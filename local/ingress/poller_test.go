package ingress

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

func TestCorrectAndResumeTask_Validation(t *testing.T) {
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	store.SetDefaultStoreForTest(store.NewLocalStore(storeFile))

	cfg := &config.AgentConfig{
		WorkspaceRoot: tempDir,
		Repos: map[string]config.RepoConfig{
			"web-app": {
				Path:       tempDir,
				BaseBranch: "main",
			},
		},
	}

	mgr := NewIngressManager(cfg)

	// 1. 测试不存在的任务
	_, err := mgr.CorrectAndResumeTask("T99999", "修复一些内容", "")
	if err == nil {
		t.Fatalf("预期找不到任务错误，但返回了 nil")
	}

	// 2. 插入一个待指派任务
	unassigned := &model.Task{
		ID:             "T8888",
		Title:          "网络连接异常",
		Status:         model.StatusUnassigned,
		CurrentVersion: 1,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	_ = store.GetStore().SaveTask(unassigned)

	// 3. 测试待指派任务且未指定仓库和无法自动推断
	_, err = mgr.CorrectAndResumeTask("T8888", "请检查网络", "")
	if err == nil {
		t.Fatalf("预期缺少代码仓库错误，但返回了 nil")
	}

	// 4. 测试指定不存在的仓库
	_, err = mgr.CorrectAndResumeTask("T8888", "请检查网络", "nonexistent-repo")
	if err == nil {
		t.Fatalf("预期找不到仓库配置错误，但返回了 nil")
	}
}

func TestEnqueueAndCancelPrompt(t *testing.T) {
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	store.SetDefaultStoreForTest(store.NewLocalStore(storeFile))

	cfg := &config.AgentConfig{
		WorkspaceRoot: tempDir,
	}
	mgr := NewIngressManager(cfg)

	task := &model.Task{
		ID:             "T-QUEUE-1",
		Title:          "排队机制测试",
		Status:         model.StatusRunning,
		CurrentVersion: 1,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	_ = store.GetStore().SaveTask(task)

	// 1. 入队第一条指令
	item1 := model.QueuedPromptItem{
		ID:     "q-1",
		Prompt: "顺便排查订单超时问题",
	}
	updated, err := mgr.EnqueuePrompt("T-QUEUE-1", item1)
	if err != nil {
		t.Fatalf("入队失败: %v", err)
	}
	if len(updated.QueuedPrompts) != 1 {
		t.Fatalf("预期队列长度为 1，实际为 %d", len(updated.QueuedPrompts))
	}
	if updated.QueuedPrompts[0].Prompt != "顺便排查订单超时问题" {
		t.Fatalf("入队内容不符合预期: %s", updated.QueuedPrompts[0].Prompt)
	}

	// 2. 入队第二条指令
	item2 := model.QueuedPromptItem{
		ID:     "q-2",
		Prompt: "检查支付回调重试逻辑",
	}
	updated, err = mgr.EnqueuePrompt("T-QUEUE-1", item2)
	if err != nil {
		t.Fatalf("入队失败: %v", err)
	}
	if len(updated.QueuedPrompts) != 2 {
		t.Fatalf("预期队列长度为 2，实际为 %d", len(updated.QueuedPrompts))
	}

	// 3. 撤回第一条指令
	updated, err = mgr.CancelQueuedPrompt("T-QUEUE-1", "q-1")
	if err != nil {
		t.Fatalf("撤回失败: %v", err)
	}
	if len(updated.QueuedPrompts) != 1 {
		t.Fatalf("预期撤回后队列长度为 1，实际为 %d", len(updated.QueuedPrompts))
	}
	if updated.QueuedPrompts[0].ID != "q-2" {
		t.Fatalf("预期剩余 q-2，实际为 %s", updated.QueuedPrompts[0].ID)
	}
}

func TestResolveCustomTaskRepoFallback(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	wsRoot := filepath.Join(tmpHome, "www", "workspace")
	nestedNonGit := filepath.Join(wsRoot, "ai_gratewall_plan", "ai_novel")
	if err := os.MkdirAll(nestedNonGit, 0755); err != nil {
		t.Fatal(err)
	}

	mgr := NewIngressManager(&config.AgentConfig{
		WorkspaceRoot: wsRoot,
		Repos:         map[string]config.RepoConfig{},
	})

	resolved, err := mgr.resolveCustomTaskRepo("ai_novel", nestedNonGit, "")
	if err != nil {
		t.Fatalf("expected fallback repo_path to resolve, got %v", err)
	}
	if resolved.Path != nestedNonGit || resolved.BaseBranch != "main" {
		t.Fatalf("unexpected resolved repo: %+v", resolved)
	}

	protectedDir := filepath.Join(tmpHome, "Documents", "ai_novel")
	if err := os.MkdirAll(protectedDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.resolveCustomTaskRepo("ai_novel", protectedDir, ""); err == nil {
		t.Fatal("expected protected fallback path to be rejected")
	}

	outsideDir := filepath.Join(tmpHome, "outside_workspace_repo")
	if err := os.MkdirAll(outsideDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.resolveCustomTaskRepo("outside", outsideDir, ""); err == nil {
		t.Fatal("expected repo_path outside workspace_root to be rejected")
	}
}
