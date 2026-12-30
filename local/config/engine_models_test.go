package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestParseAntigravityModelsGroupsEffortsAndPreservesStandalone(t *testing.T) {
	raw := "\r⠋ Fetching available models...\r" +
		"gemini-4-neon-high\tGemini 4 Neon (High)\n" +
		"gemini-4-neon-xhigh\tGemini 4 Neon (XHigh)\n" +
		"gemini-4-neon-medium\tGemini 4 Neon (Medium)\n" +
		"gemini-4-neon-low\tGemini 4 Neon (Low)\n" +
		"gemini-4-carbon-medium\tGemini 4 Carbon (Medium)\n" +
		"gemini-4-carbon-high\tGemini 4 Carbon (High)\n" +
		"gemini-4-carbon-low\tGemini 4 Carbon (Low)\n" +
		"gemini-pro-orchestrator-neon\tOrchestrator (Neon)\n" +
		"claude-opus-5-5-low\tClaude Opus 5.5 (Low)\n" +
		"claude-opus-5-5-medium\tClaude Opus 5.5 (Medium)\n" +
		"claude-opus-5-5-high\tClaude Opus 5.5 (High)\n" +
		"gpt-oss-120b-medium\tGPT-OSS 120B (Medium)\n"

	got := parseAntigravityModels(raw)
	if len(got) != 5 {
		t.Fatalf("expected 5 grouped/standalone models, got %d: %+v", len(got), got)
	}

	if got[0].Value != "gemini-4-neon" || got[0].Label != "Gemini 4 Neon" || got[0].EffortMode != "suffix" ||
		got[0].DefaultEffort != "high" || !reflect.DeepEqual(got[0].Efforts, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("unexpected gemini-4-neon option: %+v", got[0])
	}
	if got[1].Value != "gemini-4-carbon" || got[1].EffortMode != "suffix" ||
		!reflect.DeepEqual(got[1].Efforts, []string{"low", "medium", "high"}) {
		t.Fatalf("unexpected gemini-4-carbon option: %+v", got[1])
	}
	if got[2].Value != "gemini-pro-orchestrator-neon" || got[2].Label != "Orchestrator (Neon)" ||
		got[2].EffortMode != "none" || len(got[2].Efforts) != 0 {
		t.Fatalf("unexpected orchestrator option: %+v", got[2])
	}
	if got[3].Value != "claude-opus-5-5" || got[3].Label != "Claude Opus 5.5" || got[3].EffortMode != "suffix" ||
		!reflect.DeepEqual(got[3].Efforts, []string{"low", "medium", "high"}) {
		t.Fatalf("unexpected claude-opus-5-5 option: %+v", got[3])
	}
	// Single-effort entry should remain exact raw ID with EffortMode "none".
	if got[4].Value != "gpt-oss-120b-medium" || got[4].EffortMode != "none" {
		t.Fatalf("unexpected single-effort option: %+v", got[4])
	}
}

func TestParseAntigravityModelsIgnoresNonModelOutput(t *testing.T) {
	quotaOut := "Gemini Models\tWeekly Limit Remaining\t72%\nPlease log in\n"
	if got := parseAntigravityModels(quotaOut); len(got) != 0 {
		t.Fatalf("expected quota/error text to produce no models, got %+v", got)
	}
}

func TestParseCodexModelsCacheFiltersHidden(t *testing.T) {
	payload := []byte(`{
		"models": [
			{"slug":"gpt-reserve","display_name":"GPT-Reserve","visibility":"hide","supported_reasoning_levels":[{"effort":"high"}]},
			{"slug":"gpt-6-luna","display_name":"GPT-6-Luna","description":"Fast model","visibility":"list","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}]}
		]
	}`)
	got := parseCodexModelsCache(payload)
	if len(got) != 1 {
		t.Fatalf("expected 1 visible codex model, got %+v", got)
	}
	if got[0].Value != "gpt-6-luna" || got[0].Label != "GPT-6-Luna" || got[0].EffortMode != "flag" ||
		got[0].DefaultEffort != "medium" || !reflect.DeepEqual(got[0].Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected codex option: %+v", got[0])
	}
}

func TestParseCodeBuddyStorageAndHelp(t *testing.T) {
	storage := []byte(`[{
		"userId": "u1",
		"data": {
			"agents": [{"description": "cli agent", "models": ["hy4std", "hy4flash-free", "hy4flash", "glm-5.4"]}],
			"models": [
				{"id": "hy4std", "name": "Hy4"},
				{"id": "hy4flash-free", "name": "Hy4 flash"},
				{"id": "hy4flash", "name": "Hy4 flash"},
				{"id": "glm-5.4", "name": "GLM-5.4"}
			]
		}
	}]`)
	got := parseCodeBuddyStorageJSON(storage)
	if len(got) != 4 {
		t.Fatalf("expected 4 codebuddy models, got %+v", got)
	}
	if got[0].Value != "hy4std" || got[0].Label != "Hy4" {
		t.Fatalf("unexpected first model: %+v", got[0])
	}
	if got[1].Label == got[2].Label {
		t.Fatalf("duplicate codebuddy labels should be disambiguated: %+v vs %+v", got[1], got[2])
	}

	help := `  --model <model>  Model for the current session. Currently supported: (hy4std, glm-5.4, kimi-k3.1-pro)`
	fromHelp := parseCodeBuddyHelpModels(help)
	if len(fromHelp) != 3 || fromHelp[1].Value != "glm-5.4" {
		t.Fatalf("unexpected help models: %+v", fromHelp)
	}
}

