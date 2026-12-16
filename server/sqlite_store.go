package server

import (
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/airhelm/proto"
)

const serverSQLiteSchema = `
CREATE TABLE IF NOT EXISTS device_snapshots (
	device_id TEXT PRIMARY KEY,
	hostname TEXT NOT NULL DEFAULT '',
	last_seen_unix INTEGER NOT NULL DEFAULT 0,
	tasks_json TEXT NOT NULL DEFAULT '[]',
	repos_json TEXT NOT NULL DEFAULT '[]',
	repo_details_json TEXT NOT NULL DEFAULT '{}',
	engines_json TEXT NOT NULL DEFAULT '[]',
	doctor_json TEXT NOT NULL DEFAULT '',
	runtime_json TEXT NOT NULL DEFAULT '',
	pending_actions_json TEXT NOT NULL DEFAULT '[]',
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS webpush_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS webpush_subscriptions (
	endpoint TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	p256dh TEXT NOT NULL,
	auth TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_webpush_subscriptions_session ON webpush_subscriptions(session_id);
`

type brokerSQLiteStore struct {
	db *sql.DB
}

type persistedDeviceSnapshot struct {
	DeviceID           string
	Hostname           string
	LastSeenUnix       int64
	Tasks              []*proto.Task
	Repos              []string
	RepoDetails        map[string]proto.RepoSummary
	Engines            []proto.EngineInfo
	Doctor             *proto.DoctorReport
	Runtime            *proto.AgentRuntimeInfo
	PendingActions     []*proto.ActionCommand
	UpdatedAtUnix      int64
}

