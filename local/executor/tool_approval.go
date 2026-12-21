package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/store"
)

const defaultToolApprovalTimeout = 15 * time.Minute

type ToolApprovalDecision string

const (
	DecisionAllow        ToolApprovalDecision = "allow"
	DecisionDeny         ToolApprovalDecision = "deny"
	DecisionDenyReadOnly ToolApprovalDecision = "deny_readonly"
)

type ToolApprovalInput struct {
	TaskID   string `json:"taskId"`
	Engine   string `json:"engine"`
	ToolName string `json:"toolName"`
	Command  string `json:"command,omitempty"`
	Summary  string `json:"summary,omitempty"`
	RawInput string `json:"rawInput,omitempty"`
}

type pendingToolApproval struct {
	ID         string
	TaskID     string
	ToolName   string
	DecisionCh chan ToolApprovalDecision
}

// SupportsRuntimeToolApproval reports whether the engine integrates with
// Airhelm's live runtime tool-level approval callbacks (instead of relying on
// the coarse pre-turn prompt gate).
func SupportsRuntimeToolApproval(engine string) bool {
	switch model.NormalizeEngine(engine) {
	case "claude", "codex":
		return true
	default:
		// antigravity CLI (`agy`) does not support `--settings` "hooks" keys;
		// fall back to the pre-turn NeedsApprovalGate until hooks.json is integrated.
		return false
	}
}

// isSafeReadOnlyTool returns true for known non-mutating inspection tools or
// clearly read-only shell commands so runtime ask mode avoids approval fatigue.
func isSafeReadOnlyTool(toolName, command string) bool {
	norm := strings.ToLower(strings.TrimSpace(toolName))
	switch norm {
	case "read", "read_file", "view_file", "view_file_outline", "view_code_item",
		"glob", "grep", "grep_search", "find_by_name", "ls", "list_dir",
		"websearch", "web_search", "search_web", "webfetch", "web_fetch",
		"todoread", "tasklist", "taskget":
		return true
	}

	if norm == "bash" || norm == "command_execution" || norm == "commandexecution" || norm == "run_command" || norm == "shell" {
		return isSafeReadOnlyShellCommand(command)
	}
	return false
}

func isSafeReadOnlyShellCommand(command string) bool {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return false
	}
	// Reject shell chaining, backgrounding, pipes to mutating commands, redirection, or subshells.
	for _, meta := range []string{">", ">>", ";", "&", "&&", "||", "|", "`", "$(", "\n", "\r"} {
		if strings.Contains(cmd, meta) {
			return false
		}
	}
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "ls", "pwd", "cat", "head", "tail", "wc", "rg", "grep", "which", "stat", "file", "uname", "whoami", "date":
		return true
	case "git":
		if len(fields) < 2 {
			return false
		}
		switch fields[1] {
		case "status", "diff", "log", "show", "rev-parse", "ls-files":
			for _, arg := range fields[2:] {
				if arg == "--output" || strings.HasPrefix(arg, "--output=") || arg == "-o" || strings.HasPrefix(arg, "-o=") {
					return false
				}
			}
			return true
		case "branch":
			// Only read-only branch listing (no -D, -d, -m, -M, or branch creation args)
			for _, arg := range fields[2:] {
				if arg == "-d" || arg == "-D" || arg == "-m" || arg == "-M" || arg == "-c" || arg == "-C" || !strings.HasPrefix(arg, "-") {
					return false
				}
			}
			return true
		}
	case "go":
		if len(fields) < 2 {
			return false
		}
		if fields[1] == "test" || fields[1] == "vet" || fields[1] == "list" || fields[1] == "version" {
			for _, arg := range fields[2:] {
				if arg == "-exec" || strings.HasPrefix(arg, "-exec=") ||
					arg == "-toolexec" || strings.HasPrefix(arg, "-toolexec=") ||
					arg == "-o" || strings.HasPrefix(arg, "-o=") {
					return false
				}
			}
			return true
		}
	case "npm", "pnpm", "yarn":
		return len(fields) >= 2 && fields[1] == "test"
	case "vitest", "pytest", "jest":
		return true
	}
	return false
}

