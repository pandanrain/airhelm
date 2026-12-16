package executor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestExecutor_ReconcileOrphanTasks_WithCommit(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov-reconcile-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	// 初始化一个临时 git 仓库模拟 worktree
	runCmd := func(args ...string) string {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("cmd %v failed: %v, out: %s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	runCmd("git", "init")
	runCmd("git", "config", "user.name", "TestUser")
	runCmd("git", "config", "user.email", "test@test.com")

	testFile := filepath.Join(tmpDir, "test.txt")
	_ = os.WriteFile(testFile, []byte("baseline content\n"), 0644)
	runCmd("git", "add", "test.txt")
	runCmd("git", "commit", "-m", "chore: initial baseline")
	baseSHA := runCmd("git", "rev-parse", "HEAD")

	// 模拟模型在脱管期间做了修改并 commit
	_ = os.WriteFile(testFile, []byte("fixed content\n"), 0644)
	runCmd("git", "add", "test.txt")
	runCmd("git", "commit", "-m", "fix: resolve critical bug")

	// 准备独立测试 store
	storePath := filepath.Join(tmpDir, "store.json")
	s := store.NewLocalStore(storePath)
	store.SetDefaultStoreForTest(s)

	task := &model.Task{
		ID:            "TASK-TEST-RECONCILE-001",
		Status:        model.StatusRunning,
		WorktreePath:  tmpDir,
		BaseCommitSHA: baseSHA,
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "请修复 Bug"},
			{Role: "assistant", Status: "running", Content: ""},
		},
		CreatedAt: time.Now(),
	}
	_ = s.SaveTask(task)

	mgr := GetManager()
	mgr.ReconcileOrphanTasks()

	reconciled, err := s.GetTask(task.ID)
	if err != nil {
		t.Fatalf("failed to get task: %v", err)
	}

	if reconciled.Status != model.StatusTesting {
		t.Errorf("expected status %s, got %s", model.StatusTesting, reconciled.Status)
	}
	if !strings.Contains(reconciled.CurrentStage, "fix: resolve critical bug") {
		t.Errorf("expected stage to contain commit message, got %s", reconciled.CurrentStage)
	}
	if len(reconciled.ChatHistory) != 2 {
		t.Fatalf("expected 2 chat messages, got %d", len(reconciled.ChatHistory))
	}
	lastMsg := reconciled.ChatHistory[1]
	if lastMsg.Status != "completed" {
		t.Errorf("expected assistant msg status completed, got %s", lastMsg.Status)
	}
	if !strings.Contains(lastMsg.Content, "fix: resolve critical bug") {
		t.Errorf("expected assistant msg content to contain commit info, got %s", lastMsg.Content)
	}
}

func TestExecutor_ReconcileOrphanTasks_WithUncommittedDiff(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov-reconcile-test2-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	runCmd := func(args ...string) string {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("cmd %v failed: %v, out: %s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	runCmd("git", "init")
	runCmd("git", "config", "user.name", "TestUser")
	runCmd("git", "config", "user.email", "test@test.com")

	testFile := filepath.Join(tmpDir, "test.txt")
	_ = os.WriteFile(testFile, []byte("baseline content\n"), 0644)
	runCmd("git", "add", "test.txt")
	runCmd("git", "commit", "-m", "chore: initial baseline")
	baseSHA := runCmd("git", "rev-parse", "HEAD")

	// 模拟未 commit 的 diff
	_ = os.WriteFile(testFile, []byte("modified but not committed\n"), 0644)

	storePath := filepath.Join(tmpDir, "store.json")
	s := store.NewLocalStore(storePath)
	store.SetDefaultStoreForTest(s)

	task := &model.Task{
		ID:            "TASK-TEST-RECONCILE-002",
		Status:        model.StatusRunning,
		WorktreePath:  tmpDir,
		BaseCommitSHA: baseSHA,
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "请修复 Bug"},
			{Role: "assistant", Status: "running", Content: ""},
		},
		CreatedAt: time.Now(),
	}
	_ = s.SaveTask(task)

	mgr := GetManager()
	mgr.ReconcileOrphanTasks()

	reconciled, err := s.GetTask(task.ID)
	if err != nil {
		t.Fatalf("failed to get task: %v", err)
	}

	if reconciled.Status != model.StatusPaused {
		t.Errorf("expected status %s, got %s", model.StatusPaused, reconciled.Status)
	}
	if reconciled.DiffSummary == "" {
		t.Errorf("expected diffSummary to be populated, got empty")
	}
	lastMsg := reconciled.ChatHistory[1]
	if lastMsg.Status != "stopped" {
		t.Errorf("expected assistant msg status stopped, got %s", lastMsg.Status)
	}
}

func TestExecutor_ReconcileOrphanTasks_QueuedTaskBecomesPaused(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov-reconcile-queued-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	storePath := filepath.Join(tmpDir, "store.json")
	s := store.NewLocalStore(storePath)
	store.SetDefaultStoreForTest(s)

	task := &model.Task{
		ID:           "TASK-TEST-QUEUED-001",
		Status:       model.StatusQueued,
		CurrentStage: "⏳ 设备执行槽已满，排队等待中...",
		ChatHistory: []model.ChatMessage{
			{Role: "user", Content: "排队中的任务"},
			{Role: "assistant", Status: "running", Content: ""},
		},
		CreatedAt: time.Now(),
	}
	_ = s.SaveTask(task)

	mgr := GetManager()
	mgr.ReconcileOrphanTasks()

	reconciled, err := s.GetTask(task.ID)
	if err != nil {
		t.Fatalf("failed to get task: %v", err)
	}

	if reconciled.Status != model.StatusPaused {
		t.Errorf("expected status %s, got %s", model.StatusPaused, reconciled.Status)
	}
	if !strings.Contains(reconciled.CurrentStage, "暂停态") {
		t.Errorf("expected stage to contain 暂停态, got: %s", reconciled.CurrentStage)
	}
	if len(reconciled.ChatHistory) > 1 && reconciled.ChatHistory[1].Status != "stopped" {
		t.Errorf("expected assistant msg status stopped, got: %s", reconciled.ChatHistory[1].Status)
	}
}
