package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/local/config"
)

func TestRenderSystemdUnitAndPlist(t *testing.T) {
	home := t.TempDir()
	svc := agentServiceForDir(home, filepath.Join(home, ".airhelm"))

	unit := svc.renderSystemdUnit("/usr/local/bin/airhelm")
	for _, want := range []string{
		"ExecStart=/usr/local/bin/airhelm up --no-pair",
		"Restart=always",
		"WantedBy=default.target",
		`Environment="HOME=` + home + `"`,
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("systemd unit missing %q:\n%s", want, unit)
		}
	}

	plist := svc.renderPlist("/usr/local/bin/airhelm")
	if !strings.Contains(plist, "<string>io.airhelm.agent</string>") || !strings.Contains(plist, "<string>/usr/local/bin/airhelm</string>") {
		t.Fatalf("plist missing expected entries:\n%s", plist)
	}

	embeddedSvc := svc.withArgs([]string{"up", "--no-pair", "--tunnel=tailscale"})
	embeddedUnit := embeddedSvc.renderSystemdUnit("/usr/local/bin/airhelm")
	if !strings.Contains(embeddedUnit, "ExecStart=/usr/local/bin/airhelm up --no-pair --tunnel=tailscale") {
		t.Fatalf("embedded systemd unit missing up args:\n%s", embeddedUnit)
	}
	embeddedPlist := embeddedSvc.renderPlist("/usr/local/bin/airhelm")
	if !strings.Contains(embeddedPlist, "<string>up</string><string>--no-pair</string><string>--tunnel=tailscale</string>") {
		t.Fatalf("embedded plist missing up args:\n%s", embeddedPlist)
	}
}

func TestRunInitCommandNonInteractive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ws := filepath.Join(home, "workspace")
	repoDir := filepath.Join(ws, "sample-repo")
	if err := os.MkdirAll(repoDir, 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v (%s)", err, string(out))
	}

	var out bytes.Buffer
	err := runInitCommand([]string{
		"--yes",
		"--server", "https://relay.example.com/",
		"--workspace", ws,
		"--engine", "claude",
		"--mode", "ask",
	}, strings.NewReader(""), &out)
	if err != nil {
		t.Fatalf("runInitCommand failed: %v", err)
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg.RemoteControl.ServerURL != "https://relay.example.com" {
		t.Fatalf("ServerURL = %q, want https://relay.example.com", cfg.RemoteControl.ServerURL)
	}
	if cfg.WorkspaceRoot != ws {
		t.Fatalf("WorkspaceRoot = %q, want %q", cfg.WorkspaceRoot, ws)
	}
	if cfg.DefaultEngine != "claude" {
		t.Fatalf("DefaultEngine = %q, want claude", cfg.DefaultEngine)
	}
	if cfg.ApprovalMode != "ask" {
		t.Fatalf("ApprovalMode = %q, want ask", cfg.ApprovalMode)
	}
	if !strings.Contains(out.String(), "1 git repos discovered") {
		t.Fatalf("expected 1 git repo discovered in output:\n%s", out.String())
	}
}

func TestResolveStatusRelayDisplay(t *testing.T) {
	mode, localURL, remoteURL := resolveStatusRelayDisplay(&upRuntimeState{
		PID:       42,
		WebURL:    "http://127.0.0.1:6790",
		MobileURL: "https://tunnel.example.com",
	}, 42)
	if mode != "内置控制台 + 守护节点一体化" || localURL != "http://127.0.0.1:6790" || remoteURL != "https://tunnel.example.com" {
		t.Fatalf("embedded mismatch: mode=%q local=%q remote=%q", mode, localURL, remoteURL)
	}

	mode, localURL, remoteURL = resolveStatusRelayDisplay(&upRuntimeState{
		PID:       42,
		WebURL:    "https://relay.example.com",
		MobileURL: "https://relay.example.com",
	}, 42)
	if mode != "已连接中继" || localURL != "" || remoteURL != "https://relay.example.com" {
		t.Fatalf("remote upState mismatch: mode=%q local=%q remote=%q", mode, localURL, remoteURL)
	}

	tmpDir := t.TempDir()
	t.Setenv("AIRHELM_DIR", tmpDir)
	cfg := config.DefaultConfig()
	cfg.RemoteControl.ServerURL = "https://cfg.example.com"
	if err := config.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	mode, localURL, remoteURL = resolveStatusRelayDisplay(nil, 99)
	if mode != "已连接中继" || localURL != "" || remoteURL != "https://cfg.example.com" {
		t.Fatalf("config fallback mismatch: mode=%q local=%q remote=%q", mode, localURL, remoteURL)
	}
}

func TestIsolatedAirhelmDirUsesDedicatedService(t *testing.T) {
	home := t.TempDir()
	customRoot := filepath.Join(t.TempDir(), ".airhelm-public")
	svc := agentServiceForDir(home, customRoot)

	if svc.label == agentServiceLabel || !strings.HasPrefix(svc.label, agentServiceLabel+".airhelm-public-") {
		t.Fatalf("unexpected isolated label: %q", svc.label)
	}
	if svc.unitName == agentSystemdUnit || !strings.HasPrefix(svc.unitName, "airhelm-airhelm-public-") {
		t.Fatalf("unexpected isolated systemd unit: %q", svc.unitName)
	}
	if filepath.Base(svc.plist) != svc.label+".plist" {
		t.Fatalf("unexpected isolated plist path: %s", svc.plist)
	}

	plist := svc.renderPlist("/usr/local/bin/airhelm")
	for _, want := range []string{
		"<string>" + svc.label + "</string>",
		"<key>AIRHELM_DIR</key><string>" + customRoot + "</string>",
		"<key>WorkingDirectory</key><string>" + customRoot + "</string>",
		filepath.Join(customRoot, "logs", "daemon.log"),
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("isolated plist missing %q:\n%s", want, plist)
		}
	}

	unit := svc.renderSystemdUnit("/usr/local/bin/airhelm")
	for _, want := range []string{
		`Environment="AIRHELM_DIR=` + customRoot + `"`,
		"WorkingDirectory=" + customRoot,
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("isolated systemd unit missing %q:\n%s", want, unit)
		}
	}
}
