package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestBrokerSQLitePersistenceAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	srv1 := New(Config{DataDir: dir, BinDir: dir})

	secret := "test-device-secret-123"

	hbReq := proto.HeartbeatRequest{
		DeviceID:       "dev-persist-1",
		Hostname:       "macbook-pro",
		AvailableRepos: []string{"airhelm", "demo"},
		Engines: []proto.EngineInfo{
			{Label: "Claude Code", Value: "claude", Model: "claude-sonnet-4-6", Available: true},
		},
		Tasks: []*proto.Task{
			{
				ID:           "TASK-PERSIST-1",
				Title:        "Investigate relay reconnect",
				Status:       proto.StatusFinished,
				Engine:       "claude",
				ApprovalMode: "ask",
				RepoName:     "airhelm",
				UpdatedAt:    time.Now(),
				CreatedAt:    time.Now(),
			},
		},
	}
	hbBody, _ := json.Marshal(hbReq)
	req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbBody))
	req.Header.Set("X-Agent-Device-ID", "dev-persist-1")
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	srv1.HandleHeartbeat(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Simulate an offline pending claim action queued while the device is about to go offline
	srv1.broker.mu.Lock()
	srv1.broker.pendingActions["dev-persist-1"] = append(srv1.broker.pendingActions["dev-persist-1"], &proto.ActionCommand{
		ID:        "act-persist-1",
		TaskID:    "TASK-PERSIST-2",
		Action:    "claim",
		Status:    "pending",
		Payload:   map[string]any{"input": "fix bug"},
		CreatedAt: time.Now(),
	})
	srv1.broker.persistDeviceLocked("dev-persist-1", true)
	srv1.broker.mu.Unlock()

	if err := srv1.Close(); err != nil {
		t.Fatalf("srv1.Close failed: %v", err)
	}

	// Start a fresh server instance against the same DataDir
	srv2 := New(Config{DataDir: dir, BinDir: dir})
	defer srv2.Close()

	srv2.broker.mu.RLock()
	tasks := srv2.broker.clientTasks["dev-persist-1"]
	repos := srv2.broker.clientRepos["dev-persist-1"]
	engines := srv2.broker.clientEngines["dev-persist-1"]
	pending := srv2.broker.pendingActions["dev-persist-1"]
	hostname := srv2.broker.clientHostname["dev-persist-1"]
	srv2.broker.mu.RUnlock()

	if hostname != "macbook-pro" {
		t.Fatalf("restored hostname = %q, want macbook-pro", hostname)
	}
	if len(tasks) != 1 || tasks[0].ID != "TASK-PERSIST-1" || tasks[0].ApprovalMode != "ask" {
		t.Fatalf("restored tasks = %+v, want TASK-PERSIST-1 with approvalMode=ask", tasks)
	}
	if len(repos) != 2 || repos[0] != "airhelm" {
		t.Fatalf("restored repos = %v, want [airhelm demo]", repos)
	}
	if len(engines) != 1 || engines[0].Value != "claude" {
		t.Fatalf("restored engines = %+v, want claude", engines)
	}
	if len(pending) != 1 || pending[0].ID != "act-persist-1" {
		t.Fatalf("restored pendingActions = %+v, want act-persist-1", pending)
	}
}

func TestBrokerInvalidateDeviceCachesScoped(t *testing.T) {
	dir := t.TempDir()
	srv := New(Config{DataDir: dir, BinDir: dir})
	defer srv.Close()

	b := srv.broker
	b.mu.Lock()
	keyA := sessionDeviceKey{sessionID: "sess-a", deviceID: "dev-a"}
	keyB := sessionDeviceKey{sessionID: "sess-b", deviceID: "dev-b"}
	keyMulti := sessionDeviceKey{sessionID: "sess-multi", deviceID: ""}
	b.sessionTasksCache[keyA] = &sessionTasksCacheEntry{deviceIDs: []string{"dev-a"}}
	b.sessionTasksCache[keyB] = &sessionTasksCacheEntry{deviceIDs: []string{"dev-b"}}
	b.sessionTasksCache[keyMulti] = &sessionTasksCacheEntry{deviceIDs: []string{"dev-a", "dev-b"}}

	b.InvalidateDeviceCachesLocked("dev-a")

	_, hasA := b.sessionTasksCache[keyA]
	_, hasB := b.sessionTasksCache[keyB]
	_, hasMulti := b.sessionTasksCache[keyMulti]
	b.mu.Unlock()

	if hasA {
		t.Fatal("expected dev-a cache entry invalidated")
	}
	if hasMulti {
		t.Fatal("expected multi-device cache entry containing dev-a invalidated")
	}
	if !hasB {
		t.Fatal("expected unrelated dev-b cache entry preserved")
	}
}
