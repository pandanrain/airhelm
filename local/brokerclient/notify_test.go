package brokerclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
)

func TestCheckAndDispatchNotificationsTransitions(t *testing.T) {
	var (
		mu       sync.Mutex
		received []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		mu.Lock()
		received = append(received, r.Header.Get("X-Airhelm-Event"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.RemoteControl.ServerURL = "https://airhelm.example.test"
	cfg.Notifications = config.NotificationsConfig{
		Webhooks: []config.WebhookConfig{{URL: srv.URL}},
	}
	c := &BrokerClient{cfg: cfg}

	// 1. Initial seed: old finished task should NOT trigger a notification.
	c.checkAndDispatchNotifications([]*model.Task{
		{ID: "old-1", Title: "Old Task", Status: model.StatusFinished, CreatedAt: time.Now().Add(-time.Hour)},
		{ID: "run-1", Title: "Active Task", Status: model.StatusRunning, CreatedAt: time.Now()},
	}, "mac")
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if len(received) != 0 {
		mu.Unlock()
		t.Fatalf("expected 0 notifications on initial seed, got %v", received)
	}
	mu.Unlock()

	// 2. Transition RUNNING -> WAITING_APPROVAL -> FINISHED
	c.checkAndDispatchNotifications([]*model.Task{
		{ID: "old-1", Title: "Old Task", Status: model.StatusFinished},
		{ID: "run-1", Title: "Active Task", Status: model.StatusWaitingApproval, RepoName: "airhelm", Engine: "codex"},
	}, "mac")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Same status again should NOT re-fire.
	c.checkAndDispatchNotifications([]*model.Task{
		{ID: "run-1", Title: "Active Task", Status: model.StatusWaitingApproval},
	}, "mac")

	c.checkAndDispatchNotifications([]*model.Task{
		{ID: "run-1", Title: "Active Task", Status: model.StatusFinished, ResolutionComment: "All fixed"},
	}, "mac")

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[0] != "waiting_approval" || received[1] != "completed" {
		t.Fatalf("unexpected notification events: %v", received)
	}
}
