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
		SourceType: "feishu",
		RepoName:   "backend-api",
		RepoPath:   "/tmp/backend-api",
		Title:      "排查测试环境充值回调",
	}

	p := ResolvePolicy(task, false)
	if p.AllowProdRead {
		t.Fatal("test task must not allow prod read")
	}
	if !slices.Contains(p.AllowedMCPs, "relay") || !slices.Contains(p.AllowedMCPs, "feishu") || !slices.Contains(p.AllowedMCPs, "gitlab") {
		t.Fatalf("unexpected allowed MCPs: %v", p.AllowedMCPs)
	}
	if slices.Contains(p.AllowedMCPs, "zentao") {
		t.Fatalf("zentao should not be enabled for pure feishu task: %v", p.AllowedMCPs)
	}
	if !slices.Contains(p.BlockedTools, "merge_merge_request") {
		t.Fatalf("merge_merge_request must be blocked: %v", p.BlockedTools)
	}
}

func TestResolvePolicy_ProdTaskBlocksProtocolSend(t *testing.T) {
	task := &model.Task{
		ID:         "T-102",
		Env:        "prod",
		SourceType: "zentao",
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
	_ = creds.WriteProvider(home, creds.ProviderZentao, map[string]any{
		"account":      "alice",
		"passwordHash": "md5secret",
		"zentaosid":    "sid-ok",
	})
	_ = creds.WriteProvider(home, creds.ProviderFeishu, map[string]any{
		"appId":             "cli_1",
		"appSecret":         "fs-secret",
		"tenantAccessToken": "fs-tok",
	})

	task := &model.Task{
		ID:         "T-103",
		Env:        "test",
		SourceType: "zentao",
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

	ztData, err := os.ReadFile(filepath.Join(scopedDir, "zentao.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ztData), "passwordHash") || !strings.Contains(string(ztData), "sid-ok") {
		t.Fatalf("zentao.json should strip passwordHash and keep zentaosid, got: %s", string(ztData))
	}

	if _, err := os.Stat(filepath.Join(scopedDir, "feishu.json")); !os.IsNotExist(err) {
		t.Fatal("feishu.json should not be provisioned when feishu is out of task scope")
	}

	env := BuildChildEnv([]string{
		"PATH=/usr/bin",
		"AIRHELM_TOKEN=raw-secret",
		"AIRHELM_PROD_DATA_TOKEN=raw-prod",
		"FEISHU_APP_SECRET=raw-fs",
	}, scopedDir, p)

	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "raw-secret") || strings.Contains(joined, "raw-prod") || strings.Contains(joined, "raw-fs") {
		t.Fatalf("sensitive env vars leaked into child env:\n%s", joined)
	}
	if !strings.Contains(joined, "AIRHELM_CREDS_DIR="+scopedDir) || !strings.Contains(joined, "AIRHELM_ALLOW_PROD_READ=0") {
		t.Fatalf("missing sandbox policy env vars:\n%s", joined)
	}
}
