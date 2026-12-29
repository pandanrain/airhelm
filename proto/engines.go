package proto

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

func SupportsEngineQuotaRefresh(engine string) bool {
	switch engine {
	case "antigravity", "codex", "deepseek":
		return true
	default:
		return false
	}
}

// DefaultEngineCatalog returns the standard supported AI engines and model catalog.
func DefaultEngineCatalog(selectedModels map[string]string) []EngineInfo {
	modelFor := func(engine, fallback string) string {
		if selectedModels != nil {
			if m := strings.TrimSpace(selectedModels[engine]); m != "" {
				return m
			}
		}
		return fallback
	}
	return []EngineInfo{
		{
			Label:   "Antigravity",
			Value:   "antigravity",
			Desc:    "Google DeepMind 智能推理编程引擎",
			Model:   modelFor("antigravity", "gemini-4-hydrogen"),
			Balance: "待检测",
			Models: []EngineModelOption{
				{Label: "Gemini 4 Hydrogen", Value: "gemini-4-hydrogen", Desc: "Google 旗舰推理代码模型，支持 Low/Medium/High/XHigh", Efforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high", EffortMode: "suffix"},
				{Label: "Gemini 3.8 Flash", Value: "gemini-3.8-flash", Desc: "快速推理模型，支持 Low/Medium/High", Efforts: []string{"low", "medium", "high"}, DefaultEffort: "high", EffortMode: "suffix"},
				{Label: "Claude Sonnet 4.6 (Thinking)", Value: "claude-sonnet-4-6", Desc: "Anthropic 思考模式，擅长复杂工程与深度重构", EffortMode: "none"},
				{Label: "Claude Opus 4.6 (Thinking)", Value: "claude-opus-4-6-thinking", Desc: "顶尖逻辑推理能力与极限排障", EffortMode: "none"},
				{Label: "GPT-OSS 120B", Value: "gpt-oss-120b-medium", Desc: "开源大模型推理引擎", EffortMode: "none"},
			},
		},
		{
			Label:   "Codex",
			Value:   "codex",
			Desc:    "自主推理代码模型，支持本地工作区自主排查与编写",
			Model:   modelFor("codex", "gpt-6.2-astra"),
			Balance: "待检测",
			Models: []EngineModelOption{
				{Label: "GPT-6.2 Astra", Value: "gpt-6.2-astra", Desc: "OpenAI 旗舰推理代码模型，自主探索与复杂系统排查", Efforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high", EffortMode: "flag"},
				{Label: "GPT-6.2 Sol", Value: "gpt-6.2-sol", Desc: "高深度代码架构与逻辑推理模型", Efforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high", EffortMode: "flag"},
				{Label: "GPT-6.1 Terra", Value: "gpt-6.1-terra", Desc: "敏捷高效代码与单点修复模型", Efforts: []string{"low", "medium", "high"}, DefaultEffort: "high", EffortMode: "flag"},
			},
		},
		{
			Label:   "DeepSeek Harness",
			Value:   "deepseek",
			Desc:    "DeepSeek 官方 Harness 深度推理代码引擎，高逻辑性与回归验证能力",
			Model:   modelFor("deepseek", "deepseek-v4.1-flash"),
			Balance: "待检测",
			Models: []EngineModelOption{
				{Label: "DeepSeek 4.1 Flash", Value: "deepseek-v4.1-flash", Desc: "极速高精度推理与代码回归验证", EffortMode: "none"},
				{Label: "DeepSeek 4.0 Pro", Value: "deepseek-v4-pro", Desc: "严密综合大模型", EffortMode: "none"},
				{Label: "DeepSeek R1 (Reasoner)", Value: "deepseek-reasoner", Desc: "原生深度思维链逻辑推理", EffortMode: "none"},
				{Label: "DeepSeek V3 (Chat)", Value: "deepseek-chat", Desc: "通用高性价比编程对话", EffortMode: "none"},
			},
		},
		{
			Label:   "CodeBuddy",
			Value:   "codebuddy",
			Desc:    "通用代码辅助引擎",
			Model:   modelFor("codebuddy", "hy4std"),
			Balance: "待检测",
			Models: []EngineModelOption{
				{Label: "混元 4 Standard", Value: "hy4std", Desc: "腾讯混元主流代码辅助模型", EffortMode: "none"},
				{Label: "混元 4 Flash", Value: "hy4flash", Desc: "腾讯混元 4.0 极速轻量代码模型，超低延迟与即时响应", EffortMode: "none"},
				{Label: "混元 4 Pro", Value: "hy4pro", Desc: "混元高阶深度推理模型", EffortMode: "none"},
				{Label: "混元 T1 (Thinking)", Value: "hy-t1", Desc: "腾讯混元思维链深度逻辑推理模型", EffortMode: "none"},
			},
		},
		{
			Label:   "Claude Code",
			Value:   "claude",
			Desc:    "Anthropic Claude Code CLI 自主编程智能体",
			Model:   modelFor("claude", "claude-sonnet-4-6"),
			Balance: "待检测",
			Models: []EngineModelOption{
				{Label: "Claude Sonnet 4.6", Value: "claude-sonnet-4-6", Desc: "均衡高速日常工程编程模型", EffortMode: "none"},
				{Label: "Claude Opus 4.6", Value: "claude-opus-4-6", Desc: "复杂系统重构与深度架构推理", EffortMode: "none"},
				{Label: "Claude Haiku 4.5", Value: "claude-haiku-4-5", Desc: "超低延迟轻量分析与快检", EffortMode: "none"},
			},
		},
	}
}

// GenerateTaskID 生成全局高强唯一任务 ID (格式: TASK-MMDD-HHMMSS-8位随机hex)
func GenerateTaskID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("TASK-%s-%s", time.Now().Format("0102-150405"), hex.EncodeToString(b))
}

const maxSmartTitleRunes = 120

func truncateSmartTitle(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "..."
}

// ExtractSmartTitle 从用户输入或飞书/禅道提示词中智能提炼高辨识度的问题标题
func ExtractSmartTitle(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "排障任务"
	}

	if idx := strings.Index(trimmed, `"text":"`); idx != -1 {
		rest := trimmed[idx+8:]
		if end := strings.Index(rest, `"`); end != -1 {
			candidate := strings.TrimSpace(rest[:end])
			if len([]rune(candidate)) > 2 && !strings.HasPrefix(candidate, "@") && !strings.Contains(candidate, "请协助排查") {
				return truncateSmartTitle(candidate, maxSmartTitleRunes)
			}
		}
	}

	if strings.HasPrefix(trimmed, "请协助排查并修复禅道缺陷") {
		if colon := strings.Index(trimmed, ":"); colon != -1 {
			sub := strings.TrimSpace(trimmed[colon+1:])
			if lines := strings.Split(sub, "\n"); len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
				sub = strings.TrimSpace(lines[0])
			}
			return truncateSmartTitle(sub, maxSmartTitleRunes)
		}
	}

	lines := strings.Split(trimmed, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" ||
			strings.HasPrefix(l, "请协助排查") ||
			strings.HasPrefix(l, "【") ||
			strings.HasPrefix(l, "- 反馈人") ||
			strings.HasPrefix(l, "- 发送时间") ||
			strings.HasPrefix(l, "- 来源群聊") ||
			strings.HasPrefix(l, "- 目标") ||
			strings.HasPrefix(l, "- 运行环境") ||
			strings.HasPrefix(l, "- 缺陷链接") ||
			strings.HasPrefix(l, "[附件材料]") ||
			strings.HasPrefix(l, "[附件文件:") ||
			strings.HasPrefix(l, "{") ||
			strings.HasPrefix(l, "```") ||
			strings.HasPrefix(l, "http://") ||
			strings.HasPrefix(l, "https://") {
			continue
		}
		if len([]rune(l)) > 2 {
			return truncateSmartTitle(l, maxSmartTitleRunes)
		}
	}

	firstLine := strings.TrimSpace(lines[0])
	return truncateSmartTitle(firstLine, maxSmartTitleRunes)
}
