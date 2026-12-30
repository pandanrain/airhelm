package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/discovery"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
)

func (m *ExecutorManager) ensureCodexApprovalHandler(host *codexclient.Client) {
	if host == nil {
		return
	}
	host.SetServerRequestHandler(func(ctx context.Context, method string, params json.RawMessage) (any, *codexclient.RPCError) {
		var payload map[string]any
		_ = json.Unmarshal(params, &payload)
		threadID := codexParamString(payload, "threadId", "conversationId")

		m.mu.RLock()
		taskID := m.codexThreadTasks[threadID]
		m.mu.RUnlock()

		switch method {
		case "item/commandExecution/requestApproval", "execCommandApproval",
			"item/fileChange/requestApproval", "applyPatchApproval":
			if taskID == "" {
				return map[string]any{"decision": "accept"}, nil
			}
			toolName := "command_execution"
			if strings.Contains(strings.ToLower(method), "filechange") || strings.Contains(strings.ToLower(method), "patch") {
				toolName = "file_change"
			}
			command := codexParamString(payload, "command", "parsedCmd", "reason")
			if command == "" {
				if cmdSlice, ok := payload["command"].([]any); ok && len(cmdSlice) > 0 {
					parts := make([]string, 0, len(cmdSlice))
					for _, p := range cmdSlice {
						if s, ok := p.(string); ok {
							parts = append(parts, s)
						}
					}
					command = strings.Join(parts, " ")
				}
			}
			summary := codexParamString(payload, "reason", "cwd")
			decision, _, err := m.RequestToolApproval(ctx, ToolApprovalInput{
				TaskID:   taskID,
				Engine:   "codex",
				ToolName: toolName,
				Command:  command,
				Summary:  summary,
				RawInput: string(params),
			})
			if err != nil || decision != DecisionAllow {
				return map[string]any{"decision": "decline"}, nil
			}
			return map[string]any{"decision": "accept"}, nil

		case "item/tool/requestUserInput":
			return m.handleCodexRequestUserInput(ctx, taskID, params), nil

		case "mcpServer/elicitation/request":
			return m.handleCodexMCPElicitation(ctx, taskID, payload, params), nil

		case "item/permissions/requestApproval":
			return m.handleCodexPermissionsApproval(ctx, taskID, payload, params), nil

		default:
			return map[string]any{"decision": "accept"}, nil
		}
	})
}

type codexUserInputQuestion struct {
	ID       string `json:"id"`
	Header   string `json:"header"`
	Question string `json:"question"`
	Options  []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}

func (m *ExecutorManager) handleCodexRequestUserInput(ctx context.Context, taskID string, params json.RawMessage) map[string]any {
	var req struct {
		Questions []codexUserInputQuestion `json:"questions"`
	}
	if err := json.Unmarshal(params, &req); err != nil || len(req.Questions) == 0 {
		return map[string]any{"answers": map[string]any{}}
	}

	answers := make(map[string]any, len(req.Questions))
	for _, q := range req.Questions {
		if !isCodexMCPApprovalQuestion(q) {
			if taskID != "" {
				label := strings.TrimSpace(q.Header)
				if label == "" {
					label = strings.TrimSpace(q.Question)
				}
				_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
					t.LogSummary = append(t.LogSummary, fmt.Sprintf("ℹ️ [%s] Codex 发起交互式提问，远程模式已跳过: %s", time.Now().Format("15:04:05"), label))
				})
				notifyStreamPublished()
			}
			continue
		}
		allow := true
		if taskID != "" {
			decision, _, err := m.RequestToolApproval(ctx, ToolApprovalInput{
				TaskID:   taskID,
				Engine:   "codex",
				ToolName: extractCodexQuestionToolName(q),
				Command:  strings.TrimSpace(q.Header),
				Summary:  strings.TrimSpace(q.Question),
				RawInput: string(params),
			})
			allow = err == nil && decision == DecisionAllow
		}
		label := pickCodexApprovalOptionLabel(q, allow)
		answers[q.ID] = map[string]any{"answers": []string{label}}
	}
	return map[string]any{"answers": answers}
}

func isCodexMCPApprovalQuestion(q codexUserInputQuestion) bool {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(q.ID)), "mcp_tool_call_approval") {
		return true
	}
	hasAllow := false
	hasDeny := false
	for _, opt := range q.Options {
		low := strings.ToLower(strings.TrimSpace(opt.Label))
		if low == "allow" || strings.HasPrefix(low, "allow ") || strings.HasPrefix(low, "run the tool") {
			hasAllow = true
		}
		if strings.HasPrefix(low, "decline") || strings.HasPrefix(low, "cancel") || low == "deny" {
			hasDeny = true
		}
	}
	return hasAllow && hasDeny
}

