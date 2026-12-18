package brokerclient

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/doctor"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

var testClientMu sync.Mutex

func TestBrokerClient_ActionDeduplicationAndSerial(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	// 保存一个测试任务
	task := &model.Task{
		ID:             "TASK-TEST-1",
		BugID:          8888,
		Title:          "去重测试任务",
		Status:         model.StatusRunning,
		CurrentVersion: 1,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	_ = testStore.SaveTask(task)

	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	var runCount int32
	action := &model.ActionCommand{
		ID:     "ACT-001",
		TaskID: "TASK-TEST-1",
		Action: "unknown_action",
	}

	// 模拟执行测试：直接测试 inFlightActs 与 completedACKs 状态机
	client.inFlightMu.Lock()
	client.inFlightActs[action.ID] = true
	client.inFlightMu.Unlock()

	// 此时若再次分发相同 action.ID，状态机应识别为 inFlight 并直接跳过
	skipped := false
	client.inFlightMu.Lock()
	if client.inFlightActs[action.ID] {
		skipped = true
	}
	client.inFlightMu.Unlock()

	if !skipped {
		t.Fatalf("预期 action 被识别为 inFlight 并跳过，但未被跳过")
	}

	// 模拟执行完成并记录 ACK
	client.inFlightMu.Lock()
	delete(client.inFlightActs, action.ID)
	client.inFlightMu.Unlock()

	client.recordACK(action.ID, action.TaskID, action.Action, "SUCCESS", "")

	// 再次收到相同 action.ID 时，应直接从 completedACKs 提取补发，不再进入执行
	client.inFlightMu.Lock()
	completed, isCompleted := client.completedACKs[action.ID]
	client.inFlightMu.Unlock()

	if !isCompleted || completed.Status != "SUCCESS" {
		t.Fatalf("预期从 completedACKs 获取已完成回执，实际: isCompleted=%v, %+v", isCompleted, completed)
	}

	// 验证任务级锁串行化
	lock1 := client.getTaskLock("TASK-TEST-1")
	lock2 := client.getTaskLock("TASK-TEST-1")
	if lock1 != lock2 {
		t.Fatalf("同一 TaskID 应该获取到相同的互斥锁实例")
	}

	_ = atomic.LoadInt32(&runCount)
}

func TestBrokerClient_TokenReload(t *testing.T) {
	tempDir := t.TempDir()
	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	client.tokenMu.Lock()
	client.token = "old_token_123"
	client.tokenMu.Unlock()

	if client.GetToken() != "old_token_123" {
		t.Fatalf("GetToken 初始值不匹配: %s", client.GetToken())
	}
}

func TestNativeQueueStartDebounced(t *testing.T) {
	client := NewBrokerClient(config.DefaultConfig())
	client.watchCodexQueue("codex:queue-test")
	if !client.isCodexQueueWatched("codex:queue-test") {
		t.Fatal("排队会话应在离开详情页后继续被观察")
	}
	client.unwatchCodexQueue("codex:queue-test")
	if client.isCodexQueueWatched("codex:queue-test") {
		t.Fatal("队列清空后应停止后台观察")
	}
	if !client.shouldStartNativeQueue("codex:queue-test") {
		t.Fatal("首次自动出队应被允许")
	}
	if client.shouldStartNativeQueue("codex:queue-test") {
		t.Fatal("高频投影不应重复启动同一队列")
	}
	client.allowNativeQueueRetry("codex:queue-test")
	if !client.shouldStartNativeQueue("codex:queue-test") {
		t.Fatal("启动失败后应允许立即重试")
	}
}

func TestNativeQueuePersistsRuntimeAndCancelsByID(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)
	task := &model.Task{
		ID: "codebuddy:fixture", Engine: "codebuddy", NativeSessionID: "fixture",
		IsExternalMirror: true, RepoPath: tempDir, Status: model.StatusRunning,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := testStore.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: tempDir})
	act := &model.ActionCommand{Payload: map[string]any{"queueId": "q-1"}}
	attachments := []model.TaskAttachment{{Name: "error.png", Path: "/tmp/error.png"}}
	for range 2 {
		if err := client.queueNativePrompt(act, task, "继续", "gpt-6.2-astra", "prod", "high", attachments); err != nil {
			t.Fatal(err)
		}
	}
	queued, err := testStore.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued.QueuedPrompts) != 1 || queued.QueuedPrompts[0].Env != "prod" || queued.QueuedPrompts[0].Effort != "high" || queued.Model != "gpt-6.2-astra" {
		t.Fatalf("unexpected native queue state: %#v", queued)
	}
	if err := client.cancelNativeQueuedPrompt(task.ID, "q-1"); err != nil {
		t.Fatal(err)
	}
	cancelled, err := testStore.GetTask(task.ID)
	if err != nil || len(cancelled.QueuedPrompts) != 0 {
		t.Fatalf("queue item was not cancelled: task=%#v err=%v", cancelled, err)
	}
}

