package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentserver "github.com/pandanrain/airhelm/server"
	agentweb "github.com/pandanrain/airhelm/web"
)

func TestResolveFileConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	raw := []byte(`addr: "0.0.0.0:6791"
data_dir: "/var/lib/airhelm/data"
bin_dir: "/var/lib/airhelm/bin"
web_dir: "/var/lib/airhelm/web"
vapid_subject: "mailto:ops@example.com"
bootstrap_secret: "boot-123"
enroll_mode: "invite"
admin_devices:
  - dev-admin-1
admin_sessions:
  - sess-admin-1
`)
	if err := os.WriteFile(cfgPath, raw, 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := resolveFileConfig(cfgPath, true)
	if err != nil {
		t.Fatalf("resolveFileConfig failed: %v", err)
	}
	if cfg.Addr != "0.0.0.0:6791" || cfg.DataDir != "/var/lib/airhelm/data" || cfg.BinDir != "/var/lib/airhelm/bin" ||
		cfg.WebDir != "/var/lib/airhelm/web" || cfg.VAPIDSubject != "mailto:ops@example.com" ||
		cfg.BootstrapSecret != "boot-123" || cfg.EnrollMode != "invite" ||
		len(cfg.AdminDevices) != 1 || cfg.AdminDevices[0] != "dev-admin-1" ||
		len(cfg.AdminSessions) != 1 || cfg.AdminSessions[0] != "sess-admin-1" {
		t.Fatalf("unexpected resolved config: %+v", cfg)
	}

	// Explicit missing file must return an error
	if _, err := resolveFileConfig(filepath.Join(dir, "missing.yaml"), true); err == nil {
		t.Fatalf("expected error for explicit missing config")
	}

	// Implicit missing default config falls back to defaults
	defCfg, err := resolveFileConfig(filepath.Join(dir, "missing.yaml"), false)
	if err != nil {
		t.Fatalf("expected defaults for implicit missing config, got %v", err)
	}
	if defCfg.Addr != "127.0.0.1:6790" || defCfg.DataDir != "data/agent-server" || defCfg.BinDir != "bin" {
		t.Fatalf("unexpected default config: %+v", defCfg)
	}
}

func TestServerAndWebRouteMounting(t *testing.T) {
	dir := t.TempDir()
	srv := agentserver.New(agentserver.Config{DataDir: dir, BinDir: dir})
	defer srv.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv.RegisterRoutes(mux)
	agentweb.RegisterRoutes(mux, nil)

	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
		{http.MethodGet, "/", http.StatusOK},
		{http.MethodGet, "/api/agent/status", http.StatusOK},
		{http.MethodGet, "/api/agent/tasks", http.StatusUnauthorized},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
		}
	}
}

func TestEnrollTokenCLIAndLiveReload(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	dataDir := filepath.Join(dir, "data")
	rawCfg := []byte("data_dir: " + dataDir + "\nenroll_mode: invite\n")
	if err := os.WriteFile(cfgPath, rawCfg, 0600); err != nil {
		t.Fatal(err)
	}

	// Simulate an already-running server's PairingStore in invite mode.
	liveStore := agentserver.NewPairingStore(dataDir)
	liveStore.ConfigureAccess("invite", "", nil, nil)

	// 1. Create a token via CLI (separate PairingStore instance writing to disk).
	var out, errBuf bytes.Buffer
	if err := runInviteCLI([]string{"-c", cfgPath, "-ttl", "1h", "-json", "alice-mac"}, "config.yaml", false, &out, &errBuf); err != nil {
		t.Fatalf("invite create failed: %v (stderr=%s)", err, errBuf.String())
	}
	var created struct {
		Token string `json:"token"`
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	if err := json.Unmarshal(out.Bytes(), &created); err != nil {
		t.Fatalf("decode create json: %v (raw=%s)", err, out.String())
	}
	if !strings.HasPrefix(created.Token, "enr_") || created.ID == "" || created.Label != "alice-mac" {
		t.Fatalf("unexpected created token: %+v", created)
	}

	// 2. Live server sees the token via ListEnrollTokens without restart.
	if toks := liveStore.ListEnrollTokens(); len(toks) != 1 || toks[0].ID != created.ID {
		t.Fatalf("liveStore.ListEnrollTokens() = %+v, want 1 token %s", toks, created.ID)
	}

	// 3. Live server accepts a new device presenting the CLI-created token without restart.
	req := httptest.NewRequest(http.MethodPost, "/api/agent/register", nil)
	req.Header.Set("X-Agent-Device-ID", "dev-alice-1")
	req.Header.Set("Authorization", "Bearer secret-device-key-0123456789abcdef")
	req.Header.Set("X-Agent-Enroll-Token", created.Token)
	if devID, ok := liveStore.AuthenticateDevice(req, "", "Alice-MacBook"); !ok || devID != "dev-alice-1" {
		t.Fatalf("expected live server to accept CLI-created enroll token, got devID=%q ok=%v", devID, ok)
	}

	// 4. Reusing the one-time token for a second device must fail.
	req2 := httptest.NewRequest(http.MethodPost, "/api/agent/register", nil)
	req2.Header.Set("X-Agent-Device-ID", "dev-bob-2")
	req2.Header.Set("Authorization", "Bearer secret-device-key-fedcba9876543210")
	req2.Header.Set("X-Agent-Enroll-Token", created.Token)
	if _, ok := liveStore.AuthenticateDevice(req2, "", "Bob-MacBook"); ok {
		t.Fatalf("expected reused enroll token to be rejected")
	}

	// 5. Create another token and delete via `rm <id>`.
	out.Reset()
	if err := runInviteCLI([]string{"-c", cfgPath, "-json", "to-delete"}, "config.yaml", false, &out, &errBuf); err != nil {
		t.Fatalf("second invite failed: %v", err)
	}
	var created2 struct {
		Token string `json:"token"`
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	if err := json.Unmarshal(out.Bytes(), &created2); err != nil {
		t.Fatal(err)
	}
	if created2.Label != "to-delete" {
		t.Fatalf("expected positional label 'to-delete', got %q", created2.Label)
	}
	out.Reset()
	if err := runInviteCLI([]string{"rm", "-c", cfgPath, "-json", created2.ID}, "config.yaml", false, &out, &errBuf); err != nil {
		t.Fatalf("rm failed: %v", err)
	}
	req3 := httptest.NewRequest(http.MethodPost, "/api/agent/register", nil)
	req3.Header.Set("X-Agent-Device-ID", "dev-charlie-3")
	req3.Header.Set("Authorization", "Bearer secret-device-key-1122334455667788")
	req3.Header.Set("X-Agent-Enroll-Token", created2.Token)
	if _, ok := liveStore.AuthenticateDevice(req3, "", "Charlie-MacBook"); ok {
		t.Fatalf("expected CLI-deleted enroll token to be rejected by live server")
	}
}