const (
	ApprovalRuleReadOnlyTest = "readonly_test"
	ApprovalRuleWriteDir     = "write_dir"
)

// NormalizeApprovalRule validates and normalizes a fine-grained session approval rule.
func NormalizeApprovalRule(kind, pattern, label string) (model.ApprovalRule, bool) {
	k := strings.ToLower(strings.TrimSpace(kind))
	p := strings.TrimSpace(pattern)
	l := strings.TrimSpace(label)
	switch k {
	case ApprovalRuleReadOnlyTest:
		if l == "" {
			l = "允许测试/只读命令"
		}
		return model.ApprovalRule{
			ID:        fmt.Sprintf("rule-rot-%d", time.Now().UnixNano()),
			Kind:      ApprovalRuleReadOnlyTest,
			Label:     l,
			CreatedAt: time.Now(),
		}, true
	case ApprovalRuleWriteDir:
		cleanDir := filepath.ToSlash(filepath.Clean(p))
		cleanDir = strings.TrimPrefix(cleanDir, "./")
		cleanDir = strings.TrimSuffix(cleanDir, "/")
		if cleanDir == "" || cleanDir == "." || cleanDir == ".." || strings.HasPrefix(cleanDir, "../") || filepath.IsAbs(cleanDir) {
			return model.ApprovalRule{}, false
		}
		if l == "" {
			l = fmt.Sprintf("允许写入 %s/", cleanDir)
		}
		return model.ApprovalRule{
			ID:        fmt.Sprintf("rule-dir-%d", time.Now().UnixNano()),
			Kind:      ApprovalRuleWriteDir,
			Pattern:   cleanDir,
			Label:     l,
			CreatedAt: time.Now(),
		}, true
	default:
		return model.ApprovalRule{}, false
	}
}

func isSessionReadOnlyOrTestCommand(toolName, command string) bool {
	if isSafeReadOnlyTool(toolName, command) {
		return true
	}
	norm := strings.ToLower(strings.TrimSpace(toolName))
	if norm != "bash" && norm != "command_execution" && norm != "commandexecution" && norm != "run_command" && norm != "shell" {
		return false
	}
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return false
	}
	for _, meta := range []string{">", ">>", ";", "&", "||", "`", "$(", "\n", "\r"} {
		if strings.Contains(cmd, meta) {
			return false
		}
	}
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "make":
		return len(fields) >= 2 && (fields[1] == "test" || fields[1] == "lint" || fields[1] == "check" || fields[1] == "vet")
	case "npm", "pnpm", "yarn":
		if len(fields) >= 2 && (fields[1] == "test" || fields[1] == "lint") {
			return true
		}
		if len(fields) >= 3 && fields[1] == "run" && (fields[2] == "test" || fields[2] == "lint" || fields[2] == "typecheck" || fields[2] == "check") {
			return true
		}
		if len(fields) >= 4 && fields[1] == "--prefix" && (fields[3] == "test" || fields[3] == "lint") {
			return true
		}
	case "cargo":
		return len(fields) >= 2 && (fields[1] == "test" || fields[1] == "check" || fields[1] == "clippy")
	case "golangci-lint", "eslint", "tsc", "mypy", "ruff", "flake8", "vitest", "pytest", "jest":
		return true
	}
	return false
}

func extractToolTargetPath(input ToolApprovalInput, workspaceRoot string) string {
	var candidates []string
	if raw := strings.TrimSpace(input.RawInput); raw != "" && strings.HasPrefix(raw, "{") {
		var m map[string]any
		if json.Unmarshal([]byte(raw), &m) == nil {
			for _, k := range []string{"file_path", "filePath", "path", "TargetFile", "target_file", "filename"} {
				if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
					candidates = append(candidates, strings.TrimSpace(v))
				}
			}
		}
	}
	for _, rawPath := range candidates {
		if workspaceRoot != "" && filepath.IsAbs(rawPath) {
			if rel, err := filepath.Rel(workspaceRoot, rawPath); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
				return filepath.ToSlash(filepath.Clean(rel))
			}
		}
		if !filepath.IsAbs(rawPath) {
			clean := filepath.ToSlash(filepath.Clean(rawPath))
			clean = strings.TrimPrefix(clean, "./")
			if clean != "" && clean != "." && !strings.HasPrefix(clean, "..") {
				return clean
			}
		}
	}
	return ""
}