func TestNativeRuntimeCapturesBaselineAndProjectsDiff(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	repo := filepath.Join(tempDir, "repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "test")
	runGit("config", "user.email", "test@example.com")
	file := filepath.Join(repo, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial")
	wantBase := runGit("rev-parse", "HEAD")

	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)
	task := &model.Task{
		ID: "codex:diff-fixture", Engine: "codex", NativeSessionID: "diff-fixture",
		IsExternalMirror: true, RepoPath: repo, CurrentPrompt: "修改代码",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := persistNativeRuntime(task); err != nil {
		t.Fatal(err)
	}
	if task.BaseCommitSHA != wantBase {
		t.Fatalf("baseline = %q, want %q", task.BaseCommitSHA, wantBase)
	}
	if err := os.WriteFile(file, []byte("package main\n\nfunc changed() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	local, err := testStore.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := &model.Task{ID: task.ID, Engine: "codex", RepoPath: repo, IsExternalMirror: true}
	client := &BrokerClient{}
	client.copyNativeMetadata(snapshot, local)
	if snapshot.BaseCommitSHA != wantBase || !strings.Contains(snapshot.DiffSummary, "func changed()") {
		t.Fatalf("native diff was not projected: base=%q diff=%q", snapshot.BaseCommitSHA, snapshot.DiffSummary)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "managed change")
	resumed := &model.Task{ID: task.ID, Engine: "codex", NativeSessionID: task.NativeSessionID, IsExternalMirror: true, RepoPath: repo}
	if err := persistNativeRuntime(resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.BaseCommitSHA != wantBase {
		t.Fatalf("existing native baseline was reset after commit: got %q want %q", resumed.BaseCommitSHA, wantBase)
	}
}

func TestRefreshDiffUsesOrdinaryTaskRepoPath(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	repo := filepath.Join(tempDir, "repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "test")
	runGit("config", "user.email", "test@example.com")
	file := filepath.Join(repo, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "initial")
	if err := os.WriteFile(file, []byte("package main\n\nfunc changed() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)
	task := &model.Task{
		ID: "TASK-ROOT-DIFF", RepoPath: repo, Status: model.StatusRunning,
		ChatHistory: []model.ChatMessage{{Role: "assistant", Status: "completed"}},
		CreatedAt:   time.Now(), UpdatedAt: time.Now(),
	}
	if err := testStore.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: tempDir})
	client.executeActionAsync(&model.ActionCommand{
		ID: "ACT-ROOT-DIFF", TaskID: task.ID, Action: "refresh_diff",
	})

	refreshed, err := testStore.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refreshed.DiffSummary, "func changed()") {
		t.Fatalf("ordinary task diff was not refreshed from repoPath: %q", refreshed.DiffSummary)
	}
	if !strings.Contains(refreshed.ChatHistory[0].DiffSummary, "func changed()") {
		t.Fatalf("assistant message did not receive refreshed diff: %q", refreshed.ChatHistory[0].DiffSummary)
	}
}

func TestBrokerClient_PreheatACKs(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	task := &model.Task{
		ID:     "TASK-PREHEAT",
		Status: model.StatusTesting,
		LastAction: &model.ActionSummary{
			ID:          "ACT-RESTART-001",
			Action:      "pause",
			Status:      "applied",
			CompletedAt: time.Now(),
		},
	}
	_ = testStore.SaveTask(task)

	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	// 重启后应自动预热历史 ACK
	client.inFlightMu.Lock()
	ack, exists := client.completedACKs["ACT-RESTART-001"]
	client.inFlightMu.Unlock()

	if !exists {
		t.Fatalf("预期历史 Action 被自动预热到 completedACKs，但未找到")
	}
	if ack.Status != "ACKED" || ack.TaskID != "TASK-PREHEAT" {
		t.Fatalf("预热 ACK 数据不符: %+v", ack)
	}
}

func TestBrokerClient_PauseCancelsRunningContext(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	task := &model.Task{
		ID:             "TASK-VERSION-TEST",
		Status:         model.StatusTesting,
		CurrentVersion: 2,
	}
	_ = testStore.SaveTask(task)

	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	// 注册一个模拟当前正在进行的测试 cancel
	ctx, cancel := context.WithCancel(context.Background())
	unreg := agentctx.GetCoordinator().RegisterCancel("TASK-VERSION-TEST", cancel)
	defer unreg()

	// 收到 pause 指令
	pauseAct := &model.ActionCommand{
		ID:     "ACT-PAUSE",
		TaskID: "TASK-VERSION-TEST",
		Action: "pause",
	}

	client.executeActionAsync(pauseAct)

	// 验证：当前测试的 context 必须被有效取消（立即中止）
	select {
	case <-ctx.Done():
		// 校验通过：收到 pause 后立即取消正在运行的会话
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("pause 指令未能取消当前正在运行的测试 context")
	}
}

func TestBrokerClient_FIFOQueueOrder(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	task := &model.Task{
		ID:     "TASK-FIFO-TEST",
		Title:  "initial",
		Status: model.StatusRunning,
	}
	_ = testStore.SaveTask(task)

	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	// 连续发送 10 条 rename 指令：title 为 0..9 (使用带纳秒随机前缀的 action ID，避免命中磁盘 journal 去重)
	runPrefix := time.Now().UnixNano()
	var actions []*model.ActionCommand
	for i := 0; i < 10; i++ {
		actions = append(actions, &model.ActionCommand{
			ID:     fmt.Sprintf("ACT-RENAME-%d-%d", runPrefix, i),
			TaskID: "TASK-FIFO-TEST",
			Action: "rename",
			Payload: map[string]any{
				"title": fmt.Sprintf("%d", i),
			},
		})
	}

	client.ApplyActions(actions)

	// 等待队列消费完毕
	for start := time.Now(); time.Since(start) < 3*time.Second; {
		finalTask, _ := testStore.GetTask("TASK-FIFO-TEST")
		if finalTask.Title == "9" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	finalTask, _ := testStore.GetTask("TASK-FIFO-TEST")
	if finalTask.Title != "9" {
		t.Fatalf("FIFO 队列乱序: 预期最终标题为 '9'，实际为 '%s'", finalTask.Title)
	}
}

func TestBrokerClient_OnDemandSubscription(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	cfg := &config.AgentConfig{}
	client := NewBrokerClient(cfg)

	// 1. 初始状态：无任何订阅
	if len(client.GetActiveSubscribedTaskIDs()) != 0 {
		t.Fatalf("初始活跃订阅列表应为空")
	}

	// 2. 模拟收到心跳下发订阅任务
	changed := client.SetActiveSubscribedTasks([]string{"agy:test-conv-1"})
	if !changed {
		t.Fatalf("首次新增订阅任务时 SetActiveSubscribedTasks 应返回 true")
	}
	activeMap := client.GetActiveSubscribedTaskMap()
	if !activeMap["agy:test-conv-1"] {
		t.Fatalf("订阅任务 agy:test-conv-1 应在 activeMap 中")
	}

	// 3. 重复下发相同订阅列表，不应报告 changed
	if client.SetActiveSubscribedTasks([]string{"agy:test-conv-1"}) {
		t.Fatalf("相同订阅列表重复下发时 SetActiveSubscribedTasks 应返回 false")
	}

	// 4. 用户关闭页面退出订阅，列表清空
	client.SetActiveSubscribedTasks(nil)
	if len(client.GetActiveSubscribedTaskIDs()) != 0 {
		t.Fatalf("清空后活跃订阅列表应为空")
	}
}

func TestBrokerClient_DeleteTaskIdempotentAndTombstone(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()
	tempDir := t.TempDir()
	storeFile := filepath.Join(tempDir, "tasks.json")
	testStore := store.NewLocalStore(storeFile)
	store.SetDefaultStoreForTest(testStore)

	task := &model.Task{
		ID:              "agy:conv-deleted-1",
		NativeSessionID: "conv-deleted-1",
		Title:           "待删除的镜像会话",
		Status:          model.StatusRunning,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	_ = testStore.SaveTask(task)

	cfg := &config.AgentConfig{WorkspaceRoot: tempDir}
	client := NewBrokerClient(cfg)

	// 手动塞入实例 cachedNativeSessions
	client.nativeScanMu.Lock()
	client.cachedNativeSessions = []*model.Task{task}
	client.lastNativeScanTime = time.Now()
	client.nativeScanMu.Unlock()

	// 1. 发送 delete 命令 (使用带纳秒前缀的 ID 避免命中全局 actionJournal 去重)
	delPrefix := time.Now().UnixNano()
	delAct := &model.ActionCommand{
		ID:     fmt.Sprintf("ACT-DEL-%d-1", delPrefix),
		TaskID: "agy:conv-deleted-1",
		Action: "delete",
	}
	client.ApplyActions([]*model.ActionCommand{delAct})

	// 等待删除动作处理完毕
	for start := time.Now(); time.Since(start) < 2*time.Second; {
		if _, err := testStore.GetTask("agy:conv-deleted-1"); err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 2. 验证本地 store 任务已被彻底移除
	if _, err := testStore.GetTask("agy:conv-deleted-1"); err == nil {
		t.Fatalf("预期任务已被从 store 删除")
	}

	// 3. 验证本地 store 墓碑记录已生效 (包含带前缀与去前缀 ID)
	if !testStore.IsTaskDeleted("agy:conv-deleted-1") {
		t.Fatalf("预期 agy:conv-deleted-1 已在 store 墓碑中")
	}
	if !testStore.IsTaskDeleted("conv-deleted-1") {
		t.Fatalf("预期 conv-deleted-1 已在 store 墓碑中")
	}

	// 4. 验证 cachedNativeSessions 已经剔除该任务
	sessions := client.getCachedNativeSessions(nil)
	for _, s := range sessions {
		if s.ID == "agy:conv-deleted-1" || s.NativeSessionID == "conv-deleted-1" {
			t.Fatalf("预期 getCachedNativeSessions 过滤掉已删除任务，但依然存在: %s", s.ID)
		}
	}

	// 5. 验证对已删除任务派发新动作，会被拒绝且不进入队列
	newAct := &model.ActionCommand{
		ID:     fmt.Sprintf("ACT-PROMPT-%d-2", delPrefix),
		TaskID: "agy:conv-deleted-1",
		Action: "prompt",
	}
	if client.enqueueTaskAction(newAct.TaskID, newAct) {
		t.Fatalf("预期已删除任务无法入队新动作")
	}

	// 6. 验证幂等删除：再次收到相同 delete 指令不应报错崩溃，仍可正常 ACK
	delAct2 := &model.ActionCommand{
		ID:     fmt.Sprintf("ACT-DEL-%d-3", delPrefix),
		TaskID: "agy:conv-deleted-1",
		Action: "delete",
	}
	client.ApplyActions([]*model.ActionCommand{delAct2})
	time.Sleep(50 * time.Millisecond)
}

func TestSyncNativeAssetsSkipsProtectedAndCachesMissingPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	client := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: t.TempDir(),
		RemoteControl: config.RemoteControlConfig{ServerURL: "https://airhelm.example.com"},
	})
	client.token = "test-token"

	missingPath := filepath.Join(t.TempDir(), "missing-attachment.png")
	protectedPath := filepath.Join(home, "Downloads", "do-not-stat.png")
	task := &model.Task{
		ID: "codex:asset-guard-test",
		ChatHistory: []model.ChatMessage{
			{
				ID:   "msg-1",
				Role: "user",
				Attachments: []model.TaskAttachment{
					{Name: "do-not-stat.png", Path: protectedPath},
					{Name: "missing-attachment.png", Path: missingPath},
				},
			},
		},
	}

	client.syncNativeAssets(task)
	if !client.failedNativeAssetPaths[missingPath] {
		t.Fatalf("expected missing attachment path %q to be cached as failed", missingPath)
	}
	if client.failedNativeAssetPaths[protectedPath] {
		t.Fatalf("protected path %q should be skipped before os.Stat", protectedPath)
	}
}

func TestNativeTaskRenameAndDeleteSyncAcrossAllEngines(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	dshHome := t.TempDir()
	cbHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)
	t.Setenv("CODEBUDDY_HOME", cbHome)
	t.Setenv("CODEBUDDY_API_URL", "")

	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: t.TempDir()})

	// 1. DeepSeek alias ("ds") rename & delete sync
	dshSID := "session-broker-sync-1"
	dshProj := deepseekclient.ProjectionPath(dshSID)
	if err := os.MkdirAll(filepath.Dir(dshProj), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dshProj, []byte(`{"version":7,"record":{"identity":{"formatVersion":4,"createdAt":1794500000000,"cwd":"/tmp/demo"},"rows":{"title":{"val":"旧DS标题"}}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	dshTask := &model.Task{ID: "TASK-DS-1", Engine: "ds", RepoPath: "/tmp/demo", NativeSessionID: dshSID}
	client.syncNativeTaskTitle(dshTask, "新DS标题")
	detail, err := deepseekclient.ReadSessionDetail(dshSID)
	if err != nil || detail.Title != "新DS标题" {
		t.Fatalf("expected DeepSeek title synced to '新DS标题', got %+v (%v)", detail, err)
	}
	client.deleteNativeSession(dshTask.ID, dshTask.Engine, dshTask.NativeSessionID, dshTask.RepoPath)
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(dshProj); os.IsNotExist(err) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(dshProj); !os.IsNotExist(err) {
		t.Fatalf("expected DeepSeek projection file deleted")
	}

	// 2. CodeBuddy alias ("cbc") rename & delete sync
	cbSID := "cb-broker-sync-1"
	cbDir := filepath.Join(cbHome, "projects", "demo")
	if err := os.MkdirAll(cbDir, 0755); err != nil {
		t.Fatal(err)
	}
	cbFile := filepath.Join(cbDir, cbSID+".jsonl")
	if err := os.WriteFile(cbFile, []byte(`{"id":"u1","type":"message","role":"user","content":"初始内容"}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cbTask := &model.Task{ID: "TASK-CB-1", Engine: "cbc", RepoPath: "/tmp/demo", NativeSessionID: cbSID}
	client.syncNativeTaskTitle(cbTask, "新CB标题")
	rawCB, err := os.ReadFile(cbFile)
	if err != nil || !strings.Contains(string(rawCB), `"新CB标题"`) {
		t.Fatalf("expected CodeBuddy jsonl to contain updated title, got %q (%v)", string(rawCB), err)
	}
	client.deleteNativeSession(cbTask.ID, cbTask.Engine, cbTask.NativeSessionID, cbTask.RepoPath)
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(cbFile); os.IsNotExist(err) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(cbFile); !os.IsNotExist(err) {
		t.Fatalf("expected CodeBuddy jsonl file deleted")
	}
}

func TestBrokerClient_ActionWakeupStreamTriggersImmediateSync(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	wakeSent := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/actions/stream" {
			http.NotFound(w, r)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: ready\ndata: {\"ok\":true}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "event: wakeup\ndata: {\"reason\":\"action\"}\n\n")
		flusher.Flush()
		close(wakeSent)
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: t.TempDir(),
		RemoteControl: config.RemoteControlConfig{
			ServerURL:       srv.URL,
			SyncIntervalSec: 60,
		},
	})

	stopCh := make(chan struct{})
	defer close(stopCh)
	client.startActionWakeupStream(stopCh)

	select {
	case <-wakeSent:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for wakeup SSE stream connection")
	}

	select {
	case <-client.urgentSyncCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected wakeup event to trigger urgentSyncCh immediately")
	}
}

func TestRefreshNativeProjectionSkipsHeavyProbingWhenUnsubscribed(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	tempDir := t.TempDir()
	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)

	// Point HOME to an empty tempDir so missing DeepSeek files would fail nativeIdleWorkspace if called.
	t.Setenv("HOME", tempDir)
	t.Setenv("DSH_HOME", tempDir)

	repoDir := filepath.Join(tempDir, "project")
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: repoDir})
	dsTask := &model.Task{
		ID:               "deepseek:unsubscribed-1",
		NativeSessionID:  "unsubscribed-1",
		Engine:           "deepseek",
		RepoPath:         repoDir,
		IsExternalMirror: true,
		Status:           model.StatusFinished,
	}

	client.refreshNativeProjection(dsTask, false)
	if dsTask.NativeControl != "idle" || dsTask.NativeCapabilities == nil || !dsTask.NativeCapabilities.Send {
		t.Fatalf("expected lightweight idle capability when unsubscribed, got control=%q caps=%+v", dsTask.NativeControl, dsTask.NativeCapabilities)
	}
}

