package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
	"github.com/pandanrain/airhelm/proto"
)

const defaultRoomProgressThrottle = 1200 * time.Millisecond

var roomProgressANSIRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

type roomCallbackReport struct {
	status  string
	content string
	sentAt  time.Time
}

func normalizeRoomApprovalMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ask":
		return "ask"
	case "auto":
		return "auto"
	default:
		return "read-only"
	}
}

func resolveRoomReasoningEffort(engine, modelName, effort string) string {
	// 群聊日常问答默认优先轻量低延迟思考档位，除非主人显式指定 effort 或模型名已带档位后缀
	_, resolvedEffort := model.NormalizeRuntime(engine, modelName, effort)
	if resolvedEffort == "" {
		return "low"
	}
	return resolvedEffort
}

func (c *BrokerClient) handleRoomPromptAction(act *model.ActionCommand) {
	roomID, _ := act.Payload["roomId"].(string)
	replyMessageID, _ := act.Payload["replyMessageId"].(string)
	agentID, _ := act.Payload["agentId"].(string)
	mentionName, _ := act.Payload["mentionName"].(string)
	prompt, _ := act.Payload["prompt"].(string)
	engine, _ := act.Payload["engine"].(string)
	modelName, _ := act.Payload["model"].(string)
	effort, _ := act.Payload["effort"].(string)
	repo, _ := act.Payload["repo"].(string)
	var extraRepos []string
	switch rawRepos := act.Payload["repos"].(type) {
	case []string:
		for _, r := range rawRepos {
			if clean := strings.TrimSpace(r); clean != "" && clean != strings.TrimSpace(repo) {
				extraRepos = append(extraRepos, clean)
			}
		}
	case []any:
		for _, item := range rawRepos {
			if s, ok := item.(string); ok {
				if clean := strings.TrimSpace(s); clean != "" && clean != strings.TrimSpace(repo) {
					extraRepos = append(extraRepos, clean)
				}
			}
		}
	}
	approvalMode, _ := act.Payload["approvalMode"].(string)
	if strings.TrimSpace(approvalMode) == "" {
		approvalMode, _ = act.Payload["approval_mode"].(string)
	}
	localTaskID, _ := act.Payload["localTaskId"].(string)
	rawAtts := act.Payload["attachments"]
	taskAtts := worktree.ParseTaskAttachments(rawAtts)

	roomID = strings.TrimSpace(roomID)
	replyMessageID = strings.TrimSpace(replyMessageID)
	agentID = strings.TrimSpace(agentID)
	mentionName = strings.TrimSpace(mentionName)
	prompt = strings.TrimSpace(prompt)
	if prompt == "" && len(taskAtts) > 0 {
		prompt = fmt.Sprintf("请查看附带的 %d 张图片/附件并给出分析回复。", len(taskAtts))
	}
	if len(extraRepos) > 0 && c.cfg != nil {
		var pathLines []string
		for _, rName := range extraRepos {
			if rc, err := c.cfg.GetOrDiscoverRepo(rName); err == nil && rc != nil && strings.TrimSpace(rc.Path) != "" {
				pathLines = append(pathLines, fmt.Sprintf("- %s: %s", rName, rc.Path))
			} else {
				pathLines = append(pathLines, fmt.Sprintf("- %s", rName))
			}
		}
		if len(pathLines) > 0 {
			prompt += "\n\n[附加关联仓库本地路径]\n" + strings.Join(pathLines, "\n")
		}
	}
	if roomID == "" || replyMessageID == "" || agentID == "" || (prompt == "" && len(taskAtts) == 0) {
		c.recordACK(act.ID, localTaskID, act.Action, "FAILED", "room_prompt 参数不完整")
		return
	}

	// 群聊默认采用安全只读模式，支持设备主人在群内按需配置 ask / auto 权限
	normApproval := normalizeRoomApprovalMode(approvalMode)
	if strings.TrimSpace(engine) == "" {
		engine = c.cfg.DefaultEngine
	}
	if strings.TrimSpace(engine) == "" {
		engine = "claude"
	}
	resolvedEffort := resolveRoomReasoningEffort(engine, modelName, effort)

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
				Effort:             resolvedEffort,
				CreatedAt:          time.Now(),
				Attachments:        taskAtts,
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
			"effort":                resolvedEffort,
			"approval_mode":         normApproval,
			"attachments":           rawAtts,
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
		"effort":                resolvedEffort,
		"approval_mode":         normApproval,
		"title":                 title,
		"room_id":               roomID,
		"room_agent_id":         agentID,
		"room_reply_message_id": replyMessageID,
		"room_mention_name":     mentionName,
	}
	task, err := c.ingressMgr.CreateCustomTask(prompt, repo, engine, false, "", rawAtts, extraParams)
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

