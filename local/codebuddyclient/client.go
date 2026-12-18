package codebuddyclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

// CBSessionSummary 表示 CodeBuddy 会话概要信息
type CBSessionSummary struct {
	ID        string    `json:"id"`
	FilePath  string    `json:"filePath"`
	Title     string    `json:"title"`
	Cwd       string    `json:"cwd"`
	Model     string    `json:"model"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	IsActive  bool      `json:"isActive"`
}

// CBJob 对应 codebuddy agents --jobs 输出的会话作业
type CBJob struct {
	ID               string `json:"id"`
	SessionID        string `json:"sessionId"`
	InitialSessionID string `json:"initialSessionId"`
	Name             string `json:"name"`
	Cwd              string `json:"cwd"`
	Kind             string `json:"kind"`
	State            string `json:"state"`
	StartedAt        int64  `json:"startedAt"`
}

// LookCodeBuddyPath 探查系统中的 CodeBuddy 可执行文件路径
func LookCodeBuddyPath() (string, error) {
	if p, err := exec.LookPath("codebuddy"); err == nil {
		return p, nil
	}
	commonPaths := []string{
		"/opt/homebrew/bin/codebuddy",
		"/usr/local/bin/codebuddy",
		"/usr/bin/codebuddy",
	}
	for _, p := range commonPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未探查到 codebuddy 可执行文件")
}

// GetVersion 获取 CodeBuddy CLI 版本号
func GetVersion() string {
	cbBin, err := LookCodeBuddyPath()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cbBin, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// GetCodeBuddyHome 获取 CodeBuddy 根目录 (~/.codebuddy)
func GetCodeBuddyHome() string {
	if h := os.Getenv("CODEBUDDY_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codebuddy")
}

// FindSessionFile 根据 SessionID 定位对应的 .jsonl 文件路径
func FindSessionFile(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	home := GetCodeBuddyHome()
	if home == "" {
		return ""
	}
	projectsDir := filepath.Join(home, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return ""
	}
	for _, pe := range entries {
		if !pe.IsDir() {
			continue
		}
		candidate := filepath.Join(projectsDir, pe.Name(), sessionID+".jsonl")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// ListActiveJobs 获取当前活跃的 CodeBuddy 后台作业
func ListActiveJobs() ([]CBJob, error) {
	cbBin, err := LookCodeBuddyPath()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, cbBin, "agents", "--jobs")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" || trimmed == "[]" {
		return nil, nil
	}

	var jobs []CBJob
	if err := json.Unmarshal([]byte(trimmed), &jobs); err != nil {
		return nil, err
	}
	return jobs, nil
}

// DetectActiveJobsClient attempts to connect to a locally running CodeBuddy HTTP Jobs API.
func DetectActiveJobsClient() *JobsClient {
	apiURL, tokenFile := DetectJobsEndpoint()
	if apiURL == "" {
		return nil
	}
	client, err := NewJobsClient(apiURL, tokenFile)
	if err != nil {
		return nil
	}
	return client
}

// FindJobsBySession locates active/known jobs associated with sessionID via the HTTP Jobs API.
func FindJobsBySession(ctx context.Context, sessionID string) (*JobsClient, []Job, error) {
	if sessionID == "" {
		return nil, nil, nil
	}
	client := DetectActiveJobsClient()
	if client == nil {
		return nil, nil, nil
	}
	jobs, err := client.List(ctx)
	if err != nil {
		return client, nil, err
	}
	var matched []Job
	for _, job := range jobs {
		if job.SessionID == sessionID && job.ID != "" {
			matched = append(matched, job)
		}
	}
	return client, matched, nil
}

// ScanSessions 扫描本地所有 CodeBuddy 原生会话
func ScanSessions(cutoff time.Time) ([]*CBSessionSummary, error) {
	cbHome := GetCodeBuddyHome()
	if cbHome == "" {
		return nil, fmt.Errorf("无法获取 CodeBuddy 根目录")
	}

	projectsDir := filepath.Join(cbHome, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil, err
	}

	// 预加载当前活跃作业映射表（HTTP Jobs API 优先，离线或失败时降级 CLI）
	activeMap := make(map[string]bool)
	httpListed := false
	if client := DetectActiveJobsClient(); client != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		jobs, jErr := client.List(ctx)
		cancel()
		if jErr == nil {
			httpListed = true
			for _, j := range jobs {
				if j.Alive && j.Status == "busy" && j.SessionID != "" {
					activeMap[j.SessionID] = true
				}
			}
		}
	}
	if !httpListed {
		if jobs, err := ListActiveJobs(); err == nil {
			for _, j := range jobs {
				if j.State != "done" && j.State != "failed" && j.State != "stopped" {
					if j.SessionID != "" {
						activeMap[j.SessionID] = true
					}
					if j.InitialSessionID != "" {
						activeMap[j.InitialSessionID] = true
					}
					if j.ID != "" {
						activeMap[j.ID] = true
					}
				}
			}
		}
	}

	var results []*CBSessionSummary

	for _, pEntry := range entries {
		if !pEntry.IsDir() {
			continue
		}
		projPath := filepath.Join(projectsDir, pEntry.Name())
		files, err := os.ReadDir(projPath)
		if err != nil {
			continue
		}

		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			sessionID := strings.TrimSuffix(f.Name(), ".jsonl")
			filePath := filepath.Join(projPath, f.Name())
			fi, err := os.Stat(filePath)
			if err != nil {
				continue
			}

			if !cutoff.IsZero() && fi.ModTime().Before(cutoff) {
				continue
			}

			summary, err := inspectSessionMeta(filePath, sessionID, fi.ModTime())
			if err != nil || summary == nil {
				continue
			}
			summary.IsActive = activeMap[sessionID]
			results = append(results, summary)
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].UpdatedAt.After(results[j].UpdatedAt)
	})

	return results, nil
}

func extractMetaTitle(item map[string]any) string {
	if customTitle, ok := item["customTitle"].(string); ok && strings.TrimSpace(customTitle) != "" {
		return strings.TrimSpace(customTitle)
	}
	if aiTitle, ok := item["aiTitle"].(string); ok && strings.TrimSpace(aiTitle) != "" {
		return strings.TrimSpace(aiTitle)
	}
	return ""
}

// inspectSessionMeta 轻量快速提取会话元信息（标题、CWD、模型、起止时间）
func inspectSessionMeta(filePath, sessionID string, modTime time.Time) (*CBSessionSummary, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 4<<20)

	var (
		title       string
		firstPrompt string
		cwd         string
		modelName   = "codebuddy"
		firstTime   time.Time
		lastTime    time.Time
		hasContent  bool
	)

	// 前 100 行提取主元信息，后续行仅快速扫描显式标题事件，避免全量反序列化大文件
	lineCount := 0
	for scanner.Scan() {
		lineCount++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if lineCount > 100 {
			if !strings.Contains(line, `"aiTitle"`) && !strings.Contains(line, `"customTitle"`) && !strings.Contains(line, `"ai-title"`) && !strings.Contains(line, `"custom-title"`) {
				continue
			}
			var item map[string]any
			if err := json.Unmarshal([]byte(line), &item); err != nil {
				continue
			}
			if explicit := extractMetaTitle(item); explicit != "" {
				title = explicit
			}
			continue
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			continue
		}

		typ, _ := item["type"].(string)
		role, _ := item["role"].(string)

		if tsVal, ok := item["timestamp"].(float64); ok && tsVal > 0 {
			t := time.UnixMilli(int64(tsVal))
			if firstTime.IsZero() {
				firstTime = t
			}
			if t.After(lastTime) {
				lastTime = t
			}
		}

		if cwdVal, ok := item["cwd"].(string); ok && cwdVal != "" && cwd == "" {
			cwd = cwdVal
		}

		if explicit := extractMetaTitle(item); explicit != "" {
			title = explicit
		}

		if summaryVal, ok := item["summary"].(string); ok && summaryVal != "" && title == "" {
			title = strings.TrimSpace(summaryVal)
		}

		if typ == "message" && role == "user" && firstPrompt == "" {
			hasContent = true
			if arr, ok := item["content"].([]any); ok {
				for _, sub := range arr {
					if subMap, ok2 := sub.(map[string]any); ok2 {
						if txt, ok3 := subMap["text"].(string); ok3 && txt != "" {
							firstPrompt += txt
						}
					}
				}
			} else if str, ok := item["content"].(string); ok {
				firstPrompt = str
			}
		}

		if prov, ok := item["providerData"].(map[string]any); ok {
			if m, ok2 := prov["requestModelId"].(string); ok2 && m != "" {
				modelName = m
			} else if m, ok2 := prov["model"].(string); ok2 && m != "" {
				modelName = m
			}
		}
	}

	if !hasContent && title == "" {
		return nil, nil // 空白会话直接忽略
	}

	if title == "" {
		firstPrompt = cleanPromptText(firstPrompt)
		if len([]rune(firstPrompt)) > 40 {
			title = string([]rune(firstPrompt)[:40]) + "..."
		} else if firstPrompt != "" {
			title = firstPrompt
		} else {
			shortID := sessionID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			title = fmt.Sprintf("CodeBuddy 会话 (%s)", shortID)
		}
	}

	if firstTime.IsZero() {
		firstTime = modTime
	}
	if lastTime.IsZero() {
		lastTime = modTime
	}

	return &CBSessionSummary{
		ID:        sessionID,
		FilePath:  filePath,
		Title:     title,
		Cwd:       cwd,
		Model:     modelName,
		CreatedAt: firstTime,
		UpdatedAt: lastTime,
	}, nil
}

// ParseSessionTranscript 全量深度解析 CodeBuddy 的 .jsonl 对话流
// 完整提取 User 提问、AI 深度思考 (reasoning)、工具调用 (Bash/Edit/Read/MCP) 与最终回复
func ParseSessionTranscript(filePath string) ([]model.ChatMessage, model.TaskStatus, string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, model.StatusFinished, "", err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, model.StatusFinished, "", err
	}

	var (
		history       []model.ChatMessage
		currAssistant *model.ChatMessage
		status        = model.StatusFinished
		currentStage  string
		scanner       = bufio.NewScanner(f)
	)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 32<<20)
	home, _ := os.UserHomeDir()

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			continue
		}

		typ, _ := item["type"].(string)
		role, _ := item["role"].(string)
		lineID, _ := item["id"].(string)

		ts := fi.ModTime()
		if tsVal, ok := item["timestamp"].(float64); ok && tsVal > 0 {
			ts = time.UnixMilli(int64(tsVal))
		}

		// 1. 用户输入 (新的一轮开始)
		if role == "user" || (typ == "message" && role == "user") {
			if currAssistant != nil {
				finalizeAssistantMessage(currAssistant)
				history = append(history, *currAssistant)
				currAssistant = nil
			}

			textContent := extractTextContent(item["content"])
			atts := model.ExtractPromptAttachments(home, textContent)
			textContent = cleanPromptText(textContent)
			if textContent != "" || len(atts) > 0 {
				history = append(history, model.ChatMessage{
					ID:          fmt.Sprintf("msg-user-%d", len(history)),
					Role:        "user",
					Content:     textContent,
					Attachments: atts,
					CreatedAt:   ts,
					Status:      "completed",
				})
			}
			continue
		}

		// 2. 保证 currAssistant 容器存在
		if currAssistant == nil {
			currAssistant = &model.ChatMessage{
				ID:        fmt.Sprintf("msg-assistant-%d", len(history)),
				Role:      "assistant",
				CreatedAt: ts,
				Status:    "running",
				Parts:     []model.ChatPart{},
			}
		}

		// 3. 模型深度思考过程 (reasoning)
		if typ == "reasoning" {
			reasoningText := ""
			if rawArr, ok := item["rawContent"].([]any); ok {
				for _, sub := range rawArr {
					if subMap, ok2 := sub.(map[string]any); ok2 {
						if txt, ok3 := subMap["text"].(string); ok3 {
							reasoningText += txt
						}
					}
				}
			}
			if reasoningText == "" {
				if prov, ok := item["providerData"].(map[string]any); ok {
					if rStr, ok2 := prov["reasoning"].(string); ok2 {
						reasoningText = rStr
					}
				}
			}
			if reasoningText != "" {
				currentStage = "模型深度思考中"
				partID := fmt.Sprintf("part-reasoning-%d-%d", len(history), len(currAssistant.Parts))
				if lineID != "" {
					partID = "part-reasoning-" + lineID
				}
				currAssistant.Parts = append(currAssistant.Parts, model.ChatPart{
					ID:        partID,
					Kind:      "log",
					Text:      "💭 " + reasoningText,
					Status:    "completed",
					StartedAt: ts,
				})
			}
			continue
		}

		// 4. 工具调用 (function_call)
		if typ == "function_call" {
			toolName, _ := item["name"].(string)
			callID, _ := item["callId"].(string)
			if callID == "" {
				callID = lineID
			}

			argsStr := ""
			if str, ok := item["arguments"].(string); ok {
				argsStr = str
			} else if m, ok := item["arguments"].(map[string]any); ok {
				if b, bErr := json.Marshal(m); bErr == nil {
					argsStr = string(b)
				}
			}

			currentStage = fmt.Sprintf("调用工具: %s", toolName)
			currAssistant.Parts = append(currAssistant.Parts, model.ChatPart{
				ID:         fmt.Sprintf("part-tool-%s", callID),
				ToolCallID: callID,
				Kind:       "tool",
				Name:       toolName,
				Input:      argsStr,
				Status:     "running",
				StartedAt:  ts,
			})
			continue
		}

		// 5. 工具执行结果 (function_call_result)
		if typ == "function_call_result" {
			callID, _ := item["callId"].(string)
			if callID == "" {
				callID = lineID
			}
			toolName, _ := item["name"].(string)

			outputStr := extractToolOutput(item["output"])
			if outputStr == "" {
				if prov, ok := item["providerData"].(map[string]any); ok {
					if tr, ok2 := prov["toolResult"].(map[string]any); ok2 {
						if cStr, ok3 := tr["content"].(string); ok3 {
							outputStr = cStr
						}
					}
				}
			}

			state := "completed"
			if st, ok := item["status"].(string); ok {
				if st == "failed" || st == "error" {
					state = "failed"
				}
			}

			found := false
			for i := range currAssistant.Parts {
				if currAssistant.Parts[i].Kind == "tool" && (currAssistant.Parts[i].ToolCallID == callID || currAssistant.Parts[i].ID == fmt.Sprintf("part-tool-%s", callID)) {
					currAssistant.Parts[i].Output = outputStr
					currAssistant.Parts[i].Status = state
					currAssistant.Parts[i].EndedAt = &ts
					found = true
					break
				}
			}
			if !found {
				currAssistant.Parts = append(currAssistant.Parts, model.ChatPart{
					ID:         fmt.Sprintf("part-tool-%s", callID),
					ToolCallID: callID,
					Kind:       "tool",
					Name:       toolName,
					Output:     outputStr,
					Status:     state,
					StartedAt:  ts,
					EndedAt:    &ts,
				})
			}
			continue
		}

		// 6. 模型最终文本答复 (role == assistant)
		if role == "assistant" || (typ == "message" && role == "assistant") {
			textContent := extractTextContent(item["content"])
			if textContent != "" {
				if currAssistant.Content != "" {
					currAssistant.Content += "\n\n" + textContent
				} else {
					currAssistant.Content = textContent
				}
				partID := fmt.Sprintf("part-text-%d-%d", len(history), len(currAssistant.Parts))
				if lineID != "" {
					partID = "part-text-" + lineID
				}
				currAssistant.Parts = append(currAssistant.Parts, model.ChatPart{
					ID:        partID,
					Kind:      "text",
					Text:      textContent,
					Status:    "completed",
					StartedAt: ts,
				})
			}
			continue
		}
	}

	if currAssistant != nil {
		finalizeAssistantMessage(currAssistant)
		history = append(history, *currAssistant)
	}

	// 判定整体任务状态：若文件在最近 2 分钟内被修改，且最后一个 Part 仍在 running，标记为 RUNNING
	if len(history) > 0 {
		lastMsg := history[len(history)-1]
		if lastMsg.Role == "assistant" && len(lastMsg.Parts) > 0 {
			lastPart := lastMsg.Parts[len(lastMsg.Parts)-1]
			if lastPart.Status == "running" && time.Since(fi.ModTime()) < 2*time.Minute {
				status = model.StatusRunning
			}
		}
	}

	return history, status, currentStage, nil
}

// UpdateSessionTitle 同步更新 CodeBuddy 会话标题（在线 Jobs API + 本地 transcript ai-title 事件）
func UpdateSessionTitle(sessionID, title string) error {
	cleanTitle := strings.TrimSpace(title)
	if sessionID == "" || cleanTitle == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if client, jobs, jErr := FindJobsBySession(ctx, sessionID); client != nil && jErr == nil {
		for _, job := range jobs {
			_, _ = client.Rename(ctx, job.ID, cleanTitle)
		}
	}
	cancel()

	filePath := FindSessionFile(sessionID)
	if filePath == "" {
		return nil
	}
	if summary, err := inspectSessionMeta(filePath, sessionID, time.Now()); err == nil && summary != nil && summary.Title == cleanTitle {
		return nil
	}
	entry := map[string]any{
		"type":       "ai-title",
		"aiTitle":    cleanTitle,
		"session_id": sessionID,
		"timestamp":  time.Now().UnixMilli(),
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filePath, os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// DeleteSession 彻底删除指定 CodeBuddy 会话
// 1. 若本地 Jobs HTTP API 在线，先停止并删除关联的后台作业，防止进程回写复活
// 2. 调用 CLI codebuddy rm <id> 移除后台作业记录
// 3. 物理清理 ~/.codebuddy/projects/*/<sessionID>* 磁盘 transcript 与缓存
func DeleteSession(sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("sessionID 不能为空")
	}

	// 1. 停止并删除在线 Jobs API 中的关联后台作业
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	if client, jobs, jErr := FindJobsBySession(ctx, sessionID); client != nil && jErr == nil {
		for _, job := range jobs {
			if job.Alive {
				_ = client.Stop(ctx, job.ID)
			}
			_ = client.Delete(ctx, job.ID)
		}
	}
	cancel()

	// 2. 调用 CLI 移除作业视图
	if cbBin, err := LookCodeBuddyPath(); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = exec.CommandContext(ctx, cbBin, "rm", sessionID).Run()
		cancel()
	}

	// 3. 物理删除磁盘 transcript 与工具缓存目录
	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, "/\\\x00") {
		return fmt.Errorf("invalid sessionID: %q", sessionID)
	}
	cbHome := GetCodeBuddyHome()
	if cbHome == "" {
		return nil
	}
	projectsDir := filepath.Join(cbHome, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil
	}

	for _, pe := range entries {
		if !pe.IsDir() {
			continue
		}
		projDir := filepath.Join(projectsDir, pe.Name())
		// 删除 <sessionID>.jsonl
		jsonlFile := filepath.Join(projDir, sessionID+".jsonl")
		if _, err := os.Stat(jsonlFile); err == nil {
			_ = os.Remove(jsonlFile)
		}
		// 删除 <sessionID> 文件夹 (如 tool-results)
		subDir := filepath.Join(projDir, sessionID)
		if fi, err := os.Stat(subDir); err == nil && fi.IsDir() {
			_ = os.RemoveAll(subDir)
		}
	}

	return nil
}

func finalizeAssistantMessage(m *model.ChatMessage) {
	if m == nil {
		return
	}
	hasRunning := false
	for _, p := range m.Parts {
		if p.Status == "running" {
			hasRunning = true
			break
		}
	}
	if !hasRunning {
		m.Status = "completed"
	}
}

func extractTextContent(v any) string {
	if v == nil {
		return ""
	}
	if arr, ok := v.([]any); ok {
		var sb strings.Builder
		for _, sub := range arr {
			if subMap, ok2 := sub.(map[string]any); ok2 {
				if txt, ok3 := subMap["text"].(string); ok3 {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	}
	if str, ok := v.(string); ok {
		return str
	}
	return ""
}

func extractToolOutput(v any) string {
	if v == nil {
		return ""
	}
	if str, ok := v.(string); ok {
		return str
	}
	if m, ok := v.(map[string]any); ok {
		if txt, ok2 := m["text"].(string); ok2 {
			return txt
		}
		if b, err := json.Marshal(m); err == nil {
			return string(b)
		}
	}
	return fmt.Sprintf("%v", v)
}

func cleanPromptText(s string) string {
	s = strings.TrimSpace(s)
	// 清理常见结构化提示词包装标签
	for _, tag := range []string{"<user_request>", "</user_request>", "<instructions>", "</instructions>"} {
		s = strings.ReplaceAll(s, tag, "")
	}
	return model.StripPromptAttachmentNotes(s)
}
