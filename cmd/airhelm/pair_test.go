package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDoDeviceRequestDoesNotLeakRelaySessionToUntrustedServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AIRHELM_DIR", "")
	t.Setenv("AGENT_BOOTSTRAP_SECRET", "bootstrap-secret-xyz")

	credsDir := filepath.Join(home, ".airhelm", "creds")
	if err := os.MkdirAll(credsDir, 0700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{
		"token":     "relay-session-secret-123",
		"serverUrl": "https://airhelm.example.com",
	})
	if err := os.WriteFile(filepath.Join(credsDir, "relay.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	var gotSession, gotBootstrap string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("X-Airhelm-Session")
		gotBootstrap = r.Header.Get("X-Agent-Bootstrap-Token")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// 1. Untrusted custom server must NEVER receive X-Airhelm-Session or X-Agent-Bootstrap-Token.
	if _, _, err := doDeviceRequestWithTrustedOrigins(http.MethodPost, srv.URL+"/api/agent/pair/start", []string{"https://airhelm.example.com"}, "dev-1", "sec-1", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if gotSession != "" || gotBootstrap != "" {
		t.Fatalf("leaked relay credentials to untrusted server: session=%q bootstrap=%q", gotSession, gotBootstrap)
	}

	// 2. Trusted origin receives X-Airhelm-Session and X-Agent-Bootstrap-Token.
	if _, _, err := doDeviceRequestWithTrustedOrigins(http.MethodPost, srv.URL+"/api/agent/pair/start", []string{srv.URL}, "dev-1", "sec-1", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if gotSession != "relay-session-secret-123" || gotBootstrap != "bootstrap-secret-xyz" {
		t.Fatalf("expected relay credentials for trusted server, got session=%q bootstrap=%q", gotSession, gotBootstrap)
	}
}

func TestRenderTerminalQRAdaptiveContrast(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	colored := renderTerminalQR("https://example.ts.net/?pair=ABC12345")
	if !strings.Contains(colored, "\x1b[30;107m") || !strings.Contains(colored, "\x1b[0m\n") {
		t.Fatalf("expected black-on-white ANSI framing in QR output")
	}

	t.Setenv("NO_COLOR", "1")
	plain := renderTerminalQR("https://example.ts.net/?pair=ABC12345")
	if strings.Contains(plain, "\x1b[") {
		t.Fatalf("expected NO_COLOR QR output without ANSI escapes")
	}
	if !strings.Contains(plain, "▀") && !strings.Contains(plain, "▄") && !strings.Contains(plain, "█") {
		t.Fatalf("expected half-block QR glyphs in plain output")
	}
}

func TestParsePairArgsShareMode(t *testing.T) {
	now := time.Unix(1700000000, 0)

	plainOpts, err := parsePairArgs(nil, now)
	if err != nil {
		t.Fatalf("plain parsePairArgs failed: %v", err)
	}
	if plainOpts.ShareMode || plainOpts.ShareGrant != nil {
		t.Fatalf("expected nil ShareGrant for normal pair, got %+v", plainOpts)
	}

	shortShare, err := parsePairArgs([]string{"-share"}, now)
	if err != nil {
		t.Fatalf("-share parsePairArgs failed: %v", err)
	}
	if shortShare.ShareGrant == nil || shortShare.ShareGrant.Role != "share" || shortShare.ShareGrant.ApprovalCeiling != "read-only" {
		t.Fatalf("unexpected default -share grant: %+v", shortShare.ShareGrant)
	}

	scoped, err := parsePairArgs([]string{
		"--share",
		"--repos", "gochat, airhelm , gochat",
		"--engines=codex,deepseek",
		"--mode", "ask",
		"--ttl", "2h",
	}, now)
	if err != nil {
		t.Fatalf("scoped --share parsePairArgs failed: %v", err)
	}
	g := scoped.ShareGrant
	if g == nil || g.Role != "share" || g.ApprovalCeiling != "ask" {
		t.Fatalf("unexpected grant header: %+v", g)
	}
	if len(g.AllowedRepos) != 2 || g.AllowedRepos[0] != "gochat" || g.AllowedRepos[1] != "airhelm" {
		t.Fatalf("unexpected AllowedRepos: %+v", g.AllowedRepos)
	}
	if len(g.AllowedEngines) != 2 || g.AllowedEngines[0] != "codex" || g.AllowedEngines[1] != "deepseek" {
		t.Fatalf("unexpected AllowedEngines: %+v", g.AllowedEngines)
	}
	if wantExp := now.Add(2 * time.Hour).Unix(); g.ExpiresAt != wantExp {
		t.Fatalf("ExpiresAt=%d want=%d", g.ExpiresAt, wantExp)
	}

	dayTTL, err := parsePairArgs([]string{"--share", "--ttl=7d"}, now)
	if err != nil {
		t.Fatalf("--ttl=7d failed: %v", err)
	}
	if wantExp := now.Add(7 * 24 * time.Hour).Unix(); dayTTL.ShareGrant.ExpiresAt != wantExp {
		t.Fatalf("7d ExpiresAt=%d want=%d", dayTTL.ShareGrant.ExpiresAt, wantExp)
	}

	autoShare, err := parsePairArgs([]string{"--share", "--mode", "auto"}, now)
	if err != nil {
		t.Fatalf("--mode auto parsePairArgs failed: %v", err)
	}
	if autoShare.ShareGrant == nil || autoShare.ShareGrant.ApprovalCeiling != "auto" {
		t.Fatalf("expected approvalCeiling=auto, got %+v", autoShare.ShareGrant)
	}

	invalidCases := [][]string{
		{"--share", "--mode", "invalid"},
		{"--repos", "gochat"},
		{"--share", "--ttl", "0s"},
		{"--share", "--repos"},
	}
	for _, tc := range invalidCases {
		if _, err := parsePairArgs(tc, now); err == nil {
			t.Fatalf("expected error for args %v, got nil", tc)
		}
	}
}
