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
	tmpDir, err := os.MkdirTemp("", "airhelm_store_test_*")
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
	tmpDir, err := os.MkdirTemp("", "airhelm_store_del_test_*")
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
	tmpDir, err := os.MkdirTemp("", "airhelm_tombstone_test_*")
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

func TestLocalStore_ListTasksForHeartbeat_LiteVsFull(t *testing.T) {
	tmpDir := t.TempDir()
	s := NewLocalStore(filepath.Join(tmpDir, "tasks.json"))
	msgTime := time.Now().Add(-2 * time.Minute).UTC().Truncate(time.Second)

	active := &model.Task{
		ID:          "T-ACTIVE",
		Title:       "Active Task",
		Status:      model.StatusRunning,
		DiffSummary: "diff --git a/a.go b/a.go",
		LogSummary:  []string{"step 1"},
		ChatHistory: []model.ChatMessage{
			{ID: "m1", Role: "user", Content: "hi", CreatedAt: msgTime},
		},
		CreatedAt: msgTime,
	}
	idle := &model.Task{
		ID:          "T-IDLE",
		Title:       "Idle Task",
		Status:      model.StatusFinished,
		DiffSummary: "diff --git a/b.go b/b.go",
		LogSummary:  []string{"done"},
		ChatHistory: []model.ChatMessage{
			{ID: "m2", Role: "assistant", Content: "finished", CreatedAt: msgTime},
		},
		CreatedAt: msgTime.Add(-time.Minute),
	}
	if err := s.SaveTask(active); err != nil {
		t.Fatalf("SaveTask active: %v", err)
	}
	if err := s.SaveTask(idle); err != nil {
		t.Fatalf("SaveTask idle: %v", err)
	}

	tasks, err := s.ListTasksForHeartbeat(func(tk *model.Task) bool {
		return tk.ID == "T-ACTIVE"
	})
	if err != nil {
		t.Fatalf("ListTasksForHeartbeat: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	byID := map[string]*model.Task{}
	for _, tk := range tasks {
		byID[tk.ID] = tk
	}

	gotActive := byID["T-ACTIVE"]
	if gotActive.DetailOmitted || len(gotActive.ChatHistory) != 1 || gotActive.DiffSummary == "" || len(gotActive.LogSummary) != 1 {
		t.Fatalf("expected full detail for active task, got %+v", gotActive)
	}

	gotIdle := byID["T-IDLE"]
	if !gotIdle.DetailOmitted || gotIdle.ChatHistory != nil || gotIdle.DiffSummary != "" || gotIdle.LogSummary != nil {
		t.Fatalf("expected lite clone for idle task, got DetailOmitted=%v chat=%d diff=%q logs=%d",
			gotIdle.DetailOmitted, len(gotIdle.ChatHistory), gotIdle.DiffSummary, len(gotIdle.LogSummary))
	}
	if !gotIdle.LastMessageAt.Equal(msgTime) || gotIdle.LastMessageRole != "assistant" {
		t.Fatalf("expected LastMessageAt=%v role=assistant preserved, got %v %q",
			msgTime, gotIdle.LastMessageAt, gotIdle.LastMessageRole)
	}

	// Original stored task must remain intact with full detail
	storedIdle, err := s.GetTask("T-IDLE")
	if err != nil || len(storedIdle.ChatHistory) != 1 || storedIdle.DetailOmitted {
		t.Fatalf("expected stored idle task untouched, got err=%v task=%+v", err, storedIdle)
	}
}

func TestLocalStore_UpdateTaskStreaming_DefersCompactionUntilFlush(t *testing.T) {
	tmpDir := t.TempDir()
	s := NewLocalStore(filepath.Join(tmpDir, "tasks.json"))
	s.streamingFlushInterval = time.Hour // keep subsequent ticks buffered

	if err := s.SaveTask(&model.Task{
		ID:     "T-STREAM",
		Title:  "Streaming Task",
		Status: model.StatusRunning,
	}); err != nil {
		t.Fatalf("SaveTask: %v", err)
	}

	// SaveTask already set streamingLastFlushAt[id] = now, so this streaming update is buffered (not flushed).
	bigDiff := strings.Repeat("d", maxStoredDiffBytes+1000)
	if err := s.UpdateTaskStreaming("T-STREAM", func(tk *model.Task) {
		tk.DiffSummary = bigDiff
	}); err != nil {
		t.Fatalf("UpdateTaskStreaming: %v", err)
	}

	// Before flush, compaction is deferred so memory still has the raw diff without O(N) compaction per token.
	mid, err := s.GetTask("T-STREAM")
	if err != nil {
		t.Fatalf("GetTask mid: %v", err)
	}
	if len(mid.DiffSummary) != len(bigDiff) {
		t.Fatalf("expected compaction deferred while buffered, got len=%d want=%d", len(mid.DiffSummary), len(bigDiff))
	}

	// FlushPending compacts and persists to SQLite.
	if err := s.FlushPending(); err != nil {
		t.Fatalf("FlushPending: %v", err)
	}
	after, err := s.GetTask("T-STREAM")
	if err != nil {
		t.Fatalf("GetTask after flush: %v", err)
	}
	if len(after.DiffSummary) > maxStoredDiffBytes+64 || !strings.HasSuffix(after.DiffSummary, "... (Diff 已截断)") {
		t.Fatalf("expected diff compacted on FlushPending, got len=%d", len(after.DiffSummary))
	}
}