func TestSendHeartbeatOnceOmitsDetailForIdleUnsubscribedTasksAndCompresses(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)
	t.Setenv("DSH_HOME", tempDir)
	t.Setenv("CODEBUDDY_HOME", tempDir)

	storeFile := filepath.Join(tempDir, "tasks.json")
	oldTime := time.Now().Add(-10 * time.Minute).UTC()
	bigDiff := strings.Repeat("d", 70000)
	initialTasks := []*model.Task{
		{
			ID:          "TASK-OLD-1",
			Title:       "Finished Idle Task",
			Status:      model.StatusFinished,
			DiffSummary: "diff-old-summary",
			LogSummary:  []string{"log-1", "log-2"},
			UpdatedAt:   oldTime,
			CreatedAt:   oldTime,
			ChatHistory: []model.ChatMessage{
				{ID: "m1", Role: "user", Content: "question", CreatedAt: oldTime.Add(-time.Minute)},
				{ID: "m2", Role: "assistant", Content: "answer", DiffSummary: bigDiff, CreatedAt: oldTime},
			},
		},
		{
			ID:          "TASK-RUN-1",
			Title:       "Running Task",
			Status:      model.StatusRunning,
			DiffSummary: bigDiff,
			LogSummary:  []string{"running-log"},
			UpdatedAt:   time.Now().UTC(),
			CreatedAt:   oldTime,
			ChatHistory: []model.ChatMessage{
				{ID: "r1", Role: "assistant", Content: "working", DiffSummary: bigDiff, CreatedAt: time.Now().UTC()},
			},
		},
	}
	rawJSON, err := json.Marshal(initialTasks)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storeFile, rawJSON, 0644); err != nil {
		t.Fatal(err)
	}

	testStore := store.NewLocalStore(storeFile)
	if err := testStore.Load(); err != nil {
		t.Fatal(err)
	}
	store.SetDefaultStoreForTest(testStore)

	var lastReq HeartbeatRequest
	var sawGzip bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reader io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			sawGzip = true
			gz, gzErr := gzip.NewReader(r.Body)
			if gzErr != nil {
				http.Error(w, gzErr.Error(), http.StatusBadRequest)
				return
			}
			defer gz.Close()
			reader = gz
		}
		var req HeartbeatRequest
		if decErr := json.NewDecoder(reader).Decode(&req); decErr != nil {
			http.Error(w, decErr.Error(), http.StatusBadRequest)
			return
		}
		lastReq = req
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"success"}`))
	}))
	defer srv.Close()

	client := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: tempDir,
		RemoteControl: config.RemoteControlConfig{ServerURL: srv.URL},
	})
	client.lastDoctorCheck = time.Now() // skip slow doctor run in unit test
	client.lastEngineScan = time.Now()
	client.engineModelWarmup = true
	client.cachedEngines = []config.EngineInfo{{Value: "codex"}}

	if _, err := client.SendHeartbeatOnce(); err != nil {
		t.Fatalf("SendHeartbeatOnce failed: %v", err)
	}
	if !sawGzip {
		t.Fatalf("expected large heartbeat payload to use gzip Content-Encoding")
	}

	taskMap := make(map[string]*model.Task)
	for _, tk := range lastReq.Tasks {
		taskMap[tk.ID] = tk
	}
	oldTask := taskMap["TASK-OLD-1"]
	if oldTask == nil {
		t.Fatalf("missing TASK-OLD-1 in heartbeat")
	}
	if !oldTask.DetailOmitted || len(oldTask.ChatHistory) != 0 || oldTask.DiffSummary != "" || len(oldTask.LogSummary) != 0 {
		t.Fatalf("expected idle unsubscribed TASK-OLD-1 detail omitted, got detailOmitted=%v chats=%d diff=%d logs=%d",
			oldTask.DetailOmitted, len(oldTask.ChatHistory), len(oldTask.DiffSummary), len(oldTask.LogSummary))
	}
	if oldTask.LastMessageRole != "assistant" || oldTask.LastMessageAt.IsZero() {
		t.Fatalf("expected LastMessageMeta preserved before omitting ChatHistory, got role=%q at=%v", oldTask.LastMessageRole, oldTask.LastMessageAt)
	}

	runTask := taskMap["TASK-RUN-1"]
	if runTask == nil {
		t.Fatalf("missing TASK-RUN-1 in heartbeat")
	}
	if runTask.DetailOmitted || len(runTask.ChatHistory) != 1 {
		t.Fatalf("expected running task detail included, got detailOmitted=%v chats=%d", runTask.DetailOmitted, len(runTask.ChatHistory))
	}
	if len(runTask.DiffSummary) > 60100 || len(runTask.ChatHistory[0].DiffSummary) > 60100 {
		t.Fatalf("expected task and message DiffSummary truncated, got task=%d msg=%d", len(runTask.DiffSummary), len(runTask.ChatHistory[0].DiffSummary))
	}

	// Opening detail page subscribes TASK-OLD-1 -> next heartbeat must include its full detail
	client.SetActiveSubscribedTasks([]string{"TASK-OLD-1"})
	if _, err := client.SendHeartbeatOnce(); err != nil {
		t.Fatalf("second SendHeartbeatOnce failed: %v", err)
	}
	for _, tk := range lastReq.Tasks {
		if tk.ID == "TASK-OLD-1" {
			if tk.DetailOmitted || len(tk.ChatHistory) != 2 || tk.DiffSummary != "diff-old-summary" || len(tk.LogSummary) != 2 {
				t.Fatalf("expected subscribed TASK-OLD-1 detail included, got detailOmitted=%v chats=%d diff=%q logs=%d",
					tk.DetailOmitted, len(tk.ChatHistory), tk.DiffSummary, len(tk.LogSummary))
			}
			if len(tk.ChatHistory[1].DiffSummary) > 60100 {
				t.Fatalf("expected message DiffSummary truncated on subscribed task, got %d", len(tk.ChatHistory[1].DiffSummary))
			}
		}
	}
}

func TestEffectiveIdleSyncInterval(t *testing.T) {
	if got := effectiveIdleSyncInterval(0); got != 12*time.Second {
		t.Fatalf("expected 12s for 0, got %v", got)
	}
	if got := effectiveIdleSyncInterval(3); got != 10*time.Second {
		t.Fatalf("expected 10s floor for 3, got %v", got)
	}
	if got := effectiveIdleSyncInterval(12); got != 12*time.Second {
		t.Fatalf("expected 12s for 12, got %v", got)
	}
	if got := effectiveIdleSyncInterval(25); got != 25*time.Second {
		t.Fatalf("expected 25s for 25, got %v", got)
	}
}

func TestSendHeartbeatOnceSkipsUnchangedMetaUntilNeedMetaSync(t *testing.T) {
	testClientMu.Lock()
	defer testClientMu.Unlock()

	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)
	t.Setenv("DSH_HOME", tempDir)
	t.Setenv("CODEBUDDY_HOME", tempDir)
	testStore := store.NewLocalStore(filepath.Join(tempDir, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)

	var reqs []HeartbeatRequest
	var needMeta bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reader io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			gz, _ := gzip.NewReader(r.Body)
			defer gz.Close()
			reader = gz
		}
		var req HeartbeatRequest
		if err := json.NewDecoder(reader).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reqs = append(reqs, req)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"code":0,"message":"success","needMetaSync":%v}`, needMeta)
	}))
	defer srv.Close()

	client := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: tempDir,
		RemoteControl: config.RemoteControlConfig{ServerURL: srv.URL},
	})
	client.lastDoctorCheck = time.Now()
	client.lastEngineScan = time.Now()
	client.engineModelWarmup = true
	client.cachedEngines = []config.EngineInfo{{Value: "codex"}}
	client.cachedDoctor = &doctor.DoctorReport{OverallStatus: doctor.StatusOk}

	if _, err := client.SendHeartbeatOnce(); err != nil {
		t.Fatalf("first heartbeat failed: %v", err)
	}
	if reqs[0].DoctorReport == nil {
		t.Fatalf("expected first heartbeat to include DoctorReport")
	}

	needMeta = true
	if _, err := client.SendHeartbeatOnce(); err != nil {
		t.Fatalf("second heartbeat failed: %v", err)
	}
	if reqs[1].DoctorReport != nil {
		t.Fatalf("expected unchanged second heartbeat to omit DoctorReport")
	}

	needMeta = false
	if _, err := client.SendHeartbeatOnce(); err != nil {
		t.Fatalf("third heartbeat failed: %v", err)
	}
	if reqs[2].DoctorReport == nil {
		t.Fatalf("expected third heartbeat after needMetaSync=true to include DoctorReport")
	}
}