func suggestApprovalDir(input ToolApprovalInput, workspaceRoot string) string {
	rel := extractToolTargetPath(input, workspaceRoot)
	if rel == "" {
		return ""
	}
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." || dir == "/" || dir == "" {
		return ""
	}
	return dir
}

func isWriteFileTool(toolName string) bool {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "edit", "write", "write_file", "edit_file", "multi_edit", "multiedit", "replace_file_content", "multi_replace_file_content", "write_to_file", "apply_patch", "notebookedit":
		return true
	default:
		return false
	}
}

func matchesApprovalRules(rules []model.ApprovalRule, input ToolApprovalInput, workspaceRoot string) (bool, string) {
	if len(rules) == 0 {
		return false, ""
	}
	for _, rule := range rules {
		switch rule.Kind {
		case ApprovalRuleReadOnlyTest:
			if isSessionReadOnlyOrTestCommand(input.ToolName, input.Command) {
				return true, "matched session rule: readonly/test command"
			}
		case ApprovalRuleWriteDir:
			if rule.Pattern != "" && isWriteFileTool(input.ToolName) {
				if rel := extractToolTargetPath(input, workspaceRoot); rel != "" {
					if rel == rule.Pattern || strings.HasPrefix(rel, rule.Pattern+"/") {
						return true, fmt.Sprintf("matched session rule: write in %s/", rule.Pattern)
					}
				}
			}
		}
	}
	return false, ""
}

