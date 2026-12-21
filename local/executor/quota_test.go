package executor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

func initQuotaTestRepo(t *testing.T, dir string) string {
	_ = os.MkdirAll(dir, 0755)
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "user.name", "test")
	runGitCmd(t, dir, "config", "user.email", "test@test.com")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Quota Test Repo\n"), 0644)
	runGitCmd(t, dir, "add", "README.md")
	runGitCmd(t, dir, "commit", "-m", "initial commit")
	return dir
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v, out: %s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestQuota_ExecutionSlotAndQueue(t *testing.T) {
	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		slotQueue:      make([]string, 0),
		pendingRunners: make(map[string]func() error),
	}

	// 1. 模拟执行槽满 (默认 maxSlots = 3)
	mgr.processes["T1"] = &ProcessInstance{TaskID: "T1"}
	mgr.processes["T2"] = &ProcessInstance{TaskID: "T2"}
	mgr.processes["T3"] = &ProcessInstance{TaskID: "T3"}

	var executedT4 atomic.Bool
	granted, queuePos := mgr.TryAcquireSlot("T4", func() error {
		executedT4.Store(true)
		return nil
	})

	if granted {
		t.Fatalf("槽位已满时预期无法获得执行槽，但 granted = true")
	}
	if queuePos != 1 {
		t.Fatalf("T4 预期排在第 1 位，实际为: %d", queuePos)
	}

	// 2. 模拟 T1 执行结束释放槽位
	mgr.ReleaseSlot("T1")

	// 等待异步出队执行
	time.Sleep(100 * time.Millisecond)
	if !executedT4.Load() {
		t.Fatalf("T1 释放槽位后，预期 T4 被自动调度执行，但未触发")
	}
}

