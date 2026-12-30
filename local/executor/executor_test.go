package executor

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/store"
)

func TestNewCodeBuddyFullAccessCommand(t *testing.T) {
	t.Setenv("CODEBUDDY_IS_SANDBOX", "0")
	cmd := newCodeBuddyCommand(false, "-p", "排查问题", "--output-format", "stream-json")

	wantArgs := []string{
		"-y",
		"--permission-mode", "bypassPermissions",
		"--subagent-permission-mode", "bypassPermissions",
		"--tools", "default",
		"-p", "排查问题",
		"--output-format", "stream-json",
	}
	if !slices.Equal(cmd.Args[1:], wantArgs) {
		t.Fatalf("CodeBuddy full access args = %q, want %q", cmd.Args[1:], wantArgs)
	}

	fullAccessEnvCount := 0
	for _, envItem := range cmd.Env {
		if strings.HasPrefix(envItem, "CODEBUDDY_IS_SANDBOX=") {
			fullAccessEnvCount++
			if envItem != "CODEBUDDY_IS_SANDBOX=1" {
				t.Fatalf("CodeBuddy full access env = %q", envItem)
			}
		}
	}
	if fullAccessEnvCount != 1 {
		t.Fatalf("CodeBuddy full access env count = %d, want 1", fullAccessEnvCount)
	}
}

func TestExecutor_BuildExecutionPrompt_MultiTurn(t *testing.T) {
	// 单轮任务：直接透传
	singleTurnTask := &model.Task{
		ID:             "TASK-1",
		RepoName:       "backend-api",
		BranchName:     "fix/msg-recall",
		Title:          "修复消息撤回",
		CurrentPrompt:  "修复消息撤回超过2分钟的问题",
		CurrentVersion: 1,
	}
	p1 := buildExecutionPrompt(singleTurnTask)
	if p1 != "修复消息撤回超过2分钟的问题" {
		t.Fatalf("单轮任务应直接透传 prompt，实际为: %s", p1)
	}

	// 多轮任务：拼装完整历史
	multiTurnTask := &model.Task{
		ID:             "TASK-1",
		RepoName:       "backend-api",
		BranchName:     "fix/msg-recall",
		Title:          "修复消息撤回",
		CurrentPrompt:  "按第二个方案继续",
		CurrentVersion: 2,
		ChatHistory: []model.ChatMessage{
			{
				Role:      "user",
				Content:   "修复消息撤回超过2分钟的问题",
				CreatedAt: time.Now().Add(-5 * time.Minute),
			},
			{
				Role:      "assistant",
				Content:   "已分析完成，有两个方案：\n1. 前端UI拦截\n2. 服务端 protocol 拦截并在 DB 校验",
				CreatedAt: time.Now().Add(-3 * time.Minute),
			},
			{
				Role:      "user",
				Content:   "按第二个方案继续",
				CreatedAt: time.Now(),
			},
		},
	}

	p2 := buildExecutionPrompt(multiTurnTask)

	// 必须包含历史会话方案
	if !strings.Contains(p2, "服务端 protocol 拦截并在 DB 校验") {
		t.Fatalf("多轮 Prompt 未包含助手先前的方案内容:\n%s", p2)
	}

	// 必须包含用户最新指令
	if !strings.Contains(p2, "按第二个方案继续") {
		t.Fatalf("多轮 Prompt 未包含用户最新指令:\n%s", p2)
	}

	// 必须包含目标仓库和分支
	if !strings.Contains(p2, "backend-api") || !strings.Contains(p2, "fix/msg-recall") {
		t.Fatalf("多轮 Prompt 未包含仓库与分支背景:\n%s", p2)
	}

	// 必须包含用户初始诉求与约束 (即使多轮之后也绝不丢失)
	if !strings.Contains(p2, "【用户初始诉求与核心约束 (全程严格遵守)】") {
		t.Fatalf("多轮 Prompt 未包含根约束段落:\n%s", p2)
	}

	// 超长多轮约束保留测试：即使历史很长，初始约束“只排查，不要修改代码”必须全程存在
	longTask := &model.Task{
		ID:             "TASK-LONG",
		RawContent:     "排查登录超时原因，注意：只排查，不要修改代码！",
		Title:          "排查登录超时",
		CurrentPrompt:  "继续查看网关",
		CurrentVersion: 12,
		ChatHistory:    []model.ChatMessage{},
	}
	for i := 1; i <= 15; i++ {
		longTask.ChatHistory = append(longTask.ChatHistory,
			model.ChatMessage{Role: "user", Content: "中间指令", CreatedAt: time.Now()},
			model.ChatMessage{Role: "assistant", Content: "中间回复", CreatedAt: time.Now()},
		)
	}
	pLong := buildExecutionPrompt(longTask)
	if !strings.Contains(pLong, "只排查，不要修改代码！") {
		t.Fatalf("长多轮会话丢失了初始核心约束:\n%s", pLong)
	}
}

