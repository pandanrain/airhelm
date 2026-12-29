package executor

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
)

// streamTranscript normalizes CLI output into a turn-local snapshot. Text deltas
// are appended verbatim; snapshots replace their own block, never the transcript.
// Unknown output remains inspectable as logs rather than becoming assistant prose.
type streamTranscript struct {
	message       model.ChatMessage
	indexes       map[string]int
	activeMessage string
	engineHint    string
	sequence      int
	err           string
	onSessionID   func(engine, sessionID string)
	sessionOnce   sync.Once
}

func newStreamTranscript(id string, now time.Time) *streamTranscript {
	return newStreamTranscriptWithEngine(id, "", now)
}

func newStreamTranscriptWithEngine(id, engineHint string, now time.Time) *streamTranscript {
	return &streamTranscript{
		message:       model.ChatMessage{ID: id, ExecutionID: id, Role: "assistant", Status: "running", CreatedAt: now},
		indexes:       map[string]int{},
		activeMessage: "message",
		engineHint:    engineHint,
	}
}
func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func value(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch x := v.(type) {
			case string:
				if x != "" {
					return x
				}
			case float64:
				return fmt.Sprint(x)
			}
		}
	}
	return ""
}
func intVal(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch x := v.(type) {
			case float64:
				if x > 0 {
					return int(x)
				}
			case int:
				if x > 0 {
					return x
				}
			}
		}
	}
	return 0
}
func floatVal(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if x, ok := v.(float64); ok && x > 0 {
				return x
			}
		}
	}
	return 0
}
func (s *streamTranscript) mergeUsage(u map[string]any, costUSD float64) {
	if u == nil && costUSD <= 0 {
		return
	}
	inTok := intVal(u, "input_tokens", "inputTokens", "prompt_tokens", "promptTokens")
	outTok := intVal(u, "output_tokens", "outputTokens", "completion_tokens", "completionTokens")
	cacheTok := intVal(u, "cache_read_input_tokens", "cached_input_tokens", "cacheReadTokens", "cachedTokens")
	totTok := intVal(u, "total_tokens", "totalTokens")
	if costUSD <= 0 && u != nil {
		costUSD = floatVal(u, "cost_usd", "costUsd", "total_cost_usd")
	}
	if inTok == 0 && outTok == 0 && cacheTok == 0 && totTok == 0 && costUSD <= 0 {
		return
	}
	if s.message.Usage == nil {
		s.message.Usage = &model.TokenUsage{}
	}
	if inTok > s.message.Usage.InputTokens {
		s.message.Usage.InputTokens = inTok
	}
	if outTok > s.message.Usage.OutputTokens {
		s.message.Usage.OutputTokens = outTok
	}
	if cacheTok > s.message.Usage.CacheReadTokens {
		s.message.Usage.CacheReadTokens = cacheTok
	}
	if totTok > s.message.Usage.TotalTokens {
		s.message.Usage.TotalTokens = totTok
	}
	if s.message.Usage.TotalTokens == 0 {
		s.message.Usage.TotalTokens = s.message.Usage.InputTokens + s.message.Usage.OutputTokens + s.message.Usage.CacheReadTokens
	}
	if costUSD > s.message.Usage.CostUSD {
		s.message.Usage.CostUSD = costUSD
	}
}
func displayValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
func bounded(s string) string {
	if len(s) <= 16000 {
		return s
	}
	r := []rune(s)
	if len(r) > 16000 {
		return string(r[:4000]) + "\n\n…（中间日志已省略，保留最新输出）…\n\n" + string(r[len(r)-12000:])
	}
	return s
}
func (s *streamTranscript) part(key, kind string, now time.Time) *model.ChatPart {
	if i, ok := s.indexes[key]; ok {
		return &s.message.Parts[i]
	}
	s.sequence++
	s.indexes[key] = len(s.message.Parts)
	s.message.Parts = append(s.message.Parts, model.ChatPart{ID: fmt.Sprintf("%s:%d", s.message.ID, s.sequence), Kind: kind, StartedAt: now})
	return &s.message.Parts[len(s.message.Parts)-1]
}
func (s *streamTranscript) text(key, text string, delta bool, now time.Time) {
	if text == "" {
		return
	}
	p := s.part("text:"+key, "text", now)
	if delta {
		p.Text += text
	} else {
		p.Text = text
	}
}
func (s *streamTranscript) log(text string, now time.Time) {
	if text == "" {
		return
	}
	clean := strings.TrimSpace(text)
	if isIgnorableRuntimeLogLine(clean) {
		return
	}
	if clean == "error: interrupted" || strings.HasPrefix(clean, "error: interrupted") {
		text = "⏸️ 任务执行已平滑暂停，工作区现场已完整落盘"
	}
	// Group adjacent raw lines, keeping the tail bounded without unbounded block growth.
	if n := len(s.message.Parts); n > 0 && s.message.Parts[n-1].Kind == "log" {
		p := &s.message.Parts[n-1]
		p.Text = bounded(p.Text + "\n" + text)
		return
	}
	p := s.part(fmt.Sprintf("log:%d", s.sequence), "log", now)
	p.Text = bounded(text)
}
func (s *streamTranscript) tool(id, name string, input, output any, status string, now time.Time) {
	if id == "" {
		// Only associate an ID-less result when there is one unambiguous active call.
		candidate := ""
		count := 0
		for key, i := range s.indexes {
			p := s.message.Parts[i]
			if p.Kind == "tool" && p.Status == "running" && (name == "" || p.Name == name) {
				candidate = key
				count++
			}
		}
		if count == 1 {
			id = strings.TrimPrefix(candidate, "tool:")
		} else {
			id = fmt.Sprintf("anonymous:%d", s.sequence)
		}
	}
	p := s.part("tool:"+id, "tool", now)
	p.ToolCallID = id
	if name != "" {
		p.Name = name
	}
	if p.Name == "" {
		p.Name = "工具调用"
	}
	if input != nil {
		p.Input = bounded(displayValue(input))
	}
	if output != nil {
		p.Output = bounded(displayValue(output))
	}
	// An echoed start must not reopen an already completed tool.
	if p.Status != "" && p.Status != "running" && status == "running" {
		return
	}
	p.Status = status
	if status != "running" {
		p.EndedAt = &now
	}
}
func (s *streamTranscript) content() string {
	var texts []string
	for _, p := range s.message.Parts {
		if p.Kind == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n\n")
}
func (s *streamTranscript) result(text string, now time.Time) {
	if text == "" {
		return
	}
	var textIndexes []int
	for i, p := range s.message.Parts {
		if p.Kind == "text" {
			textIndexes = append(textIndexes, i)
		}
	}
	if len(textIndexes) == 0 {
		s.text("result", text, false, now)
		return
	}
	// Final result frequently repeats the assistant message. If there was a single
	// partial text block, the final snapshot also supplies any missing suffix.
	if len(textIndexes) == 1 {
		s.message.Parts[textIndexes[0]].Text = text
		return
	}
	if strings.TrimSpace(s.content()) == strings.TrimSpace(text) {
		return
	}
	last := &s.message.Parts[textIndexes[len(textIndexes)-1]]
	if strings.HasPrefix(text, last.Text) {
		last.Text = text
		return
	}
	// 当多段回复后的最终结论为独立内容时，不可丢弃，按独立结果段落追加
	if !strings.Contains(s.content(), text) {
		s.text(fmt.Sprintf("result:%d", s.sequence+1), text, false, now)
	}
}
func (s *streamTranscript) fail(e any, now time.Time) {
	text := value(object(e), "message")
	if text == "" {
		text = displayValue(e)
	}
	if text == "" {
		text = "模型执行失败"
	}
	s.err = bounded(text)
	s.log(s.err, now)
}
func (s *streamTranscript) consume(line string, now time.Time) {
	var e map[string]any
	if json.Unmarshal([]byte(line), &e) != nil || e == nil {
		s.log(line, now)
		return
	}

	// 捕获底层会话 UUID 并触发双向反向注册 (Antigravity / Codex)
	if convID := value(e, "conversation_id"); convID != "" {
		if s.onSessionID != nil {
			s.sessionOnce.Do(func() {
				s.onSessionID("antigravity", convID)
			})
		}
	}
	if value(e, "type") == "session_meta" {
		p := object(e["payload"])
		if sid := value(p, "session_id", "id"); sid != "" {
			if s.onSessionID != nil {
				s.sessionOnce.Do(func() {
					s.onSessionID("codex", sid)
				})
			}
		}
	} else if value(e, "type") == "thread.started" {
		if tid := value(e, "thread_id"); tid != "" {
			if s.onSessionID != nil {
				s.sessionOnce.Do(func() {
					s.onSessionID("codex", tid)
				})
			}
		}
	} else if value(e, "type") == "system" && value(e, "subtype") == "init" {
		if sid := value(e, "session_id", "uuid"); sid != "" {
			if s.onSessionID != nil {
				eng := "codebuddy"
				if s.engineHint != "" && s.engineHint != "codebuddy" {
					eng = s.engineHint
				}
				s.sessionOnce.Do(func() {
					s.onSessionID(eng, sid)
				})
			}
		}
	} else if value(e, "type") == "session-meta" {
		if sid := value(e, "sessionId", "session_id"); sid != "" {
			if s.onSessionID != nil {
				s.sessionOnce.Do(func() {
					s.onSessionID("codebuddy", sid)
				})
			}
		}
	} else if typ := value(e, "type"); typ == "session" || typ == "final" {
		if sid := value(e, "sessionId", "session_id"); sid != "" {
			if strings.HasPrefix(sid, "session-") {
				if s.onSessionID != nil {
					s.sessionOnce.Do(func() {
						s.onSessionID("deepseek", sid)
					})
				}
			} else if typ == "session" && s.engineHint != "" && s.engineHint != "deepseek" {
				if s.onSessionID != nil {
					s.sessionOnce.Do(func() {
						s.onSessionID(s.engineHint, sid)
					})
				}
			}
		}
	}

	if value(e, "event") == "step_update" {
		u := object(e["step_update"])
		key := value(u, "step_id", "id", "step_index")
		if key == "" {
			key = "response"
		}
		switch value(u, "step_type") {
		case "agent_response":
			if delta, ok := u["text_delta"].(string); ok {
				s.text("agy:"+key, delta, true, now)
			} else {
				s.text("agy:"+key, value(u, "text", "response"), false, now)
			}
		case "tool":
			info := object(u["tool_info"])
			id := value(u, "step_id", "id", "step_index")
			if id == "" {
				id = value(info, "id", "tool_call_id")
			}
			name := value(info, "name")
			if name == "" {
				name = value(u, "tool_name")
			}
			state := "running"
			switch value(u, "state") {
			case "DONE", "COMPLETED":
				state = "completed"
			case "ERROR", "FAILED":
				state = "failed"
			}
			s.tool(id, name, info["parameters"], info["output"], state, now)
		default:
			if msg := value(u, "message", "text", "description", "thought"); msg != "" {
				s.log(msg, now)
			}
		}
		return
	}
	if value(e, "event") == "result" {
		res := object(e["result"])
		s.mergeUsage(object(res["usage"]), floatVal(res, "total_cost_usd", "cost_usd", "costUsd"))
		resp := value(res, "response")
		if resp != "" {
			s.result(resp, now)
		} else if denied, ok := res["denied_actions"].([]any); ok && len(denied) > 0 && strings.TrimSpace(s.content()) == "" {
			s.err = "Antigravity headless 模式工具权限被拒绝，未产出分析结果"
		} else if errText := value(res, "error"); errText != "" && strings.TrimSpace(s.content()) == "" {
			s.err = bounded(errText)
		}
		return
	}
	typ := value(e, "type")
	if typ == "stream_event" {
		e = object(e["event"])
		typ = value(e, "type")
	}
	switch typ {
	case "message_start":
		msgObj := object(e["message"])
		s.mergeUsage(object(msgObj["usage"]), 0)
		s.activeMessage = value(msgObj, "id")
		if s.activeMessage == "" {
			s.activeMessage = fmt.Sprintf("message:%d", s.sequence)
		}
	case "content_block_start":
		b := object(e["content_block"])
		key := s.activeMessage + ":" + value(e, "index")
		if value(b, "type") == "text" {
			s.text(key, value(b, "text"), false, now)
		}
		if value(b, "type") == "tool_use" {
			s.tool(value(b, "id"), value(b, "name"), b["input"], nil, "running", now)
		}
	case "content_block_delta":
		d := object(e["delta"])
		if value(d, "type") == "text_delta" {
			s.text(s.activeMessage+":"+value(e, "index"), value(d, "text"), true, now)
		}
	case "assistant", "user":
		msg := object(e["message"])
		key := value(msg, "id")
		if key == "" {
			key = s.activeMessage
		}
		blocks, _ := msg["content"].([]any)
		for i, b := range blocks {
			c := object(b)
			switch value(c, "type") {
			case "text":
				if typ == "assistant" {
					s.text(fmt.Sprintf("%s:%d", key, i), value(c, "text"), false, now)
				}
			case "thinking":
				if thk := value(c, "thinking"); thk != "" {
					s.log("💭 "+thk, now)
				}
			case "tool_use":
				s.tool(value(c, "id"), value(c, "name"), c["input"], nil, "running", now)
			case "tool_result":
				state := "completed"
				if c["is_error"] == true {
					state = "failed"
				}
				s.tool(value(c, "tool_use_id"), "", nil, c["content"], state, now)
			}
		}
	case "function_call":
		s.tool(value(e, "callId", "id"), value(e, "name"), e["arguments"], nil, "running", now)
	case "function_call_result":
		state := "completed"
		if value(e, "status") == "failed" || value(e, "status") == "error" || e["is_error"] == true {
			state = "failed"
		}
		output := e["output"]
		if m := object(output); m != nil && m["text"] != nil {
			output = m["text"]
		}
		s.tool(value(e, "callId", "id"), value(e, "name"), nil, output, state, now)
	case "reasoning":
		rawContent, _ := e["rawContent"].([]any)
		for _, rc := range rawContent {
			if rcMap, ok := rc.(map[string]any); ok {
				if txt, ok := rcMap["text"].(string); ok && txt != "" {
					s.log("💭 "+txt, now)
				}
			}
		}
		if prov := object(e["providerData"]); prov != nil {
			if rStr := value(prov, "reasoning"); rStr != "" {
				s.log("💭 "+rStr, now)
			}
		}
	case "message":
		role := value(e, "role")
		if role == "assistant" {
			blocks, _ := e["content"].([]any)
			for i, b := range blocks {
				c := object(b)
				if value(c, "type") == "output_text" {
					s.text(fmt.Sprintf("%s:%d", value(e, "id"), i), value(c, "text"), false, now)
				}
			}
		}
	case "tool_use":
		s.tool(value(e, "id", "tool_call_id"), value(e, "name"), e["input"], nil, "running", now)
	case "tool_result":
		state := "completed"
		if e["is_error"] == true || value(e, "status") == "error" || value(e, "status") == "failed" {
			state = "failed"
		}
		output := e["error"]
		if output == nil {
			output = e["output"]
		}
		if output == nil {
			output = e["result"]
		}
		if output == nil {
			output = e["content"]
		}
		id := value(e, "tool_use_id", "tool_call_id", "callId", "id")
		s.tool(id, value(e, "name"), nil, output, state, now)
	case "tool_call":
		s.tool(value(e, "callId", "id"), value(e, "tool", "name"), e["input"], nil, "running", now)
	case "thinking":
		if txt := value(e, "text"); txt != "" {
			s.log("💭 "+txt, now)
		}
	case "text":
		if txt := value(e, "text"); txt != "" {
			s.text(fmt.Sprintf("dsh:%d", len(s.message.Parts)), txt, false, now)
		}
	case "final":
		if reason := object(e["reason"]); value(reason, "kind") == "error" {
			errVal := reason["error"]
			if errVal == nil {
				errVal = "DeepSeek Harness 执行失败"
			}
			s.fail(errVal, now)
		} else if txt := value(e, "text"); txt != "" {
			s.result(txt, now)
		}
	case "result":
		s.mergeUsage(object(e["usage"]), floatVal(e, "total_cost_usd", "cost_usd", "costUsd"))
		if e["is_error"] == true {
			s.fail(e["result"], now)
		} else {
			s.result(value(e, "result"), now)
		}
	case "item.started", "item.updated", "item.completed":
		item := object(e["item"])
		id := value(item, "id")
		switch value(item, "type") {
		case "agent_message":
			s.text("codex:"+id, value(item, "text"), false, now)
		case "command_execution", "mcp_tool_call", "file_change", "web_search":
			state := "running"
			if typ == "item.completed" {
				state = "completed"
			}
			if value(item, "status") == "failed" || (item["exit_code"] != nil && item["exit_code"] != float64(0)) {
				state = "failed"
			}
			name := value(item, "tool", "type")
			input := item["command"]
			if input == nil {
				input = item["arguments"]
			}
			if input == nil {
				input = item["changes"]
			}
			if input == nil {
				input = item["query"]
			}
			output := item["aggregated_output"]
			if output == nil {
				output = item["result"]
			}
			if item["error"] != nil {
				output = item["error"]
				state = "failed"
			}
			s.tool("codex:"+id, name, input, output, state, now)
		case "reasoning", "todo_list": // Not assistant prose.
		default:
			if msg := value(item, "text", "message"); msg != "" {
				s.log(msg, now)
			}
		}
	case "error", "turn.failed":
		err := e["error"]
		if err == nil {
			err = e["message"]
		}
		s.fail(err, now)
	case "message_delta", "turn.completed", "turn-metrics":
		s.mergeUsage(object(e["usage"]), floatVal(e, "total_cost_usd", "cost_usd", "costUsd"))
		if metrics := object(e["metrics"]); metrics != nil {
			s.mergeUsage(metrics, floatVal(metrics, "total_cost_usd", "cost_usd", "costUsd"))
		}
	case "system", "init", "session", "status", "message_stop", "content_block_stop", "thread.started", "turn.started", "ai-title", "summary", "file-history-snapshot":
		// Lifecycle metadata has no chat content.
	default:
		if strings.HasPrefix(strings.TrimSpace(line), "{") {
			if msg := value(e, "message", "text", "description"); msg != "" {
				s.log(msg, now)
			}
		} else {
			s.log(line, now)
		}
	}
}
func (s *streamTranscript) snapshot() model.ChatMessage {
	s.message.Content = s.content()
	return model.CloneChatMessage(s.message)
}
func finishMessage(m *model.ChatMessage, status string, now time.Time) {
	m.Status = status
	m.EndedAt = &now
	for i := range m.Parts {
		p := &m.Parts[i]
		if p.Kind == "tool" && p.Status == "running" {
			p.Status = "interrupted"
			p.EndedAt = &now
		}
	}
}

// ErrIdleTimeout 表示模型子进程在设定时间内无任何输出
var ErrIdleTimeout = fmt.Errorf("模型输出空闲超时")

// ErrMaxDuration 表示模型子进程单轮执行超出设定的总时长上限
var ErrMaxDuration = fmt.Errorf("模型单轮执行总时长超时")

// Publish snapshots at a bounded rate even when the CLI pauses between chunks.
// The scanner has one owner; cmd.Wait remains the executor's responsibility.
func readTranscript(r io.Reader, s *streamTranscript, publish func(model.ChatMessage)) error {
	return readTranscriptWithIdleTimeout(r, s, 0, publish)
}

func readTranscriptWithIdleTimeout(r io.Reader, s *streamTranscript, idleTimeout time.Duration, publish func(model.ChatMessage)) error {
	return readTranscriptWithIdleTimeoutAndGuard(r, s, idleTimeout, nil, publish)
}

func readTranscriptWithIdleTimeoutAndGuard(r io.Reader, s *streamTranscript, idleTimeout time.Duration, shouldPauseIdle func() bool, publish func(model.ChatMessage)) error {
	return readTranscriptWithTimeoutsAndGuard(r, s, idleTimeout, 0, shouldPauseIdle, publish)
}

func readTranscriptWithTimeoutsAndGuard(r io.Reader, s *streamTranscript, idleTimeout, maxDuration time.Duration, shouldPauseIdle func() bool, publish func(model.ChatMessage)) error {
	lines := make(chan string, 32)
	scanErrCh := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)

	safego.Go(func() {
		defer close(lines)
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-done:
				return
			}
		}
		scanErrCh <- scanner.Err()
	})

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	var idleTimer *time.Timer
	var idleCh <-chan time.Time
	if idleTimeout > 0 {
		idleTimer = time.NewTimer(idleTimeout)
		defer idleTimer.Stop()
		idleCh = idleTimer.C
	}
	resetIdle := func() {
		if idleTimer == nil {
			return
		}
		if !idleTimer.Stop() {
			select {
			case <-idleTimer.C:
			default:
			}
		}
		idleTimer.Reset(idleTimeout)
	}

	var maxTimer *time.Timer
	var maxCh <-chan time.Time
	if maxDuration > 0 {
		maxTimer = time.NewTimer(maxDuration)
		defer maxTimer.Stop()
		maxCh = maxTimer.C
	}
	deferMax := func() {
		if maxTimer == nil {
			return
		}
		grace := time.Second
		if maxDuration < grace {
			grace = maxDuration
		}
		if !maxTimer.Stop() {
			select {
			case <-maxTimer.C:
			default:
			}
		}
		maxTimer.Reset(grace)
	}

	dirty := false
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				if dirty {
					publish(s.snapshot())
				}
				return <-scanErrCh
			}
			resetIdle()
			if strings.TrimSpace(line) == "" {
				continue
			}
			s.consume(line, time.Now())
			dirty = true
		case <-ticker.C:
			if dirty {
				publish(s.snapshot())
				dirty = false
			}
		case <-idleCh:
			if shouldPauseIdle != nil && shouldPauseIdle() {
				resetIdle()
				continue
			}
			if dirty {
				publish(s.snapshot())
			}
			return fmt.Errorf("%w (%s 无新输出，已自动终止子进程)", ErrIdleTimeout, idleTimeout.Round(time.Second))
		case <-maxCh:
			if shouldPauseIdle != nil && shouldPauseIdle() {
				deferMax()
				continue
			}
			if dirty {
				publish(s.snapshot())
			}
			return fmt.Errorf("%w (已达单轮总时长上限 %s，已自动终止子进程)", ErrMaxDuration, maxDuration.Round(time.Second))
		}
	}
}

func isIgnorableRuntimeLogLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, "SecCodeCheckValidity") {
		return true
	}
	// Chromium/Electron macOS launcher stderr chatter: [MMDD/HHMMSS.xxxxxx:LEVEL:electron/...]
	if strings.HasPrefix(trimmed, "[") && strings.Contains(trimmed, ":electron/") {
		return true
	}
	return false
}

// consumeDeepSeekSDKEvent maps a `session.event` payload from `dsh --profile sdk-preset`
// into the normalized Airhelm chat transcript. Returns tool call metadata if the
// event is a `tool/call` so subsequent `approval/request` prompts can enrich inputs.
func (s *streamTranscript) consumeDeepSeekSDKEvent(ev map[string]any, now time.Time) (toolCallID, toolName string, rawArgs string) {
	if ev == nil {
		return "", "", ""
	}
	typ := value(ev, "type")
	data := object(ev["data"])
	switch typ {
	case "turn/start", "step/start":
		return "", "", ""

	case "assistant/attempt":
		if u := extractDSHStreamUsage(data["stream"]); u != nil {
			s.mergeUsage(u, 0)
		}

	case "assistant/message":
		if u := object(data["usage"]); u != nil {
			s.mergeUsage(u, 0)
		} else if u := extractDSHStreamUsage(data["stream"]); u != nil {
			s.mergeUsage(u, 0)
		}
		msgObj := object(data["message"])
		seqKey := value(ev, "seq")
		if seqKey == "" {
			seqKey = strconv.Itoa(s.sequence)
		}
		if content, ok := msgObj["content"].([]any); ok {
			for idx, rawBlock := range content {
				block := object(rawBlock)
				switch value(block, "type") {
				case "reasoning":
					if txt := value(block, "text"); txt != "" {
						s.log("💭 "+txt, now)
					}
				case "text":
					if txt := value(block, "text"); txt != "" {
						s.text(fmt.Sprintf("dsh:%s:%d", seqKey, idx), txt, false, now)
					}
				}
			}
		}

	case "tool/call":
		callID := value(data, "callId", "id")
		name := value(data, "name", "tool")
		raw := value(data, "arguments")
		var inputVal any
		if raw != "" {
			var parsed any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				inputVal = parsed
			} else {
				inputVal = raw
			}
		}
		s.tool(callID, name, inputVal, nil, "running", now)
		return callID, name, raw

	case "tool/result":
		if op := value(ev, "surfaceOp"); op != "" && op != "append" {
			return "", "", ""
		}
		msgObj := object(data["message"])
		callID := value(msgObj, "toolCallId", "callId")
		var parts []string
		if content, ok := msgObj["content"].([]any); ok {
			for _, rawBlock := range content {
				block := object(rawBlock)
				if value(block, "type") == "text" {
					if txt := value(block, "text"); txt != "" {
						parts = append(parts, txt)
					}
				}
			}
		}
		out := strings.Join(parts, "\n")
		if out == "" && data["error"] != nil {
			out = displayValue(data["error"])
		}
		status := "completed"
		if msgObj["isError"] == true {
			status = "failed"
		}
		s.tool(callID, value(msgObj, "name"), nil, out, status, now)

	case "turn/end":
		if reason := object(data["reason"]); value(reason, "kind") == "error" {
			errVal := reason["error"]
			if errVal == nil {
				errVal = "DeepSeek Harness 执行失败"
			}
			s.fail(errVal, now)
		}
	}
	return "", "", ""
}

func extractDSHStreamUsage(raw any) map[string]any {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	for i := len(items) - 1; i >= 0; i-- {
		chunk := object(items[i])
		if chunk == nil {
			continue
		}
		if value(chunk, "type") == "usage" {
			if u := object(chunk["usage"]); u != nil {
				return u
			}
		}
	}
	return nil
}

func replaceExecutionMessage(task *model.Task, message model.ChatMessage) {
	for i := len(task.ChatHistory) - 1; i >= 0; i-- {
		if task.ChatHistory[i].ID == message.ID || (message.ExecutionID != "" && task.ChatHistory[i].ExecutionID == message.ExecutionID) {
			task.ChatHistory[i] = model.CloneChatMessage(message)
			return
		}
	}
	task.ChatHistory = append(task.ChatHistory, model.CloneChatMessage(message))
}
