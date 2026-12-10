package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDoDeviceRequestDoesNotLeakGovSessionToUntrustedServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_BOOTSTRAP_SECRET", "bootstrap-secret-xyz")

	credsDir := filepath.Join(home, ".airhelm", "creds")
	if err := os.MkdirAll(credsDir, 0700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]string{
		"govToken": "gov-session-secret-123",
		"govUrl":   "https://airhelm.example.com",
	})
	if err := os.WriteFile(filepath.Join(credsDir, "governance.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}

	var gotSession, gotBootstrap string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("X-Gov-Session")
		gotBootstrap = r.Header.Get("X-Agent-Bootstrap-Token")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// 1. Untrusted custom server must NEVER receive X-Gov-Session or X-Agent-Bootstrap-Token.
	if _, _, err := doDeviceRequestWithTrustedOrigins(http.MethodPost, srv.URL+"/api/agent/pair/start", []string{"https://airhelm.example.com"}, "dev-1", "sec-1", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if gotSession != "" || gotBootstrap != "" {
		t.Fatalf("leaked governance credentials to untrusted server: session=%q bootstrap=%q", gotSession, gotBootstrap)
	}

	// 2. Trusted origin receives X-Gov-Session and X-Agent-Bootstrap-Token.
	if _, _, err := doDeviceRequestWithTrustedOrigins(http.MethodPost, srv.URL+"/api/agent/pair/start", []string{srv.URL}, "dev-1", "sec-1", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}
	if gotSession != "gov-session-secret-123" || gotBootstrap != "bootstrap-secret-xyz" {
		t.Fatalf("expected governance credentials for trusted server, got session=%q bootstrap=%q", gotSession, gotBootstrap)
	}
}
