package executor

import (
	"testing"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
)

func TestResolveApprovalMode_Precedence(t *testing.T) {
	cfg := &config.AgentConfig{ApprovalMode: "ask"}
	if got := ResolveApprovalMode(&model.Task{}, cfg); got != ApprovalModeAsk {
		t.Fatalf("expected config ask mode, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{ApprovalMode: "read-only"}, cfg); got != ApprovalModeReadOnly {
		t.Fatalf("expected task read-only override, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{ApprovalMode: "auto"}, cfg); got != ApprovalModeAuto {
		t.Fatalf("expected task auto override, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{ApprovalMode: "read_only"}, cfg); got != ApprovalModeReadOnly {
		t.Fatalf("expected read_only alias to normalize to read-only, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{ApprovalMode: "typo-mode"}, &config.AgentConfig{ApprovalMode: "auto"}); got != ApprovalModeAsk {
		t.Fatalf("expected unrecognized task approval mode to fail safe to ask, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{}, &config.AgentConfig{ApprovalMode: "typo-global"}); got != ApprovalModeAsk {
		t.Fatalf("expected unrecognized config approval mode to fail safe to ask, got %q", got)
	}
	if got := ResolveApprovalMode(&model.Task{}, &config.AgentConfig{}); got != ApprovalModeAuto {
		t.Fatalf("expected empty approval mode to preserve default auto, got %q", got)
	}
}

func TestNeedsApprovalGate_Lifecycle(t *testing.T) {
	cfg := &config.AgentConfig{ApprovalMode: "ask"}
	task := &model.Task{
		ID:             "TASK-APR-1",
		Engine:         "antigravity",
		RepoName:       "backend-api",
		BranchName:     "task/apr-1",
		CurrentVersion: 2,
		CurrentPrompt:  "Fix bug and git push to origin",
	}

	gated, req := NeedsApprovalGate(task, cfg, false)
	if !gated || req == nil {
		t.Fatalf("expected gate to trigger for unapproved version on pre-turn engine")
	}
	if req.Kind != "push_mr" || req.Version != 2 {
		t.Fatalf("unexpected approval request: %+v", req)
	}

	// Approving the current version unlocks execution.
	task.ApprovedVersion = 2
	if gated2, _ := NeedsApprovalGate(task, cfg, false); gated2 {
		t.Fatal("expected approved version to bypass gate")
	}

	// Next prompt version requires fresh confirmation.
	task.CurrentVersion = 3
	if gated3, _ := NeedsApprovalGate(task, cfg, false); !gated3 {
		t.Fatal("expected bumped version 3 to trigger fresh gate")
	}

	// Native continuations bypass the write gate even in ask mode.
	task.ApprovalMode = ApprovalModeAsk
	if gatedNative, _ := NeedsApprovalGate(task, cfg, true); gatedNative {
		t.Fatal("native continuation should bypass approval gate")
	}

	// Read-only mode never triggers the write gate.
	task.ApprovalMode = ApprovalModeReadOnly
	if gatedRO, _ := NeedsApprovalGate(task, cfg, false); gatedRO {
		t.Fatal("read-only mode should run directly without write gate")
	}
}

func TestNeedsApprovalGate_BypassedForRuntimeToolApprovalEngines(t *testing.T) {
	cfg := &config.AgentConfig{ApprovalMode: "ask"}
	for _, engine := range []string{"claude", "codex", "deepseek"} {
		task := &model.Task{
			ID:             "TASK-RT-" + engine,
			Engine:         engine,
			RepoName:       "backend-api",
			CurrentVersion: 1,
			CurrentPrompt:  "Edit files and run tests",
		}
		if gated, req := NeedsApprovalGate(task, cfg, false); gated || req != nil {
			t.Fatalf("engine %q should bypass pre-turn gate and rely on runtime tool approval, got gated=%v req=%+v", engine, gated, req)
		}
	}

	agyTask := &model.Task{
		ID:             "TASK-PRE-agy",
		Engine:         "antigravity",
		RepoName:       "backend-api",
		CurrentVersion: 1,
		CurrentPrompt:  "Edit files and run tests",
	}
	if gated, req := NeedsApprovalGate(agyTask, cfg, false); !gated || req == nil {
		t.Fatalf("antigravity ask mode should use pre-turn approval gate, got gated=%v req=%+v", gated, req)
	}
}