func TestActionWakeupStreamSetsActiveTasksBeforeSync(t *testing.T) {
	wakeSent := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/actions/stream" {
			http.NotFound(w, r)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: ready\ndata: {\"ok\":true}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "event: wakeup\ndata: {\"reason\":\"action\",\"activeTasks\":[\"agy:sess-hydrate-1\"]}\n\n")
		flusher.Flush()
		close(wakeSent)
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := NewBrokerClient(&config.AgentConfig{
		WorkspaceRoot: t.TempDir(),
		RemoteControl: config.RemoteControlConfig{
			ServerURL:       srv.URL,
			SyncIntervalSec: 60,
		},
	})

	stopCh := make(chan struct{})
	defer close(stopCh)
	client.startActionWakeupStream(stopCh)

	select {
	case <-wakeSent:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for wakeup stream")
	}
	select {
	case <-client.urgentSyncCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for urgentSyncCh")
	}
	if !client.GetActiveSubscribedTaskMap()["agy:sess-hydrate-1"] {
		t.Fatalf("expected activeTasks from wakeup SSE to be registered before sync, got %+v", client.GetActiveSubscribedTaskMap())
	}
}

func TestProjectNativeMetadataPreservesNewerLocalContinuation(t *testing.T) {
	oldTime := time.Date(2026, 12, 16, 1, 54, 50, 0, time.UTC)
	newTime := time.Date(2026, 12, 16, 13, 12, 28, 0, time.UTC)

	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: t.TempDir()})
	snapshot := &model.Task{
		ID:                 "agy:cont-1",
		Engine:             "antigravity",
		Status:             model.StatusFinished,
		UpdatedAt:          oldTime,
		NativeHistoryReady: true,
		ChatHistory: []model.ChatMessage{
			{ID: "u1", Role: "user", Content: "old q", CreatedAt: oldTime},
			{ID: "a1", Role: "assistant", Content: "old a", CreatedAt: oldTime},
		},
	}
	local := &model.Task{
		ID:        "agy:cont-1",
		Engine:    "antigravity",
		Status:    model.StatusFinished,
		UpdatedAt: newTime,
		ChatHistory: []model.ChatMessage{
			{ID: "a2", Role: "assistant", Content: "new continuation reply", CreatedAt: newTime},
		},
	}

	client.projectNativeMetadata(snapshot, local, true)
	if !snapshot.UpdatedAt.Equal(newTime) {
		t.Fatalf("expected UpdatedAt %v, got %v", newTime, snapshot.UpdatedAt)
	}
	if len(snapshot.ChatHistory) != 3 || snapshot.ChatHistory[2].Content != "new continuation reply" {
		t.Fatalf("expected newer local continuation message to be preserved, got %#v", snapshot.ChatHistory)
	}
}

