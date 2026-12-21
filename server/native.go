package server

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func copyAgentTaskSnapshot(task *proto.Task) *proto.Task {
	snapshot := *task
	snapshot.LogSummary = slices.Clone(task.LogSummary)
	snapshot.Attachments = slices.Clone(task.Attachments)
	snapshot.ChatHistory = slices.Clone(task.ChatHistory)
	for i := range snapshot.ChatHistory {
		snapshot.ChatHistory[i] = proto.CloneChatMessage(task.ChatHistory[i])
	}
	snapshot.QueuedPrompts = slices.Clone(task.QueuedPrompts)
	for i := range snapshot.QueuedPrompts {
		snapshot.QueuedPrompts[i].Attachments = slices.Clone(task.QueuedPrompts[i].Attachments)
	}
	if task.LastAction != nil {
		action := *task.LastAction
		snapshot.LastAction = &action
	}
	if task.NativeCapabilities != nil {
		caps := *task.NativeCapabilities
		snapshot.NativeCapabilities = &caps
	}
	if task.PendingApproval != nil {
		apr := *task.PendingApproval
		snapshot.PendingApproval = &apr
	}
	snapshot.ApprovalRules = slices.Clone(task.ApprovalRules)
	return &snapshot
}

func (s *Server) dispatchNativeActionLocked(w http.ResponseWriter, deviceID string, task *proto.Task, req ActionReq) {
	b := s.broker
	if !proto.IsNativeTaskID(task.ID) || !task.AllowsNativeAction(req.Action) {
		reason := task.NativeControlReason
		if task.NativeCapabilities != nil && task.NativeCapabilities.Reason != "" {
			reason = task.NativeCapabilities.Reason
		}
		if reason == "" {
			reason = "当前原生会话未开放此操作，请在原生应用中处理"
		}
		log.Printf("[agent-native] reject task=%s engine=%s control=%s action=%s reason=%s", task.ID, task.Engine, task.NativeControl, req.Action, reason)
		writeError(w, http.StatusConflict, reason)
		return
	}
	for _, act := range b.pendingActions[deviceID] {
		if act != nil && act.TaskID == task.ID && act.Action != "delete" && !proto.IsNativePromptAction(req.Action) {
			writeError(w, http.StatusConflict, "该会话还有一条指令等待引擎确认")
			return
		}
	}
	if req.Action == "pause" || req.Action == "stop" || req.Action == "steer" {
		req.Payload["expectedTurnId"] = task.NativeActiveTurnID
	}
	if envVal, ok := req.Payload["env"].(string); ok && (envVal == "test" || envVal == "prod") {
		task.Env = envVal
	}
	if modelVal, ok := req.Payload["model"].(string); ok && strings.TrimSpace(modelVal) != "" {
		task.Model = strings.TrimSpace(modelVal)
	}
	if effort, ok := req.Payload["effort"].(string); ok && strings.TrimSpace(effort) != "" {
		task.ReasoningEffort = strings.TrimSpace(effort)
	}
	task.Model, task.ReasoningEffort = proto.NormalizeRuntime(task.Engine, task.Model, task.ReasoningEffort)
	if task.Model != "" {
		req.Payload["model"] = task.Model
	}
	if task.ReasoningEffort != "" {
		req.Payload["effort"] = task.ReasoningEffort
	}
	isQueued := proto.IsNativePromptAction(req.Action) && (task.Status == proto.StatusRunning || len(task.QueuedPrompts) > 0) && req.Action != "steer"
	if isQueued {
		qID, _ := req.Payload["queueId"].(string)
		if qID == "" {
			qID = fmt.Sprintf("q-%d", time.Now().UnixNano())
		}
		prompt, _ := req.Payload["prompt"].(string)
		modelVal, _ := req.Payload["model"].(string)
		exists := false
		for _, queued := range task.QueuedPrompts {
			if queued.ID == qID {
				exists = true
				break
			}
		}
		if !exists {
			effort, _ := req.Payload["effort"].(string)
			task.QueuedPrompts = append(task.QueuedPrompts, proto.QueuedPromptItem{
				ID: qID, Prompt: prompt, Attachments: proto.ParseTaskAttachments(req.Payload["attachments"]),
				Engine: task.Engine, Model: modelVal, Env: task.Env, Effort: effort, CreatedAt: time.Now(),
			})
		}
	} else if proto.IsNativePromptAction(req.Action) && req.Action != "steer" {
		task.Status = proto.StatusRunning
		task.CurrentStage = "正在派发至原生引擎..."
	}
	cmd := &proto.ActionCommand{
		ID: fmt.Sprintf("act-%d", time.Now().UnixNano()), TaskID: task.ID,
		Action: req.Action, Payload: req.Payload, Status: "pending", CreatedAt: time.Now(),
	}
	b.pendingActions[deviceID] = append(b.pendingActions[deviceID], cmd)
	b.actionHistory[cmd.ID] = cmd
	task.ActionPending = cmd.Action
	task.LastAction = &proto.ActionSummary{ID: cmd.ID, Action: cmd.Action, Status: "pending"}
	b.BroadcastTask(deviceID, task)
	b.NotifyHomeEvent(deviceID, "tasks")
	b.NotifyDeviceAction(deviceID)
	writeSuccess(w, map[string]any{"actionId": cmd.ID, "status": "pending", "message": "等待原生引擎确认"})
}

func (b *Broker) acceptNativeACKLocked(deviceID string, ack proto.ActionACK) {
	pending := b.pendingActions[deviceID]
	for i, cmd := range pending {
		if cmd == nil || cmd.ID != ack.ID || cmd.TaskID != ack.TaskID || cmd.Action != ack.Action {
			continue
		}
		status := strings.ToLower(ack.Status)
		if status != "acked" && status != "failed" && status != "completed" && status != "unknown" {
			return
		}
		cmd.Status, cmd.ErrorMessage, cmd.CompletedAt = status, ack.Error, time.Now()
		b.pendingActions[deviceID] = slices.Delete(pending, i, i+1)
		for _, task := range b.clientTasks[deviceID] {
			if task == nil || task.ID != cmd.TaskID {
				continue
			}
			task.ActionPending = ""
			task.LastAction = &proto.ActionSummary{
				ID: cmd.ID, Action: cmd.Action, Status: status, ErrorMessage: ack.Error, CompletedAt: cmd.CompletedAt,
			}
			b.BroadcastTask(deviceID, task)
			b.NotifyHomeEvent(deviceID, "tasks")
			break
		}
		return
	}
}