// RequestToolApproval evaluates a live tool invocation from an agent engine.
// Read-only tools and auto-mode tasks pass immediately; write/shell tools in
// ask mode pause the tool call and surface a mobile/Web confirmation card until
// resolved, cancelled, or timed out.
func (m *ExecutorManager) RequestToolApproval(ctx context.Context, input ToolApprovalInput) (ToolApprovalDecision, string, error) {
	taskID := strings.TrimSpace(input.TaskID)
	if taskID == "" {
		return DecisionDeny, "missing task context", nil
	}

	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return DecisionDeny, "task not found", nil
	}
	cfg, cfgErr := config.LoadConfig()
	if cfgErr != nil {
		cfg = config.DefaultConfig()
	}

	mode := ResolveApprovalMode(task, cfg)
	if mode == ApprovalModeAuto {
		return DecisionAllow, "auto mode", nil
	}
	if isSafeReadOnlyTool(input.ToolName, input.Command) {
		return DecisionAllow, "read-only tool auto-allowed", nil
	}
	if mode == ApprovalModeReadOnly {
		return DecisionDenyReadOnly, "task is in read-only mode", nil
	}

	workspaceRoot := task.WorktreePath
	if workspaceRoot == "" {
		workspaceRoot = task.RepoPath
	}
	if matched, reason := matchesApprovalRules(task.ApprovalRules, input, workspaceRoot); matched {
		return DecisionAllow, reason, nil
	}

	reqID := fmt.Sprintf("tapr-%d", time.Now().UnixNano())
	kind, title, summary := buildToolApprovalCopy(task, input)
	req := &model.ApprovalRequest{
		ID:           reqID,
		Kind:         kind,
		Title:        title,
		Summary:      summary,
		ToolName:     strings.TrimSpace(input.ToolName),
		Command:      truncateRunes(strings.TrimSpace(input.Command), 400),
		SuggestedDir: suggestApprovalDir(input, workspaceRoot),
		Runtime:      true,
		RepoName:     task.RepoName,
		BranchName:   task.BranchName,
		Prompt:       truncateRunes(strings.TrimSpace(input.Command), 300),
		Version:      task.CurrentVersion,
		RequestedAt:  time.Now(),
	}
	if req.Prompt == "" {
		req.Prompt = truncateRunes(strings.TrimSpace(input.Summary), 300)
	}
	if req.Prompt == "" {
		req.Prompt = truncateRunes(strings.TrimSpace(input.RawInput), 300)
	}

	waiter := &pendingToolApproval{
		ID:         reqID,
		TaskID:     taskID,
		ToolName:   req.ToolName,
		DecisionCh: make(chan ToolApprovalDecision, 1),
	}

	m.mu.Lock()
	if m.toolApprovals == nil {
		m.toolApprovals = make(map[string]*pendingToolApproval)
	}
	m.toolApprovals[taskID] = waiter
	var cancelCh <-chan struct{}
	if inst, ok := m.processes[taskID]; ok && inst != nil {
		cancelCh = inst.CancelCh
	}
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		if cur, ok := m.toolApprovals[taskID]; ok && cur.ID == reqID {
			delete(m.toolApprovals, taskID)
		}
		m.mu.Unlock()
	}()

	_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		t.Status = model.StatusWaitingApproval
		t.PendingApproval = req
		t.CurrentStage = fmt.Sprintf("🛡️ 等待审批工具调用: %s", req.ToolName)
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛡️ [%s] 工具调用待审批 (%s): %s", time.Now().Format("15:04:05"), req.ToolName, truncateRunes(req.Summary, 120)))
	})
	notifyStreamPublished()

	timeout := defaultToolApprovalTimeout
	if m.toolApprovalTimeout > 0 {
		timeout = m.toolApprovalTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case decision := <-waiter.DecisionCh:
		switch decision {
		case DecisionAllow:
			return DecisionAllow, "approved by user", nil
		case DecisionDenyReadOnly:
			return DecisionDenyReadOnly, "user switched task to read-only mode; do not modify files or run mutating commands", nil
		default:
			return DecisionDeny, "rejected by user in Airhelm console", nil
		}
	case <-cancelCh:
		m.clearStaleToolApproval(taskID, reqID)
		return DecisionDeny, "task cancelled", nil
	case <-ctx.Done():
		m.clearStaleToolApproval(taskID, reqID)
		return DecisionDeny, "approval request cancelled", nil
	case <-timer.C:
		m.clearStaleToolApproval(taskID, reqID)
		return DecisionDeny, "approval timed out", nil
	}
}

func (m *ExecutorManager) clearStaleToolApproval(taskID, reqID string) {
	_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		if t.PendingApproval != nil && t.PendingApproval.ID == reqID {
			t.PendingApproval = nil
			if t.Status == model.StatusWaitingApproval {
				t.Status = model.StatusRunning
			}
		}
	})
	notifyStreamPublished()
}

// HasPendingToolApproval returns true if taskID currently has a live blocked
// runtime tool approval awaiting user confirmation.
func (m *ExecutorManager) HasPendingToolApproval(taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.toolApprovals[taskID]
	return ok
}

// ResolveToolApproval unblocks a live runtime tool approval waiter for taskID.
func (m *ExecutorManager) ResolveToolApproval(taskID, approvalID string, decision ToolApprovalDecision) (bool, error) {
	m.mu.Lock()
	waiter, ok := m.toolApprovals[taskID]
	if !ok || waiter == nil {
		m.mu.Unlock()
		return false, nil
	}
	if approvalID != "" && waiter.ID != approvalID {
		m.mu.Unlock()
		return true, fmt.Errorf("审批请求已过期，请刷新后确认最新操作")
	}
	delete(m.toolApprovals, taskID)
	m.mu.Unlock()

	_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		t.PendingApproval = nil
		t.ActionPending = ""
		t.Status = model.StatusRunning
		switch decision {
		case DecisionAllow:
			t.CurrentStage = fmt.Sprintf("✅ 已放行工具 %s，继续执行...", waiter.ToolName)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("✅ [%s] 已放行工具调用: %s", time.Now().Format("15:04:05"), waiter.ToolName))
		case DecisionDenyReadOnly:
			t.ApprovalMode = ApprovalModeReadOnly
			t.CurrentStage = fmt.Sprintf("🔍 已切为只读模式，拒绝写入工具 %s", waiter.ToolName)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🔍 [%s] 切换只读并拒绝工具调用: %s", time.Now().Format("15:04:05"), waiter.ToolName))
		default:
			t.CurrentStage = fmt.Sprintf("🛑 已拒绝工具 %s，等待模型继续处理...", waiter.ToolName)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛑 [%s] 已拒绝工具调用: %s", time.Now().Format("15:04:05"), waiter.ToolName))
		}
	})
	notifyStreamPublished()

	select {
	case waiter.DecisionCh <- decision:
	default:
	}
	return true, nil
}