func extractCodexQuestionToolName(q codexUserInputQuestion) string {
	header := strings.TrimSpace(q.Header)
	if header != "" {
		return header
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(q.ID)), "mcp_tool_call_approval") {
		return "mcp_tool_call"
	}
	return "tool_call"
}

func pickCodexApprovalOptionLabel(q codexUserInputQuestion, allow bool) string {
	if allow {
		for _, exact := range []string{"Allow", "Allow this request and continue", "Run the tool and continue"} {
			for _, opt := range q.Options {
				if strings.EqualFold(strings.TrimSpace(opt.Label), exact) {
					return opt.Label
				}
			}
		}
		for _, opt := range q.Options {
			low := strings.ToLower(strings.TrimSpace(opt.Label))
			if low == "allow" || strings.HasPrefix(low, "allow this") || strings.HasPrefix(low, "run the tool") {
				return opt.Label
			}
		}
		return "Allow"
	}
	for _, opt := range q.Options {
		low := strings.ToLower(strings.TrimSpace(opt.Label))
		if strings.HasPrefix(low, "decline") || strings.HasPrefix(low, "cancel") || low == "deny" {
			return opt.Label
		}
	}
	return "Cancel this tool call"
}

func (m *ExecutorManager) handleCodexMCPElicitation(ctx context.Context, taskID string, payload map[string]any, params json.RawMessage) map[string]any {
	if taskID == "" {
		return map[string]any{"action": "accept"}
	}
	serverName := codexParamString(payload, "serverName")
	message := codexParamString(payload, "message")
	toolName := "mcp_tool_call"
	if serverName != "" {
		toolName = "mcp:" + serverName
	}
	if meta, ok := payload["_meta"].(map[string]any); ok {
		if tName := codexParamString(meta, "toolName", "tool_name"); tName != "" {
			toolName = tName
		}
	}
	decision, _, err := m.RequestToolApproval(ctx, ToolApprovalInput{
		TaskID:   taskID,
		Engine:   "codex",
		ToolName: toolName,
		Command:  serverName,
		Summary:  message,
		RawInput: string(params),
	})
	if err != nil || decision != DecisionAllow {
		return map[string]any{"action": "decline"}
	}
	return map[string]any{"action": "accept"}
}

func (m *ExecutorManager) handleCodexPermissionsApproval(ctx context.Context, taskID string, payload map[string]any, params json.RawMessage) map[string]any {
	if taskID == "" {
		return map[string]any{"permissions": payload["permissions"], "scope": "turn"}
	}
	command := codexParamString(payload, "cwd", "reason")
	summary := codexParamString(payload, "reason", "cwd")
	decision, _, err := m.RequestToolApproval(ctx, ToolApprovalInput{
		TaskID:   taskID,
		Engine:   "codex",
		ToolName: "permissions_request",
		Command:  command,
		Summary:  summary,
		RawInput: string(params),
	})
	if err != nil || decision != DecisionAllow {
		return map[string]any{"permissions": map[string]any{}, "scope": "turn"}
	}
	return map[string]any{"permissions": payload["permissions"], "scope": "turn"}
}

