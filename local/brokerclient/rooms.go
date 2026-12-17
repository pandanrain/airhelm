package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/proto"
)

func (c *BrokerClient) handleRoomPromptAction(act *model.ActionCommand) {
	roomID, _ := act.Payload["roomId"].(string)
	replyMessageID, _ := act.Payload["replyMessageId"].(string)
	agentID, _ := act.Payload["agentId"].(string)
	mentionName, _ := act.Payload["mentionName"].(string)
	prompt, _ := act.Payload["prompt"].(string)
	engine, _ := act.Payload["engine"].(string)
	modelName, _ := act.Payload["model"].(string)
	repo, _ := act.Payload["repo"].(string)
	approvalMode, _ := act.Payload["approvalMode"].(string)
	localTaskID, _ := act.Payload["localTaskId"].(string)

	roomID = strings.TrimSpace(roomID)
	replyMessageID = strings.TrimSpace(replyMessageID)
	agentID = strings.TrimSpace(agentID)
	mentionName = strings.TrimSpace(mentionName)
	prompt = strings.TrimSpace(prompt)
	if roomID == "" || replyMessageID == "" || agentID == "" || prompt == "" {
		c.recordACK(act.ID, localTaskID, act.Action, "FAILED", "room_prompt 参数不完整")
		return
	}

	normApproval := executor.NormalizeApprovalMode(approvalMode)
	if normApproval == "" {
		normApproval = "read-only"
	}
	if strings.TrimSpace(engine) == "" {
		engine = c.cfg.DefaultEngine
	}
	if strings.TrimSpace(engine) == "" {
		engine = "claude"
	}

	var existing *model.Task
	if localTaskID != "" {
		if t, err := store.GetStore().GetTask(localTaskID); err == nil && t != nil && !t.IsExternalMirror {
			existing = t
		}
	}

	if existing != nil {
		isBusy := executor.GetManager().IsRunning(existing.ID) || existing.Status == model.StatusRunning || len(existing.QueuedPrompts) > 0
		if isBusy {
			qItem := model.QueuedPromptItem{
				ID:                 fmt.Sprintf("q-room-%d", time.Now().UnixNano()),
				Prompt:             prompt,
				Repo:               repo,
				Engine:             engine,
				Model:              modelName,
				CreatedAt:          time.Now(),
				RoomReplyMessageID: replyMessageID,
				ApprovalMode:       normApproval,
			}
			if _, err := c.ingressMgr.EnqueuePrompt(existing.ID, qItem); err != nil {
				c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, existing.ID, "failed", "", err.Error())
				c.recordACK(act.ID, existing.ID, act.Action, "FAILED", err.Error())
				return
			}
			c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, existing.ID, "running", "", "")
			c.recordACK(act.ID, existing.ID, act.Action, "ACKED", "")
			c.TriggerFastSync()
			return
		}

		resumed, err := c.ingressMgr.CorrectAndResumeTask(existing.ID, prompt, repo, map[string]any{
			"engine":                engine,
			"model":                 modelName,
			"approval_mode":         normApproval,
			"room_id":               roomID,
			"room_agent_id":         agentID,
			"room_reply_message_id": replyMessageID,
			"room_mention_name":     mentionName,
		})
		if err != nil {
			c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, existing.ID, "failed", "", err.Error())
			c.recordACK(act.ID, existing.ID, act.Action, "FAILED", err.Error())
			return
		}
		cbStatus := "running"
		if resumed != nil && resumed.Status == model.StatusWaitingApproval {
			cbStatus = "waiting_approval"
		}
		c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, existing.ID, cbStatus, "", "")
		c.recordACK(act.ID, existing.ID, act.Action, "ACKED", "")
		c.TriggerFastSync()
		return
	}

	title := "[群聊] 协作问答"
	if mentionName != "" {
		title = fmt.Sprintf("[群聊] @%s", mentionName)
	}
	extraParams := map[string]any{
		"model":                 modelName,
		"approval_mode":         normApproval,
		"title":                 title,
		"room_id":               roomID,
		"room_agent_id":         agentID,
		"room_reply_message_id": replyMessageID,
		"room_mention_name":     mentionName,
	}
	task, err := c.ingressMgr.CreateCustomTask(prompt, repo, engine, false, "", nil, extraParams)
	if err != nil {
		c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, "", "failed", "", err.Error())
		c.recordACK(act.ID, "", act.Action, "FAILED", err.Error())
		return
	}
	cbStatus := "running"
	if task.Status == model.StatusWaitingApproval {
		cbStatus = "waiting_approval"
	}
	c.sendRoomCallbackAsync(roomID, replyMessageID, agentID, task.ID, cbStatus, "", "")
	c.recordACK(act.ID, task.ID, act.Action, "ACKED", "")
	c.TriggerFastSync()
}

