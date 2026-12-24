package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
)

func TestEnsureUpConfigAutoInitializes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AIRHELM_DIR", "")
	ws := filepath.Join(home, "workspace")
	repoDir := filepath.Join(ws, "demo-app")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v (%s)", err, string(out))
	}

	cfg, err := ensureUpConfig("", ws, "claude", "")
	if err != nil {
		t.Fatalf("ensureUpConfig failed: %v", err)
	}
	if cfg.WorkspaceRoot != ws {
		t.Fatalf("WorkspaceRoot = %q, want %q", cfg.WorkspaceRoot, ws)
	}
	if cfg.DefaultEngine != "claude" {
		t.Fatalf("DefaultEngine = %q, want claude", cfg.DefaultEngine)
	}
	if cfg.ApprovalMode != "ask" {
		t.Fatalf("ApprovalMode = %q, want ask default", cfg.ApprovalMode)
	}
	if _, err := os.Stat(config.GetConfigPath()); err != nil {
		t.Fatalf("expected config saved at %s: %v", config.GetConfigPath(), err)
	}
}

func TestShouldUseExternalRelayAndListenPort(t *testing.T) {
	if shouldUseExternalRelay("") {
		t.Fatal("empty URL should use embedded relay")
	}
	if shouldUseExternalRelay("http://127.0.0.1:6790") {
		t.Fatal("loopback URL should prefer embedded relay unless --server passed")
	}
	if !shouldUseExternalRelay("https://relay.example.com") {
		t.Fatal("remote HTTPS URL should use external relay")
	}

	ln1, addr1, err := listenAvailablePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln1.Close()

	// Verify busy port falls back cleanly to next available port
	ln2, addr2, err := listenAvailablePort(addr1)
	if err != nil {
		t.Fatalf("expected fallback port when %s is busy: %v", addr1, err)
	}
	defer ln2.Close()
	if addr2 == addr1 {
		t.Fatalf("expected different fallback addr, got %s", addr2)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()
	waitForRelayReady(ts.URL, 500_000_000)
}

func TestRunCommandWithTimeoutKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix process group test")
	}
	start := time.Now()
	// Mimic macOS /usr/local/bin/tailscale wrapper: /bin/sh spawns a child holding stdout open.
	_, err := runCommandWithTimeout(200*time.Millisecond, "/bin/sh", "-c", "sleep 30")
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("runCommandWithTimeout hung for %v waiting on grandchild pipe", elapsed)
	}
}

func TestBuildDetachedUpArgsAndRuntimeState(t *testing.T) {
	args := buildDetachedUpArgs("0.0.0.0:6790", "", "tailscale", false)
	want := []string{"up", "--no-pair", "--tunnel=tailscale"}
	if len(args) != len(want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, args[i], want[i])
		}
	}

	t.Setenv("AIRHELM_DIR", t.TempDir())
	st := upRuntimeState{
		PID:       4242,
		WebURL:    "http://127.0.0.1:6790",
		MobileURL: "https://dev.tailnet.ts.net",
	}
	if err := saveUpRuntimeState(st); err != nil {
		t.Fatal(err)
	}
	got := loadUpRuntimeState()
	if got == nil || got.PID != 4242 || got.MobileURL != "https://dev.tailnet.ts.net" {
		t.Fatalf("loadUpRuntimeState = %+v", got)
	}
	// Mismatched PID must not clear another process's state.
	clearUpRuntimeState(9999)
	if loadUpRuntimeState() == nil {
		t.Fatal("clearUpRuntimeState removed state belonging to a different PID")
	}
	clearUpRuntimeState(4242)
	if loadUpRuntimeState() != nil {
		t.Fatal("expected up-state.json removed for matching PID")
	}

	if gotURL := extractTailscaleURL("Available within your tailnet:\n\nhttps://demo-mac.tail123.ts.net/\n|-- proxy http://127.0.0.1:6790"); gotURL != "https://demo-mac.tail123.ts.net" {
		t.Fatalf("extractTailscaleURL = %q", gotURL)
	}
	env := ensureCLIEnv([]string{"HOME=/tmp"})
	foundTerm := false
	for _, kv := range env {
		if kv == "TERM=dumb" {
			foundTerm = true
		}
	}
	if !foundTerm {
		t.Fatalf("ensureCLIEnv did not inject TERM=dumb: %v", env)
	}
}

