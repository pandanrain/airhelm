package brokerclient

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pandanrain/airhelm/local/config"
)

func TestListLocalDirs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "alpha", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Beta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &BrokerClient{
		cfg: &config.AgentConfig{WorkspaceRoot: root},
	}

	res, err := c.listLocalDirs("", false)
	if err != nil {
		t.Fatalf("listLocalDirs failed: %v", err)
	}
	if res.Path != root {
		t.Fatalf("expected path %s, got %s", root, res.Path)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("expected 2 visible dirs, got %d: %+v", len(res.Entries), res.Entries)
	}
	if res.Entries[0].Name != "alpha" || !res.Entries[0].IsGit {
		t.Fatalf("expected alpha with isGit=true, got %+v", res.Entries[0])
	}
	if res.Entries[1].Name != "Beta" || res.Entries[1].IsGit {
		t.Fatalf("expected Beta with isGit=false, got %+v", res.Entries[1])
	}

	resHidden, err := c.listLocalDirs(root, true)
	if err != nil {
		t.Fatalf("listLocalDirs(showHidden=true) failed: %v", err)
	}
	if len(resHidden.Entries) != 4 {
		t.Fatalf("expected 4 dirs with hidden, got %d", len(resHidden.Entries))
	}
}

func TestUpdateDeviceConfig(t *testing.T) {
	airhelmDir := t.TempDir()
	t.Setenv("AIRHELM_DIR", airhelmDir)

	ws1 := t.TempDir()
	ws2 := t.TempDir()
	en := true
	cfg := &config.AgentConfig{
		WorkspaceRoot:        ws1,
		DefaultEngine:        "antigravity",
		ApprovalMode:         "auto",
		HeadlessTimeoutSec:   600,
		MaxConcurrentSlots:   3,
		MaxWorktrees:         9,
		WorktreeIdleTTLHours: 72,
		Notifications: config.NotificationsConfig{
			Webhooks: []config.WebhookConfig{
				{
					Name:    "Feishu",
					URL:     "https://open.feishu.cn/open-apis/bot/v2/hook/abc",
					Type:    "feishu",
					Secret:  "top-secret-123",
					Enabled: &en,
				},
			},
		},
	}
	c := &BrokerClient{cfg: cfg}

	snap := c.getDeviceConfigSnapshot()
	if len(snap.Webhooks) != 1 || snap.Webhooks[0].Secret != "" || !snap.Webhooks[0].HasSecret {
		t.Fatalf("expected secret masked with hasSecret=true, got %+v", snap.Webhooks)
	}

	updated, err := c.updateDeviceConfig(map[string]any{
		"workspaceRoot":        ws2,
		"defaultEngine":        "codex",
		"approvalMode":         "ask",
		"headlessTimeoutSec":   900,
		"maxConcurrentSlots":   4,
		"maxWorktrees":         12,
		"worktreeIdleTtlHours": 48,
		"webhooks": []map[string]any{
			{
				"name":      "Feishu",
				"url":       "https://open.feishu.cn/open-apis/bot/v2/hook/abc",
				"type":      "feishu",
				"events":    []string{"completed", "failed"},
				"secret":    "",
				"hasSecret": true,
				"enabled":   true,
			},
		},
	})
	if err != nil {
		t.Fatalf("updateDeviceConfig failed: %v", err)
	}
	if updated.WorkspaceRoot != ws2 || updated.DefaultEngine != "codex" || updated.ApprovalMode != "ask" {
		t.Fatalf("unexpected updated config: %+v", updated)
	}
	if cfg.Notifications.Webhooks[0].Secret != "top-secret-123" {
		t.Fatalf("expected existing webhook secret preserved, got %q", cfg.Notifications.Webhooks[0].Secret)
	}
}
