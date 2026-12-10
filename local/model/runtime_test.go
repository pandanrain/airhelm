package model

import (
	"testing"

	"github.com/pandanrain/airhelm/proto"
)

func TestNormalizeAntigravityRuntime(t *testing.T) {
	modelName, effort := NormalizeRuntime("antigravity", "gemini-4-hydrogen-xhigh", "")
	if modelName != "gemini-4-hydrogen" || effort != "xhigh" {
		t.Fatalf("unexpected normalized runtime: model=%q effort=%q", modelName, effort)
	}

	modelName, effort = NormalizeRuntime("antigravity", "gemini-3.8-flash-low", "high")
	if modelName != "gemini-3.8-flash" || effort != "high" {
		t.Fatalf("explicit effort should win: model=%q effort=%q", modelName, effort)
	}

	modelName, effort = NormalizeRuntime("antigravity", "claude-opus-5-5-high", "")
	if modelName != "claude-opus-5-5" || effort != "high" {
		t.Fatalf("claude effort suffix should normalize cleanly: model=%q effort=%q", modelName, effort)
	}

	modelName, effort = NormalizeRuntime("antigravity", "gemini-pro-orchestrator-neon", "high")
	if modelName != "gemini-pro-orchestrator-neon" {
		t.Fatalf("orchestrator model should not be stripped: model=%q", modelName)
	}
}

func TestAntigravityCLIModel(t *testing.T) {
	if got := AntigravityCLIModel("gemini-4-hydrogen", "xhigh"); got != "gemini-4-hydrogen-xhigh" {
		t.Fatalf("unexpected CLI model: %q", got)
	}
	if got := AntigravityCLIModel("gemini-3.8-flash", "high"); got != "gemini-3.8-flash-high" {
		t.Fatalf("unexpected CLI model: %q", got)
	}
	if got := AntigravityCLIModel("gemini-3.8-flash", "xhigh"); got != "gemini-3.8-flash-high" {
		t.Fatalf("expected gemini-3.8-flash xhigh to clamp to high, got: %q", got)
	}
	if got := AntigravityCLIModel("claude-sonnet-4-6", "high"); got != "claude-sonnet-4-6" {
		t.Fatalf("non-Gemini legacy model should remain unchanged: %q", got)
	}
	if got := AntigravityCLIModel("claude-opus-5-5", "xhigh"); got != "claude-opus-5-5-high" {
		t.Fatalf("expected claude-opus-5-5 xhigh to clamp to high, got: %q", got)
	}
	if got := AntigravityCLIModel("gemini-pro-orchestrator-neon", "high"); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("orchestrator should not append effort: %q", got)
	}

	catalog := []proto.EngineModelOption{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", Efforts: []string{"low", "medium", "high", "xhigh"}, DefaultEffort: "high", EffortMode: "suffix"},
		{Value: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", Efforts: []string{"low", "medium", "high"}, DefaultEffort: "high", EffortMode: "suffix"},
		{Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", EffortMode: "none"},
	}
	if got := AntigravityCLIModelWithCatalog("gemini-4-neon", "xhigh", catalog); got != "gemini-4-neon-xhigh" {
		t.Fatalf("unexpected catalog neon model: %q", got)
	}
	if got := AntigravityCLIModelWithCatalog("claude-sonnet-5-5", "xhigh", catalog); got != "claude-sonnet-5-5-high" {
		t.Fatalf("expected catalog claude xhigh clamp to high, got: %q", got)
	}
	if got := AntigravityCLIModelWithCatalog("gemini-pro-orchestrator-neon", "high", catalog); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("expected catalog orchestrator untouched, got: %q", got)
	}
}
