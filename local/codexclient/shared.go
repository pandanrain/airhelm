package codexclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/pandanrain/airhelm/local/model"
)

// DetectSharedSocket 探查本机正在运行的 Codex 共享 Unix socket
func DetectSharedSocket() string {
	if sock := os.Getenv("CODEX_APP_SERVER_SOCKET"); sock != "" {
		if fi, err := os.Stat(sock); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return sock
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	defaultSock := filepath.Join(home, ".codex", "app-server-control", "app-server-control.sock")
	if fi, err := os.Stat(defaultSock); err == nil && fi.Mode()&os.ModeSocket != 0 {
		return defaultSock
	}
	return ""
}

// OpenShared attaches to an explicitly selected local host. It never starts a second app-server.
func OpenShared(socket string) (*Client, error) {
	if !filepath.IsAbs(socket) {
		return nil, fmt.Errorf("Codex 共享宿主需要配置绝对路径的 Unix socket")
	}
	fi, err := os.Stat(socket)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return nil, fmt.Errorf("Codex 共享宿主 socket 不可用")
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dial net.Dialer
			return dial.DialContext(ctx, "unix", socket)
		},
	}
	ws, resp, err := dialer.Dial("ws://localhost/", nil)
	if err != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return nil, fmt.Errorf("无法连接 Codex 共享宿主: %w", err)
	}
	ws.SetReadLimit(64 << 20)
	c := &Client{
		shared: true,
		stdin:  ws,
		readMessage: func() ([]byte, error) {
			_, payload, err := ws.ReadMessage()
			return payload, err
		},
		writeMessage: func(data []byte) error {
			_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
			return ws.WriteMessage(websocket.TextMessage, data)
		},
	}
	if err := c.initialize(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) Changes() <-chan struct{} { return c.changes }
func (c *Client) Done() <-chan struct{}    { return c.doneCh }

type NativeInput struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
	Path string `json:"path,omitempty"`
}

type NativeItem struct {
	ID               string        `json:"id"`
	Type             string        `json:"type"`
	Text             string        `json:"text"`
	Content          []NativeInput `json:"content"`
	Status           string        `json:"status"`
	Command          string        `json:"command"`
	AggregatedOutput string        `json:"aggregatedOutput"`
	Tool             string        `json:"tool"`
	Summary          []string      `json:"summary"`
}

type NativeTurn struct {
	ID        string       `json:"id"`
	Status    string       `json:"status"`
	StartedAt int64        `json:"startedAt"`
	Items     []NativeItem `json:"items"`
}

type NativeQueueItem struct {
	ID                  string        `json:"id"`
	ClientUserMessageID string        `json:"clientUserMessageId"`
	Input               []NativeInput `json:"input"`
}

type SubmitOptions struct {
	Attachments []model.TaskAttachment
	Model       string
	Effort      string
	Env         string
}

const legacyTurnCursorPrefix = "gov-legacy-turn:"

func (c *Client) Turns(ctx context.Context, threadID, cursor string, limit int, view string) ([]NativeTurn, string, error) {
	if before, legacy := strings.CutPrefix(cursor, legacyTurnCursorPrefix); legacy {
		return c.legacyTurns(ctx, threadID, before, limit, view)
	}
	params := map[string]any{
		"threadId": threadID, "limit": limit, "sortDirection": "desc", "itemsView": view,
	}
	if cursor != "" {
		params["cursor"] = cursor
	}
	var page struct {
		Data       *[]NativeTurn `json:"data"`
		NextCursor string        `json:"nextCursor"`
	}
	err := c.Call(ctx, "thread/turns/list", params, &page)
	if err != nil {
		var rpc *jsonRPCError
		if cursor == "" && errors.As(err, &rpc) && rpc.Code == -32601 {
			return c.legacyTurns(ctx, threadID, "", limit, view)
		}
		return nil, "", err
	}
	if page.Data == nil {
		return nil, "", fmt.Errorf("Codex 未返回历史快照")
	}
	return *page.Data, page.NextCursor, nil
}

// Older history stores return chronological turns through thread/read.
func (c *Client) legacyTurns(ctx context.Context, threadID, before string, limit int, view string) ([]NativeTurn, string, error) {
	thread, err := c.ReadThread(ctx, threadID, true)
	if err != nil {
		return nil, "", err
	}
	if thread.ID != threadID {
		return nil, "", fmt.Errorf("Codex 返回了其他会话的历史")
	}
	end := len(thread.Turns)
	if before != "" {
		end = slices.IndexFunc(thread.Turns, func(turn NativeTurn) bool { return turn.ID == before })
		if end < 0 {
			return nil, "", fmt.Errorf("Codex 历史分页游标已失效")
		}
	}
	if limit <= 0 {
		limit = 50
	}
	start := max(0, end-limit)
	turns := thread.Turns[start:end]
	slices.Reverse(turns)
	if view == "notLoaded" {
		for i := range turns {
			turns[i].Items = nil
		}
	}
	if start > 0 && turns[len(turns)-1].ID != "" {
		return turns, legacyTurnCursorPrefix + turns[len(turns)-1].ID, nil
	}
	return turns, "", nil
}