func openBrokerSQLiteStore(dbPath string) (*brokerSQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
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
	if _, err := db.Exec(serverSQLiteSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &brokerSQLiteStore{db: db}, nil
}

func (s *brokerSQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *brokerSQLiteStore) loadSnapshots(maxAge time.Duration) ([]persistedDeviceSnapshot, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	cutoff := time.Now().Add(-maxAge).Unix()
	rows, err := s.db.Query(`
		SELECT device_id, hostname, last_seen_unix, tasks_json, repos_json, repo_details_json,
		       engines_json, doctor_json, runtime_json, pending_actions_json, updated_at
		FROM device_snapshots
		WHERE updated_at = 0 OR updated_at >= ?
	`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []persistedDeviceSnapshot
	for rows.Next() {
		var (
			deviceID, hostname                                          string
			lastSeenUnix, updatedAtUnix                                 int64
			tasksRaw, reposRaw, repoDetailsRaw, enginesRaw              string
			doctorRaw, runtimeRaw, pendingActionsRaw                    string
		)
		if err := rows.Scan(
			&deviceID, &hostname, &lastSeenUnix,
			&tasksRaw, &reposRaw, &repoDetailsRaw,
			&enginesRaw, &doctorRaw, &runtimeRaw, &pendingActionsRaw, &updatedAtUnix,
		); err != nil {
			return nil, err
		}
		snap := persistedDeviceSnapshot{
			DeviceID:      deviceID,
			Hostname:      hostname,
			LastSeenUnix:  lastSeenUnix,
			UpdatedAtUnix: updatedAtUnix,
		}
		if tasksRaw != "" {
			_ = json.Unmarshal([]byte(tasksRaw), &snap.Tasks)
		}
		if reposRaw != "" {
			_ = json.Unmarshal([]byte(reposRaw), &snap.Repos)
		}
		if repoDetailsRaw != "" {
			_ = json.Unmarshal([]byte(repoDetailsRaw), &snap.RepoDetails)
		}
		if enginesRaw != "" {
			_ = json.Unmarshal([]byte(enginesRaw), &snap.Engines)
		}
		if doctorRaw != "" {
			var doc proto.DoctorReport
			if json.Unmarshal([]byte(doctorRaw), &doc) == nil {
				snap.Doctor = &doc
			}
		}
		if runtimeRaw != "" {
			var rt proto.AgentRuntimeInfo
			if json.Unmarshal([]byte(runtimeRaw), &rt) == nil {
				snap.Runtime = &rt
			}
		}
		if pendingActionsRaw != "" {
			_ = json.Unmarshal([]byte(pendingActionsRaw), &snap.PendingActions)
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) saveSnapshot(snap persistedDeviceSnapshot) error {
	if s == nil || s.db == nil || snap.DeviceID == "" {
		return nil
	}
	tasksJSON, err := json.Marshal(snap.Tasks)
	if err != nil {
		return err
	}
	reposJSON, err := json.Marshal(snap.Repos)
	if err != nil {
		return err
	}
	repoDetailsJSON, err := json.Marshal(snap.RepoDetails)
	if err != nil {
		return err
	}
	enginesJSON, err := json.Marshal(snap.Engines)
	if err != nil {
		return err
	}
	var doctorJSON string
	if snap.Doctor != nil {
		if b, err := json.Marshal(snap.Doctor); err == nil {
			doctorJSON = string(b)
		}
	}
	var runtimeJSON string
	if snap.Runtime != nil {
		if b, err := json.Marshal(snap.Runtime); err == nil {
			runtimeJSON = string(b)
		}
	}
	pendingJSON, err := json.Marshal(snap.PendingActions)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(`
		INSERT INTO device_snapshots (
			device_id, hostname, last_seen_unix, tasks_json, repos_json, repo_details_json,
			engines_json, doctor_json, runtime_json, pending_actions_json, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			hostname = excluded.hostname,
			last_seen_unix = excluded.last_seen_unix,
			tasks_json = excluded.tasks_json,
			repos_json = excluded.repos_json,
			repo_details_json = excluded.repo_details_json,
			engines_json = excluded.engines_json,
			doctor_json = excluded.doctor_json,
			runtime_json = excluded.runtime_json,
			pending_actions_json = excluded.pending_actions_json,
			updated_at = excluded.updated_at
	`,
		snap.DeviceID,
		snap.Hostname,
		snap.LastSeenUnix,
		string(tasksJSON),
		string(reposJSON),
		string(repoDetailsJSON),
		string(enginesJSON),
		doctorJSON,
		runtimeJSON,
		string(pendingJSON),
		snap.UpdatedAtUnix,
	)
	return err
}

func (s *brokerSQLiteStore) deleteDevice(deviceID string) error {
	if s == nil || s.db == nil || deviceID == "" {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM device_snapshots WHERE device_id = ?`, deviceID)
	return err
}

func (b *Broker) initSQLite(dataDir string) {
	dbPath := filepath.Join(dataDir, "airhelm-server.db")
	st, err := openBrokerSQLiteStore(dbPath)
	if err != nil {
		log.Printf("[AgentServer] 无法初始化 SQLite 持久化 (%s): %v", dbPath, err)
		return
	}
	b.sqlite = st
	snaps, err := st.loadSnapshots(30 * 24 * time.Hour)
	if err != nil {
		log.Printf("[AgentServer] 加载 SQLite 设备快照失败: %v", err)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, snap := range snaps {
		if snap.DeviceID == "" {
			continue
		}
		if snap.Hostname != "" {
			b.clientHostname[snap.DeviceID] = snap.Hostname
		}
		if snap.LastSeenUnix > 0 {
			b.lastHeartbeat[snap.DeviceID] = time.Unix(snap.LastSeenUnix, 0)
		}
		if snap.Repos != nil {
			b.clientRepos[snap.DeviceID] = snap.Repos
		}
		if snap.RepoDetails != nil {
			b.clientRepoDetails[snap.DeviceID] = snap.RepoDetails
		}
		if len(snap.Engines) > 0 {
			b.clientEngines[snap.DeviceID] = snap.Engines
		}
		if snap.Doctor != nil {
			b.clientDoctor[snap.DeviceID] = snap.Doctor
		}
		if snap.Runtime != nil {
			b.agentRuntimes[snap.DeviceID] = *snap.Runtime
		}
		if len(snap.Tasks) > 0 {
			filtered := make([]*proto.Task, 0, len(snap.Tasks))
			for _, t := range snap.Tasks {
				if t == nil || t.ID == "" || b.isTaskDeletedLocked(snap.DeviceID, t) {
					continue
				}
				filtered = append(filtered, t)
				b.taskDevices[t.ID] = snap.DeviceID
			}
			b.clientTasks[snap.DeviceID] = filtered
		}
		if len(snap.PendingActions) > 0 {
			actions := make([]*proto.ActionCommand, 0, len(snap.PendingActions))
			for _, act := range snap.PendingActions {
				if act == nil || act.ID == "" {
					continue
				}
				if act.Action != "delete" && act.TaskID != "" && b.isTaskDeletedLocked(snap.DeviceID, &proto.Task{ID: act.TaskID}) {
					continue
				}
				actions = append(actions, act)
				b.actionHistory[act.ID] = act
			}
			if len(actions) > 0 {
				b.pendingActions[snap.DeviceID] = actions
			}
		}
	}
}

func (b *Broker) persistDeviceLocked(deviceID string, force bool) {
	if b == nil || b.sqlite == nil || deviceID == "" {
		return
	}
	now := time.Now()
	if !force {
		if last, ok := b.lastPersistAt[deviceID]; ok && now.Sub(last) < 15*time.Second {
			return
		}
	}
	var lastSeenUnix int64
	if t, ok := b.lastHeartbeat[deviceID]; ok && !t.IsZero() {
		lastSeenUnix = t.Unix()
	}
	var rtPtr *proto.AgentRuntimeInfo
	if rt, ok := b.agentRuntimes[deviceID]; ok {
		rtCopy := rt
		rtPtr = &rtCopy
	}
	snap := persistedDeviceSnapshot{
		DeviceID:       deviceID,
		Hostname:       b.clientHostname[deviceID],
		LastSeenUnix:   lastSeenUnix,
		Tasks:          b.clientTasks[deviceID],
		Repos:          b.clientRepos[deviceID],
		RepoDetails:    b.clientRepoDetails[deviceID],
		Engines:        b.clientEngines[deviceID],
		Doctor:         b.clientDoctor[deviceID],
		Runtime:        rtPtr,
		PendingActions: b.pendingActions[deviceID],
		UpdatedAtUnix:  now.Unix(),
	}
	if err := b.sqlite.saveSnapshot(snap); err != nil {
		log.Printf("[AgentServer] 持久化设备快照失败 (%s): %v", deviceID, err)
		return
	}
	b.lastPersistAt[deviceID] = now
}

func (s *Server) Close() error {
	if s == nil || s.broker == nil || s.broker.sqlite == nil {
		return nil
	}
	return s.broker.sqlite.Close()
}