func TestParseDeepSeekDumpConfigModels(t *testing.T) {
	dump := `
- id: agent-default-model
  name: '@deepseek-ai/dsh-agent-default-model'
  config:
    provider: deepseek-official
    model: deepseek-flash
- id: jobs
  name: '@deepseek-ai/dsh-jobs-local'
`
	got := parseDeepSeekDumpConfigModels(dump)
	if len(got) != 1 || got[0].Value != "deepseek-flash" || got[0].Label != "DeepSeek Flash" || got[0].EffortMode != "none" {
		t.Fatalf("unexpected deepseek model: %+v", got)
	}
}

func TestProbeEngineModelsRefreshesAntigravityCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell script fixture")
	}
	ResetEngineModelCache()
	t.Cleanup(ResetEngineModelCache)

	home := t.TempDir()
	t.Setenv("HOME", home)
	agyPath := filepath.Join(home, "agy")
	script := "#!/bin/sh\nif [ \"$1\" = \"models\" ]; then\n  printf 'gemini-4-neon-high\\tGemini 4 Neon (High)\\n'\n  printf 'gemini-4-neon-low\\tGemini 4 Neon (Low)\\n'\n  printf 'claude-opus-5-5-high\\tClaude Opus 5.5 (High)\\n'\n  printf 'claude-opus-5-5-low\\tClaude Opus 5.5 (Low)\\n'\nfi\n"
	if err := os.WriteFile(agyPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTIGRAVITY_BIN", agyPath)

	engines := DefaultConfig().ProbeEngineModels(nil, "antigravity", true)
	var agy EngineInfo
	for _, e := range engines {
		if e.Value == "antigravity" {
			agy = e
			break
		}
	}
	if agy.ModelsSource != "antigravity_cli" || len(agy.Models) != 2 {
		t.Fatalf("expected 2 live antigravity models, got source=%q models=%+v", agy.ModelsSource, agy.Models)
	}
	if agy.Models[0].Value != "gemini-4-neon" || agy.Model != "gemini-4-neon" {
		t.Fatalf("expected default model to align with live models, got model=%q first=%+v", agy.Model, agy.Models[0])
	}
}

func TestResolveCodexModelReplacesLegacyDefaultWithLiveCache(t *testing.T) {
	ResetEngineModelCache()
	t.Cleanup(ResetEngineModelCache)

	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	cacheJSON := `{"models":[{"slug":"gpt-reserve","visibility":"hide"},{"slug":"gpt-6-luna","visibility":"list"},{"slug":"gpt-5.6-luna","visibility":"list"}]}`
	if err := os.WriteFile(filepath.Join(codexHome, "models_cache.json"), []byte(cacheJSON), 0600); err != nil {
		t.Fatal(err)
	}

	if got := ResolveCodexModel("gpt-6.2-astra"); got != "gpt-6-luna" {
		t.Fatalf("expected legacy default to resolve to gpt-6-luna, got %q", got)
	}
	if got := ResolveCodexModel("gpt-5.6-luna"); got != "gpt-5.6-luna" {
		t.Fatalf("expected live configured model to be preserved, got %q", got)
	}
}

func TestResolveCodexModelUsesConfigTomlFallback(t *testing.T) {
	ResetEngineModelCache()
	t.Cleanup(ResetEngineModelCache)

	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	configToml := "model = \"gpt-6.3-astra\" # default\nmodel_reasoning_effort = \"high\"\n[mcp_servers.demo]\nmodel = \"should-ignore\"\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(configToml), 0600); err != nil {
		t.Fatal(err)
	}

	// Without models_cache.json, legacy default falls back to ~/.codex/config.toml model.
	if got := ResolveCodexModel("gpt-6.2-astra"); got != "gpt-6.3-astra" {
		t.Fatalf("expected config.toml fallback gpt-6.3-astra, got %q", got)
	}
	if got := ResolveCodexModel(""); got != "gpt-6.3-astra" {
		t.Fatalf("expected empty model to resolve to gpt-6.3-astra, got %q", got)
	}

	// With models_cache.json containing gpt-6.3-astra, config.toml preference wins over list order.
	cacheJSON := `{"models":[{"slug":"gpt-6-luna","visibility":"list"},{"slug":"gpt-6.3-astra","visibility":"list"}]}`
	if err := os.WriteFile(filepath.Join(codexHome, "models_cache.json"), []byte(cacheJSON), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ResolveCodexModel("gpt-6.2-astra"); got != "gpt-6.3-astra" {
		t.Fatalf("expected config.toml model in live cache to win, got %q", got)
	}
}
