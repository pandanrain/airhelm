package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