func TestBuildExecutionPromptNativeRuntimeAndAttachments(t *testing.T) {
	task := &model.Task{
		ID: "antigravity:fixture", IsExternalMirror: true, CurrentPrompt: "检查截图里的报错",
		Env: "prod", Model: "gemini-3-pro", ReasoningEffort: "high",
		Attachments: []model.TaskAttachment{{Name: "error.png", Path: ".agent_task_assets/error.png"}},
	}
	prompt := buildExecutionPrompt(task)
	for _, hidden := range []string{"env=prod", "model=gemini-3-pro", "effort=high", "执行配置"} {
		if strings.Contains(prompt, hidden) {
			t.Fatalf("native execution prompt should not expose runtime config %q:\n%s", hidden, prompt)
		}
	}
	for _, want := range []string{"error.png", ".agent_task_assets/error.png"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("native execution prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestMapAntigravityModelSeparatesEffort(t *testing.T) {
	if got := mapAntigravityModel("gemini-4-hydrogen", "xhigh"); got != "gemini-4-hydrogen-xhigh" {
		t.Fatalf("unexpected Antigravity CLI model: %q", got)
	}
	if got := mapAntigravityModel("gemini-4-hydrogen", "high"); got != "gemini-4-hydrogen-high" {
		t.Fatalf("unexpected Antigravity CLI model: %q", got)
	}
	if got := mapAntigravityModel("gemini-4-neon", "xhigh"); got != "gemini-4-neon-xhigh" {
		t.Fatalf("unexpected dynamic neon model: %q", got)
	}
	if got := mapAntigravityModel("claude-opus-5-5", "high"); got != "claude-opus-5-5-high" {
		t.Fatalf("dynamic claude model should not remap to legacy 4.6: %q", got)
	}
	if got := mapAntigravityModel("gemini-pro-orchestrator-neon", "high"); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("orchestrator should pass through without effort suffix: %q", got)
	}
	if got := mapAntigravityModel("gemini-3.8-flash", "high"); got != "gemini-3.8-flash-high" {
		t.Fatalf("unexpected Antigravity CLI model: %q", got)
	}
	if got := mapAntigravityModel("gemini-3.8-flash-high", ""); got != "gemini-3.8-flash-high" {
		t.Fatalf("legacy Antigravity model should remain CLI-compatible: %q", got)
	}
	if got := mapCodexModel("gpt-6-luna"); got != "gpt-6-luna" {
		t.Fatalf("dynamic codex model should pass through verbatim, got: %q", got)
	}
}

func TestCollectExecutionDiffForManagedNativeSession(t *testing.T) {
	repo := t.TempDir()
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
	base := runGit("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("package main\n\nfunc fixed() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	managed := &model.Task{IsExternalMirror: true, RepoPath: repo, BaseCommitSHA: base}
	if diff := collectExecutionDiff(managed, repo); !strings.Contains(diff, "func fixed()") {
		t.Fatalf("managed native diff missing change: %q", diff)
	}
	unmanaged := &model.Task{IsExternalMirror: true, RepoPath: repo}
	if diff := collectExecutionDiff(unmanaged, repo); diff != "" {
		t.Fatalf("unmanaged native session leaked repository diff: %q", diff)
	}
	ordinary := &model.Task{RepoPath: repo}
	if diff := collectExecutionDiff(ordinary, repo); !strings.Contains(diff, "func fixed()") {
		t.Fatalf("ordinary root-workspace diff missing change: %q", diff)
	}
}

func TestBuildChatMessageFromCodexTurn(t *testing.T) {
	now := time.Now()
	turn := codexclient.NativeTurn{
		ID:        "turn-1",
		Status:    "completed",
		StartedAt: now.Unix(),
		Items: []codexclient.NativeItem{
			{ID: "u1", Type: "userMessage", Content: []codexclient.NativeInput{{Type: "text", Text: "hello"}}},
			{ID: "r1", Type: "reasoning", Summary: []string{"thinking step"}},
			{ID: "c1", Type: "commandExecution", Command: "git status", AggregatedOutput: "clean", Status: "completed"},
			{ID: "a1", Type: "agentMessage", Text: "all good"},
		},
	}
	msg := buildChatMessageFromCodexTurn("exec-1", now, turn)
	if msg.ID != "exec-1" || msg.ExecutionID != "exec-1" || msg.Status != "completed" || msg.Content != "all good" {
		t.Fatalf("unexpected built message: %#v", msg)
	}
	if len(msg.Parts) != 3 || msg.Parts[0].Kind != "log" || msg.Parts[1].Kind != "tool" || msg.Parts[2].Kind != "text" {
		t.Fatalf("unexpected message parts: %#v", msg.Parts)
	}
}

func TestTryExecuteCodexOnSharedHostFlow(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	sockDir, err := os.MkdirTemp("/tmp", "gov-exec-uds-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "app.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	failTurnStart := false
	deletedThread := ""
	startedTurn := false
	namedThread := ""
	upgrader := websocket.Upgrader{}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params map[string]any  `json:"params"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			var result any = map[string]any{}
			switch req.Method {
			case "initialized":
				continue
			case "thread/start":
				result = map[string]any{"thread": map[string]any{"id": "th-shared-1", "cwd": tempHome}}
			case "thread/name/set":
				mu.Lock()
				namedThread, _ = req.Params["name"].(string)
				mu.Unlock()
			case "thread/read":
				mu.Lock()
				st := "idle"
				if !startedTurn {
					st = "idle"
				}
				mu.Unlock()
				result = map[string]any{"thread": map[string]any{"id": req.Params["threadId"], "status": map[string]string{"type": st}}}
			case "turn/start":
				mu.Lock()
				shouldFail := failTurnStart
				if !shouldFail {
					startedTurn = true
				}
				mu.Unlock()
				if shouldFail {
					_ = conn.WriteJSON(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": "boom"}})
					continue
				}
			case "thread/turns/list":
				result = map[string]any{"data": []codexclient.NativeTurn{{
					ID:     "turn-shared-1",
					Status: "completed",
					Items:  []codexclient.NativeItem{{ID: "a1", Type: "agentMessage", Text: "done via shared host"}},
				}}}
			case "thread/delete":
				mu.Lock()
				deletedThread, _ = req.Params["threadId"].(string)
				mu.Unlock()
			}
			if err := conn.WriteJSON(map[string]any{"id": req.ID, "result": result}); err != nil {
				return
			}
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })
	t.Setenv("CODEX_APP_SERVER_SOCKET", socket)

	testStore := store.NewLocalStore(filepath.Join(tempHome, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)
	task := &model.Task{
		ID: "TASK-SHARED-1", Title: "新 Codex 会话", Engine: "codex",
		Status: model.StatusRunning, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := testStore.SaveTask(task); err != nil {
		t.Fatal(err)
	}

	mgr := &ExecutorManager{
		processes:        make(map[string]*ProcessInstance),
		pendingRunners:   make(map[string]func() error),
		codexThreadTasks: make(map[string]string),
	}
	handled, err := mgr.tryExecuteCodexOnSharedHost(task, "hello", tempHome, "gpt-6.2-astra", ApprovalModeAuto)
	if !handled || err != nil {
		t.Fatalf("tryExecuteCodexOnSharedHost = (%v, %v), want (true, nil)", handled, err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, gErr := testStore.GetTask(task.ID)
		if gErr == nil && got.Status == model.StatusFinished {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got, gErr := testStore.GetTask(task.ID)
	if gErr != nil {
		t.Fatal(gErr)
	}
	if got.NativeSessionID != "th-shared-1" || got.Status != model.StatusFinished {
		t.Fatalf("unexpected finished task: %#v", got)
	}
	if len(got.ChatHistory) == 0 || got.ChatHistory[len(got.ChatHistory)-1].Content != "done via shared host" {
		t.Fatalf("unexpected chat history: %#v", got.ChatHistory)
	}
	mu.Lock()
	if namedThread != "新 Codex 会话" {
		mu.Unlock()
		t.Fatalf("namedThread = %q, want title", namedThread)
	}
	failTurnStart = true
	mu.Unlock()

	fallbackTask := &model.Task{ID: "TASK-SHARED-FALLBACK", Title: "fallback", Engine: "codex"}
	handled2, err2 := mgr.tryExecuteCodexOnSharedHost(fallbackTask, "hello", tempHome, "", ApprovalModeAuto)
	if handled2 || err2 != nil {
		t.Fatalf("expected fallback (false, nil), got (%v, %v)", handled2, err2)
	}
	mu.Lock()
	defer mu.Unlock()
	if deletedThread != "th-shared-1" {
		t.Fatalf("expected failed pre-allocated thread to be deleted, got %q", deletedThread)
	}
}

func TestNormalizeAndResolveEngine(t *testing.T) {
	cases := []struct {
		taskID string
		engine string
		want   string
	}{
		{"TASK-1", "", "antigravity"},
		{"TASK-2", "agy", "antigravity"},
		{"TASK-3", "gemini", "antigravity"},
		{"TASK-4", "cbc", "codebuddy"},
		{"TASK-5", "cb", "codebuddy"},
		{"TASK-6", "ds", "deepseek"},
		{"codex:th-1", "", "codex"},
		{"ds:session-1", "", "deepseek"},
		{"cb:abc", "", "codebuddy"},
	}
	for _, tc := range cases {
		if got := model.ResolveEngine(tc.taskID, tc.engine); got != tc.want {
			t.Fatalf("ResolveEngine(%q, %q) = %q, want %q", tc.taskID, tc.engine, got, tc.want)
		}
	}
	if got := model.NormalizeEngine(""); got != "" {
		t.Fatalf("NormalizeEngine(\"\") = %q, want empty string", got)
	}
}

func TestStreamTranscriptDeepSeek(t *testing.T) {
	tr := newStreamTranscript("exec-dsh-1", time.Now())
	var capturedEng, capturedSID string
	tr.onSessionID = func(eng, sid string) {
		capturedEng = eng
		capturedSID = sid
	}

	now := time.Now()
	lines := []string{
		`{"type":"session","sessionId":"session-dsh-999","cwd":"/tmp/demo"}`,
		`{"type":"status","phase":"turn_start","turn":1}`,
		`{"type":"thinking","text":"先检查目录"}`,
		`{"type":"tool_call","callId":"call-1","tool":"read_file","input":{"path":"main.go"}}`,
		`{"type":"tool_result","callId":"call-1","status":"completed","result":"package main"}`,
		`{"type":"text","text":"已完成检查。"}`,
		`{"type":"final","sessionId":"session-dsh-999","reason":{"kind":"completed"},"text":"已完成检查。"}`,
	}
	for _, line := range lines {
		tr.consume(line, now)
	}

	if capturedEng != "deepseek" || capturedSID != "session-dsh-999" {
		t.Fatalf("onSessionID = (%q, %q), want (\"deepseek\", \"session-dsh-999\")", capturedEng, capturedSID)
	}
	msg := tr.snapshot()
	if msg.Content != "已完成检查。" {
		t.Fatalf("msg.Content = %q, want %q", msg.Content, "已完成检查。")
	}
	if len(msg.Parts) != 3 {
		t.Fatalf("expected 3 parts (thinking, tool, text), got %d: %#v", len(msg.Parts), msg.Parts)
	}
	if msg.Parts[0].Kind != "log" || msg.Parts[1].Kind != "tool" || msg.Parts[1].Name != "read_file" || msg.Parts[1].Status != "completed" || msg.Parts[2].Kind != "text" {
		t.Fatalf("unexpected parts: %#v", msg.Parts)
	}
}

func TestBuildCodexExecArgsIncludesModelAndEffortOnResume(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	resumeArgs := buildCodexExecArgs(&model.Task{
		NativeSessionID: "01a21877-a218-7be0-99f8-eaeac0057a99",
		ReasoningEffort: "high",
	}, "gpt-6.2-sol", "继续排查", false, false)
	wantResume := []string{
		"exec", "resume", "01a21877-a218-7be0-99f8-eaeac0057a99", "--json",
		"-m", "gpt-6.2-sol",
		"-c", `model_reasoning_effort="high"`,
		"--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check", "继续排查",
	}
	if !slices.Equal(resumeArgs, wantResume) {
		t.Fatalf("resume args = %q, want %q", resumeArgs, wantResume)
	}

	roResumeArgs := buildCodexExecArgs(&model.Task{
		NativeSessionID: "01a21877-a218-7be0-99f8-eaeac0057a99",
		ReasoningEffort: "high",
	}, "gpt-6.2-sol", "只读续聊", false, true)
	wantROResume := []string{
		"exec", "--sandbox", "read-only", "resume", "01a21877-a218-7be0-99f8-eaeac0057a99", "--json",
		"-m", "gpt-6.2-sol",
		"-c", `model_reasoning_effort="high"`,
		"--skip-git-repo-check", "只读续聊",
	}
	if !slices.Equal(roResumeArgs, wantROResume) {
		t.Fatalf("read-only resume args = %q, want %q", roResumeArgs, wantROResume)
	}

	newArgs := buildCodexExecArgs(&model.Task{
		RepoName:        "backend-api",
		ReasoningEffort: "xhigh",
	}, "gpt-6.2-astra", "分析问题", false, false)
	wantNew := []string{
		"exec", "--json",
		"-m", "gpt-6.2-astra",
		"-c", `model_reasoning_effort="xhigh"`,
		"--sandbox", "workspace-write", "分析问题",
	}
	if !slices.Equal(newArgs, wantNew) {
		t.Fatalf("new exec args = %q, want %q", newArgs, wantNew)
	}

	roArgs := buildCodexExecArgs(&model.Task{
		RepoName: "backend-api",
	}, "gpt-6.2-astra", "只读检查", false, true)
	wantRO := []string{
		"exec", "--json",
		"-m", "gpt-6.2-astra",
		"--sandbox", "read-only", "只读检查",
	}
	if !slices.Equal(roArgs, wantRO) {
		t.Fatalf("read-only exec args = %q, want %q", roArgs, wantRO)
	}
}

func TestStreamTranscriptExternalEngineSessionID(t *testing.T) {
	tr := newStreamTranscriptWithEngine("exec-ext-1", "gemini-app", time.Now())
	var capturedEng, capturedSID string
	tr.onSessionID = func(eng, sid string) {
		capturedEng = eng
		capturedSID = sid
	}

	now := time.Now()
	tr.consume(`{"type":"system","subtype":"init","session_id":"conv-42"}`, now)
	tr.consume(`{"type":"text","text":"外部引擎已完成分析。"}`, now)
	tr.consume(`{"type":"result","result":"外部引擎已完成分析。"}`, now)

	if capturedEng != "gemini-app" || capturedSID != "conv-42" {
		t.Fatalf("onSessionID = (%q, %q), want (\"gemini-app\", \"conv-42\")", capturedEng, capturedSID)
	}
	if got := tr.snapshot().Content; got != "外部引擎已完成分析。" {
		t.Fatalf("snapshot.Content = %q, want %q", got, "外部引擎已完成分析。")
	}
}

func TestStartNativeContinuationBypassesApprovalGateInAskMode(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)

	airhelmDir := filepath.Join(tempHome, ".airhelm")
	if err := os.MkdirAll(airhelmDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(airhelmDir, "config.yaml"), []byte("approval_mode: ask\n"), 0600); err != nil {
		t.Fatal(err)
	}

	workDir := filepath.Join(tempHome, "repo")
	if err := os.MkdirAll(workDir, 0755); err != nil {
		t.Fatal(err)
	}

	fakeBin := filepath.Join(tempHome, "fake-agy.sh")
	argsLog := filepath.Join(tempHome, "invoked.txt")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"" + argsLog + "\"\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTIGRAVITY_BIN", fakeBin)

	testStore := store.NewLocalStore(filepath.Join(tempHome, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)

	task := &model.Task{
		ID:               "agy:sess-ask-1",
		Engine:           "antigravity",
		NativeSessionID:  "sess-ask-1",
		IsExternalMirror: true,
		RepoPath:         workDir,
		RepoName:         "repo",
		CurrentPrompt:    "继续排查",
		Status:           model.StatusFinished,
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}
	if err := testStore.SaveTask(task); err != nil {
		t.Fatal(err)
	}

	mgr := &ExecutorManager{
		processes:      make(map[string]*ProcessInstance),
		pendingRunners: make(map[string]func() error),
		pendingMeta:    make(map[string]slotMeta),
	}
	if err := mgr.StartNativeContinuation(task); err != nil {
		t.Fatalf("StartNativeContinuation error = %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(argsLog); err == nil {
			got, gErr := testStore.GetTask(task.ID)
			if gErr == nil && got.Status != model.StatusRunning {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}

	invokedBytes, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("expected fake agy CLI to be invoked, got read error: %v", err)
	}
	if !strings.Contains(string(invokedBytes), "--conversation sess-ask-1") {
		t.Fatalf("unexpected invoked args: %q", string(invokedBytes))
	}

	got, err := testStore.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status == model.StatusWaitingApproval || got.PendingApproval != nil {
		t.Fatalf("native continuation entered approval gate: status=%s pending=%+v", got.Status, got.PendingApproval)
	}
}

func TestResolveWorkspacePathAndPrepareDirFallbackToSessionDir(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("AIRHELM_DIR", filepath.Join(tempHome, ".airhelm"))

	missingRoot := filepath.Join(tempHome, "workspace")
	cfg := &config.AgentConfig{WorkspaceRoot: missingRoot}

	// 1. 未绑定仓库的任务（如 Room Agent/纯聊天）应直接落到自动创建的独立会话目录，不依赖 ~/workspace
	unboundTask := &model.Task{ID: "room-unbound-1", RepoName: ""}
	gotUnbound := resolveWorkspacePath(unboundTask, cfg)
	wantUnbound := paths.TaskSessionDir(unboundTask.ID)
	if gotUnbound != wantUnbound {
		t.Fatalf("resolveWorkspacePath(unbound) = %q, want %q", gotUnbound, wantUnbound)
	}
	if !isExistingDir(gotUnbound) {
		t.Fatalf("expected session dir %q to exist", gotUnbound)
	}

	// 2. 绑定了不存在的仓库且 workspace_root 也不存在时，同样安全回退到独立会话目录
	missingRepoTask := &model.Task{ID: "missing-repo-1", RepoName: "ghost-repo"}
	gotMissing := resolveWorkspacePath(missingRepoTask, cfg)
	wantMissing := paths.TaskSessionDir(missingRepoTask.ID)
	if gotMissing != wantMissing || !isExistingDir(gotMissing) {
		t.Fatalf("resolveWorkspacePath(missing repo) = %q, want existing %q", gotMissing, wantMissing)
	}

	// 3. 绑定了已存在仓库时，优先定位真实仓库根目录
	realRepo := filepath.Join(tempHome, "projects", "demo")
	if err := os.MkdirAll(realRepo, 0755); err != nil {
		t.Fatal(err)
	}
	cfgWithRepo := &config.AgentConfig{
		WorkspaceRoot: missingRoot,
		Repos:         map[string]config.RepoConfig{"demo": {Path: realRepo}},
	}
	boundTask := &model.Task{ID: "bound-1", RepoName: "demo"}
	if gotBound := resolveWorkspacePath(boundTask, cfgWithRepo); gotBound != realRepo {
		t.Fatalf("resolveWorkspacePath(bound) = %q, want %q", gotBound, realRepo)
	}

	// 4. prepareChildCommandEnvAndDir 遇到已失效的 RepoPath 时应兜底回退到独立会话目录
	staleTask := &model.Task{ID: "stale-dir-1", RepoPath: filepath.Join(tempHome, "deleted-dir")}
	_, dir, cleanup := prepareChildCommandEnvAndDir(os.Environ(), staleTask, false, nil)
	defer cleanup()
	wantStale := paths.TaskSessionDir(staleTask.ID)
	if dir != wantStale || !isExistingDir(dir) {
		t.Fatalf("prepareChildCommandEnvAndDir(stale) dir = %q, want existing %q", dir, wantStale)
	}
}

func TestAntigravityRoomReadOnlySkipsPlanMode(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("HOME", tempHome)
	t.Setenv("AIRHELM_DIR", filepath.Join(tempHome, ".airhelm"))

	workDir := filepath.Join(tempHome, "repo")
	if err := os.MkdirAll(workDir, 0755); err != nil {
		t.Fatal(err)
	}

	fakeBin := filepath.Join(tempHome, "fake-agy.sh")
	argsLog := filepath.Join(tempHome, "args.txt")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"" + argsLog + "\"\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"ok\"}'\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTIGRAVITY_BIN", fakeBin)

	testStore := store.NewLocalStore(filepath.Join(tempHome, "tasks.json"))
	store.SetDefaultStoreForTest(testStore)

	runAndReadArgs := func(task *model.Task) string {
		t.Helper()
		_ = os.Remove(argsLog)
		if err := testStore.SaveTask(task); err != nil {
			t.Fatal(err)
		}
		mgr := &ExecutorManager{
			processes:      make(map[string]*ProcessInstance),
			pendingRunners: make(map[string]func() error),
			pendingMeta:    make(map[string]slotMeta),
		}
		if err := mgr.StartExecution(task, false); err != nil {
			t.Fatalf("StartExecution(%s) error = %v", task.ID, err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(argsLog); err == nil {
				got, gErr := testStore.GetTask(task.ID)
				if gErr == nil && got.Status != model.StatusRunning {
					break
				}
			}
			time.Sleep(30 * time.Millisecond)
		}
		b, err := os.ReadFile(argsLog)
		if err != nil {
			t.Fatalf("expected fake agy CLI invoked for %s: %v", task.ID, err)
		}
		return string(b)
	}

	roomArgs := runAndReadArgs(&model.Task{
		ID:              "TASK-ROOM-AGY",
		RoomID:          "room-123",
		Engine:          "antigravity",
		Model:           "gemini-4-hydrogen",
		ReasoningEffort: "low",
		ApprovalMode:    ApprovalModeReadOnly,
		RepoPath:        workDir,
		CurrentPrompt:   "报数",
		Status:          model.StatusRunning,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	})
	if strings.Contains(roomArgs, "--mode plan") {
		t.Fatalf("room read-only antigravity task should skip --mode plan, got: %q", roomArgs)
	}
	if !strings.Contains(roomArgs, "--model gemini-4-hydrogen-low") {
		t.Fatalf("expected low effort model suffix for room task, got: %q", roomArgs)
	}

	soloArgs := runAndReadArgs(&model.Task{
		ID:            "TASK-SOLO-AGY",
		Engine:        "antigravity",
		Model:         "gemini-4-hydrogen",
		ApprovalMode:  ApprovalModeReadOnly,
		RepoPath:      workDir,
		CurrentPrompt: "只读分析",
		Status:        model.StatusRunning,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	})
	if !strings.Contains(soloArgs, "--mode plan") {
		t.Fatalf("non-room read-only antigravity task should keep --mode plan, got: %q", soloArgs)
	}
}
