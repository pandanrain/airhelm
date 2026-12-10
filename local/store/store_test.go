package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func TestLocalStore_CRUDAndIsolation(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov_agent_store_test_*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	storePath := filepath.Join(tmpDir, "tasks.json")
	s := NewLocalStore(storePath)

	task := &model.Task{
		ID:             "T1001",
		BugID:          1001,
		Title:          "测试缺陷1",
		Status:         model.StatusRunning,
		Engine:         "deepseek",
		RepoName:       "web-app",
		BranchName:     "fix/bug-1001",
		CurrentVersion: 1,
		LogSummary:     []string{"line1", "line2"},
		CreatedAt:      time.Now(),
	}

	// 1. 测试保存
	if err := s.SaveTask(task); err != nil {
		t.Fatalf("SaveTask 失败: %v", err)
	}

	// 2. 测试克隆隔离 (修改外部 task 不应污染内部 store)
	task.Title = "已污染的外部标题"
	task.LogSummary[0] = "corrupted"

	fetched, err := s.GetTask("T1001")
	if err != nil {
		t.Fatalf("GetTask 失败: %v", err)
	}
	if fetched.Title != "测试缺陷1" {
		t.Fatalf("对象未深度隔离，Title 受到污染: %s", fetched.Title)
	}
	if fetched.LogSummary[0] != "line1" {
		t.Fatalf("LogSummary 未深度隔离: %s", fetched.LogSummary[0])
	}

	// 3. 测试线程安全 UpdateTask
	err = s.UpdateTask("T1001", func(tk *model.Task) {
		tk.Status = model.StatusRunning
		tk.CurrentStage = "正在修复"
		tk.CurrentVersion++
	})
	if err != nil {
		t.Fatalf("UpdateTask 失败: %v", err)
	}

	updated, _ := s.GetTask("T1001")
	if updated.Status != model.StatusRunning || updated.CurrentVersion != 2 {
		t.Fatalf("UpdateTask 更新未生效: %+v", updated)
	}

	// 4. 测试从磁盘重载
	s2 := NewLocalStore(storePath)
	if err := s2.Load(); err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	list, _ := s2.ListTasks()
	if len(list) != 1 || list[0].ID != "T1001" {
		t.Fatalf("持久化重载校验失败: len=%d", len(list))
	}
}

func TestSetDefaultStoreForTest_NotOverridden(t *testing.T) {
	mockStore := NewLocalStore("/tmp/mock_tasks_never_used.json")
	SetDefaultStoreForTest(mockStore)

	got := GetStore()
	if got != mockStore {
		t.Fatalf("SetDefaultStoreForTest 后 GetStore() 未返回 mockStore")
	}
}

func TestLocalStore_RollbackOnFlushError(t *testing.T) {
	// 创建一个指向非法路径的 store (使得 flushLocked 必然失败)
	s := NewLocalStore("/dev/null/impossible/path/tasks.json")

	task := &model.Task{
		ID:     "FAIL-TASK",
		Title:  "落盘失败任务",
		Status: model.StatusRunning,
	}

	err := s.SaveTask(task)
	if err == nil {
		t.Fatalf("预期 SaveTask 遇到非法路径应返回错误，但返回了 nil")
	}

	// 核心断言：落盘失败后，内存中任务必须被回滚移除，不能遗留脏状态
	_, getErr := s.GetTask("FAIL-TASK")
	if getErr == nil {
		t.Fatalf("落盘失败但内存未回滚，导致 GetTask 依然查到了任务，会引发错误推进水位！")
	}
}

func TestLocalStore_DeleteTask(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov_agent_store_del_test_*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	storePath := filepath.Join(tmpDir, "tasks.json")
	s := NewLocalStore(storePath)

	task := &model.Task{
		ID:     "DEL-TASK-1",
		BugID:  999,
		Title:  "待删除任务",
		Status: model.StatusFailed,
	}

	if err := s.SaveTask(task); err != nil {
		t.Fatalf("SaveTask 失败: %v", err)
	}

	if err := s.DeleteTask("DEL-TASK-1"); err != nil {
		t.Fatalf("DeleteTask 失败: %v", err)
	}

	_, err = s.GetTask("DEL-TASK-1")
	if err == nil {
		t.Fatalf("DeleteTask 成功后依然能查到任务，未正确删除")
	}

	s2 := NewLocalStore(storePath)
	if err := s2.Load(); err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	list, _ := s2.ListTasks()
	if len(list) != 0 {
		t.Fatalf("持久化删除校验失败: len=%d", len(list))
	}
	if !s2.IsTaskDeleted("DEL-TASK-1") {
		t.Fatalf("s2 应识别 DEL-TASK-1 为已删除墓碑")
	}
	// 已删除任务禁止复活 SaveTask
	if err := s2.SaveTask(task); err == nil {
		t.Fatalf("对已删除任务 SaveTask 应当报错拒绝，但未报错")
	}
}

