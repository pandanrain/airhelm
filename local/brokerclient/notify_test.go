package brokerclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestNormalizeNotifyTitle(t *testing.T) {
	// 110-rune title (previously truncated at 96) with embedded newlines should be preserved cleanly.
	mid := "[16:44:24] 备用客服账号1 (@木鱼): ID：87510640 平台：趣对聊\n拉黑用户后服务端送礼接口未做黑名单校验导致仍可送礼问题排查"
	gotMid := normalizeNotifyTitle(mid, maxNotifyTitleRunes)
	if strings.Contains(gotMid, "\n") {
		t.Fatalf("expected newlines collapsed in notify title: %q", gotMid)
	}
	if strings.HasSuffix(gotMid, "...") {
		t.Fatalf("expected title under %d runes not truncated: %q", maxNotifyTitleRunes, gotMid)
	}

	// Overlong title (> 200 runes) truncates without trailing whitespace before ellipsis.
	over := strings.Repeat("甲乙丙丁 ", 60)
	gotOver := normalizeNotifyTitle(over, maxNotifyTitleRunes)
	if !strings.HasSuffix(gotOver, "...") {
		t.Fatalf("expected ellipsis on overlong title: %q", gotOver)
	}
	if strings.HasSuffix(gotOver, " ...") {
		t.Fatalf("unexpected trailing space before ellipsis: %q", gotOver)
	}
	if len([]rune(gotOver)) > maxNotifyTitleRunes+3 {
		t.Fatalf("overlong title exceeded max length: %d", len([]rune(gotOver)))
	}
}
