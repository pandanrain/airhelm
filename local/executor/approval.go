package executor

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
)

const (
	ApprovalModeAuto     = "auto"
	ApprovalModeAsk      = "ask"
	ApprovalModeReadOnly = "read-only"
)

// NormalizeApprovalMode returns one of "auto", "ask", or "read-only" (empty when unset).
func NormalizeApprovalMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto", "full-auto", "full_auto":
		return ApprovalModeAuto
	case "ask", "confirm", "gate":
		return ApprovalModeAsk
	case "read-only", "read_only", "readonly", "plan":
		return ApprovalModeReadOnly
	default:
		return ""
	}
}

// ResolveApprovalMode determines the effective policy for a task, preferring task override over daemon config.
// When an explicit non-empty approval mode is unrecognized, it fails safe to "ask" rather than silently escalating to "auto".
func ResolveApprovalMode(task *model.Task, cfg *config.AgentConfig) string {
	if task != nil && strings.TrimSpace(task.ApprovalMode) != "" {
		if m := NormalizeApprovalMode(task.ApprovalMode); m != "" {
			return m
		}
		log.Printf("⚠️ [Approval] 无法识别的任务审批模式 %q (task=%s)，已安全降级为 %s", task.ApprovalMode, task.ID, ApprovalModeAsk)
		return ApprovalModeAsk
	}
	if cfg != nil && strings.TrimSpace(cfg.ApprovalMode) != "" {
		if m := NormalizeApprovalMode(cfg.ApprovalMode); m != "" {
			return m
		}
		log.Printf("⚠️ [Approval] 无法识别的全局配置审批模式 %q，已安全降级为 %s", cfg.ApprovalMode, ApprovalModeAsk)
		return ApprovalModeAsk
	}
	return ApprovalModeAuto
}

// NeedsApprovalGate evaluates whether a headless turn must pause for explicit user confirmation.
// Engines with native runtime tool-level approval callbacks (Claude Code, Codex, Antigravity)
// bypass the coarse pre-turn prompt gate and intercept mutating tool calls at runtime instead.
func NeedsApprovalGate(task *model.Task, cfg *config.AgentConfig, nativeContinuation bool) (bool, *model.ApprovalRequest) {
	if task == nil || nativeContinuation {
		return false, nil
	}
	if ResolveApprovalMode(task, cfg) != ApprovalModeAsk {
		return false, nil
	}
	if SupportsRuntimeToolApproval(model.ResolveEngine(task.ID, task.Engine)) {
		return false, nil
	}
	version := task.CurrentVersion
	if version <= 0 {
		version = 1
	}
	if task.ApprovedVersion >= version {
		return false, nil
	}

	prompt := strings.TrimSpace(task.CurrentPrompt)
	if prompt == "" {
		prompt = strings.TrimSpace(task.RawContent)
	}
	kind, title, summary := classifyApprovalIntent(task, prompt)
	req := &model.ApprovalRequest{
		ID:          fmt.Sprintf("apr-%d", time.Now().UnixNano()),
		Kind:        kind,
		Title:       title,
		Summary:     summary,
		RepoName:    task.RepoName,
		BranchName:  task.BranchName,
		Prompt:      truncateRunes(prompt, 300),
		Version:     version,
		RequestedAt: time.Now(),
	}
	return true, req
}

func classifyApprovalIntent(task *model.Task, prompt string) (kind, title, summary string) {
	lower := strings.ToLower(prompt)
	repoLabel := task.RepoName
	if repoLabel == "" {
		repoLabel = "workspace"
	}

	switch {
	case strings.Contains(lower, "git push") || strings.Contains(lower, "merge request") || strings.Contains(lower, "create mr") || strings.Contains(lower, "create pr") || strings.Contains(lower, "提测") || strings.Contains(lower, "提交mr") || strings.Contains(lower, "推送"):
		return "push_mr", "Confirm Push / PR Operation", fmt.Sprintf("Task requests remote repository push or PR/MR creation in %s.", repoLabel)
	case strings.Contains(lower, "rm -rf") || strings.Contains(lower, "drop table") || strings.Contains(lower, "delete ") || strings.Contains(lower, "reset --hard") || strings.Contains(lower, "migrate"):
		return "shell_command", "Confirm High-Risk Command", fmt.Sprintf("Task prompt mentions potentially destructive operations in %s.", repoLabel)
	default:
		return "write_execution", "Confirm Workspace Write Execution", fmt.Sprintf("Allow %s to edit files and run commands in %s?", model.ResolveEngine(task.ID, task.Engine), repoLabel)
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "..."
}