func TestLocalStore_MarkTaskDeletedWithPrefix(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "gov_agent_tombstone_test_*")
	if err != nil {
		t.Fatalf("创建临时目录失败: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	s := NewLocalStore(filepath.Join(tmpDir, "tasks.json"))
	_ = s.MarkTaskDeleted("codex:sess-12345")

	if !s.IsTaskDeleted("codex:sess-12345") {
		t.Fatalf("全量带前缀 ID 墓碑检查失败")
	}
	if !s.IsTaskDeleted("sess-12345") {
		t.Fatalf("剥离前缀后的 bare ID 墓碑检查失败")
	}
}

func TestLocalStore_PrunesExpiredAndCompactsHistoricalTasks(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "tasks.json")

	now := time.Now().UTC()
	bigDiff := strings.Repeat("x", 70000)
	bigOut := strings.Repeat("o", 10000)
	bigIn := strings.Repeat("i", 5000)
	bigPreview := "data:image/png;base64," + strings.Repeat("A", 4096)

	seed := []*model.Task{
		{
			ID:        "EXPIRED-OLD",
			Title:     "Old Finished Task",
			Status:    model.StatusFinished,
			CreatedAt: now.Add(-20 * 24 * time.Hour),
			UpdatedAt: now.Add(-15 * 24 * time.Hour),
		},
		{
			ID:          "RECENT-HISTORICAL",
			Title:       "3-Day Old Finished Task",
			Status:      model.StatusFinished,
			DiffSummary: bigDiff,
			Attachments: []model.TaskAttachment{{Name: "a.png", PreviewURL: bigPreview}},
			CreatedAt:   now.Add(-4 * 24 * time.Hour),
			UpdatedAt:   now.Add(-3 * 24 * time.Hour),
			ChatHistory: []model.ChatMessage{
				{
					ID:          "m1",
					Role:        "assistant",
					Content:     "done",
					DiffSummary: bigDiff,
					Parts:       []model.ChatPart{{ID: "p1", Kind: "tool", Input: bigIn, Output: bigOut}},
				},
			},
		},
		{
			ID:          "ACTIVE-PAUSED",
			Title:       "Old Paused Task Kept",
			Status:      model.StatusPaused,
			DiffSummary: "keep-paused-diff",
			CreatedAt:   now.Add(-20 * 24 * time.Hour),
			UpdatedAt:   now.Add(-15 * 24 * time.Hour),
		},
	}

	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storePath, raw, 0644); err != nil {
		t.Fatal(err)
	}

	s := NewLocalStore(storePath)
	if err := s.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if _, err := s.GetTask("EXPIRED-OLD"); err == nil {
		t.Fatalf("expected expired finished task >14d to be pruned on Load")
	}
	if _, err := s.GetTask("ACTIVE-PAUSED"); err != nil {
		t.Fatalf("expected paused task to be preserved regardless of age: %v", err)
	}

	hist, err := s.GetTask("RECENT-HISTORICAL")
	if err != nil {
		t.Fatalf("expected recent 3-day task to be preserved: %v", err)
	}
	if len(hist.DiffSummary) > maxStoredDiffBytes+64 {
		t.Fatalf("expected task DiffSummary capped, got %d", len(hist.DiffSummary))
	}
	if hist.Attachments[0].PreviewURL != "" {
		t.Fatalf("expected oversized attachment PreviewURL stripped")
	}
	if hist.ChatHistory[0].DiffSummary != "" {
		t.Fatalf("expected >48h finished message DiffSummary cleared, got %d bytes", len(hist.ChatHistory[0].DiffSummary))
	}
	if len(hist.ChatHistory[0].Parts[0].Output) > maxArchivedPartOutBytes+64 || len(hist.ChatHistory[0].Parts[0].Input) > maxArchivedPartInBytes+64 {
		t.Fatalf("expected >48h finished part input/output trimmed, got in=%d out=%d",
			len(hist.ChatHistory[0].Parts[0].Input), len(hist.ChatHistory[0].Parts[0].Output))
	}
}
