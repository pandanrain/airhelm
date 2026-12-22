package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/model"
)

func TestMergeMissingAntigravitySessionsPreservesHubProjection(t *testing.T) {
	hubTask := &model.Task{
		ID:              "agy:shared",
		NativeSessionID: "shared",
		Title:           "Hub title",
		Status:          model.StatusRunning,
	}
	sqliteDuplicate := &model.Task{
		ID:              "agy:shared",
		NativeSessionID: "shared",
		Title:           "SQLite title",
		Status:          model.StatusFinished,
	}
	sqliteHistory := &model.Task{
		ID:              "agy:history",
		NativeSessionID: "history",
		Title:           "Historical session",
		Status:          model.StatusFinished,
	}

	seen := map[string]*model.Task{"shared": hubTask}
	mergeMissingAntigravitySessions(seen, []*model.Task{sqliteDuplicate, sqliteHistory, nil})

	if len(seen) != 2 {
		t.Fatalf("merged session count = %d, want 2", len(seen))
	}
	if seen["shared"] != hubTask {
		t.Fatalf("duplicate session should retain the Hub projection")
	}
	if seen["history"] != sqliteHistory {
		t.Fatalf("SQLite-only historical session was not merged")
	}
}

func TestBuildAntigravitySQLiteQueryUsesRecentWindow(t *testing.T) {
	cutoff := time.Date(2026, 11, 18, 8, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	query := buildAntigravitySQLiteQuery(cutoff)

	if !strings.Contains(query, "last_modified_time >= '2026-11-18 00:30:00+00:00'") {
		t.Fatalf("query does not contain the UTC cutoff: %s", query)
	}
	if strings.Contains(query, "LIMIT 100") {
		t.Fatalf("recent-window query should not truncate sessions globally: %s", query)
	}
}

func TestInspectNativeSessionCurrent(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	sid := "11111111-2222-3333-4444-555555555555"
	logDir := filepath.Join(tmpHome, ".gemini", "antigravity", "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-01T08:00:00Z","content":"Analyze failing test"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T08:00:05Z","content":"Identified root cause."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(lines), 0644); err != nil {
		t.Fatal(err)
	}

	origFetch := fetchAntigravityHubTrajectory
	defer func() { fetchAntigravityHubTrajectory = origFetch }()
	fetchAntigravityHubTrajectory = func(string) (*hubclient.CascadeTrajectoryResponse, error) {
		return nil, os.ErrNotExist
	}

	history, status, _, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if len(history) != 2 || status == "" {
		t.Fatalf("unexpected history=%d status=%q", len(history), status)
	}
}

func TestScanNativeSessions(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	// Seed a Claude Code native session in temp HOME to test clean-runner discovery without host files
	claudeDir := filepath.Join(tmpHome, ".claude", "projects", "-tmp-demo")
	if err := os.MkdirAll(claudeDir, 0755); err != nil {
		t.Fatal(err)
	}
	sid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	now := time.Now().UTC().Format(time.RFC3339)
	claudeLines := strings.Join([]string{
		`{"type":"user","cwd":"/tmp/demo","timestamp":"` + now + `","message":{"role":"user","content":"Check unit tests"}}`,
		`{"type":"assistant","timestamp":"` + now + `","message":{"role":"assistant","content":[{"type":"text","text":"All tests pass."}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, sid+".jsonl"), []byte(claudeLines), 0644); err != nil {
		t.Fatal(err)
	}

	tasks := ScanNativeSessions(10)
	if len(tasks) != 1 || tasks[0].ID != "claude:"+sid {
		t.Fatalf("unexpected ScanNativeSessions result: %#v", tasks)
	}

	history, _, _, err := InspectNativeSession("claude", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession(claude) failed: %v", err)
	}
	if len(history) != 2 || history[0].Role != "user" || history[1].Role != "assistant" {
		t.Fatalf("unexpected claude history: %#v", history)
	}
}

func TestReadCodexTranscript(t *testing.T) {
	home, _ := os.UserHomeDir()
	sid := "01a1f8fe-2c59-71a1-bd68-9246cced9a85"
	rolloutFile := findCodexRolloutFile(home, sid)
	if rolloutFile == "" {
		t.Skip("未找到 codex 测试会话文件")
	}
	history, _, _ := inspectCodexSession(rolloutFile)
	t.Logf("成功读取 Codex 01a1f8f4 历史轮次数: %d", len(history))
	for idx, m := range history {
		preview := string([]rune(m.Content)[:min(30, len([]rune(m.Content)))])
		t.Logf("  [%d] %s: %s (parts: %d)", idx, m.Role, preview, len(m.Parts))
	}

	hist2, st2, stage2, err2 := InspectNativeSession("codex", sid)
	t.Logf("InspectNativeSession -> err: %v, status: %s, stage: %s, count: %d", err2, st2, stage2, len(hist2))
}

func TestParseRepoFromWorkspaceURIs(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		wantRepoName string
		wantRepoPath string
	}{
		{
			name:         "valid backend-api uri",
			raw:          `["file:///tmp/workspace/backend-api"]`,
			wantRepoName: "backend-api",
			wantRepoPath: "/tmp/workspace/backend-api",
		},
		{
			name:         "valid web-app uri",
			raw:          `["file:///tmp/workspace/web-app"]`,
			wantRepoName: "web-app",
			wantRepoPath: "/tmp/workspace/web-app",
		},
		{
			name:         "empty uri",
			raw:          ``,
			wantRepoName: "",
			wantRepoPath: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repoName, repoPath := parseRepoFromWorkspaceURIs(tc.raw)
			if repoName != tc.wantRepoName {
				t.Errorf("repoName = %q, want %q", repoName, tc.wantRepoName)
			}
			if repoPath != tc.wantRepoPath {
				t.Errorf("repoPath = %q, want %q", repoPath, tc.wantRepoPath)
			}
		})
	}
}

func TestResolveRepoFromPath(t *testing.T) {
	home, _ := os.UserHomeDir()
	tests := []struct {
		name         string
		path         string
		wantRepoName string
	}{
		{
			name:         "direct backend-api workspace",
			path:         home + "/workspace/backend-api",
			wantRepoName: "backend-api",
		},
		{
			name:         "direct web-app workspace",
			path:         home + "/workspace/web-app",
			wantRepoName: "web-app",
		},
		{
			name:         "empty path",
			path:         "",
			wantRepoName: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repoName, _ := resolveRepoFromPath(tc.path)
			if repoName != tc.wantRepoName {
				t.Errorf("resolveRepoFromPath(%s) = %q, want %q", tc.path, repoName, tc.wantRepoName)
			}
		})
	}
}

func TestInspectCodexSession_RealFile(t *testing.T) {
	samplePath := filepath.Join(t.TempDir(), "rollout-sample.jsonl")
	if _, err := os.Stat(samplePath); err != nil {
		t.Skip("本地文件不存在，跳过")
	}

	history, status, stage := inspectCodexSession(samplePath)
	t.Logf("解析出消息总数: %d, status=%s, stage=%s", len(history), status, stage)
	if len(history) == 0 {
		t.Fatalf("解析失败，history 不能为空")
	}

	var hasUserMsg bool
	for idx, msg := range history {
		t.Logf("  [%d] Role=%s, ContentLen=%d, PartsCount=%d, ContentPreview=%s", idx, msg.Role, len(msg.Content), len(msg.Parts), msg.Content)
		if msg.Role == "user" {
			hasUserMsg = true
		}
	}

	if !hasUserMsg {
		t.Fatalf("解析结果中必须包含用户消息 (User prompt)")
	}
}

func TestDeepSeekScanAndInspect(t *testing.T) {
	tasks := scanDeepSeekSessions(time.Now().Add(-90 * 24 * time.Hour))
	t.Logf("成功扫描到 %d 个 DeepSeek Harness 会话", len(tasks))
	if len(tasks) == 0 {
		t.Skip("未找到 DeepSeek 测试会话")
	}

	for _, task := range tasks {
		t.Logf(" - [%s] Title=%s | Repo=%s | UpdatedAt=%s", task.ID, task.Title, task.RepoName, task.UpdatedAt.Format("2006-01-02 15:04:05"))
	}

	// 选取第一个测试 InspectNativeSession
	targetID := tasks[0].NativeSessionID
	history, status, stage, err := InspectNativeSession("deepseek", targetID)
	if err != nil {
		t.Fatalf("InspectNativeSession deepseek 失败: %v", err)
	}
	t.Logf("InspectNativeSession 成功: 会话 %s, 消息数 %d, status=%s, stage=%s", targetID, len(history), status, stage)
	for i, m := range history {
		prev := m.Content
		if len([]rune(prev)) > 40 {
			prev = string([]rune(prev)[:40]) + "..."
		}
		t.Logf("   [%d] %s: %s", i, m.Role, prev)
	}
}

func TestCodeBuddyScanAndInspect(t *testing.T) {
	home, _ := os.UserHomeDir()
	tasks := scanCodeBuddySessions(home, time.Now().Add(-90*24*time.Hour))
	t.Logf("成功扫描到 %d 个 CodeBuddy 会话", len(tasks))
	if len(tasks) == 0 {
		t.Skip("未找到 CodeBuddy 测试会话")
	}

	for _, task := range tasks {
		t.Logf(" - [%s] Title=%s | Repo=%s | Model=%s | UpdatedAt=%s", task.ID, task.Title, task.RepoName, task.Model, task.UpdatedAt.Format("2006-01-02 15:04:05"))
	}

	// 选取第一个测试 InspectNativeSession
	targetID := tasks[0].NativeSessionID
	history, status, stage, err := InspectNativeSession("codebuddy", targetID)
	if err != nil {
		t.Fatalf("InspectNativeSession codebuddy 失败: %v", err)
	}
	t.Logf("InspectNativeSession 成功: 会话 %s, 消息数 %d, status=%s, stage=%s", targetID, len(history), status, stage)
	for i, m := range history {
		prev := m.Content
		if len([]rune(prev)) > 40 {
			prev = string([]rune(prev)[:40]) + "..."
		}
		t.Logf("   [%d] %s: %s (parts: %d)", i, m.Role, prev, len(m.Parts))
	}
}

func TestResolveRepoFromPathSkipsProtectedDirs(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir")
	}
	for _, p := range []string{
		home,
		home + "/Downloads",
		home + "/Downloads/subdir",
		home + "/Documents/local",
		home + "/Desktop/scratch",
	} {
		if repoName, repoPath := resolveRepoFromPath(p); repoName != "" || repoPath != "" {
			t.Fatalf("resolveRepoFromPath(%q) = (%q, %q), want empty", p, repoName, repoPath)
		}
		if isWorktreeDir(p) {
			t.Fatalf("isWorktreeDir(%q) = true, want false", p)
		}
	}
}

func TestInspectAntigravityInlineAttachmentExtraction(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	assetDir := tmpHome + "/www/workspace/airhelm/.agent_task_assets"
	if err := os.MkdirAll(assetDir, 0755); err != nil {
		t.Fatal(err)
	}
	imgPath := assetDir + "/IMG_4318.png"
	if err := os.WriteFile(imgPath, []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}

	sid := "11111111-2222-3333-4444-555555555555"
	logDir := tmpHome + "/.gemini/antigravity/brain/" + sid + "/.system_generated/logs"
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	line := `{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-25T04:17:41Z","content":"<USER_REQUEST>\n啥情况，图片又不渲染了？\n\n[附件文件: IMG_4318.png, 位于本地工作区: ` + imgPath + `]\n</USER_REQUEST>"}` + "\n"
	if err := os.WriteFile(logDir+"/transcript.jsonl", []byte(line), 0644); err != nil {
		t.Fatal(err)
	}

	history, _, _, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("expected 1 message, got %d", len(history))
	}
	if history[0].Content != "啥情况，图片又不渲染了？" {
		t.Fatalf("unexpected cleaned content: %q", history[0].Content)
	}
	if len(history[0].Attachments) != 1 || history[0].Attachments[0].Name != "IMG_4318.png" || history[0].Attachments[0].Path != imgPath {
		t.Fatalf("unexpected attachments: %#v", history[0].Attachments)
	}
}

func TestInspectNativeSessionReconcilesRecalledMessageFromHub(t *testing.T) {
	tmpHome := t.TempDir()
	origHome := os.Getenv("HOME")
	t.Setenv("HOME", tmpHome)
	defer func() { _ = os.Setenv("HOME", origHome) }()

	sid := "22222222-3333-4444-5555-666666666666"
	logDir := tmpHome + "/.gemini/antigravity/brain/" + sid + "/.system_generated/logs"
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	// transcript.jsonl 仍残留用户在 IDE 撤回的消息，且为 USER_INPUT 末尾
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-30T03:50:00Z","content":"第一条消息"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-30T03:50:05Z","content":"已处理第一条"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-30T03:54:00Z","content":"这条在IDE里被撤回的消息"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(logDir+"/transcript.jsonl", []byte(lines), 0644); err != nil {
		t.Fatal(err)
	}

	origFetch := fetchAntigravityHubTrajectory
	defer func() { fetchAntigravityHubTrajectory = origFetch }()

	fetchAntigravityHubTrajectory = func(cascadeID string) (*hubclient.CascadeTrajectoryResponse, error) {
		if cascadeID != sid {
			t.Fatalf("unexpected cascadeID: %s", cascadeID)
		}
		return &hubclient.CascadeTrajectoryResponse{
			Status: "CASCADE_RUN_STATUS_IDLE",
			Trajectory: hubclient.CascadeTrajectory{
				CascadeID: sid,
				Steps: []hubclient.CascadeStep{
					{
						Type:     "CORTEX_STEP_TYPE_USER_INPUT",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-11-30T03:50:00Z"},
						UserInput: &hubclient.CascadeUserInput{
							Items: []hubclient.CascadeUserInputItem{{Text: "第一条消息"}},
						},
					},
					{
						Type:     "CORTEX_STEP_TYPE_PLANNER_RESPONSE",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-11-30T03:50:05Z"},
						PlannerResponse: &hubclient.CascadePlannerResponse{
							ModifiedResponse: "已处理第一条",
						},
					},
				},
			},
		}, nil
	}

	history, status, stage, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if status != model.StatusFinished {
		t.Fatalf("expected StatusFinished after recall, got %s (stage=%q)", status, stage)
	}
	if stage != "" {
		t.Fatalf("expected empty stage, got %q", stage)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 messages after recalled prompt removed, got %d: %#v", len(history), history)
	}
	if history[0].Content != "第一条消息" || history[1].Content != "已处理第一条" {
		t.Fatalf("unexpected chat history after reconciliation: %#v", history)
	}
}

func TestInspectNativeSessionHubRunningAndAllRecalledEmpty(t *testing.T) {
	tmpHome := t.TempDir()
	origHome := os.Getenv("HOME")
	t.Setenv("HOME", tmpHome)
	defer func() { _ = os.Setenv("HOME", origHome) }()

	sid := "33333333-4444-5555-6666-777777777777"
	logDir := tmpHome + "/.gemini/antigravity/brain/" + sid + "/.system_generated/logs"
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logDir+"/transcript.jsonl", []byte(`{"step_index":0,"type":"USER_INPUT","created_at":"2026-11-30T03:54:00Z","content":"已撤回的首条消息"}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	origFetch := fetchAntigravityHubTrajectory
	defer func() { fetchAntigravityHubTrajectory = origFetch }()

	// Case 1: 首条消息也被撤回，Hub 返回空 steps + CASCADE_RUN_STATUS_IDLE
	fetchAntigravityHubTrajectory = func(cascadeID string) (*hubclient.CascadeTrajectoryResponse, error) {
		return &hubclient.CascadeTrajectoryResponse{
			Status: "CASCADE_RUN_STATUS_IDLE",
			Trajectory: hubclient.CascadeTrajectory{
				CascadeID: sid,
				Steps:     nil,
			},
		}, nil
	}
	history, status, stage, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if len(history) != 0 || status != model.StatusFinished || stage != "" {
		t.Fatalf("expected empty finished history when all steps recalled, got len=%d status=%s stage=%q", len(history), status, stage)
	}

	// Case 2: Hub 正在执行工具，验证 stage 与 running part
	fetchAntigravityHubTrajectory = func(cascadeID string) (*hubclient.CascadeTrajectoryResponse, error) {
		return &hubclient.CascadeTrajectoryResponse{
			Status: "CASCADE_RUN_STATUS_RUNNING",
			Trajectory: hubclient.CascadeTrajectory{
				CascadeID: sid,
				Steps: []hubclient.CascadeStep{
					{
						Type:     "CORTEX_STEP_TYPE_USER_INPUT",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-11-30T03:55:00Z"},
						UserInput: &hubclient.CascadeUserInput{
							Items: []hubclient.CascadeUserInputItem{{Text: "运行测试"}},
						},
					},
					{
						Type:     "CORTEX_STEP_TYPE_PLANNER_RESPONSE",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-11-30T03:55:02Z"},
						PlannerResponse: &hubclient.CascadePlannerResponse{
							ToolCalls: []hubclient.CascadeToolCall{
								{ID: "tc1", Name: "run_command", ArgumentsJSON: `{"toolSummary":"Running unit tests","CommandLine":"go test ./..."}`},
							},
						},
					},
					{
						Type:     "CORTEX_STEP_TYPE_RUN_COMMAND",
						Status:   "CORTEX_STEP_STATUS_RUNNING",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-11-30T03:55:02Z"},
					},
				},
			},
		}, nil
	}
	history, status, stage, err = InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession running case failed: %v", err)
	}
	if status != model.StatusRunning || stage != "正在执行: Running unit tests" {
		t.Fatalf("unexpected running status/stage: status=%s stage=%q", status, stage)
	}
	if len(history) != 2 || len(history[1].Parts) != 1 || history[1].Parts[0].Status != "running" {
		t.Fatalf("unexpected running parts: %#v", history)
	}
}

func TestFormatAntigravityToolCallPreservesUpdateSteps(t *testing.T) {
	steps := make([]map[string]string, 0, 8)
	for i := 0; i < 8; i++ {
		steps = append(steps, map[string]string{
			"status": "done",
			"title":  "Complete deployment verification step with long descriptive title text",
		})
	}
	title, desc := formatAntigravityToolCall("update_steps", map[string]any{"steps": steps})
	if title != "update_steps" {
		t.Fatalf("expected title update_steps, got %q", title)
	}
	if len([]rune(desc)) <= 300 || strings.HasSuffix(desc, "...") {
		t.Fatalf("expected full update_steps JSON beyond 300 runes without ellipsis truncation, len=%d desc=%q", len([]rune(desc)), desc)
	}
}

func TestParseAntigravityHubTrajectory_EnrichesOrchReport(t *testing.T) {
	resp := &hubclient.CascadeTrajectoryResponse{}
	resp.Trajectory.Steps = []hubclient.CascadeStep{
		{
			Type: "CORTEX_STEP_TYPE_USER_INPUT",
			UserInput: &hubclient.CascadeUserInput{
				Items: []hubclient.CascadeUserInputItem{
					{Text: "<USER_REQUEST>\n【来自子 Agent (codex / codex-review) 的协作回报】\n- 子任务 ID: `TASK-1209-190152-63a84b2c`\n- 引擎 / 模型: codex\n\n### 子 Agent 输出\nLGTM\n</USER_REQUEST>"},
				},
			},
		},
	}
	history, _, _ := parseAntigravityHubTrajectory(t.TempDir(), resp)
	if len(history) != 1 {
		t.Fatalf("expected 1 message, got %d", len(history))
	}
	msg := history[0]
	if msg.MessageKind != "orch_report" || msg.SenderLabel != "codex / codex-review" || msg.SenderTaskID != "TASK-1209-190152-63a84b2c" {
		t.Fatalf("expected enriched orch_report metadata, got %+v", msg)
	}
}

func TestInspectNativeSessionPrefersTranscriptOverStaleHub(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	sid := "44444444-5555-6666-7777-888888888888"
	logDir := filepath.Join(tmpHome, ".gemini", "antigravity", "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-16T01:54:00Z","content":"第一轮问题"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-16T01:54:50Z","content":"第一轮回复"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-16T13:12:04Z","content":"续聊问题"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-16T13:12:16Z","content":"续聊回复"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(lines), 0644); err != nil {
		t.Fatal(err)
	}

	origFetch := fetchAntigravityHubTrajectory
	defer func() { fetchAntigravityHubTrajectory = origFetch }()

	fetchAntigravityHubTrajectory = func(cascadeID string) (*hubclient.CascadeTrajectoryResponse, error) {
		return &hubclient.CascadeTrajectoryResponse{
			Status: "CASCADE_RUN_STATUS_IDLE",
			Trajectory: hubclient.CascadeTrajectory{
				CascadeID: sid,
				Steps: []hubclient.CascadeStep{
					{
						Type:     "CORTEX_STEP_TYPE_USER_INPUT",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-12-16T01:54:00Z"},
						UserInput: &hubclient.CascadeUserInput{
							Items: []hubclient.CascadeUserInputItem{{Text: "第一轮问题"}},
						},
					},
					{
						Type:     "CORTEX_STEP_TYPE_PLANNER_RESPONSE",
						Status:   "CORTEX_STEP_STATUS_DONE",
						Metadata: hubclient.CascadeStepMetadata{CreatedAt: "2026-12-16T01:54:50Z"},
						PlannerResponse: &hubclient.CascadePlannerResponse{
							ModifiedResponse: "第一轮回复",
						},
					},
				},
			},
		}, nil
	}

	history, status, _, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if status != model.StatusFinished {
		t.Fatalf("expected StatusFinished, got %s", status)
	}
	if len(history) != 4 || history[2].Content != "续聊问题" || history[3].Content != "续聊回复" {
		t.Fatalf("expected newer transcript continuation turns to override stale Hub cache, got: %#v", history)
	}
}

func TestMergeMissingAntigravitySessionsUpdatesStaleHubTimestamp(t *testing.T) {
	oldTime := time.Date(2026, 12, 16, 1, 54, 50, 0, time.UTC)
	newTime := time.Date(2026, 12, 16, 13, 12, 28, 0, time.UTC)

	hubTask := &model.Task{
		ID:              "agy:shared",
		NativeSessionID: "shared",
		Title:           "Hub title",
		Status:          model.StatusFinished,
		UpdatedAt:       oldTime,
	}
	sqliteNewer := &model.Task{
		ID:              "agy:shared",
		NativeSessionID: "shared",
		RepoName:        "airhelm",
		RepoPath:        "/tmp/airhelm",
		Status:          model.StatusFinished,
		UpdatedAt:       newTime,
	}
	seen := map[string]*model.Task{"shared": hubTask}
	mergeMissingAntigravitySessions(seen, []*model.Task{sqliteNewer})

	if seen["shared"] != hubTask {
		t.Fatalf("expected hubTask pointer identity to be preserved")
	}
	if !hubTask.UpdatedAt.Equal(newTime) || hubTask.RepoName != "airhelm" {
		t.Fatalf("expected newer SQLite timestamp and repo to update stale Hub entry, got updatedAt=%v repo=%q", hubTask.UpdatedAt, hubTask.RepoName)
	}
}

func TestInspectNativeSessionDoesNotPinStaleRunningAfterInterrupt(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	origFetch := fetchAntigravityHubTrajectory
	defer func() { fetchAntigravityHubTrajectory = origFetch }()
	fetchAntigravityHubTrajectory = func(string) (*hubclient.CascadeTrajectoryResponse, error) {
		return nil, os.ErrNotExist
	}

	sid := "55555555-6666-7777-8888-999999999999"
	logDir := filepath.Join(tmpHome, ".gemini", "antigravity", "brain", sid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}
	transcriptPath := filepath.Join(logDir, "transcript.jsonl")
	content := strings.Join([]string{
		`{"step_index":0,"source":"USER","type":"USER_INPUT","created_at":"2026-12-21T11:56:00Z","content":"check status"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-21T11:56:02Z","tool_calls":[{"name":"run_command","args":{"CommandLine":"ls"}}]}`,
		`{"step_index":2,"source":"GENERIC","type":"GENERIC","created_at":"2026-12-21T11:56:09Z","content":"done"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(transcriptPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	// First read right after manual interrupt (recent file, no final reply yet) sees StatusRunning.
	_, status1, _, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession failed: %v", err)
	}
	if status1 != model.StatusRunning {
		t.Fatalf("expected StatusRunning while file is fresh, got %s", status1)
	}

	// Age file mtime past staleTranscriptRunningWindow without altering file size/content;
	// snapshot cache must not stay pinned on StatusRunning forever.
	aged := time.Now().Add(-(staleTranscriptRunningWindow + time.Minute))
	if err := os.Chtimes(transcriptPath, aged, aged); err != nil {
		t.Fatal(err)
	}
	_, status2, _, err := InspectNativeSession("antigravity", sid)
	if err != nil {
		t.Fatalf("InspectNativeSession after aging failed: %v", err)
	}
	if status2 != model.StatusFinished {
		t.Fatalf("expected StatusFinished once interrupted transcript aged, got %s", status2)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
