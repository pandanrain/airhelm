package executor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestIsSafeReadOnlyTool(t *testing.T) {
	safeCases := []struct {
		tool string
		cmd  string
	}{
		{"Read", ""},
		{"Grep", ""},
		{"Glob", ""},
		{"view_file", ""},
		{"Bash", "git status"},
		{"Bash", "git diff --stat"},
		{"Bash", "go test ./..."},
		{"command_execution", "ls -la"},
	}
	for _, tc := range safeCases {
		if !isSafeReadOnlyTool(tc.tool, tc.cmd) {
			t.Errorf("expected (%q, %q) to be auto-allowed as read-only", tc.tool, tc.cmd)
		}
	}

	unsafeCases := []struct {
		tool string
		cmd  string
	}{
		{"Edit", ""},
		{"Write", ""},
		{"Bash", "rm -rf /tmp/foo"},
		{"Bash", "git push origin main"},
		{"Bash", "git status && rm -f a.txt"},
		{"Bash", "cat foo > bar"},
		{"Bash", "git branch -D feat"},
		{"Bash", "ls & rm -rf /tmp/foo"},
		{"Bash", "git diff --output=/tmp/pwn"},
		{"Bash", "go test -exec=sh ./..."},
	}
	for _, tc := range unsafeCases {
		if isSafeReadOnlyTool(tc.tool, tc.cmd) {
			t.Errorf("expected (%q, %q) to require approval", tc.tool, tc.cmd)
		}
	}
}

func TestRequestAndResolveToolApproval(t *testing.T) {
	tmpDir := t.TempDir()
	s := store.NewLocalStore(filepath.Join(tmpDir, "tasks.db"))
	store.SetDefaultStoreForTest(s)

	task := &model.Task{
		ID:           "TASK-TOOL-APR-1",
		Engine:       "claude",
		RepoName:     "airhelm",
		ApprovalMode: ApprovalModeAsk,
		Status:       model.StatusRunning,
		CreatedAt:    time.Now(),
	}
	if err := s.SaveTask(task); err != nil {
		t.Fatal(err)
	}

	mgr := GetManager()
	// 1. Read-only tool auto-allows immediately
	dec, _, err := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
		TaskID:   task.ID,
		Engine:   "claude",
		ToolName: "Read",
	})
	if err != nil || dec != DecisionAllow {
		t.Fatalf("expected Read tool to auto-allow, got dec=%q err=%v", dec, err)
	}

	// 2. Write/Bash tool blocks until ResolveToolApproval is called
	done := make(chan ToolApprovalDecision, 1)
	go func() {
		d, _, _ := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
			TaskID:   task.ID,
			Engine:   "claude",
			ToolName: "Bash",
			Command:  "git push origin feat",
		})
		done <- d
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.HasPendingToolApproval(task.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !mgr.HasPendingToolApproval(task.ID) {
		t.Fatal("expected pending tool approval to be registered")
	}

	updated, _ := s.GetTask(task.ID)
	if updated.Status != model.StatusWaitingApproval || updated.PendingApproval == nil || !updated.PendingApproval.Runtime {
		t.Fatalf("expected WAITING_APPROVAL with runtime PendingApproval, got status=%s pending=%+v", updated.Status, updated.PendingApproval)
	}

	handled, rErr := mgr.ResolveToolApproval(task.ID, updated.PendingApproval.ID, DecisionAllow)
	if !handled || rErr != nil {
		t.Fatalf("ResolveToolApproval failed: handled=%v err=%v", handled, rErr)
	}

	select {
	case got := <-done:
		if got != DecisionAllow {
			t.Fatalf("decision = %q, want allow", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tool approval decision")
	}
}

func TestPrepareHookSettingsFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, cleanup, err := PrepareHookSettingsFile("TASK-HOOK-1", "claude")
	if err != nil {
		t.Fatalf("PrepareHookSettingsFile failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read generated settings file: %v", err)
	}
	if !strings.Contains(string(raw), "PreToolUse") || !strings.Contains(string(raw), "_tool-approve --engine claude") {
		t.Fatalf("unexpected hook settings content: %s", string(raw))
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected cleanup to remove %s", path)
	}
}

func TestRequestToolApprovalFailsClosedOnMissingTask(t *testing.T) {
	mgr := GetManager()
	dec, _, err := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
		TaskID:   "",
		ToolName: "Bash",
		Command:  "rm -rf /",
	})
	if err != nil || dec != DecisionDeny {
		t.Fatalf("empty taskID decision = (%q, %v), want deny", dec, err)
	}
	dec2, _, err2 := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
		TaskID:   "NON-EXISTENT-TASK-ID",
		ToolName: "Write",
	})
	if err2 != nil || dec2 != DecisionDeny {
		t.Fatalf("unknown taskID decision = (%q, %v), want deny", dec2, err2)
	}
}