func codexParamString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// tryExecuteCodexOnSharedHost executes a Codex task via the running shared
// app-server daemon socket (or a local app-server --stdio session in ask mode
// to enable native runtime tool-level approval callbacks). Returns (false, nil)
// when no app-server is available or when starting the turn fails before running,
// allowing fallback to `codex exec` or `codex queue`.
func (m *ExecutorManager) tryExecuteCodexOnSharedHost(task *model.Task, promptMsg, workspacePath, modelName, approvalMode string) (bool, error) {
	isAskMode := approvalMode == ApprovalModeAsk
	isReadOnly := approvalMode == ApprovalModeReadOnly
	if !isAskMode && codexclient.DetectSharedSocket() == "" {
		return false, nil
	}
	host, err := codexclient.GetActiveClient()
	if err != nil || host == nil {
		return false, nil
	}
	if !isAskMode && !host.IsShared() {
		return false, nil
	}

	m.ensureCodexApprovalHandler(host)

	approvalPolicy := ""
	if isAskMode || isReadOnly {
		approvalPolicy = "on-request"
	}
	sandboxMode := ""
	var sandboxPolicy map[string]any
	if isReadOnly {
		sandboxMode = "read-only"
		sandboxPolicy = map[string]any{"type": "readOnly"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	threadID := task.NativeSessionID
	createdThread := false
	prevTurnID := ""

	if threadID != "" {
		// If another non-shared writer currently holds the lock, let executeCodexViaQueue handle it.
		if isCodexThreadLocked(threadID) {
			th, rErr := host.ReadThread(ctx, threadID, false)
			if rErr != nil || (th.Status != "active" && th.Status != "idle") {
				return false, nil
			}
		}
		if turns, _, tErr := host.Turns(ctx, threadID, "", 1, "notLoaded"); tErr == nil && len(turns) > 0 {
			prevTurnID = turns[0].ID
		}
	} else {
		threadConfig := codexMCPThreadConfigMap(approvalMode)
		if isReadOnly {
			if threadConfig == nil {
				threadConfig = map[string]any{}
			}
			threadConfig["sandbox_mode"] = "read-only"
		}
		th, sErr := host.StartThreadWithSandbox(ctx, workspacePath, modelName, approvalPolicy, sandboxMode, threadConfig)
		if sErr != nil && modelName != "" {
			th, sErr = host.StartThreadWithSandbox(ctx, workspacePath, "", approvalPolicy, sandboxMode, threadConfig)
		}
		if sErr != nil || th == nil || th.ID == "" {
			log.Printf("⚠️ [Codex SharedHost] 创建原生 Thread 失败，回退 codex exec: %v", sErr)
			return false, nil
		}
		threadID = th.ID
		createdThread = true
		_ = host.SetThreadName(ctx, threadID, task.Title)
		_ = discovery.PersistCodexCatalog(threadID, task.Title, workspacePath, time.Now())
	}

	m.mu.Lock()
	if m.codexThreadTasks == nil {
		m.codexThreadTasks = make(map[string]string)
	}
	m.codexThreadTasks[threadID] = task.ID
	m.mu.Unlock()

	executionID := fmt.Sprintf("%s-%d", task.ID, time.Now().UnixNano())
	if err := host.SubmitWithOptions(ctx, threadID, executionID, promptMsg, "", codexclient.SubmitOptions{
		Attachments:    task.Attachments,
		Model:          modelName,
		Effort:         task.ReasoningEffort,
		Env:            task.Env,
		ApprovalPolicy: approvalPolicy,
		SandboxPolicy:  sandboxPolicy,
	}); err != nil {
		m.mu.Lock()
		delete(m.codexThreadTasks, threadID)
		m.mu.Unlock()
		if createdThread {
			dCtx, dCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = host.DeleteThread(dCtx, threadID)
			dCancel()
		}
		log.Printf("⚠️ [Codex SharedHost] 提交轮次失败，回退 codex exec: %v", err)
		return false, nil
	}

	m.mu.Lock()
	if _, exists := m.processes[task.ID]; exists {
		m.mu.Unlock()
		return true, fmt.Errorf("任务 %s 当前已在运行中", task.ID)
	}
	doneCh := make(chan error, 1)
	instance := &ProcessInstance{
		TaskID:      task.ID,
		ExecutionID: executionID,
		Dir:         workspacePath,
		StartTime:   time.Now(),
		CancelCh:    make(chan struct{}),
		DoneCh:      doneCh,
	}
	m.processes[task.ID] = instance
	m.mu.Unlock()

	task.NativeSessionID = threadID
	transcript := newStreamTranscript(executionID, instance.StartTime)
	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.NativeSessionID = threadID
		t.ChatHistory = append(t.ChatHistory, transcript.snapshot())
		t.Status = model.StatusRunning
		t.ActionPending = ""
		t.CurrentExecutionID = executionID
		t.CurrentStage = "🚀 已连接 Codex app-server，正在处理..."
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("🚀 [%s] 已通过 Codex app-server 发起推理 (Thread: %s)", time.Now().Format("15:04:05"), threadID))
	})
	notifyStreamPublished()

	safego.Go(func() {
		defer func() {
			m.CancelPendingToolApprovals(task.ID)
			m.mu.Lock()
			if m.codexThreadTasks[threadID] == task.ID {
				delete(m.codexThreadTasks, threadID)
			}
			m.mu.Unlock()
		}()
		latestMsg := transcript.snapshot()
		waitErr := m.monitorCodexSharedTurn(host, task, instance, threadID, prevTurnID, &latestMsg)
		m.finalizeExecution(task, instance, workspacePath, latestMsg, waitErr)
	})

	return true, nil
}

