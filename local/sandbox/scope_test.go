package sandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/model"
)

func TestResolvePolicy_TestTaskBlocksProdAndMerge(t *testing.T) {
	task := &model.Task{
		ID:         "T-101",
		Env:        "test",
		SourceType: "chatops",
		RepoName:   "backend-api",
		RepoPath:   "/tmp/backend-api",
		Title:      "排查测试环境充值回调",
	}

	p := ResolvePolicy(task, false)
	if p.AllowProdRead {
		t.Fatal("test task must not allow prod read")
	}
	if !slices.Contains(p.AllowedMCPs, "relay") || !slices.Contains(p.AllowedMCPs, "chatops") || !slices.Contains(p.AllowedMCPs, "gitlab") {
		t.Fatalf("unexpected allowed MCPs: %v", p.AllowedMCPs)
	}
	if slices.Contains(p.AllowedMCPs, "tracker") {
		t.Fatalf("tracker should not be enabled for pure chatops task: %v", p.AllowedMCPs)
	}
	if !slices.Contains(p.BlockedTools, "merge_merge_request") {
		t.Fatalf("merge_merge_request must be blocked: %v", p.BlockedTools)
	}
}

func TestResolvePolicy_ProdTaskBlocksProtocolSend(t *testing.T) {
	task := &model.Task{
		ID:         "T-102",
		Env:        "prod",
		SourceType: "tracker",
		BugID:      1042,
		Title:      "线上问题排查",
	}

	p := ResolvePolicy(task, false)
	if !p.AllowProdRead {
		t.Fatal("prod task should allow prod read")
	}
	if !slices.Contains(p.BlockedTools, "send_protocol_request") {
		t.Fatalf("prod task must block send_protocol_request: %v", p.BlockedTools)
	}
}

func TestPrepareScopedCredsDirAndBuildChildEnv(t *testing.T) {
	home := t.TempDir()
	_ = creds.WriteProvider(home, creds.ProviderRelay, map[string]any{
		"serverUrl":     "https://relay.example.com",
		"token":         "session-tok",
		"prodDataToken": "prod-secret-tok",
	})
	_ = creds.WriteProvider(home, "tracker", map[string]any{
		"account":      "alice",
		"passwordHash": "md5secret",
		"sessionId":    "sid-ok",
	})
	_ = creds.WriteProvider(home, "chatops", map[string]any{
		"appId":             "cli_1",
		"appSecret":         "secret-1",
		"tenantAccessToken": "tok-1",
	})

	task := &model.Task{
		ID:         "T-103",
		Env:        "test",
		SourceType: "tracker",
		BugID:      42,
		RepoPath:   "/tmp/repo",
	}
	p := ResolvePolicy(task, false)
	scopedDir, cleanup, err := PrepareScopedCredsDir(home, task.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	relayData, err := os.ReadFile(filepath.Join(scopedDir, "relay.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(relayData), "prodDataToken") {
		t.Fatal("test task scoped relay.json must strip prodDataToken")
	}

	trData, err := os.ReadFile(filepath.Join(scopedDir, "tracker.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(trData), "passwordHash") || !strings.Contains(string(trData), "sid-ok") {
		t.Fatalf("tracker.json should strip passwordHash and keep sessionId, got: %s", string(trData))
	}

	if _, err := os.Stat(filepath.Join(scopedDir, "chatops.json")); !os.IsNotExist(err) {
		t.Fatal("chatops.json should not be provisioned when chatops is out of task scope")
	}

	env := BuildChildEnv([]string{
		"PATH=/usr/bin",
		"AIRHELM_TOKEN=raw-secret",
		"AIRHELM_PROD_DATA_TOKEN=raw-prod",
		"GITHUB_TOKEN=raw-gh",
	}, scopedDir, p)

	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "raw-secret") || strings.Contains(joined, "raw-prod") || strings.Contains(joined, "raw-gh") {
		t.Fatalf("sensitive env vars leaked into child env:\n%s", joined)
	}
	if !strings.Contains(joined, "AIRHELM_CREDS_DIR="+scopedDir) || !strings.Contains(joined, "AIRHELM_ALLOW_PROD_READ=0") {
		t.Fatalf("missing sandbox policy env vars:\n%s", joined)
	}
}