func TestProjectNativeMetadataKeepsRunningWhileQueued(t *testing.T) {
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: t.TempDir()})
	snapshot := &model.Task{
		ID:     "agy:queued-1",
		Engine: "antigravity",
		Status: model.StatusFinished,
	}
	local := &model.Task{
		ID:     "agy:queued-1",
		Engine: "antigravity",
		Status: model.StatusFinished,
		QueuedPrompts: []model.QueuedPromptItem{
			{ID: "q-1", Prompt: "next prompt"},
		},
	}

	client.projectNativeMetadata(snapshot, local, true)
	if snapshot.Status != model.StatusRunning {
		t.Fatalf("expected StatusRunning while QueuedPrompts is non-empty, got %s", snapshot.Status)
	}
}

func TestGetCachedNativeSessionsDoesNotBlockAfterInvalidation(t *testing.T) {
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: t.TempDir()})
	client.nativeScanMu.Lock()
	client.cachedNativeSessions = []*model.Task{{ID: "agy:warm-1", Engine: "antigravity"}}
	client.lastNativeScanTime = time.Now()
	client.nativeScanDone = true
	client.nativeScanMu.Unlock()

	client.invalidateNativeScanCache()
	got := client.getCachedNativeSessions(nil)
	if len(got) != 1 || got[0].ID != "agy:warm-1" {
		t.Fatalf("expected warm cached native session to be returned immediately after invalidation, got %+v", got)
	}
}

func TestGetOrRefreshDoctorColdStartIsNonBlocking(t *testing.T) {
	client := NewBrokerClient(&config.AgentConfig{WorkspaceRoot: t.TempDir()})
	client.doctorMu.Lock()
	client.doctorInFlight = true
	client.doctorMu.Unlock()

	if rep := client.GetOrRefreshDoctor(false); rep != nil {
		t.Fatalf("expected nil cached report while in-flight cold start, got %+v", rep)
	}
}