// CancelPendingToolApprovals unblocks any waiting tool approval with DecisionDeny.
func (m *ExecutorManager) CancelPendingToolApprovals(taskID string) {
	m.mu.Lock()
	waiter, ok := m.toolApprovals[taskID]
	if ok {
		delete(m.toolApprovals, taskID)
	}
	m.mu.Unlock()
	if ok && waiter != nil {
		select {
		case waiter.DecisionCh <- DecisionDeny:
		default:
		}
	}
}

func buildToolApprovalCopy(task *model.Task, input ToolApprovalInput) (kind, title, summary string) {
	tool := strings.TrimSpace(input.ToolName)
	if tool == "" {
		tool = "tool"
	}
	cmd := strings.TrimSpace(input.Command)
	lowerCmd := strings.ToLower(cmd)
	repoLabel := task.RepoName
	if repoLabel == "" {
		repoLabel = "workspace"
	}

	switch {
	case strings.Contains(lowerCmd, "git push") || strings.Contains(lowerCmd, "gh pr") || strings.Contains(lowerCmd, "glab mr"):
		kind = "push_mr"
		title = fmt.Sprintf("Confirm %s (Push / PR)", tool)
	case strings.Contains(lowerCmd, "rm -rf") || strings.Contains(lowerCmd, "reset --hard") || strings.Contains(lowerCmd, "drop table") || strings.Contains(lowerCmd, "delete "):
		kind = "shell_command"
		title = fmt.Sprintf("Confirm High-Risk %s", tool)
	default:
		kind = "tool_approval"
		title = fmt.Sprintf("Confirm Tool: %s", tool)
	}

	if s := strings.TrimSpace(input.Summary); s != "" {
		summary = s
	} else if cmd != "" {
		summary = fmt.Sprintf("%s wants to run `%s` in %s", tool, truncateRunes(cmd, 140), repoLabel)
	} else {
		summary = fmt.Sprintf("Allow %s to execute `%s` in %s?", model.ResolveEngine(task.ID, task.Engine), tool, repoLabel)
	}
	return kind, title, summary
}

// PrepareHookSettingsFile writes a temporary per-session PreToolUse hook
// settings file consumed by Claude Code (--settings <path>).
func PrepareHookSettingsFile(taskID, engine string) (string, func(), error) {
	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "airhelm"
	}
	sessionDir := paths.TaskSessionDir(taskID)
	if err := os.MkdirAll(sessionDir, 0700); err != nil {
		return "", func() {}, err
	}
	settingsPath := filepath.Join(sessionDir, fmt.Sprintf("%s-approval-hooks.json", model.NormalizeEngine(engine)))
	hookCmd := fmt.Sprintf("%q _tool-approve --engine %s", binPath, model.NormalizeEngine(engine))
	payload := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []map[string]any{
				{
					"matcher": ".*",
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": hookCmd,
						},
					},
				},
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", func() {}, err
	}
	if err := os.WriteFile(settingsPath, raw, 0600); err != nil {
		return "", func() {}, err
	}
	cleanup := func() {
		_ = os.Remove(settingsPath)
	}
	return settingsPath, cleanup, nil
}
