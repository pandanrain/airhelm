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
CREATE TABLE IF NOT EXISTS rooms (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	invite_code TEXT NOT NULL UNIQUE,
	created_by_session_id TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS room_members (
	room_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	display_name TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'member',
	joined_at INTEGER NOT NULL,
	PRIMARY KEY (room_id, session_id)
);
CREATE INDEX IF NOT EXISTS idx_room_members_session ON room_members(session_id);
CREATE TABLE IF NOT EXISTS room_agents (
	id TEXT PRIMARY KEY,
	room_id TEXT NOT NULL,
	owner_session_id TEXT NOT NULL,
	owner_name TEXT NOT NULL DEFAULT '',
	device_id TEXT NOT NULL,
	device_name TEXT NOT NULL DEFAULT '',
	mention_name TEXT NOT NULL,
	engine TEXT NOT NULL,
	model TEXT NOT NULL DEFAULT '',
	effort TEXT NOT NULL DEFAULT '',
	repo_name TEXT NOT NULL DEFAULT '',
	repo_names_json TEXT NOT NULL DEFAULT '[]',
	approval_mode TEXT NOT NULL DEFAULT 'read-only',
	max_replies INTEGER NOT NULL DEFAULT 0,
	reply_count INTEGER NOT NULL DEFAULT 0,
	last_seen_message_id TEXT NOT NULL DEFAULT '',
	local_task_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_room_agents_mention ON room_agents(room_id, LOWER(mention_name));
CREATE INDEX IF NOT EXISTS idx_room_agents_room ON room_agents(room_id);
CREATE TABLE IF NOT EXISTS room_messages (
	id TEXT PRIMARY KEY,
	room_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	sender_type TEXT NOT NULL,
	sender_session_id TEXT NOT NULL DEFAULT '',
	sender_agent_id TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL,
	sender_engine TEXT NOT NULL DEFAULT '',
	mention_agent_ids_json TEXT NOT NULL DEFAULT '[]',
	reply_to_message_id TEXT NOT NULL DEFAULT '',
	target_agent_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL DEFAULT '',
	attachments_json TEXT NOT NULL DEFAULT '[]',
	error TEXT NOT NULL DEFAULT '',
	created_at_ns INTEGER NOT NULL,
	updated_at_ns INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_room_messages_room_time ON room_messages(room_id, created_at_ns);
CREATE TABLE IF NOT EXISTS room_assets (
	asset_key TEXT NOT NULL,
	room_id TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (asset_key, room_id)
);
CREATE INDEX IF NOT EXISTS idx_room_assets_room ON room_assets(room_id);
`

type brokerSQLiteStore struct {
	db *sql.DB
}

type persistedDeviceSnapshot struct {
	DeviceID       string
	Hostname       string
	LastSeenUnix   int64
	Tasks          []*proto.Task
	Repos          []string
	RepoDetails    map[string]proto.RepoSummary
	Engines        []proto.EngineInfo
	Doctor         *proto.DoctorReport
	Runtime        *proto.AgentRuntimeInfo
	PendingActions []*proto.ActionCommand
	UpdatedAtUnix  int64
}

func openBrokerSQLiteStore(dbPath string) (*brokerSQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(dbPath, 0600)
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
	st := &brokerSQLiteStore{db: db}
	if err := st.ensureRoomMigrations(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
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
			deviceID, hostname                             string
			lastSeenUnix, updatedAtUnix                    int64
			tasksRaw, reposRaw, repoDetailsRaw, enginesRaw string
			doctorRaw, runtimeRaw, pendingActionsRaw       string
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
	b.startPersistLoop()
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

func clonePersistedSnapshotLocked(b *Broker, deviceID string, now time.Time) persistedDeviceSnapshot {
	var lastSeenUnix int64
	if t, ok := b.lastHeartbeat[deviceID]; ok && !t.IsZero() {
		lastSeenUnix = t.Unix()
	}
	var rtPtr *proto.AgentRuntimeInfo
	if rt, ok := b.agentRuntimes[deviceID]; ok {
		rtCopy := rt
		rtPtr = &rtCopy
	}
	var tasksCopy []*proto.Task
	if src := b.clientTasks[deviceID]; len(src) > 0 {
		tasksCopy = make([]*proto.Task, 0, len(src))
		for _, t := range src {
			if t != nil {
				tasksCopy = append(tasksCopy, copyAgentTaskSnapshot(t))
			}
		}
	}
	var reposCopy []string
	if src := b.clientRepos[deviceID]; len(src) > 0 {
		reposCopy = append([]string(nil), src...)
	}
	var repoDetailsCopy map[string]proto.RepoSummary
	if src := b.clientRepoDetails[deviceID]; len(src) > 0 {
		repoDetailsCopy = make(map[string]proto.RepoSummary, len(src))
		for k, v := range src {
			repoDetailsCopy[k] = v
		}
	}
	var enginesCopy []proto.EngineInfo
	if src := b.clientEngines[deviceID]; len(src) > 0 {
		enginesCopy = make([]proto.EngineInfo, len(src))
		copy(enginesCopy, src)
	}
	var doctorCopy *proto.DoctorReport
	if src := b.clientDoctor[deviceID]; src != nil {
		d := *src
		doctorCopy = &d
	}
	var pendingCopy []*proto.ActionCommand
	if src := b.pendingActions[deviceID]; len(src) > 0 {
		pendingCopy = make([]*proto.ActionCommand, 0, len(src))
		for _, act := range src {
			if act != nil {
				a := *act
				pendingCopy = append(pendingCopy, &a)
			}
		}
	}
	return persistedDeviceSnapshot{
		DeviceID:       deviceID,
		Hostname:       b.clientHostname[deviceID],
		LastSeenUnix:   lastSeenUnix,
		Tasks:          tasksCopy,
		Repos:          reposCopy,
		RepoDetails:    repoDetailsCopy,
		Engines:        enginesCopy,
		Doctor:         doctorCopy,
		Runtime:        rtPtr,
		PendingActions: pendingCopy,
		UpdatedAtUnix:  now.Unix(),
	}
}

func (b *Broker) startPersistLoop() {
	b.persistMu.Lock()
	if b.persistQueue != nil {
		b.persistMu.Unlock()
		return
	}
	b.persistQueue = make(map[string]persistedDeviceSnapshot)
	b.persistWake = make(chan struct{}, 1)
	b.persistStop = make(chan struct{})
	b.persistDone = make(chan struct{})
	b.persistClosed = false
	b.persistMu.Unlock()

	go func() {
		defer close(b.persistDone)
		flushAll := func() {
			b.persistMu.Lock()
			if len(b.persistQueue) == 0 {
				b.persistMu.Unlock()
				return
			}
			batch := make([]persistedDeviceSnapshot, 0, len(b.persistQueue))
			for id, snap := range b.persistQueue {
				batch = append(batch, snap)
				delete(b.persistQueue, id)
			}
			b.persistMu.Unlock()
			for _, snap := range batch {
				if err := b.sqlite.saveSnapshot(snap); err != nil {
					log.Printf("[AgentServer] 持久化设备快照失败 (%s): %v", snap.DeviceID, err)
				}
			}
		}
		for {
			select {
			case <-b.persistWake:
				flushAll()
			case <-b.persistStop:
				flushAll()
				return
			}
		}
	}()
}

func (b *Broker) cancelPendingPersist(deviceID string) {
	if b == nil || deviceID == "" {
		return
	}
	b.persistMu.Lock()
	delete(b.persistQueue, deviceID)
	b.persistMu.Unlock()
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
	snap := clonePersistedSnapshotLocked(b, deviceID, now)
	b.lastPersistAt[deviceID] = now

	b.persistMu.Lock()
	if b.persistClosed || b.persistQueue == nil {
		b.persistMu.Unlock()
		return
	}
	b.persistQueue[deviceID] = snap
	wake := b.persistWake
	b.persistMu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (b *Broker) closeSQLite() error {
	if b == nil {
		return nil
	}
	b.persistMu.Lock()
	var doneCh chan struct{}
	if !b.persistClosed && b.persistStop != nil {
		b.persistClosed = true
		doneCh = b.persistDone
		close(b.persistStop)
	}
	b.persistMu.Unlock()
	if doneCh != nil {
		<-doneCh
	}
	if b.sqlite == nil {
		return nil
	}
	return b.sqlite.Close()
}

func (s *Server) Close() error {
	if s == nil || s.broker == nil {
		return nil
	}
	return s.broker.closeSQLite()
}
