package executor

import (
	"strings"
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
