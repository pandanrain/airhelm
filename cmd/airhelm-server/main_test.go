package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
