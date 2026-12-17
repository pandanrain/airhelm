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

func TestResolvePolicy_ScopesAllowedProviders(t *testing.T) {
	task := &model.Task{
		ID:         "T-101",
		Env:        "test",
		SourceType: "github-issues",
		RepoName:   "backend-api",
		RepoPath:   "/tmp/backend-api",
		Title:      "Fix webhook retry",
	}

	p := ResolvePolicy(task, false)
	if p.AllowProdRead {
		t.Fatal("test task must not allow prod read")
	}
	if !slices.Contains(p.AllowedMCPs, "relay") || !slices.Contains(p.AllowedMCPs, "github-issues") {
		t.Fatalf("unexpected allowed MCPs: %v", p.AllowedMCPs)
	}
	if slices.Contains(p.AllowedMCPs, "tracker") {
		t.Fatalf("unrelated provider should not be enabled: %v", p.AllowedMCPs)
	}
}

func TestResolvePolicy_ProdTaskSetsAllowProdRead(t *testing.T) {
	task := &model.Task{
		ID:         "T-102",
		Env:        "prod",
		SourceType: "tracker",
		Title:      "Investigate prod issue",
	}

	p := ResolvePolicy(task, false)
	if !p.AllowProdRead {
		t.Fatal("prod task should allow prod read")
	}
}

func TestPrepareScopedCredsDirAndBuildChildEnv(t *testing.T) {
	dir := t.TempDir()
	_ = creds.WriteProviderForDir(dir, creds.ProviderRelay, map[string]any{
		"serverUrl": "https://relay.example.com",
		"token":     "session-tok",
	})
	_ = creds.WriteProviderForDir(dir, "tracker", map[string]any{
		"account":      "alice",
		"passwordHash": "md5secret",
		"sessionId":    "sid-ok",
	})
	_ = creds.WriteProviderForDir(dir, "notifier", map[string]any{
		"appId":       "cli_1",
		"appSecret":   "secret-1",
		"accessToken": "tok-1",
	})

	task := &model.Task{
		ID:         "T-103",
		Env:        "test",
		SourceType: "tracker",
		RepoPath:   "/tmp/repo",
	}
	p := ResolvePolicy(task, false)
	scopedDir, cleanup, err := PrepareScopedCredsDirForDir(dir, task.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	if _, err := os.ReadFile(filepath.Join(scopedDir, "relay.json")); err != nil {
		t.Fatal(err)
	}

	trData, err := os.ReadFile(filepath.Join(scopedDir, "tracker.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(trData), "passwordHash") || !strings.Contains(string(trData), "sid-ok") {
		t.Fatalf("tracker.json should strip passwordHash and keep sessionId, got: %s", string(trData))
	}

	if _, err := os.Stat(filepath.Join(scopedDir, "notifier.json")); !os.IsNotExist(err) {
		t.Fatal("notifier.json should not be provisioned when notifier is out of task scope")
	}

	env := BuildChildEnv([]string{
		"PATH=/usr/bin",
		"AIRHELM_TOKEN=raw-secret",
		"GITHUB_TOKEN=raw-gh",
	}, scopedDir, p)

	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "raw-secret") || strings.Contains(joined, "raw-gh") {
		t.Fatalf("sensitive env vars leaked into child env:\n%s", joined)
	}
	if !strings.Contains(joined, "AIRHELM_CREDS_DIR="+scopedDir) || !strings.Contains(joined, "AIRHELM_ALLOW_PROD_READ=0") {
		t.Fatalf("missing sandbox policy env vars:\n%s", joined)
	}
}