func (c *Client) Queue(ctx context.Context, threadID string) ([]NativeQueueItem, error) {
	var items []NativeQueueItem
	params := map[string]any{"threadId": threadID}
	for {
		var page struct {
			Data       []NativeQueueItem `json:"data"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := c.Call(ctx, "thread/queue/list", params, &page); err != nil {
			return nil, err
		}
		items = append(items, page.Data...)
		if page.NextCursor == "" {
			return items, nil
		}
		if page.NextCursor == params["cursor"] {
			return nil, fmt.Errorf("Codex 队列返回重复分页游标")
		}
		params["cursor"] = page.NextCursor
	}
}

// Submit uses a stable command ID so reconnects identify the same user input.
func (c *Client) Submit(ctx context.Context, threadID, commandID, prompt, expectedTurn string, attachments ...model.TaskAttachment) error {
	return c.SubmitWithOptions(ctx, threadID, commandID, prompt, expectedTurn, SubmitOptions{Attachments: attachments})
}

func (c *Client) SubmitWithOptions(ctx context.Context, threadID, commandID, prompt, expectedTurn string, options SubmitOptions) error {
	thread, err := c.loadedThread(ctx, threadID)
	if err != nil {
		return err
	}
	inputs := []NativeInput{{Type: "text", Text: prompt}}
	for _, att := range options.Attachments {
		if att.Path != "" {
			path := att.Path
			if !filepath.IsAbs(path) {
				path = filepath.Join(thread.Cwd, path)
			}
			inputs = append(inputs, NativeInput{Type: "localImage", Path: path})
		} else if att.URL != "" {
			inputs = append(inputs, NativeInput{Type: "image", URL: att.URL})
		}
	}
	params := map[string]any{"threadId": threadID, "clientUserMessageId": commandID, "input": inputs}
	metadata := make(map[string]string)
	if options.Env != "" {
		metadata["gov.environment"] = options.Env
	}
	if options.Model != "" {
		metadata["gov.requested_model"] = options.Model
	}
	if options.Effort != "" {
		metadata["gov.requested_effort"] = options.Effort
	}
	switch thread.Status {
	case "active":
		if expectedTurn == "" {
			if len(metadata) > 0 {
				params["responsesapiClientMetadata"] = metadata
			}
			return c.Call(ctx, "thread/queue/add", params, nil)
		}
		turnID, err := c.activeTurn(ctx, threadID)
		if err != nil {
			return err
		}
		if turnID != expectedTurn {
			return fmt.Errorf("Codex 当前轮次已切换")
		}
		params["expectedTurnId"] = expectedTurn
		return c.Call(ctx, "turn/steer", params, nil)
	case "idle":
		if expectedTurn != "" {
			return fmt.Errorf("Codex 当前没有可插话的轮次")
		}
		queued, err := c.Queue(ctx, threadID)
		if err != nil {
			return err
		}
		if len(queued) > 0 {
			if len(metadata) > 0 {
				params["responsesapiClientMetadata"] = metadata
			}
			return c.Call(ctx, "thread/queue/add", params, nil)
		}
		if len(metadata) > 0 {
			params["responsesapiClientMetadata"] = metadata
		}
		if options.Model != "" {
			params["model"] = options.Model
		}
		if options.Effort != "" {
			params["effort"] = options.Effort
		}
		return c.Call(ctx, "turn/start", params, nil)
	default:
		return fmt.Errorf("Codex 宿主未确认会话状态，不能发送")
	}
}

func (c *Client) loadedThread(ctx context.Context, id string) (*ThreadInfo, error) {
	thread, err := c.ReadThread(ctx, id, false)
	if err != nil {
		return nil, err
	}
	if thread.ID != id || (thread.Status != "active" && thread.Status != "idle") {
		// 若会话处于未加载状态 (notLoaded)，调用官方 thread/resume 载入内存
		if err := c.Call(ctx, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true}, nil); err == nil {
			if t, err := c.ReadThread(ctx, id, false); err == nil && t.ID == id && (t.Status == "active" || t.Status == "idle") {
				return t, nil
			}
		}
		return nil, fmt.Errorf("Codex 宿主未确认加载该会话")
	}
	return thread, nil
}

func (c *Client) activeTurn(ctx context.Context, threadID string) (string, error) {
	turns, _, err := c.Turns(ctx, threadID, "", 1, "notLoaded")
	if err != nil {
		return "", err
	}
	if len(turns) != 1 || turns[0].Status != "inProgress" || turns[0].ID == "" {
		return "", fmt.Errorf("Codex 当前没有可操作的轮次")
	}
	return turns[0].ID, nil
}

func (c *Client) Interrupt(ctx context.Context, threadID, expectedTurn string) error {
	thread, err := c.loadedThread(ctx, threadID)
	if err != nil {
		return err
	}
	if thread.Status != "active" {
		return fmt.Errorf("Codex 当前没有可中止的轮次")
	}
	turn, err := c.activeTurn(ctx, threadID)
	if err != nil {
		return err
	}
	if expectedTurn == "" || turn != expectedTurn {
		return fmt.Errorf("Codex 当前轮次已切换")
	}
	return c.Call(ctx, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": expectedTurn}, nil)
}

// InterruptLatest interrupts whichever turn is currently active on threadID.
func (c *Client) InterruptLatest(ctx context.Context, threadID string) error {
	turn, err := c.activeTurn(ctx, threadID)
	if err != nil {
		return err
	}
	return c.Call(ctx, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": turn}, nil)
}

func (c *Client) QueueAction(ctx context.Context, method, threadID, queuedID string) error {
	if queuedID == "" {
		return fmt.Errorf("缺少已确认的原生队列 ID")
	}
	if _, err := c.loadedThread(ctx, threadID); err != nil {
		return err
	}
	return c.Call(ctx, method, map[string]any{"threadId": threadID, "queuedSubmissionId": queuedID}, nil)
}

func DisplayInput(input []NativeInput) (string, []model.TaskAttachment) {
	var texts []string
	var attachments []model.TaskAttachment
	for _, item := range input {
		switch item.Type {
		case "text":
			texts = append(texts, item.Text)
		case "localImage":
			if item.Path != "" {
				attachments = append(attachments, model.TaskAttachment{Name: filepath.Base(item.Path), Path: item.Path, Type: "image/" + strings.TrimPrefix(filepath.Ext(item.Path), ".")})
			}
		case "image":
			if item.URL != "" {
				attachments = append(attachments, model.TaskAttachment{Name: "截图", URL: item.URL, Type: "image/"})
			}
		}
	}
	return strings.Join(texts, "\n"), attachments
}

// ProjectTurns preserves native IDs and stream order, including repeated prompt text.
func ProjectTurns(turns []NativeTurn, fallbackTime time.Time) []model.ChatMessage {
	var history []model.ChatMessage
	for i := len(turns) - 1; i >= 0; i-- {
		turn := turns[i]
		ts := fallbackTime
		if turn.StartedAt > 0 {
			ts = time.Unix(turn.StartedAt, 0)
		}
		status := map[string]string{"inProgress": "running", "completed": "completed", "failed": "failed", "interrupted": "stopped"}[turn.Status]
		var answer *model.ChatMessage
		for _, item := range turn.Items {
			if item.Type == "userMessage" {
				text, attachments := DisplayInput(item.Content)
				msg := model.ChatMessage{ID: item.ID, Role: "user", Content: text, CreatedAt: ts, Attachments: attachments}
				model.EnrichOrchMessage(&msg)
				history = append(history, msg)
				answer = nil
				continue
			}
			part := model.ChatPart{ID: item.ID, StartedAt: ts, Status: status}
			switch item.Type {
			case "agentMessage", "plan":
				part.Kind, part.Text = "text", item.Text
			case "reasoning":
				summary := strings.TrimSpace(strings.Join(item.Summary, "\n"))
				if summary == "" {
					continue
				}
				part.Kind, part.Text = "log", summary
			case "commandExecution", "mcpToolCall", "dynamicToolCall", "fileChange":
				part.Kind, part.Name, part.Input, part.Output = "tool", item.Type, item.Command, item.AggregatedOutput
				if item.Tool != "" {
					part.Name = item.Tool
				}
				if item.Status != "" {
					part.Status = item.Status
					if part.Status == "inProgress" {
						part.Status = "running"
					}
				}
			default:
				continue
			}
			if answer == nil {
				history = append(history, model.ChatMessage{ID: "codex:" + item.ID, ExecutionID: turn.ID, Role: "assistant", CreatedAt: ts, Status: status})
				answer = &history[len(history)-1]
			}
			answer.Parts = append(answer.Parts, part)
			if part.Kind == "text" && part.Text != "" {
				answer.Content = strings.TrimSpace(answer.Content + "\n\n" + part.Text)
			}
		}
	}
	return history
}