func TestBuildCloudflaredArgsAndPublicURL(t *testing.T) {
	if got := normalizePublicURL("  https://airhelm.example.com/ "); got != "https://airhelm.example.com" {
		t.Fatalf("normalizePublicURL = %q", got)
	}
	if got := normalizePublicURL("airhelm.example.com"); got != "https://airhelm.example.com" {
		t.Fatalf("normalizePublicURL schemeless = %q", got)
	}

	// Quick tunnel default when cloudflared_tunnel and cloudflared_token are empty.
	args, extraEnv, fixedURL, err := buildCloudflaredArgs("http://127.0.0.1:6790", config.RemoteControlConfig{})
	if err != nil {
		t.Fatalf("unexpected error for quick tunnel: %v", err)
	}
	if len(extraEnv) != 0 {
		t.Fatalf("expected no extraEnv for quick tunnel, got %v", extraEnv)
	}
	if fixedURL != "" {
		t.Fatalf("expected empty fixedURL for quick tunnel, got %q", fixedURL)
	}
	if len(args) != 4 || args[0] != "tunnel" || args[2] != "--url" || args[3] != "http://127.0.0.1:6790" {
		t.Fatalf("unexpected quick tunnel args: %v", args)
	}

	// Token-based Cloudflare tunnel passes TUNNEL_TOKEN via env, never on the command line.
	sampleToken := "eyJhIjoiMTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIiLCJ0IjoiYWJjZGVmMDEtMjM0NS02Nzg5LWFiY2QtZWYwMTIzNDU2Nzg5IiwicyI6ImR1bW15c2VjcmV0In0="
	args, extraEnv, fixedURL, err = buildCloudflaredArgs("http://127.0.0.1:6790", config.RemoteControlConfig{
		CloudflaredToken: "cloudflared tunnel run --token=" + sampleToken,
		PublicURL:        "https://airhelm.example.com/",
	})
	if err != nil {
		t.Fatalf("unexpected error for token tunnel: %v", err)
	}
	if fixedURL != "https://airhelm.example.com" {
		t.Fatalf("fixedURL = %q, want https://airhelm.example.com", fixedURL)
	}
	if len(args) != 3 || args[0] != "tunnel" || args[1] != "--no-autoupdate" || args[2] != "run" {
		t.Fatalf("unexpected token tunnel args: %v", args)
	}
	if len(extraEnv) != 1 || extraEnv[0] != "TUNNEL_TOKEN="+sampleToken {
		t.Fatalf("unexpected token tunnel env: %v", extraEnv)
	}

	// Reject malformed Cloudflare token (e.g. Cloudflare API token instead of Tunnel JWT token).
	if _, _, _, err := buildCloudflaredArgs("http://127.0.0.1:6790", config.RemoteControlConfig{
		CloudflaredToken: "cf-secret-api-token-only-53-chars",
		PublicURL:        "https://airhelm.example.com/",
	}); err == nil {
		t.Fatal("expected error for invalid cloudflared_token format")
	}

	// Named tunnel requires public_url.
	if _, _, _, err := buildCloudflaredArgs("http://127.0.0.1:6790", config.RemoteControlConfig{
		CloudflaredTunnel: "airhelm",
	}); err == nil {
		t.Fatal("expected error when public_url is missing for named tunnel")
	}

	// Named tunnel uses `cloudflared tunnel --no-autoupdate run --url <local> <name>`.
	args, extraEnv, fixedURL, err = buildCloudflaredArgs("http://127.0.0.1:6790", config.RemoteControlConfig{
		CloudflaredTunnel: "airhelm",
		PublicURL:         "https://airhelm.example.com/",
	})
	if err != nil {
		t.Fatalf("unexpected error for named tunnel: %v", err)
	}
	if len(extraEnv) != 0 {
		t.Fatalf("expected no extraEnv for named tunnel, got %v", extraEnv)
	}
	if fixedURL != "https://airhelm.example.com" {
		t.Fatalf("fixedURL = %q, want https://airhelm.example.com", fixedURL)
	}
	want := []string{"tunnel", "--no-autoupdate", "run", "--url", "http://127.0.0.1:6790", "airhelm"}
	if len(args) != len(want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, args[i], want[i])
		}
	}
}
