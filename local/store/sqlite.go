package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/airhelm/local/model"
)

const localSQLiteSchema = `
CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	created_at_ns INTEGER NOT NULL DEFAULT 0,
	payload_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_created ON tasks(created_at_ns DESC);

CREATE TABLE IF NOT EXISTS deleted_tasks (
	id TEXT PRIMARY KEY,
	deleted_at INTEGER NOT NULL DEFAULT 0
);
`

func deriveSQLitePath(jsonPath string) string {
	dir := filepath.Dir(jsonPath)
	base := filepath.Base(jsonPath)
	if strings.HasSuffix(strings.ToLower(base), ".json") {
		base = strings.TrimSuffix(base, filepath.Ext(base)) + ".db"
	} else {
		base = base + ".db"
	}
	return filepath.Join(dir, base)
}

func (s *LocalStore) ensureSQLiteLocked() (*sql.DB, error) {
	if s.db != nil {
		return s.db, nil
	}
	if s.dbPath == "" {
		s.dbPath = deriveSQLitePath(s.filePath)
	}
	if err := os.MkdirAll(filepath.Dir(s.dbPath), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", s.dbPath)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(s.dbPath, 0600)
	db.SetMaxOpenConns(1)
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	if _, err := db.Exec(localSQLiteSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.db = db
	return db, nil
}

// Close 关闭底层 SQLite 连接
func (s *LocalStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	_ = s.flushDirtyStreamingTasksLocked()
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *LocalStore) upsertSQLiteTaskLocked(db *sql.DB, t *model.Task) error {
	if db == nil || t == nil || t.ID == "" {
		return nil
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = db.Exec(`
		INSERT INTO tasks (id, created_at_ns, payload_json)
		VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			created_at_ns = excluded.created_at_ns,
			payload_json = excluded.payload_json
	`, t.ID, t.CreatedAt.UnixNano(), string(data))
	return err
}

func (s *LocalStore) deleteSQLiteTasksLocked(db *sql.DB, ids ...string) error {
	if db == nil || len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		if ids[0] == "" {
			return nil
		}
		_, err := db.Exec(`DELETE FROM tasks WHERE id = ?`, ids[0])
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`DELETE FROM tasks WHERE id = ?`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, err := stmt.Exec(id); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *LocalStore) upsertSQLiteDeletedLocked(db *sql.DB, entries map[string]int64) error {
	if db == nil {
		return nil
	}
	cutoff := time.Now().Add(-60 * 24 * time.Hour).Unix()
	for id, ts := range s.deletedTaskIDs {
		if ts < cutoff {
			delete(s.deletedTaskIDs, id)
		}
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM deleted_tasks WHERE deleted_at < ?`, cutoff); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare(`
		INSERT INTO deleted_tasks (id, deleted_at)
		VALUES (?, ?)
		ON CONFLICT(id) DO UPDATE SET deleted_at = excluded.deleted_at
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for id, ts := range entries {
		if id == "" {
			continue
		}
		if _, err := stmt.Exec(id, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *LocalStore) loadFromSQLiteLocked() (loaded bool, err error) {
	db, err := s.ensureSQLiteLocked()
	if err != nil {
		return false, err
	}

	delRows, err := db.Query(`SELECT id, deleted_at FROM deleted_tasks`)
	if err != nil {
		return false, err
	}
	for delRows.Next() {
		var id string
		var ts int64
		if scanErr := delRows.Scan(&id, &ts); scanErr == nil && id != "" {
			s.deletedTaskIDs[id] = ts
		}
	}
	_ = delRows.Close()

	rows, err := db.Query(`SELECT payload_json FROM tasks ORDER BY created_at_ns DESC`)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	now := time.Now()
	rowCount := 0
	needsCompactionFlush := false
	for rows.Next() {
		rowCount++
		var payload string
		if scanErr := rows.Scan(&payload); scanErr != nil {
			return false, scanErr
		}
		var t model.Task
		if json.Unmarshal([]byte(payload), &t) != nil || t.ID == "" {
			needsCompactionFlush = true
			continue
		}
		if s.isTaskDeletedLocked(t.ID) {
			needsCompactionFlush = true
			continue
		}
		if t.IsExternalMirror && strings.Contains(t.Title, "镜像会话") && len(t.ChatHistory) == 0 {
			needsCompactionFlush = true
			continue
		}
		if isTaskExpiredForStorage(&t, now) {
			needsCompactionFlush = true
			continue
		}
		if compactTaskForStorage(&t, now) {
			needsCompactionFlush = true
		}
		s.tasks[t.ID] = &t
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if rowCount == 0 && len(s.deletedTaskIDs) == 0 {
		return false, nil
	}
	if needsCompactionFlush {
		_ = s.flushSQLiteTasksLocked(db)
	}
	return true, nil
}

func (s *LocalStore) flushSQLiteTasksLocked(db *sql.DB) error {
	list := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		if t != nil {
			list = append(list, t)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tasks`); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO tasks (id, created_at_ns, payload_json) VALUES (?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, t := range list {
		data, err := json.Marshal(t)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if _, err := stmt.Exec(t.ID, t.CreatedAt.UnixNano(), string(data)); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *LocalStore) flushSQLiteDeletedLocked(db *sql.DB) error {
	cutoff := time.Now().Add(-60 * 24 * time.Hour).Unix()
	for id, ts := range s.deletedTaskIDs {
		if ts < cutoff {
			delete(s.deletedTaskIDs, id)
		}
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM deleted_tasks`); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO deleted_tasks (id, deleted_at) VALUES (?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for id, ts := range s.deletedTaskIDs {
		if _, err := stmt.Exec(id, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