func extractFinalRoomError(task *model.Task) string {
	if task == nil {
		return "Agent 执行失败"
	}
	rawErr := strings.TrimSpace(task.ErrorMessage)
	isGenericExit := rawErr == "" || strings.HasPrefix(rawErr, "exit status ")
	if !isGenericExit {
		return rawErr
	}
	for i := len(task.ChatHistory) - 1; i >= 0; i-- {
		m := task.ChatHistory[i]
		if m.Role != "assistant" {
			continue
		}
		for j := len(m.Parts) - 1; j >= 0; j-- {
			p := m.Parts[j]
			if p.Kind == "log" && strings.TrimSpace(p.Text) != "" {
				lines := strings.Split(strings.TrimSpace(p.Text), "\n")
				for k := len(lines) - 1; k >= 0; k-- {
					line := strings.TrimSpace(lines[k])
					if line != "" && !strings.HasPrefix(line, "Reading additional input") {
						if rawErr != "" {
							return fmt.Sprintf("%s: %s", rawErr, line)
						}
						return line
					}
				}
			}
		}
		if strings.TrimSpace(m.Error) != "" && !strings.HasPrefix(strings.TrimSpace(m.Error), "exit status ") {
			return strings.TrimSpace(m.Error)
		}
	}
	if rawErr != "" {
		return rawErr
	}
	return "Agent 执行失败"
}

func trimRoomProgressSnippet(raw string, maxLines, maxRunes int) string {
	clean := roomProgressANSIRe.ReplaceAllString(raw, "")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	rawLines := strings.Split(clean, "\n")
	var lines []string
	for _, l := range rawLines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || strings.HasPrefix(trimmed, "Reading additional input") {
			continue
		}
		lines = append(lines, trimmed)
	}
	if len(lines) == 0 {
		return ""
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	joined := strings.Join(lines, "\n")
	runes := []rune(joined)
	if maxRunes > 0 && len(runes) > maxRunes {
		joined = "…" + string(runes[len(runes)-(maxRunes-1):])
	}
	return joined
}

func extractLiveRoomProgress(task *model.Task) string {
	if task == nil {
		return ""
	}
	if task.Status == model.StatusWaitingApproval && task.PendingApproval != nil {
		if title := strings.TrimSpace(task.PendingApproval.Title); title != "" {
			return trimRoomProgressSnippet("等待审批: "+title, 2, 220)
		}
	}
	if n := len(task.ChatHistory); n > 0 {
		last := task.ChatHistory[n-1]
		if last.Role == "assistant" {
			for j := len(last.Parts) - 1; j >= 0; j-- {
				p := last.Parts[j]
				switch p.Kind {
				case "tool":
					if name := strings.TrimSpace(p.Name); name != "" {
						return trimRoomProgressSnippet("正在调用工具: "+name, 1, 120)
					}
				case "log":
					if snippet := trimRoomProgressSnippet(p.Text, 2, 220); snippet != "" {
						return snippet
					}
				case "text":
					if snippet := trimRoomProgressSnippet(p.Text, 2, 180); snippet != "" {
						return "正在生成回复: " + snippet
					}
				}
			}
			if snippet := trimRoomProgressSnippet(last.Content, 2, 180); snippet != "" {
				return "正在生成回复: " + snippet
			}
		}
	}
	if stage := trimRoomProgressSnippet(task.CurrentStage, 2, 220); stage != "" {
		return stage
	}
	for i := len(task.LogSummary) - 1; i >= 0; i-- {
		if snippet := trimRoomProgressSnippet(task.LogSummary[i], 2, 220); snippet != "" {
			return snippet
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
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "waiting_approval", extractLiveRoomProgress(task), "")
	case task.Status == model.StatusFailed:
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "failed", "", extractFinalRoomError(task))
	case stopped || task.Status == model.StatusPaused:
		c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "failed", "", "设备主人已暂停或拒绝本次执行")
	default:
		reply := extractFinalRoomReply(task)
		if reply == "" {
			c.sendRoomCallbackAsync(task.RoomID, task.RoomReplyMessageID, task.RoomAgentID, task.ID, "failed", "", "Agent 本轮未产出有效文本回复，请查看设备本地任务日志")
			return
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
			content = extractLiveRoomProgress(t)
		case model.StatusWaitingApproval:
			targetStatus = "waiting_approval"
			content = extractLiveRoomProgress(t)
		case model.StatusFailed:
			targetStatus = "failed"
			errMsg = extractFinalRoomError(t)
		case model.StatusPaused:
			targetStatus = "failed"
			errMsg = "设备主人已暂停或拒绝本次执行"
		case model.StatusFinished, model.StatusResolved:
			content = extractFinalRoomReply(t)
			if content == "" {
				targetStatus = "failed"
				errMsg = "Agent 本轮未产出有效文本回复，请查看设备本地任务日志"
			} else {
				targetStatus = "completed"
			}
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
	throttle := c.roomProgressThrottle
	if throttle == 0 {
		throttle = defaultRoomProgressThrottle
	}
	now := time.Now()
	c.roomReportedMu.Lock()
	if c.roomReported == nil {
		c.roomReported = make(map[string]roomCallbackReport)
	}
	prev, hasPrev := c.roomReported[messageID]
	if hasPrev {
		// 已完成/失败不再被旧状态回退
		if (prev.status == "completed" || prev.status == "failed") && (status == "running" || status == "waiting_approval") {
			c.roomReportedMu.Unlock()
			return
		}
		if prev.status == status {
			if status == "completed" || status == "failed" {
				c.roomReportedMu.Unlock()
				return
			}
			if content == "" || content == prev.content {
				c.roomReportedMu.Unlock()
				return
			}
			if throttle > 0 && now.Sub(prev.sentAt) < throttle {
				c.roomReportedMu.Unlock()
				return
			}
		}
	}
	c.roomReported[messageID] = roomCallbackReport{status: status, content: content, sentAt: now}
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