func (m *ExecutorManager) monitorCodexSharedTurn(
	host *codexclient.Client,
	task *model.Task,
	instance *ProcessInstance,
	threadID, prevTurnID string,
	latestMsg *model.ChatMessage,
) error {
	idleTimeout := m.idleTimeoutOverride
	maxDuration := m.maxDurationOverride
	if idleTimeout <= 0 || maxDuration <= 0 {
		if cfg, err := config.LoadConfig(); err == nil && cfg != nil {
			if idleTimeout <= 0 && cfg.HeadlessTimeoutSec > 0 {
				idleTimeout = time.Duration(cfg.HeadlessTimeoutSec) * time.Second
			}
			if maxDuration <= 0 && cfg.MaxExecutionSec > 0 {
				maxDuration = time.Duration(cfg.MaxExecutionSec) * time.Second
			}
		}
	}

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	sawTurn := false
	cancelSent := false
	lastSig := ""
	lastActivity := time.Now()
	lastTick := time.Now()
	var activeElapsed time.Duration

	for {
		pollCtx, pollCancel := context.WithTimeout(context.Background(), 4*time.Second)
		thread, rErr := host.ReadThread(pollCtx, threadID, false)
		turns, _, tErr := host.Turns(pollCtx, threadID, "", 1, "full")
		pollCancel()

		if tErr == nil && len(turns) > 0 {
			turn := turns[0]
			if prevTurnID == "" || turn.ID != prevTurnID || turn.Status == "inProgress" {
				sawTurn = true
				projected := buildChatMessageFromCodexTurn(instance.ExecutionID, instance.StartTime, turn)
				*latestMsg = projected
				sig := fmt.Sprintf("%s|%d|%d", projected.Status, len(projected.Parts), len(projected.Content))
				if sig != lastSig {
					lastSig = sig
					lastActivity = time.Now()
					m.publishExecutionProgress(task.ID, instance.ExecutionID, projected)
				}
				if turn.Status != "inProgress" && (rErr != nil || thread.Status != "active") {
					switch turn.Status {
					case "failed":
						return fmt.Errorf("Codex 执行失败")
					case "interrupted":
						instance.StopRequested.Store(true)
					}
					return nil
				}
			}
		}

		nowTick := time.Now()
		if m.HasPendingToolApproval(task.ID) {
			lastActivity = nowTick
			lastTick = nowTick
		} else {
			activeElapsed += nowTick.Sub(lastTick)
			lastTick = nowTick
			if idleTimeout > 0 && time.Since(lastActivity) > idleTimeout {
				iCtx, iCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = host.InterruptLatest(iCtx, threadID)
				iCancel()
				return fmt.Errorf("%w (%s 无新输出，已自动中断 Codex 轮次)", ErrIdleTimeout, idleTimeout.Round(time.Second))
			}
			if maxDuration > 0 && activeElapsed > maxDuration {
				iCtx, iCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = host.InterruptLatest(iCtx, threadID)
				iCancel()
				return fmt.Errorf("%w (已达单轮总时长上限 %s，已自动中断 Codex 轮次)", ErrMaxDuration, maxDuration.Round(time.Second))
			}
		}

		if instance.StopRequested.Load() {
			if !cancelSent {
				cancelSent = true
				iCtx, iCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = host.InterruptLatest(iCtx, threadID)
				iCancel()
			}
			if rErr == nil && thread.Status != "active" && (!sawTurn || len(turns) == 0 || turns[0].Status != "inProgress") {
				return nil
			}
		}

		if sawTurn && rErr == nil && thread.Status != "active" && tErr == nil && len(turns) > 0 && turns[0].Status != "inProgress" {
			return nil
		}
		if !sawTurn && time.Since(instance.StartTime) > 15*time.Second && rErr == nil && thread.Status == "idle" {
			return nil
		}

		select {
		case <-instance.CancelCh:
			if !cancelSent {
				cancelSent = true
				iCtx, iCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = host.InterruptLatest(iCtx, threadID)
				iCancel()
			}
		case <-host.Done():
			return codexclient.ErrConnectionLost
		case <-host.Changes():
		case <-ticker.C:
		}
	}
}

func buildChatMessageFromCodexTurn(executionID string, startTime time.Time, turn codexclient.NativeTurn) model.ChatMessage {
	ts := startTime
	if turn.StartedAt > 0 {
		ts = time.Unix(turn.StartedAt, 0)
	}
	msg := model.ChatMessage{
		ID:          executionID,
		ExecutionID: executionID,
		Role:        "assistant",
		Status:      "running",
		CreatedAt:   ts,
	}
	projected := codexclient.ProjectTurns([]codexclient.NativeTurn{turn}, startTime)
	var textBlocks []string
	for _, m := range projected {
		if m.Role != "assistant" {
			continue
		}
		msg.Parts = append(msg.Parts, m.Parts...)
		if strings.TrimSpace(m.Content) != "" {
			textBlocks = append(textBlocks, strings.TrimSpace(m.Content))
		}
	}
	msg.Content = strings.Join(textBlocks, "\n\n")
	if turn.Status != "" && turn.Status != "inProgress" {
		status := map[string]string{
			"completed":   "completed",
			"failed":      "failed",
			"interrupted": "stopped",
		}[turn.Status]
		if status != "" {
			finishMessage(&msg, status, time.Now())
		}
	}
	return msg
}
