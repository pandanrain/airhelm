package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/codexclient"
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
		switch method {
		case "item/commandExecution/requestApproval", "execCommandApproval",
			"item/fileChange/requestApproval", "applyPatchApproval":
		default:
			return map[string]any{"decision": "accept"}, nil
		}

		var payload map[string]any
		_ = json.Unmarshal(params, &payload)

		threadID := codexParamString(payload, "threadId", "conversationId")
		m.mu.RLock()
		taskID := m.codexThreadTasks[threadID]
		m.mu.RUnlock()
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
	})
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
	if isAskMode {
		approvalPolicy = "on-request"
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
		th, sErr := host.StartThreadWithPolicy(ctx, workspacePath, modelName, approvalPolicy)
		if sErr != nil && modelName != "" {
			th, sErr = host.StartThreadWithPolicy(ctx, workspacePath, "", approvalPolicy)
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
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	sawTurn := false
	cancelSent := false
	lastSig := ""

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
