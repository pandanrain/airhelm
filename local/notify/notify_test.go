package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
)

func TestDetectTypeAndEventFilter(t *testing.T) {
	if got := DetectType("https://open.feishu.cn/open-apis/bot/v2/hook/abc", ""); got != "feishu" {
		t.Fatalf("expected feishu, got %s", got)
	}
	if got := DetectType("https://hooks.slack.com/services/T0/B0/XX", ""); got != "slack" {
		t.Fatalf("expected slack, got %s", got)
	}
	if got := DetectType("https://discord.com/api/webhooks/123/abc", ""); got != "discord" {
		t.Fatalf("expected discord, got %s", got)
	}
	if got := DetectType("https://example.com/hook", ""); got != "webhook" {
		t.Fatalf("expected webhook, got %s", got)
	}

	disabled := false
	if EventAllowed(config.WebhookConfig{URL: "https://a.test", Enabled: &disabled}, EventCompleted) {
		t.Fatal("disabled webhook should not fire")
	}
	wh := config.WebhookConfig{URL: "https://a.test", Events: []string{EventWaitingApproval}}
	if !EventAllowed(wh, EventWaitingApproval) || EventAllowed(wh, EventCompleted) {
		t.Fatal("event filter mismatch")
	}
}

func TestDispatchSignedWebhookAndFormats(t *testing.T) {
	var gotBody []byte
	var gotSig string
	var gotEvent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Airhelm-Signature")
		gotEvent = r.Header.Get("X-Airhelm-Event")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ev := Event{
		Type:      EventWaitingApproval,
		TaskID:    "codex:demo-1",
		Title:     "Fix login race condition",
		Repo:      "airhelm",
		Engine:    "codex",
		Status:    "WAITING_APPROVAL",
		Summary:   "Needs write approval to modify auth.go",
		TaskURL:   "https://demo.ts.net/tasks/codex%3Ademo-1",
		Hostname:  "mac-studio",
		Timestamp: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
	}

	secret := "top-secret"
	errs := DispatchAll(context.Background(), config.NotificationsConfig{
		Webhooks: []config.WebhookConfig{
			{URL: srv.URL, Secret: secret},
		},
	}, ev)
	if len(errs) != 0 {
		t.Fatalf("unexpected DispatchAll errors: %v", errs)
	}
	if gotEvent != EventWaitingApproval {
		t.Fatalf("unexpected X-Airhelm-Event: %q", gotEvent)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(gotBody)
	expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != expectedSig {
		t.Fatalf("signature mismatch: got %q want %q", gotSig, expectedSig)
	}
	if !strings.Contains(string(gotBody), "Fix login race condition") {
		t.Fatalf("missing title in payload: %s", string(gotBody))
	}

}

func TestBuildPayloadFormats(t *testing.T) {
	ev := Event{
		Type:      EventWaitingApproval,
		TaskID:    "codex:demo-1",
		Title:     "Fix login race condition",
		Repo:      "airhelm",
		Engine:    "codex",
		Status:    "WAITING_APPROVAL",
		Summary:   "Needs write approval to modify auth.go",
		TaskURL:   "https://demo.ts.net/tasks/codex%3Ademo-1",
		Hostname:  "mac-studio",
		Timestamp: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
	}

	for _, kind := range []string{"feishu", "slack", "discord", "webhook"} {
		raw, err := BuildPayload(kind, ev)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("invalid %s payload: err=%v raw=%s", kind, err, string(raw))
		}
		if (kind == "feishu" || kind == "slack") && strings.Contains(string(raw), "Open in Airhelm") {
			t.Fatalf("unexpected action button in %s payload: %s", kind, string(raw))
		}
	}
}