func TestQuota_SafeRecycleAndLRUEviction(t *testing.T) {
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	repoDir := initQuotaTestRepo(t, filepath.Join(tempDir, "repo"))
	revCmd := exec.Command("git", "rev-parse", "HEAD")
	revCmd.Dir = repoDir
	out, _ := revCmd.Output()
	baseSHA := strings.TrimSpace(string(out))

	cfg := &config.AgentConfig{
		WorkspaceRoot:        tempDir,
		MaxWorktrees:         2, // 测试将配额限定为 2 个
		MaxConcurrentSlots:   2,
		WorktreeIdleTTLHours: 72,
		Repos: map[string]config.RepoConfig{
			"test_repo": {
				Path:       repoDir,
				BaseBranch: "main",
			},
		},
	}

	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		slotQueue:      make([]string, 0),
		pendingRunners: make(map[string]func() error),
	}

	// 1. 创建干净无改动任务 Task 1
	wt1 := filepath.Join(tempDir, ".worktrees", "t1")
	sha1, err := worktree.EnsureWorktree(repoDir, "task/t1", wt1, baseSHA)
	if err != nil {
		t.Fatalf("EnsureWorktree T1 failed: %v", err)
	}
	t1 := &model.Task{
		ID:            "T1",
		RepoName:      "test_repo",
		RepoPath:      repoDir,
		BranchName:    "task/t1",
		WorktreePath:  wt1,
		BaseCommitSHA: sha1,
		Status:        model.StatusFinished,
		LastUsedAt:    time.Now().Add(-2 * time.Hour),
		CreatedAt:     time.Now().Add(-2 * time.Hour),
		UpdatedAt:     time.Now().Add(-2 * time.Hour),
	}
	_ = testStore.SaveTask(t1)

	// 验证第一版安全回收：干净无改动的 T1 可以被安全回收
	recycled := mgr.RecycleTaskWorktreeIfSafe(t1)
	if !recycled {
		t.Fatalf("预期干净且 HEAD 等于基线的 T1 可以被安全回收，实际未回收")
	}
	if _, statErr := os.Stat(wt1); !os.IsNotExist(statErr) {
		t.Fatalf("T1 工作区物理目录未被清理")
	}

	// 2. 重新挂载 T1 并写入业务代码 (模拟有改动)
	sha1, _ = worktree.EnsureWorktree(repoDir, "task/t1", wt1, baseSHA)
	_ = os.WriteFile(filepath.Join(wt1, "dirty.go"), []byte("package main"), 0644)
	t1.WorktreePath = wt1
	t1.BaseCommitSHA = sha1
	_ = testStore.SaveTask(t1)

	// 验证：有改动的工作区绝不能被回收！
	recycledDirty := mgr.RecycleTaskWorktreeIfSafe(t1)
	if recycledDirty {
		t.Fatalf("预期包含未提交改动的 T1 拒绝回收，但实际被错误回收了")
	}

	// 3. 挂载 T2 (作为另一个有改动/占用的工作区)
	wt2 := filepath.Join(tempDir, ".worktrees", "t2")
	sha2, _ := worktree.EnsureWorktree(repoDir, "task/t2", wt2, baseSHA)
	_ = os.WriteFile(filepath.Join(wt2, "feat2.go"), []byte("package main"), 0644)
	t2 := &model.Task{
		ID:            "T2",
		RepoName:      "test_repo",
		RepoPath:      repoDir,
		BranchName:    "task/t2",
		WorktreePath:  wt2,
		BaseCommitSHA: sha2,
		Status:        model.StatusTesting,
		LastUsedAt:    time.Now().Add(-1 * time.Hour),
		CreatedAt:     time.Now().Add(-1 * time.Hour),
		UpdatedAt:     time.Now().Add(-1 * time.Hour),
	}
	_ = testStore.SaveTask(t2)

	// 当前活跃工作区数量已达配额上限 (2 个，且全部有代码改动)
	t3 := &model.Task{
		ID:            "T3",
		RepoName:      "test_repo",
		RepoPath:      repoDir,
		BranchName:    "task/t3",
		BaseCommitSHA: baseSHA,
		Status:        model.StatusRunning,
	}

	_, _, err = mgr.EnsureTaskWorktreeWithQuota(t3, cfg)
	if err == nil {
		t.Fatalf("所有活跃工作区均有改动时，预期 EnsureTaskWorktreeWithQuota 报错 ErrDiskQuotaFull，但未报错")
	}
	if !strings.Contains(err.Error(), "活跃工作区已达上限") {
		t.Fatalf("错误信息不符合预期: %v", err)
	}

	// 4. 将 T1 清理为干净工作区，测试 LRU 自动淘汰
	_ = os.Remove(filepath.Join(wt1, "dirty.go"))
	// 再次尝试为 T3 创建工作区，此时应当成功触发 LRU 淘汰 T1 并为 T3 成功建立现场！
	wt3, sha3, err := mgr.EnsureTaskWorktreeWithQuota(t3, cfg)
	if err != nil {
		t.Fatalf("T1 干净时为 T3 创建工作区失败: %v", err)
	}
	if wt3 == "" || sha3 == "" {
		t.Fatalf("T3 工作区或基线 SHA 为空")
	}

	// 验证 T1 目录已被 LRU 回收释放
	if _, statErr := os.Stat(wt1); !os.IsNotExist(statErr) {
		t.Fatalf("T1 工作区预期已被 LRU 回收，但物理目录仍存在")
	}
}

func TestQuota_ReconstructFromBaselineOnResume(t *testing.T) {
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	repoDir := initQuotaTestRepo(t, filepath.Join(tempDir, "repo"))
	revCmd := exec.Command("git", "rev-parse", "HEAD")
	revCmd.Dir = repoDir
	out, _ := revCmd.Output()
	baseSHA := strings.TrimSpace(string(out))

	cfg := &config.AgentConfig{
		WorkspaceRoot:      tempDir,
		MaxWorktrees:       9,
		MaxConcurrentSlots: 2,
		Repos: map[string]config.RepoConfig{
			"test_repo": {
				Path:       repoDir,
				BaseBranch: "main",
			},
		},
	}

	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		slotQueue:      make([]string, 0),
		pendingRunners: make(map[string]func() error),
	}

	// 模拟一个老会话：物理目录已被回收 (WorktreePath == "")，但保留原基线 SHA
	taskOld := &model.Task{
		ID:            "T-OLD-1",
		RepoName:      "test_repo",
		RepoPath:      repoDir,
		BranchName:    "task/t-old-1",
		WorktreePath:  "", // 目录已回收
		BaseCommitSHA: baseSHA,
		Status:        model.StatusFinished,
		Title:         "排查历史缺陷",
	}
	_ = testStore.SaveTask(taskOld)

	// 会话续跑，触发 EnsureTaskWorktreeWithQuota 重建现场
	reconstructedDir, reconstructedSHA, err := mgr.EnsureTaskWorktreeWithQuota(taskOld, cfg)
	if err != nil {
		t.Fatalf("老任务按基线重建工作区失败: %v", err)
	}

	if reconstructedSHA != baseSHA {
		t.Fatalf("重建后的基线 SHA (%s) 与原始基线 SHA (%s) 不一致", reconstructedSHA, baseSHA)
	}

	if _, statErr := os.Stat(reconstructedDir); os.IsNotExist(statErr) {
		t.Fatalf("重建后的工作区物理目录不存在: %s", reconstructedDir)
	}
}

