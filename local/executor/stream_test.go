package executor

import (
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func TestStreamTranscript_Bounded_RetainsHeadAndTail(t *testing.T) {
	// 构造超过 16000 字符的长字符串
	headText := "START_OF_LOGS_HEAD_MARKER_"
	tailText := "_END_OF_LOGS_TAIL_MARKER"
	middle := strings.Repeat("A", 18000)
	longInput := headText + middle + tailText

	res := bounded(longInput)

	// 1. 验证必须包含日志头部
	if !strings.Contains(res, headText) {
		t.Fatalf("bounded() 丢失了日志头部: %s", headText)
	}

	// 2. 验证必须包含最新日志尾部 (Defect 6 修复验证)
	if !strings.Contains(res, tailText) {
		t.Fatalf("bounded() 丢失了日志最新尾部: %s", tailText)
	}

	// 3. 验证包含省略标识
	if !strings.Contains(res, "…（中间日志已省略，保留最新输出）…") {
		t.Fatalf("bounded() 缺少中间省略提示")
	}
}

func TestStreamTranscript_Result_RetainsIndependentConclusionAfterMultiTurn(t *testing.T) {
	now := time.Now()
	s := &streamTranscript{
		message: model.ChatMessage{
			ID:   "msg-test-1",
			Role: "assistant",
		},
		indexes: make(map[string]int),
	}

	// 模拟多段回复 (例如两段中间分析文本)
	s.text("step1", "正在定位服务日志...", false, now)
	s.text("step2", "发现 MySQL 连接池耗尽，需要调大 max_connections", false, now)

	if len(s.message.Parts) != 2 {
		t.Fatalf("expected 2 parts, got %d", len(s.message.Parts))
	}

	// 模拟独立的最终结论 (Defect 5: 非 last.Text 的前缀)
	independentConclusion := "【最终排查结论】：根本原因是连接池泄露，已在 config.yaml 补充超时回收参数并回归验证通过。"
	s.result(independentConclusion, now)

	// 验证最终结论被成功保留，未被丢弃
	found := false
	for _, p := range s.message.Parts {
		if strings.Contains(p.Text, "【最终排查结论】") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("多段回复后的独立最终结论被错误丢弃！parts: %+v", s.message.Parts)
	}

	// 进一步验证：后续的 streaming 前缀扩展能正常原地更新
	extendedConclusion := independentConclusion + "\n所有测试用例已绿。"
	s.result(extendedConclusion, now)

	lastPart := s.message.Parts[len(s.message.Parts)-1]
	if lastPart.Text != extendedConclusion {
		t.Fatalf("最终结论流式扩展失败，预期为: %s，实际为: %s", extendedConclusion, lastPart.Text)
	}
}

func TestStreamTranscript_Consume_IgnoresRawProtocolControlJSON(t *testing.T) {
	now := time.Now()
	s := &streamTranscript{
		message: model.ChatMessage{
			ID:   "msg-test-proto",
			Role: "assistant",
		},
		indexes: make(map[string]int),
	}

	// 模拟 Antigravity/Codex 等引擎的内部流式控制 JSON 事件
	rawStepUpdate := `{"event":"step_update","step_update":{"conversation_id":"c123","step_type":"init_heartbeat"}}`
	s.consume(rawStepUpdate, now)

	rawThreadStarted := `{"type":"thread.started","thread_id":"th_123"}`
	s.consume(rawThreadStarted, now)

	// 确认内部控制 JSON 不会被暴露为裸 log part
	for _, p := range s.message.Parts {
		if strings.Contains(p.Text, "step_update") || strings.Contains(p.Text, "thread.started") {
			t.Fatalf("内部控制 JSON 不应被作为裸日志放入 parts: %s", p.Text)
		}
	}

	// 模拟包含真正文本的非结构化日志或包含 message 的事件
	normalLog := "Running tests on backend-api..."
	s.consume(normalLog, now)

	foundNormal := false
	for _, p := range s.message.Parts {
		if strings.Contains(p.Text, "Running tests on backend-api...") {
			foundNormal = true
			break
		}
	}
	if !foundNormal {
		t.Fatalf("常规日志应该正常记录进入 parts")
	}
}

func TestStreamTranscriptMarksEmptyDeniedResultAsError(t *testing.T) {
	s := &streamTranscript{
		message: model.ChatMessage{
			ID:   "msg-test-denied",
			Role: "assistant",
		},
		indexes: make(map[string]int),
	}
	now := time.Now()
	s.consume(`{"event":"result","result":{"status":"SUCCESS","response":"","denied_actions":[{"action":"command","display_name":"Bash"}]}}`, now)
	if s.err == "" {
		t.Fatal("expected stream error when antigravity result has denied_actions and empty response")
	}
}

func TestReadTranscriptWithIdleTimeout(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	s := newStreamTranscript("idle-1", time.Now())
	go func() {
		_, _ = pw.Write([]byte("hello line 1\n"))
		time.Sleep(40 * time.Millisecond)
		_, _ = pw.Write([]byte("hello line 2\n"))
		// Then hang without closing pw
	}()

	err := readTranscriptWithIdleTimeout(pr, s, 120*time.Millisecond, func(model.ChatMessage) {})
	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("expected ErrIdleTimeout, got %v", err)
	}
}