func extractFinalRoomReply(task *model.Task) string {
	if task == nil {
		return ""
	}
	for i := len(task.ChatHistory) - 1; i >= 0; i-- {
		m := task.ChatHistory[i]
		if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" {
			return strings.TrimSpace(m.Content)
		}
	}
	return ""
}

func (c *BrokerClient) notifyRoomTaskFinished(task *model.Task, stopped bool) {
	if c == nil || task == nil || task.RoomID == "" || task.RoomReplyMessageID == "" || task.RoomAgentID == "" {
		return
	}
	switch {
	case task.Status == model.StatusWaitingApproval:
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "waiting_approval", "", "")
	case task.Status == model.StatusFailed:
		errMsg := strings.TrimSpace(task.ErrorMessage)
		if errMsg == "" {
			errMsg = "Agent 执行失败"
		}
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "failed", "", errMsg)
	case stopped || task.Status == model.StatusPaused:
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "failed", "", "设备主人已暂停或拒绝本次执行")
	default:
		reply := extractFinalRoomReply(task)
		if reply == "" {
			reply = strings.TrimSpace(task.CurrentStage)
		}
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "completed", reply, "")
	}
}

func (c *BrokerClient) syncRoomTaskStatuses(tasks []*model.Task) {
	if c == nil {
		return
	}
	for _, t := range tasks {
		if t == nil || t.RoomID == "" || t.RoomReplyMessageID == "" || t.RoomAgentID == "" {
			continue
		}
		var targetStatus, content, errMsg string
		switch t.Status {
		case model.StatusRunning:
			targetStatus = "running"
		case model.StatusWaitingApproval:
			targetStatus = "waiting_approval"
		case model.StatusFailed:
			targetStatus = "failed"
			errMsg = strings.TrimSpace(t.ErrorMessage)
			if errMsg == "" {
				errMsg = "Agent 执行失败"
			}
		case model.StatusPaused:
			targetStatus = "failed"
			errMsg = "设备主人已暂停或拒绝本次执行"
		case model.StatusFinished, model.StatusResolved:
			targetStatus = "completed"
			content = extractFinalRoomReply(t)
		default:
			continue
		}
		c.sendRoomCallbackAsync(t.RoomID, t.RoomReplyMessageID, t.RoomAgentID, t.ID, targetStatus, content, errMsg)
	}
}

func (c *BrokerClient) sendRoomCallbackAsync(roomID, messageID, agentID, localTaskID, status, content, errMsg string) {
	if c == nil || c.cfg == nil || c.cfg.RemoteControl.ServerURL == "" {
		return
	}
	c.roomReportedMu.Lock()
	if c.roomReported == nil {
		c.roomReported = make(map[string]string)
	}
	prev := c.roomReported[messageID]
	if prev == status {
		c.roomReportedMu.Unlock()
		return
	}
	// 已完成/失败不再被旧状态回退
	if (prev == "completed" || prev == "failed") && (status == "running" || status == "waiting_approval") {
		c.roomReportedMu.Unlock()
		return
	}
	c.roomReported[messageID] = status
	if len(c.roomReported) > 500 {
		for k := range c.roomReported {
			if k != messageID {
				delete(c.roomReported, k)
				if len(c.roomReported) <= 400 {
					break
				}
			}
		}
	}
	c.roomReportedMu.Unlock()

	payload := proto.RoomAgentCallbackRequest{
		RoomID:      roomID,
		MessageID:   messageID,
		AgentID:     agentID,
		LocalTaskID: localTaskID,
		Status:      status,
		Content:     content,
		Error:       errMsg,
	}
	safego.Go(func() {
		body, err := json.Marshal(payload)
		if err != nil {
			return
		}
		serverURL := strings.TrimRight(c.cfg.RemoteControl.ServerURL, "/")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/api/agent/rooms/callback", bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if c.deviceID != "" {
			req.Header.Set("X-Agent-Device-ID", c.deviceID)
		}
		if tok := c.GetToken(); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			log.Printf("⚠️ [RoomCallback] 上报群聊结果失败: %v", err)
			return
		}
		resp.Body.Close()
	})
}