func TestQuota_PerEngineConcurrencyLimit(t *testing.T) {
	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		slotQueue:      make([]string, 0),
		pendingRunners: make(map[string]func() error),
		pendingMeta:    make(map[string]slotMeta),
	}
	mgr.processes["G1"] = &ProcessInstance{
		TaskID:               "G1",
		Engine:               "gemini-app",
		MaxEngineConcurrency: 1,
	}

	var ranG2 atomic.Bool
	grantedG2, posG2 := mgr.TryAcquireSlotForEngine("G2", "gemini-app", 1, func() error {
		ranG2.Store(true)
		return nil
	})
	if grantedG2 || posG2 != 1 {
		t.Fatalf("expected G2 to queue at pos 1 due to max_concurrency=1, got granted=%v pos=%d", grantedG2, posG2)
	}

	// Another engine without concurrency limit should not be blocked by G2 waiting on gemini-app.
	grantedCodex, _ := mgr.TryAcquireSlotForEngine("C1", "codex", 0, func() error { return nil })
	if !grantedCodex {
		t.Fatal("expected unrelated engine C1 to acquire slot without head-of-line blocking")
	}

	mgr.ReleaseSlot("G1")
	time.Sleep(100 * time.Millisecond)
	if !ranG2.Load() {
		t.Fatal("expected G2 to run after G1 released slot")
	}
}

func TestQuota_SameWorkspaceWriteSerialization(t *testing.T) {
	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		slotQueue:      make([]string, 0),
		pendingRunners: make(map[string]func() error),
		pendingMeta:    make(map[string]slotMeta),
	}
	repoA := filepath.Join(t.TempDir(), "repo-a")
	repoB := filepath.Join(t.TempDir(), "repo-b")

	mgr.processes["W1"] = &ProcessInstance{
		TaskID:        "W1",
		Engine:        "claude",
		WorkspacePath: repoA,
		ReadOnly:      false,
	}

	// Second write task on the same repo must queue
	var ranW2 atomic.Bool
	grantedW2, posW2 := mgr.TryAcquireSlotForExecution("W2", "claude", 0, repoA, false, func() error {
		ranW2.Store(true)
		return nil
	})
	if grantedW2 || posW2 != 1 {
		t.Fatalf("expected W2 to queue for same repo write, got granted=%v pos=%d", grantedW2, posW2)
	}

	// Read-only task on the same repo should not be blocked
	grantedRO, _ := mgr.TryAcquireSlotForExecution("RO1", "claude", 0, repoA, true, func() error { return nil })
	if !grantedRO {
		t.Fatal("expected read-only task on same repo to acquire slot immediately")
	}

	// Write task on a different repo should not be blocked
	grantedOther, _ := mgr.TryAcquireSlotForExecution("W-OTHER", "claude", 0, repoB, false, func() error { return nil })
	if !grantedOther {
		t.Fatal("expected write task on different repo to acquire slot immediately")
	}

	mgr.ReleaseSlot("W1")
	time.Sleep(100 * time.Millisecond)
	if !ranW2.Load() {
		t.Fatal("expected W2 to start after W1 released repoA")
	}
}