func TestReadTranscriptWithIdleTimeoutAndGuard(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	var paused atomic.Bool
	paused.Store(true)
	go func() {
		time.Sleep(180 * time.Millisecond)
		paused.Store(false)
	}()

	start := time.Now()
	s := newStreamTranscript("idle-guard-1", start)
	err := readTranscriptWithIdleTimeoutAndGuard(pr, s, 90*time.Millisecond, paused.Load, func(model.ChatMessage) {})
	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("expected ErrIdleTimeout after guard cleared, got %v", err)
	}
	if elapsed := time.Since(start); elapsed < 180*time.Millisecond {
		t.Fatalf("timed out too early while approval guard was active: %v", elapsed)
	}
}

func TestReadTranscriptWithMaxDurationAndApprovalGuard(t *testing.T) {
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	var paused atomic.Bool
	paused.Store(true)
	stopWrite := make(chan struct{})
	defer close(stopWrite)

	// Continuously emit lines so idleTimeout never triggers.
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopWrite:
				return
			case <-ticker.C:
				_, _ = pw.Write([]byte("still working...\n"))
			}
		}
	}()
	go func() {
		time.Sleep(150 * time.Millisecond)
		paused.Store(false)
	}()

	start := time.Now()
	s := newStreamTranscript("maxdur-1", start)
	err := readTranscriptWithTimeoutsAndGuard(pr, s, 5*time.Second, 80*time.Millisecond, paused.Load, func(model.ChatMessage) {})
	if !errors.Is(err, ErrMaxDuration) {
		t.Fatalf("expected ErrMaxDuration, got %v", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("maxDuration fired before approval guard cleared: %v", elapsed)
	}
}

func TestBuildExecutionPrompt_BoundedLength(t *testing.T) {
	task := &model.Task{
		ID:             "TASK-BOUND-1",
		RepoName:       "airhelm",
		Title:          "Long session",
		RawContent:     "ROOT_CONSTRAINT_KEEP_ME",
		CurrentPrompt:  "LATEST_INSTRUCTION_KEEP_ME",
		CurrentVersion: 30,
	}
	for i := 0; i < 40; i++ {
		task.ChatHistory = append(task.ChatHistory, model.ChatMessage{
			Role:    "assistant",
			Content: strings.Repeat("X", 4096),
		})
	}
	got := buildExecutionPrompt(task)
	if len(got) > 64*1024+512 {
		t.Fatalf("prompt length = %d, expected bounded near 64KiB", len(got))
	}
	if !strings.Contains(got, "ROOT_CONSTRAINT_KEEP_ME") {
		t.Fatal("expected root requirement preserved")
	}
	if !strings.Contains(got, "LATEST_INSTRUCTION_KEEP_ME") {
		t.Fatal("expected latest prompt preserved")
	}
	if !strings.Contains(got, "已省略更早的") {
		t.Fatal("expected truncation notice for omitted history")
	}
}

func TestStreamTranscript_TokenUsageParsing(t *testing.T) {
	now := time.Now()

	// 1. Claude Code result event with usage + total_cost_usd
	sClaude := newStreamTranscript("usage-claude", now)
	sClaude.consume(`{"type":"result","result":"done","total_cost_usd":0.0425,"usage":{"input_tokens":1200,"output_tokens":450,"cache_read_input_tokens":800}}`, now)
	if sClaude.message.Usage == nil {
		t.Fatal("expected Claude usage to be populated")
	}
	if sClaude.message.Usage.InputTokens != 1200 || sClaude.message.Usage.OutputTokens != 450 || sClaude.message.Usage.CacheReadTokens != 800 {
		t.Fatalf("unexpected Claude usage: %+v", sClaude.message.Usage)
	}
	if sClaude.message.Usage.TotalTokens != 2450 {
		t.Fatalf("expected TotalTokens=2450, got %d", sClaude.message.Usage.TotalTokens)
	}
	if sClaude.message.Usage.CostUSD < 0.042 || sClaude.message.Usage.CostUSD > 0.043 {
		t.Fatalf("unexpected CostUSD: %f", sClaude.message.Usage.CostUSD)
	}

	// 2. Codex turn.completed event
	sCodex := newStreamTranscript("usage-codex", now)
	sCodex.consume(`{"type":"turn.completed","usage":{"input_tokens":3000,"cached_input_tokens":1500,"output_tokens":600}}`, now)
	if sCodex.message.Usage == nil || sCodex.message.Usage.TotalTokens != 5100 || sCodex.message.Usage.CacheReadTokens != 1500 {
		t.Fatalf("unexpected Codex usage: %+v", sCodex.message.Usage)
	}

	// 3. Antigravity result event
	sAgy := newStreamTranscript("usage-agy", now)
	sAgy.consume(`{"event":"result","result":{"status":"SUCCESS","response":"ok","usage":{"input_tokens":500,"output_tokens":200,"total_tokens":700}}}`, now)
	if sAgy.message.Usage == nil || sAgy.message.Usage.TotalTokens != 700 {
		t.Fatalf("unexpected Antigravity usage: %+v", sAgy.message.Usage)
	}
}