func TestToolApproval_SessionMemoryRules(t *testing.T) {
	tmpDir := t.TempDir()
	s := store.NewLocalStore(filepath.Join(tmpDir, "tasks.db"))
	store.SetDefaultStoreForTest(s)

	worktreeDir := filepath.Join(tmpDir, "wt")
	task := &model.Task{
		ID:           "TASK-TOOL-RULES-1",
		Engine:       "claude",
		RepoName:     "airhelm",
		WorktreePath: worktreeDir,
		ApprovalMode: ApprovalModeAsk,
		Status:       model.StatusRunning,
		ApprovalRules: []model.ApprovalRule{
			{ID: "r1", Kind: ApprovalRuleReadOnlyTest, Label: "允许只读与测试命令"},
			{ID: "r2", Kind: ApprovalRuleWriteDir, Pattern: "web/src/components", Label: "允许写入 web/src/components/"},
		},
		CreatedAt: time.Now(),
	}
	if err := s.SaveTask(task); err != nil {
		t.Fatal(err)
	}

	mgr := GetManager()

	// 1. Test command matched by readonly_test rule auto-allows.
	dec, _, err := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
		TaskID:   task.ID,
		Engine:   "claude",
		ToolName: "Bash",
		Command:  "npm --prefix web test",
	})
	if err != nil || dec != DecisionAllow {
		t.Fatalf("expected npm test to match readonly_test rule, got dec=%q err=%v", dec, err)
	}

	// 2. Write inside allowed directory auto-allows.
	dec, _, err = mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
		TaskID:   task.ID,
		Engine:   "claude",
		ToolName: "Edit",
		RawInput: `{"file_path":"` + filepath.ToSlash(filepath.Join(worktreeDir, "web/src/components/ChatInputBar.vue")) + `"}`,
	})
	if err != nil || dec != DecisionAllow {
		t.Fatalf("expected Edit inside web/src/components to auto-allow, got dec=%q err=%v", dec, err)
	}

	// 3. Write outside allowed directory still blocks and populates SuggestedDir.
	done := make(chan ToolApprovalDecision, 1)
	go func() {
		d, _, _ := mgr.RequestToolApproval(context.Background(), ToolApprovalInput{
			TaskID:   task.ID,
			Engine:   "claude",
			ToolName: "Write",
			RawInput: `{"file_path":"` + filepath.ToSlash(filepath.Join(worktreeDir, "server/handlers.go")) + `"}`,
		})
		done <- d
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.HasPendingToolApproval(task.ID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	updated, _ := s.GetTask(task.ID)
	if updated.PendingApproval == nil {
		t.Fatal("expected Write outside allowed dir to trigger pending approval")
	}
	if updated.PendingApproval.SuggestedDir != "server" {
		t.Fatalf("expected SuggestedDir='server', got %q", updated.PendingApproval.SuggestedDir)
	}

	_, _ = mgr.ResolveToolApproval(task.ID, updated.PendingApproval.ID, DecisionDeny)
	select {
	case got := <-done:
		if got != DecisionDeny {
			t.Fatalf("expected deny, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for decision")
	}
}
