package executor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/claudeclient"
	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/discovery"
	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

var (
	streamPublishedHookMu sync.RWMutex
	onStreamPublishedHook func()

	urgentSyncHookMu sync.RWMutex
	onUrgentSyncHook func()

	executionFinishedHookMu sync.RWMutex
	onExecutionFinishedHook func(taskID string, stopped bool)
)

// SetOnStreamPublished 注册模型输出流式事件发布时的回调 (用于触发 broker 快速节流同步)
func SetOnStreamPublished(fn func()) {
	streamPublishedHookMu.Lock()
	defer streamPublishedHookMu.Unlock()
	onStreamPublishedHook = fn
}

// SetOnUrgentSync 注册终态/审批等关键状态跃迁时的无节流即时同步回调
func SetOnUrgentSync(fn func()) {
	urgentSyncHookMu.Lock()
	defer urgentSyncHookMu.Unlock()
	onUrgentSyncHook = fn
}

// SetOnExecutionFinished 注册单轮执行完成时的回调 (用于自动触发队列下一条指令的流转)
func SetOnExecutionFinished(fn func(taskID string, stopped bool)) {
	executionFinishedHookMu.Lock()
	defer executionFinishedHookMu.Unlock()
	onExecutionFinishedHook = fn
}

func notifyStreamPublished() {
	streamPublishedHookMu.RLock()
	fn := onStreamPublishedHook
	streamPublishedHookMu.RUnlock()
	if fn != nil {
		fn()
	}
}

func notifyUrgentSync() {
	urgentSyncHookMu.RLock()
	fn := onUrgentSyncHook
	urgentSyncHookMu.RUnlock()
	if fn != nil {
		fn()
		return
	}
	notifyStreamPublished()
}

func notifyExecutionFinished(taskID string, stopped bool) {
	executionFinishedHookMu.RLock()
	fn := onExecutionFinishedHook
	executionFinishedHookMu.RUnlock()
	if fn != nil {
		go fn(taskID, stopped)
	}
}

func newCodeBuddyCommand(readOnly bool, args ...string) *exec.Cmd {
	cbBin, err := codebuddyclient.LookCodeBuddyPath()
	if err != nil {
		cbBin = "codebuddy"
	}
	permArgs := []string{"-y", "--permission-mode", "bypassPermissions", "--subagent-permission-mode", "bypassPermissions", "--tools", "default"}
	if readOnly {
		permArgs = []string{"--permission-mode", "plan"}
	}
	commandArgs := append(permArgs, args...)
	cmd := exec.Command(cbBin, commandArgs...)
	cmd.Env = make([]string, 0, len(os.Environ())+1)
	for _, envItem := range os.Environ() {
		if !strings.HasPrefix(envItem, "CODEBUDDY_IS_SANDBOX=") {
			cmd.Env = append(cmd.Env, envItem)
		}
	}
	cmd.Env = append(cmd.Env, "CODEBUDDY_IS_SANDBOX=1")
	return cmd
}

// isCodexThreadLocked 探查底层 Codex 会话是否正被活跃进程 (如 ChatGPT.app 及其 app-server) 加锁占用
func isCodexThreadLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	lockPath := filepath.Join(home, ".codex", "thread-writer-locks", sessionID+".lock")
	f, err := os.OpenFile(lockPath, os.O_RDWR, 0666)
	if err != nil {
		return false
	}
	defer f.Close()

	// 尝试非阻塞排他锁探查
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		// 返回 EWOULDBLOCK 或 EAGAIN 说明正被另一个活跃 writer 独占锁定
		return true
	}
	// 探测完成后立即释放，绝不阻碍后续操作
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

func appendCodexModelFlags(args []string, modelName, effort string) []string {
	if modelName != "" {
		args = append(args, "-m", modelName)
	}
	if trimmed := strings.TrimSpace(effort); trimmed != "" {
		args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", trimmed))
	}
	return args
}

func appendCodexExecConfigFlags(args []string, modelName, effort, approvalMode string, interactive bool) []string {
	args = appendCodexModelFlags(args, modelName, effort)
	if !interactive {
		for _, ov := range codexMCPApprovalOverrides(approvalMode) {
			args = append(args, "-c", fmt.Sprintf("%s=%q", ov.Key, ov.Value))
		}
	}
	return args
}

func buildCodexExecArgs(task *model.Task, modelName, promptMsg string, interactive, readOnly bool, imagePaths ...string) []string {
	approvalMode := ""
	if readOnly {
		approvalMode = ApprovalModeReadOnly
	} else if !interactive {
		approvalMode = ResolveApprovalMode(task, nil)
	}
	return buildCodexExecArgsForMode(task, modelName, promptMsg, approvalMode, interactive, imagePaths...)
}

func buildCodexExecArgsForMode(task *model.Task, modelName, promptMsg, approvalMode string, interactive bool, imagePaths ...string) []string {
	readOnly := approvalMode == ApprovalModeReadOnly
	var imgFlags []string
	for _, p := range imagePaths {
		if clean := strings.TrimSpace(p); clean != "" {
			imgFlags = append(imgFlags, "-i", clean)
		}
	}
	if task.NativeSessionID != "" {
		if readOnly {
			args := appendCodexExecConfigFlags([]string{"exec", "--sandbox", "read-only", "resume", task.NativeSessionID, "--json"}, modelName, task.ReasoningEffort, approvalMode, interactive)
			args = append(args, imgFlags...)
			return append(args, "--skip-git-repo-check", promptMsg)
		}
		args := appendCodexExecConfigFlags([]string{"exec", "resume", task.NativeSessionID, "--json"}, modelName, task.ReasoningEffort, approvalMode, interactive)
		args = append(args, imgFlags...)
		return append(args, "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check", promptMsg)
	}
	if interactive {
		args := appendCodexModelFlags(nil, modelName, task.ReasoningEffort)
		return append(args, promptMsg)
	}
	args := appendCodexExecConfigFlags([]string{"exec", "--json"}, modelName, task.ReasoningEffort, approvalMode, interactive)
	if readOnly {
		args = append(args, "--sandbox", "read-only")
		if task.RepoName == "" {
			args = append(args, "--skip-git-repo-check")
		}
	} else if task.RepoName == "" {
		args = append(args, "--skip-git-repo-check")
	} else {
		args = append(args, "--sandbox", "workspace-write")
	}
	args = append(args, imgFlags...)
	return append(args, promptMsg)
}

func isImageAttachmentPath(p string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(p))) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	default:
		return false
	}
}

func mapCodexModel(m string) string {
	trimmed := strings.TrimSpace(m)
	norm := strings.ToLower(trimmed)
	if norm == "" || norm == "default" {
		if cached, _, _ := config.GetCachedEngineModels("codex"); len(cached) > 0 {
			return cached[0].Value
		}
		return "gpt-6.2-astra"
	}
	// Pass through real model slugs directly so newly discovered models (e.g. gpt-6-luna) are never remapped.
	if !strings.ContainsAny(trimmed, " \t") {
		return trimmed
	}
	switch {
	case strings.Contains(norm, "astra") || strings.Contains(norm, "6.2-astra"):
		return "gpt-6.2-astra"
	case strings.Contains(norm, "sol") || strings.Contains(norm, "6.2-sol"):
		return "gpt-6.2-sol"
	case strings.Contains(norm, "terra") || strings.Contains(norm, "6.1"):
		return "gpt-6.1-terra"
	case strings.Contains(norm, "luna"):
		return "gpt-5.6-luna"
	default:
		return trimmed
	}
}

func mapAntigravityModel(m, effort string) string {
	trimmed := strings.TrimSpace(m)
	cleanedModel, resolvedEffort := model.NormalizeRuntime("antigravity", trimmed, effort)
	norm := strings.ToLower(strings.TrimSpace(cleanedModel))
	if resolvedEffort == "" {
		for _, cand := range []string{"xhigh", "high", "medium", "low", "max"} {
			if strings.Contains(norm, " "+cand) || strings.HasSuffix(norm, "-"+cand) {
				resolvedEffort = cand
				break
			}
		}
	}
	cached, _, _ := config.GetCachedEngineModels("antigravity")
	base := cleanedModel
	switch {
	case norm == "" || norm == "default":
		if len(cached) > 0 {
			base = cached[0].Value
		} else {
			base = "gemini-4-hydrogen"
		}
	case !strings.ContainsAny(cleanedModel, " \t"):
		// Real CLI model ID or normalized base ID (e.g. gemini-4-neon, claude-opus-5-5, gemini-pro-orchestrator-neon):
		// preserve verbatim and let catalog-aware effort resolution format the final CLI flag.
		base = cleanedModel
	case strings.Contains(norm, "hydrogen"):
		base = "gemini-4-hydrogen"
	case strings.Contains(norm, "neon") && strings.Contains(norm, "orchestrator"):
		base = "gemini-pro-orchestrator-neon"
	case strings.Contains(norm, "neon"):
		base = "gemini-4-neon"
	case strings.Contains(norm, "carbon"):
		base = "gemini-4-carbon"
	case strings.Contains(norm, "3.8") || strings.Contains(norm, "flash"):
		base = "gemini-3.8-flash"
	case strings.Contains(norm, "sonnet"):
		base = "claude-sonnet-4-6"
	case strings.Contains(norm, "opus"):
		base = "claude-opus-4-6-thinking"
	case strings.Contains(norm, "oss"):
		base = "gpt-oss-120b-medium"
	}
	return model.AntigravityCLIModelWithCatalog(base, resolvedEffort, cached)
}

func mapCodeBuddyModel(m string) string {
	trimmed := strings.TrimSpace(m)
	norm := strings.ToLower(trimmed)
	if norm == "hy4" || norm == "hy4std" {
		return "hy4std"
	}
	if trimmed != "" {
		return trimmed
	}
	return "hy4std"
}

type ProcessInstance struct {
	TaskID               string
	ExecutionID          string
	Engine               string
	MaxEngineConcurrency int
	WorkspacePath        string
	ReadOnly             bool
	Cmd                  *exec.Cmd
	Dir                  string
	PGID                 int
	StartTime            time.Time
	CancelCh             chan struct{}
	DoneCh               chan error
	StopRequested        atomic.Bool
	Cleanup              func()
}

type slotMeta struct {
	Engine               string
	MaxEngineConcurrency int
	WorkspacePath        string
	ReadOnly             bool
}

type ExecutorManager struct {
	mu                  sync.RWMutex
	processes           map[string]*ProcessInstance
	slotQueue           []string                // 等待设备执行槽的任务 ID 队列
	pendingRunners      map[string]func() error // 排队任务的启动执行闭包
	pendingMeta         map[string]slotMeta
	toolApprovals       map[string]*pendingToolApproval
	toolApprovalTimeout time.Duration
	idleTimeoutOverride time.Duration
	maxDurationOverride time.Duration
	codexThreadTasks    map[string]string
}

var (
	defaultManager *ExecutorManager
	managerOnce    sync.Once
)

func GetManager() *ExecutorManager {
	managerOnce.Do(func() {
		defaultManager = &ExecutorManager{
			processes:        make(map[string]*ProcessInstance),
			slotQueue:        make([]string, 0),
			pendingRunners:   make(map[string]func() error),
			pendingMeta:      make(map[string]slotMeta),
			toolApprovals:    make(map[string]*pendingToolApproval),
			codexThreadTasks: make(map[string]string),
		}
	})
	return defaultManager
}

// StartExecution 启动模型 CLI 子进程 (Antigravity / Codex / CodeBuddy / DeepSeek)
func buildExecutionPrompt(task *model.Task) string {
	latestPrompt := task.CurrentPrompt
	if strings.TrimSpace(latestPrompt) == "" {
		latestPrompt = task.RawContent
	}
	if strings.TrimSpace(latestPrompt) == "" {
		latestPrompt = task.Title
	}
	if strings.TrimSpace(latestPrompt) == "" {
		latestPrompt = "请根据当前工作区代码进行分析与推进。"
	}

	// 对于原生镜像会话或已有底层原生 Session 的任务，底层 CLI 本身已持久化全量上下文，
	// 续接时必须保持原汁原味的纯净指令，绝不重复包装和拼接历史多轮记录与背景模板
	if task.IsExternalMirror || task.NativeSessionID != "" {
		var contextNotes []string
		if len(task.Attachments) > 0 {
			for _, att := range task.Attachments {
				if att.Path != "" {
					contextNotes = append(contextNotes, fmt.Sprintf("[附件文件: %s, 位于本地工作区: %s]", att.Name, att.Path))
				} else if att.URL != "" {
					contextNotes = append(contextNotes, fmt.Sprintf("[附件文件: %s, 访问地址: %s]", att.Name, att.URL))
				}
			}
		}
		if len(contextNotes) > 0 {
			return latestPrompt + "\n\n" + strings.Join(contextNotes, "\n")
		}
		return latestPrompt
	}

	// 仅有 1 轮会话且无历史消息，保持纯净直接传递
	if len(task.ChatHistory) <= 1 && task.CurrentVersion <= 1 {
		return latestPrompt
	}

	// 多轮连续对话场景：结构化拼装前序交互与已有方案，彻底恢复上下文记忆，并绝对保留初始约束
	var b strings.Builder
	if task.RepoName == "" {
		b.WriteString("【会话背景】\n")
		if task.Title != "" {
			b.WriteString(fmt.Sprintf("- 会话主题: %s\n", task.Title))
		}
	} else {
		b.WriteString("【任务背景】\n")
		if task.RepoName != "" {
			b.WriteString(fmt.Sprintf("- 目标仓库: %s\n", task.RepoName))
		}
		if task.BranchName != "" {
			b.WriteString(fmt.Sprintf("- 工作分支: %s\n", task.BranchName))
		}
		if task.Title != "" {
			b.WriteString(fmt.Sprintf("- 任务目标: %s\n", task.Title))
		}
	}
	b.WriteString("\n")

	const (
		maxExecutionPromptBytes = 64 * 1024
		maxRootRequirementBytes = 12 * 1024
		maxLatestPromptBytes    = 24 * 1024
	)
	truncateUTF8 := func(s string, maxBytes int, suffix string) string {
		if len(s) <= maxBytes {
			return s
		}
		cut := maxBytes
		for cut > 0 && (s[cut]&0xc0) == 0x80 {
			cut--
		}
		return s[:cut] + suffix
	}

	// 1. 始终锁定并保留用户初始诉求与核心约束 (全程严格生效，无论后续多轮对话如何追加都不丢失)
	rootRequirement := task.RawContent
	if rootRequirement == "" && len(task.ChatHistory) > 0 && task.ChatHistory[0].Role == "user" {
		rootRequirement = task.ChatHistory[0].Content
	}
	if rootRequirement != "" {
		b.WriteString("【用户初始诉求与核心约束 (全程严格遵守)】\n")
		b.WriteString(truncateUTF8(rootRequirement, maxRootRequirementBytes, "\n... (初始诉求过长已截断)"))
		b.WriteString("\n\n")
	}

	latestSection := "【用户最新指令】\n" + truncateUTF8(latestPrompt, maxLatestPromptBytes, "\n... (指令过长已截断)")
	historyHeader := "【此前多轮交互与排查记录】\n"
	budget := maxExecutionPromptBytes - b.Len() - len(historyHeader) - len(latestSection) - 160

	// 2. 按滑动窗口从最新往最早挑选前序多轮历史，避免命令行参数超长触发 E2BIG
	var selected []string
	omitted := 0
	used := 0
	for i := len(task.ChatHistory) - 1; i >= 0; i-- {
		msg := task.ChatHistory[i]
		if i == len(task.ChatHistory)-1 && msg.Role == "user" && msg.Content == latestPrompt {
			continue
		}
		roleName := "用户指令"
		if msg.Role == "assistant" {
			roleName = "AI 助手回复"
		} else if msg.Role == "system" {
			roleName = "系统信息"
		}
		entry := fmt.Sprintf("--- %s ---\n%s\n\n", roleName, msg.Content)
		if budget <= 0 {
			omitted++
			continue
		}
		if used+len(entry) > budget {
			if len(selected) == 0 && budget > 128 {
				entry = truncateUTF8(entry, budget-64, "\n... (历史消息已截断)\n\n")
				selected = append(selected, entry)
				used += len(entry)
			} else {
				omitted++
			}
			for j := i - 1; j >= 0; j-- {
				omitted++
			}
			break
		}
		selected = append(selected, entry)
		used += len(entry)
	}

	b.WriteString(historyHeader)
	if omitted > 0 {
		b.WriteString(fmt.Sprintf("...（已省略更早的 %d 条历史消息，以避免超出命令行参数长度上限）...\n\n", omitted))
	}
	for i := len(selected) - 1; i >= 0; i-- {
		b.WriteString(selected[i])
	}

	b.WriteString(latestSection)
	return b.String()
}

func collectExecutionDiff(task *model.Task, executionDir string) string {
	if task == nil || strings.TrimSpace(executionDir) == "" {
		return ""
	}
	if task.IsExternalMirror {
		if task.BaseCommitSHA == "" {
			return ""
		}
	}
	diff, _ := worktree.GetDiff(executionDir, task.BaseCommitSHA)
	return diff
}

func (m *ExecutorManager) StartExecution(task *model.Task, interactive bool) error {
	m.mu.RLock()
	if _, exists := m.processes[task.ID]; exists {
		m.mu.RUnlock()
		return fmt.Errorf("任务 %s 当前已在运行中", task.ID)
	}
	m.mu.RUnlock()

	cfg, err := config.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	if gated, req := NeedsApprovalGate(task, cfg, false); gated && req != nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusWaitingApproval
			t.PendingApproval = req
			t.ActionPending = ""
			t.CurrentStage = "🛡️ 等待人工审批: " + req.Title
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛡️ [%s] 等待审批 (%s): %s", time.Now().Format("15:04:05"), req.Kind, req.Title))
		})
		notifyStreamPublished()
		return nil
	}

	// 1. 先拿设备的执行槽：槽位已满、引擎达单实例并发上限或同仓库已有写入任务运行时进入队列排队
	resolvedEngine := model.ResolveEngine(task.ID, task.Engine)
	maxEngineConc := 0
	if mf, extErr := engines.NewManager(cfg.WorkspaceRoot).FindManifest(resolvedEngine); extErr == nil {
		maxEngineConc = mf.MaxConcurrency
	}
	lockWorkspace := ""
	if (task.RepoName != "" && task.RepoName != "none" && task.RepoName != "未指定仓库") || task.RepoPath != "" {
		lockWorkspace = resolveWorkspacePath(task, cfg)
	}
	readOnly := ResolveApprovalMode(task, cfg) == ApprovalModeReadOnly
	granted, queuePos := m.TryAcquireSlotForExecution(task.ID, resolvedEngine, maxEngineConc, lockWorkspace, readOnly, func() error {
		latestTask, err := store.GetStore().GetTask(task.ID)
		if err != nil || latestTask == nil {
			latestTask = task
		}
		return m.executeInternal(latestTask, interactive, cfg, false)
	})

	if !granted {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusQueued
			m.mu.RLock()
			runningCount := len(m.processes)
			wsConflict := m.hasWorkspaceConflictLocked(lockWorkspace, readOnly)
			m.mu.RUnlock()
			maxSlots := cfg.GetMaxConcurrentSlots()
			if wsConflict {
				t.CurrentStage = fmt.Sprintf("⏳ 同仓库已有写入任务执行中，排队等待中 (第 %d 位)...", queuePos)
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏳ [%s] 同仓库写入互斥，任务进入执行队列 (第 %d 位)", time.Now().Format("15:04:05"), queuePos))
			} else {
				t.CurrentStage = fmt.Sprintf("⏳ 设备执行槽已满 (当前并发 %d/%d)，排队等待中 (第 %d 位)...", runningCount, maxSlots, queuePos)
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏳ [%s] 并发槽位已满 (%d/%d)，任务进入执行队列 (第 %d 位)", time.Now().Format("15:04:05"), runningCount, maxSlots, queuePos))
			}
		})
		log.Printf("⏳ [ExecutionSlot] 任务 %s 进入排队队列 (排在第 %d 位)", task.ID, queuePos)
		return nil
	}

	// 2. 获得执行槽后，进入内部执行 (在此步骤按需创建/重建工作区，核验磁盘额度)
	return m.executeInternal(task, interactive, cfg, false)
}

// StartNativeContinuation starts a verified idle native session immediately. A
// delayed slot would invalidate the host state checked by the caller.
func (m *ExecutorManager) StartNativeContinuation(task *model.Task) error {
	norm := model.NormalizeEngine(task.Engine)
	supportsExtResume := false
	if mf, extErr := engines.NewManager("").FindManifest(norm); extErr == nil && mf.SupportsResume {
		supportsExtResume = true
	}
	if !task.IsExternalMirror || task.NativeSessionID == "" ||
		(!supportsExtResume && norm != "antigravity" && norm != "deepseek" && norm != "codebuddy" && norm != "claude") {
		return fmt.Errorf("该会话不支持空闲续聊")
	}
	cfg, err := config.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
	}

	if gated, req := NeedsApprovalGate(task, cfg, true); gated && req != nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusWaitingApproval
			t.PendingApproval = req
			t.ActionPending = ""
			t.CurrentStage = "🛡️ 等待人工审批: " + req.Title
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛡️ [%s] 等待审批 (%s): %s", time.Now().Format("15:04:05"), req.Kind, req.Title))
		})
		notifyStreamPublished()
		return nil
	}
	return m.executeInternal(task, false, cfg, true)
}

func (m *ExecutorManager) executeInternal(task *model.Task, interactive bool, cfg *config.AgentConfig, nativeContinuation bool) error {
	engine := model.ResolveEngine(task.ID, task.Engine)
	task.Model, task.ReasoningEffort = model.NormalizeRuntime(engine, task.Model, task.ReasoningEffort)

	// 2.1 原生主目录对齐 (App 同款：零 Worktree 开销，零磁盘垃圾，直接在项目真实主根目录工作)
	workspacePath := task.RepoPath
	if nativeContinuation {
		fi, err := os.Stat(workspacePath)
		if !filepath.IsAbs(workspacePath) || err != nil || !fi.IsDir() {
			return fmt.Errorf("原生会话工作目录不可用")
		}
	} else {
		workspacePath = resolveWorkspacePath(task, cfg)
	}
	if task.BaseCommitSHA == "" {
		if sha, err := worktree.CurrentCommit(workspacePath); err == nil {
			task.BaseCommitSHA = sha
		}
	}

	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.WorktreePath = "" // 真实主根目录直接工作，严禁把主仓库根目录写入 WorktreePath 造成误删
		t.RepoPath = workspacePath
		if t.BaseCommitSHA == "" {
			t.BaseCommitSHA = task.BaseCommitSHA
		}
		t.LastUsedAt = time.Now()
		t.Model = task.Model
		t.ReasoningEffort = task.ReasoningEffort
	})
	task.WorktreePath = ""
	task.RepoPath = workspacePath

	var savedTurnPaths []string
	if len(task.Attachments) > 0 {
		turnAtts := task.Attachments
		if len(task.ChatHistory) > 0 {
			last := task.ChatHistory[len(task.ChatHistory)-1]
			if last.Role == "user" {
				turnAtts = last.Attachments
			}
		}
		if len(turnAtts) > 0 && len(turnAtts) != len(task.Attachments) {
			_ = worktree.SaveAttachmentsToWorktree(workspacePath, task.Attachments)
			savedTurnPaths = worktree.SaveAttachmentsToWorktree(workspacePath, turnAtts)
		} else {
			allSaved := worktree.SaveAttachmentsToWorktree(workspacePath, task.Attachments)
			if len(turnAtts) > 0 {
				savedTurnPaths = allSaved
			}
		}
		worktree.ExcludeAgentMaterials(workspacePath)
	}

	m.mu.Lock()
	if _, exists := m.processes[task.ID]; exists {
		m.mu.Unlock()
		return fmt.Errorf("任务 %s 当前已在运行中", task.ID)
	}

	if nativeContinuation && (len(m.processes) >= cfg.GetMaxConcurrentSlots() || len(m.slotQueue) > 0) {
		m.mu.Unlock()
		return fmt.Errorf("本机执行槽暂不可用，请稍后重试")
	}

	var cmd *exec.Cmd
	var instanceEngineMaxConc int
	var hookCleanup func()
	disableSessionCapture := false
	promptMsg := buildExecutionPrompt(task)
	if len(savedTurnPaths) > 0 && !strings.Contains(promptMsg, ".agent_task_assets/") {
		promptMsg = fmt.Sprintf("%s\n\n[附件材料]: 成员上传了截图/附件，已保存至工作区: %s，请直接使用文件查看工具读取并结合问题分析。", promptMsg, strings.Join(savedTurnPaths, ", "))
	}
	var savedImagePaths []string
	for _, p := range savedTurnPaths {
		if isImageAttachmentPath(p) {
			savedImagePaths = append(savedImagePaths, p)
		}
	}
	approvalMode := ResolveApprovalMode(task, cfg)
	readOnly := approvalMode == ApprovalModeReadOnly

	switch engine {
	case "codex":
		modelName := task.Model
		if modelName == "" {
			modelName = cfg.GetEngineModel("codex")
		}
		modelName = config.ResolveCodexModel(modelName)
		modelName = mapCodexModel(modelName)
		if !interactive {
			m.mu.Unlock()
			handled, err := m.tryExecuteCodexOnSharedHost(task, promptMsg, workspacePath, modelName, approvalMode)
			if handled {
				return err
			}
			m.mu.Lock()
			if _, exists := m.processes[task.ID]; exists {
				m.mu.Unlock()
				return fmt.Errorf("任务 %s 当前已在运行中", task.ID)
			}
		}
		codexPath, err := codexclient.LookCodexPath()
		if err != nil {
			m.mu.Unlock()
			return err
		}

		if task.NativeSessionID != "" && isCodexThreadLocked(task.NativeSessionID) {
			// 检测当前底层 Session 是否已被 ChatGPT.app 或其它活跃进程加锁独占
			log.Printf("🔒 检测到原生 Codex 会话 %s 处于活跃独占锁状态，切换为官方无冲突安全入队模式 (codex queue)", task.NativeSessionID)
			m.mu.Unlock()
			return m.executeCodexViaQueue(task, codexPath, promptMsg)
		}
		cmd = exec.Command(codexPath, buildCodexExecArgsForMode(task, modelName, promptMsg, approvalMode, interactive, savedImagePaths...)...)

	case "claude":
		claudePath, err := claudeclient.LookClaudePath()
		if err != nil {
			m.mu.Unlock()
			return err
		}
		modelName := task.Model
		if modelName == "" {
			modelName = cfg.GetEngineModel("claude")
		}
		claudeArgs := claudeclient.BuildHeadlessArgs(promptMsg, modelName, task.NativeSessionID, readOnly)
		if !interactive && approvalMode == ApprovalModeAsk {
			if settingsPath, cleanup, hookErr := PrepareHookSettingsFile(task.ID, "claude"); hookErr == nil && settingsPath != "" {
				claudeArgs = append(claudeArgs, "--settings", settingsPath)
				hookCleanup = cleanup
			} else if hookErr != nil {
				log.Printf("⚠️ [Claude] 生成工具审批 Hook 配置失败，降级继续执行: %v", hookErr)
			}
		}
		cmd = exec.Command(claudePath, claudeArgs...)

	case "codebuddy":
		if _, err := codebuddyclient.LookCodeBuddyPath(); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("未探查到 codebuddy 可执行文件 (请检查 codebuddy 是否已安装并配置 PATH): %w", err)
		}
		if task.NativeSessionID != "" {
			jCtx, jCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, jobs, listErr := codebuddyclient.FindJobsBySession(jCtx, task.NativeSessionID)
			jCancel()
			if listErr == nil {
				for _, job := range jobs {
					if job.ForegroundHeld {
						m.mu.Unlock()
						return fmt.Errorf("CodeBuddy 会话 %s 由前台持有，请在原生端操作", task.NativeSessionID)
					}
					if job.Alive && job.Status == "busy" {
						m.mu.Unlock()
						return fmt.Errorf("CodeBuddy 会话 %s 正在后台运行，请稍后重试", task.NativeSessionID)
					}
				}
			}
		}
		modelName := task.Model
		if modelName == "" {
			modelName = cfg.GetEngineModel("codebuddy")
		}
		modelName = mapCodeBuddyModel(modelName)
		if task.NativeSessionID != "" {
			args := []string{"-r", task.NativeSessionID, "-p", promptMsg, "--output-format", "stream-json"}
			if modelName != "" {
				args = append(args, "--model", modelName)
			}
			cmd = newCodeBuddyCommand(readOnly, args...)
		} else if interactive {
			args := []string{}
			if modelName != "" {
				args = append(args, "--model", modelName)
			}
			args = append(args, promptMsg)
			cmd = newCodeBuddyCommand(readOnly, args...)
		} else {
			args := []string{"-p", promptMsg, "--output-format", "stream-json"}
			if modelName != "" {
				args = append(args, "--model", modelName)
			}
			cmd = newCodeBuddyCommand(readOnly, args...)
		}

	case "deepseek":
		m.mu.Unlock()
		return m.executeDeepSeekSDK(task, cfg, workspacePath, promptMsg, approvalMode, nativeContinuation)

	case "antigravity":
		antigravityBin, err := config.LookAntigravityPath()
		if err != nil {
			m.mu.Unlock()
			return err
		}
		modelName := task.Model
		if modelName == "" && !nativeContinuation {
			modelName = cfg.GetEngineModel("antigravity")
		}
		if modelName != "" {
			modelName = mapAntigravityModel(modelName, task.ReasoningEffort)
		}
		log.Printf("🤖 使用本地 Antigravity 原生 CLI (路径: %s, 模型: %s) 启动会话 %s (原生镜像: %v, 底座会话: %s)", antigravityBin, modelName, task.ID, task.IsExternalMirror, task.NativeSessionID)
		args := []string{}
		// 统一强制指向官方桌面 App 的 app_data_dir，杜绝目录分裂
		args = append(args, "--app_data_dir=antigravity")

		// 绑定对应项目的 Project ID 或项目名，确保会话正确归属到 Antigravity 桌面 App 侧边栏
		targetWorkspace := task.RepoPath
		if targetWorkspace == "" {
			targetWorkspace = task.WorktreePath
		}
		var projectID string
		if task.NativeSessionID != "" {
			projectID = discovery.ResolveAntigravityProjectIDBySessionID(task.NativeSessionID)
		}
		if projectID == "" && targetWorkspace != "" {
			projectID = discovery.ResolveAntigravityProjectID(targetWorkspace)
		}

		// 若未分配底层会话 ID，优先通过原生 Hub 进程协议直接创建官方 Cascade 会话
		if task.NativeSessionID == "" {
			if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				if cascadeID, cErr := hub.StartCascade(ctx, targetWorkspace, projectID); cErr == nil && cascadeID != "" {
					task.NativeSessionID = cascadeID
					_ = hub.UpdateConversationAnnotations(ctx, cascadeID, task.Title)
					log.Printf("✨ [HubClient] 已通过原生 Hub 进程协议预分配会话 ID: %s", cascadeID)
					_ = discovery.RegisterNativeSession("antigravity", cascadeID, task.Title, targetWorkspace, time.Now())
				}
				cancel()
			}
		}

		if projectID != "" {
			args = append(args, "--project", projectID)
		} else if task.RepoName != "" {
			args = append(args, "--project", task.RepoName)
		}
		if task.NativeSessionID != "" {
			args = append(args, "--conversation", task.NativeSessionID)
		}
		args = append(args, "-p", promptMsg, "--output-format", "stream-json")
		if readOnly && strings.TrimSpace(task.RoomID) == "" {
			// `--mode plan` sets system /plan guidance for standalone read-only tasks, while
			// room chat tasks already carry explicit read-only instructions and skip heavy /plan mode.
			args = append(args, "--mode", "plan", "--dangerously-skip-permissions")
		} else {
			args = append(args, "--dangerously-skip-permissions")
		}
		if modelName != "" {
			args = append(args, "--model", modelName)
		}
		if task.ReasoningEffort != "" {
			args = append(args, "--effort", task.ReasoningEffort)
		}
		cmd = exec.Command(antigravityBin, args...)

		// 注入活跃 Hub 环境变量，使 CLI 与 Hub 进程实时互通
		if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
			cmd.Env = append(cmd.Environ(), hub.FormatEnvVars()...)
		}

	default:
		extMgr := engines.NewManager(cfg.WorkspaceRoot)
		mf, extErr := extMgr.FindManifest(engine)
		if extErr != nil {
			m.mu.Unlock()
			return fmt.Errorf("拒绝执行: 不受支持的未知驱动引擎【%s】(仅支持内置白名单引擎 claude/antigravity/codex/codebuddy/deepseek 或 ~/.airhelm/engines/ 外部引擎插件)", engine)
		}
		modelName := task.Model
		if modelName == "" {
			modelName = cfg.GetEngineModel(engine)
		}
		sessionID := task.NativeSessionID
		if !mf.SupportsResume {
			sessionID = ""
			disableSessionCapture = true
		}
		extCmd, buildErr := extMgr.BuildRunCommand(mf, engines.RunRequest{
			TaskID:      task.ID,
			SessionID:   sessionID,
			Prompt:      promptMsg,
			RepoPath:    workspacePath,
			Model:       modelName,
			Effort:      task.ReasoningEffort,
			ReadOnly:    readOnly,
			Interactive: interactive,
		})
		if buildErr != nil {
			m.mu.Unlock()
			return fmt.Errorf("构建外部引擎插件 %s 执行命令失败: %w", engine, buildErr)
		}
		cmd = extCmd
		instanceEngineMaxConc = mf.MaxConcurrency
	}
	env, workDir, combinedCleanup := prepareChildCommandEnvAndDir(cmd.Environ(), task, nativeContinuation, hookCleanup)
	cmd.Env = env
	cmd.Dir = workDir
	// 启用独立的进程组，支持向负 PGID 发送终止信号
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		combinedCleanup()
		m.mu.Unlock()
		return fmt.Errorf("创建 stdout 管道失败: %v", err)
	}
	cmd.Stderr = cmd.Stdout // 合并 stderr

	if err := cmd.Start(); err != nil {
		combinedCleanup()
		m.mu.Unlock()
		return fmt.Errorf("启动模型进程 (%s) 失败 (dir=%s): %v", engine, cmd.Dir, err)
	}

	if nativeContinuation {
		if t, _ := store.GetStore().GetTask(task.ID); t == nil {
			_ = store.GetStore().SaveTask(task)
		}
	}

	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		pgid = cmd.Process.Pid
	}

	executionID := fmt.Sprintf("%s-%d", task.ID, time.Now().UnixNano())
	doneCh := make(chan error, 1)
	trackedWorkspace := ""
	if (task.RepoName != "" && task.RepoName != "none" && task.RepoName != "未指定仓库") || task.RepoPath != "" {
		trackedWorkspace = workspacePath
	}
	idleTimeout := m.idleTimeoutOverride
	if idleTimeout <= 0 && cfg != nil && cfg.HeadlessTimeoutSec > 0 {
		idleTimeout = time.Duration(cfg.HeadlessTimeoutSec) * time.Second
	}
	maxDuration := m.maxDurationOverride
	if maxDuration <= 0 && cfg != nil && cfg.MaxExecutionSec > 0 {
		maxDuration = time.Duration(cfg.MaxExecutionSec) * time.Second
	}
	instance := &ProcessInstance{
		TaskID:               task.ID,
		ExecutionID:          executionID,
		Engine:               engine,
		MaxEngineConcurrency: instanceEngineMaxConc,
		WorkspacePath:        trackedWorkspace,
		ReadOnly:             readOnly,
		Cmd:                  cmd,
		Dir:                  cmd.Dir,
		PGID:                 pgid,
		StartTime:            time.Now(),
		CancelCh:             make(chan struct{}),
		DoneCh:               doneCh,
		Cleanup:              combinedCleanup,
	}
	m.processes[task.ID] = instance
	m.mu.Unlock()

	transcript := newStreamTranscriptWithEngine(executionID, engine, instance.StartTime)
	if !disableSessionCapture {
		syncedSID := task.NativeSessionID
		transcript.onSessionID = func(eng, sid string) {
			if sid == "" || sid == syncedSID {
				return
			}
			syncedSID = sid
			log.Printf("🔗 捕捉到模型底层会话 (%s: %s)，正在反向同步至原生宿主元数据...", eng, sid)
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.NativeSessionID = sid
			})
			workPath := task.RepoPath
			if workPath == "" {
				workPath = task.WorktreePath
			}
			_ = discovery.RegisterNativeSession(eng, sid, task.Title, workPath, time.Now())
		}
	}
	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		if task.NativeSessionID != "" && t.NativeSessionID == "" {
			t.NativeSessionID = task.NativeSessionID
		}
		t.ChatHistory = append(t.ChatHistory, transcript.snapshot())
		t.Status = model.StatusRunning
		t.PendingApproval = nil
		t.ActionPending = ""
		t.CurrentExecutionID = executionID
		t.CurrentStage = fmt.Sprintf("🚀 模型已启动 (引擎: %s)，正在处理...", engine)
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("🚀 [%s] 模型引擎 %s (PID: %d) 已就绪并开始运行", time.Now().Format("15:04:05"), engine, cmd.Process.Pid))
	})

	// 异步监听输出并维护生命周期 (唯一的 cmd.Wait 调用者)
	safego.Go(func() {
		readErr := readTranscriptWithTimeoutsAndGuard(
			stdoutPipe,
			transcript,
			idleTimeout,
			maxDuration,
			func() bool { return m.HasPendingToolApproval(task.ID) },
			func(message model.ChatMessage) {
				m.publishExecutionProgress(task.ID, executionID, message)
			},
		)
		waitErr := waitProcessWithTimeout(cmd, pgid, readErr != nil)
		if readErr != nil {
			if errors.Is(readErr, ErrIdleTimeout) || errors.Is(readErr, ErrMaxDuration) {
				waitErr = readErr
			} else {
				waitErr = fmt.Errorf("读取模型输出失败: %w", readErr)
			}
		}
		if transcript.err != "" && (waitErr == nil || isGenericExitStatusError(waitErr)) {
			waitErr = fmt.Errorf("%s", transcript.err)
		}
		m.finalizeExecution(task, instance, instance.Cmd.Dir, transcript.snapshot(), waitErr)
	})

	return nil
}

// waitProcessWithTimeout bounds cmd.Wait() so a hung child process cannot leak
// an execution slot. When terminateFirst is true it sends SIGTERM immediately.
func waitProcessWithTimeout(cmd *exec.Cmd, pgid int, terminateFirst bool) error {
	if terminateFirst && pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	waitDone := make(chan error, 1)
	safego.Go(func() {
		waitDone <- cmd.Wait()
	})
	select {
	case err := <-waitDone:
		return err
	case <-time.After(1500 * time.Millisecond):
		if pgid > 0 {
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
		}
		select {
		case err := <-waitDone:
			return err
		case <-time.After(1500 * time.Millisecond):
			if pgid > 0 {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
			return <-waitDone
		}
	}
}

func (m *ExecutorManager) publishExecutionProgress(taskID, executionID string, message model.ChatMessage) {
	_ = store.GetStore().UpdateTaskStreaming(taskID, func(t *model.Task) {
		if t.CurrentExecutionID != executionID {
			return
		}

		replaceExecutionMessage(t, message)
		if len(message.Parts) > 0 {
			part := message.Parts[len(message.Parts)-1]
			switch part.Kind {
			case "text":
				t.CurrentStage = "正在回复…"
			case "tool":
				t.CurrentStage = "工具: " + part.Name
			case "log":
				t.CurrentStage = "正在执行，已收到日志"
			}
		}
	})
	notifyStreamPublished()
}

func (m *ExecutorManager) finalizeExecution(task *model.Task, instance *ProcessInstance, executionDir string, message model.ChatMessage, waitErr error) {
	m.CancelPendingToolApprovals(task.ID)

	// 刷新最新 diff 摘要：普通任务使用隔离 Worktree，受 Gov 接管的
	// 原生镜像会话使用发送前记录的不可变 Git 基线。
	diff := collectExecutionDiff(task, executionDir)

	// 先完成状态与 diff 刷盘 (带 ExecutionID 校验)，再通知 DoneCh，防止新轮次被旧协程踩踏
	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		if t.CurrentExecutionID != instance.ExecutionID {
			return
		}
		if diff != "" {
			t.DiffSummary = diff
		}
		status := "completed"
		if waitErr != nil {
			status = "failed"
			message.Error = waitErr.Error()
		}
		if instance.StopRequested.Load() {
			status = "stopped"
			message.Error = ""
		}
		finishMessage(&message, status, time.Now())
		if diff != "" {
			message.DiffSummary = diff
		}

		replaceExecutionMessage(t, message)
		if status == "stopped" {
			t.Status = model.StatusPaused
			t.ErrorMessage = ""
			return
		}

		if waitErr != nil {
			t.Status = model.StatusFailed
			t.ErrorMessage = waitErr.Error()
			t.CurrentStage = "❌ 执行异常退出: " + waitErr.Error()
		} else if len(t.QueuedPrompts) > 0 {
			t.Status = model.StatusRunning
			t.CurrentStage = fmt.Sprintf("🤖 本轮已完成，正在自动推进下一条排队指令 (剩余 %d 条)...", len(t.QueuedPrompts))
		} else {
			if t.Status != model.StatusMRCreated {
				t.Status = model.StatusFinished
				if diff != "" {
					t.CurrentStage = "✅ 本轮代码改动已完成"
				} else {
					t.CurrentStage = "✅ 本轮会话与分析已完成"
				}
			}
		}
	})
	notifyUrgentSync()

	// 结束后回收：
	// 1. 无论目录是否保留，立即释放执行槽，自动唤醒调度下一个排队任务
	m.ReleaseSlot(task.ID)

	// 2. 回收第一版保守安全回收：仅回收空闲、干净且 HEAD 等于基线 SHA 的无改动目录
	latestTask, _ := store.GetStore().GetTask(task.ID)
	if latestTask != nil {
		m.RecycleTaskWorktreeIfSafe(latestTask)
	}

	if instance.Cleanup != nil {
		instance.Cleanup()
	}

	instance.DoneCh <- waitErr
	close(instance.DoneCh)
	notifyExecutionFinished(task.ID, instance.StopRequested.Load())
}

// PauseExecution 优雅暂停执行进程 (唯一通过 DoneCh 等待，杜绝并发 Wait)
func (m *ExecutorManager) PauseExecution(taskID string) error {
	m.mu.Lock()
	// 检查是否处于排队队列中
	inQueue := false
	var remaining []string
	for _, id := range m.slotQueue {
		if id == taskID {
			inQueue = true
		} else {
			remaining = append(remaining, id)
		}
	}
	if inQueue {
		m.slotQueue = remaining
		delete(m.pendingRunners, taskID)
		delete(m.pendingMeta, taskID)
		m.mu.Unlock()
		return store.GetStore().UpdateTask(taskID, func(t *model.Task) {
			t.Status = model.StatusPaused
			t.ActionPending = ""
			t.CurrentStage = "⏸️ 排队中的任务已取消"
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 任务在排队队列中被主动取消", time.Now().Format("15:04:05")))
		})
	}

	instance, exists := m.processes[taskID]
	m.mu.Unlock()

	if !exists {
		// 检查任务是否本来就是暂停态
		t, err := store.GetStore().GetTask(taskID)
		if err == nil && t.Status == model.StatusPaused {
			return nil
		}
		return fmt.Errorf("任务 %s 当前并未在活跃执行中，无需暂停", taskID)
	}

	instance.StopRequested.Store(true)
	// 针对无独立进程组的实例 (如原生队列代理 PGID <= 0)，严禁向负 PGID 发信号 (避免 kill(0) 杀死 daemon 自己)
	if instance.CancelCh != nil {
		select {
		case <-instance.CancelCh:
		default:
			close(instance.CancelCh)
		}
	}

	if instance.PGID > 0 {
		// 1. 向负 PGID 发送平滑终止信号 SIGTERM
		_ = syscall.Kill(-instance.PGID, syscall.SIGTERM)

		// 2. 等待唯一的 Wait 协程通过 DoneCh 给出退出通知
		select {
		case <-instance.DoneCh:
		case <-time.After(2500 * time.Millisecond):
			// 超时强杀
			_ = syscall.Kill(-instance.PGID, syscall.SIGKILL)
			select {
			case <-instance.DoneCh:
			case <-time.After(1500 * time.Millisecond):
				return fmt.Errorf("暂停任务 %s 超时: 进程组 (PGID %d) 在 SIGKILL 后仍未终止", taskID, instance.PGID)
			}
		}
	} else {
		// 原生队列代理模式，直接等待其退出
		select {
		case <-instance.DoneCh:
		case <-time.After(2500 * time.Millisecond):
		}
	}

	// 3. 此时进程已彻底终结，更新为暂停状态
	task, _ := store.GetStore().GetTask(taskID)
	baseSHA := ""
	if task != nil {
		baseSHA = task.BaseCommitSHA
	}
	diff := ""
	if task != nil {
		task.BaseCommitSHA = baseSHA
		execDir := instance.Dir
		if instance.Cmd != nil && instance.Cmd.Dir != "" {
			execDir = instance.Cmd.Dir
		}
		if execDir != "" {
			diff = collectExecutionDiff(task, execDir)
		}
	}
	return store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		t.Status = model.StatusPaused
		t.ActionPending = ""
		t.CurrentStage = "⏸️ 任务已由人工/手机端主动暂停，工作区现场已保留"
		t.CurrentVersion++
		if diff != "" {
			t.DiffSummary = diff
		}
		if len(t.ChatHistory) > 0 {
			lastIdx := len(t.ChatHistory) - 1
			if t.ChatHistory[lastIdx].Role == "assistant" {
				t.ChatHistory[lastIdx].Status = "stopped"
				now := time.Now()
				t.ChatHistory[lastIdx].EndedAt = &now
				if diff != "" {
					t.ChatHistory[lastIdx].DiffSummary = diff
				}
			}
		}
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 任务执行已平滑暂停，工作区现场保留 (v%d)", time.Now().Format("15:04:05"), t.CurrentVersion))
	})
}

// IsRunning 检查任务是否处于活跃运行态
func (m *ExecutorManager) IsRunning(taskID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, exists := m.processes[taskID]
	return exists
}

func (m *ExecutorManager) HasPendingWork() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.processes) != 0 || len(m.slotQueue) != 0 || len(m.pendingRunners) != 0
}

// KillAllRemainingProcesses 强制终结所有剩余受管进程组 (兜底清场，杜绝孤儿进程)
func (m *ExecutorManager) KillAllRemainingProcesses() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for taskID, inst := range m.processes {
		if inst != nil && inst.PGID > 0 {
			log.Printf("⚠️ 正在强制终结残留任务 %s 进程组 (PGID: %d)...", taskID, inst.PGID)
			_ = syscall.Kill(-inst.PGID, syscall.SIGKILL)
		}
	}
	m.processes = make(map[string]*ProcessInstance)
}

func isExistingDir(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// resolveWorkspacePath 原生对齐桌面 App 习惯：绑了仓库直接定位真实项目根目录，
// 未绑定仓库（纯聊天/房间助手）或目录不存在时回退到自动创建的独立会话目录，不依赖 ~/workspace。
func resolveWorkspacePath(task *model.Task, cfg *config.AgentConfig) string {
	if task != nil {
		if isExistingDir(task.RepoPath) {
			return task.RepoPath
		}
		if isExistingDir(task.WorktreePath) {
			return task.WorktreePath
		}
	}

	workspaceRoot := ""
	if cfg != nil {
		workspaceRoot = strings.TrimSpace(cfg.WorkspaceRoot)
	}

	hasRepo := task != nil &&
		strings.TrimSpace(task.RepoName) != "" &&
		task.RepoName != "none" &&
		task.RepoName != "未指定仓库"
	if hasRepo {
		if cfg != nil && cfg.Repos != nil {
			if rc, ok := cfg.Repos[task.RepoName]; ok && isExistingDir(rc.Path) {
				return rc.Path
			}
		}
		if workspaceRoot != "" {
			target := filepath.Join(workspaceRoot, task.RepoName)
			if isExistingDir(target) {
				return target
			}
		}
		if isExistingDir(workspaceRoot) {
			return workspaceRoot
		}
	}

	if task != nil && strings.TrimSpace(task.ID) != "" {
		sessionDir := paths.TaskSessionDir(task.ID)
		if err := os.MkdirAll(sessionDir, 0755); err == nil {
			return sessionDir
		}
	}
	if isExistingDir(workspaceRoot) {
		return workspaceRoot
	}
	if home, err := os.UserHomeDir(); err == nil && isExistingDir(home) {
		return home
	}
	return os.TempDir()
}

// executeCodexViaQueue 在会话已被活跃桌面进程 (ChatGPT.app) 占用时，走官方无锁消息队列注入
func (m *ExecutorManager) executeCodexViaQueue(task *model.Task, codexPath, promptMsg string) error {
	m.mu.Lock()
	if _, exists := m.processes[task.ID]; exists {
		m.mu.Unlock()
		return fmt.Errorf("任务 %s 当前已在运行中", task.ID)
	}
	executionID := fmt.Sprintf("%s-%d", task.ID, time.Now().UnixNano())
	instance := &ProcessInstance{
		TaskID:      task.ID,
		ExecutionID: executionID,
		StartTime:   time.Now(),
		CancelCh:    make(chan struct{}),
		DoneCh:      make(chan error, 1),
	}
	m.processes[task.ID] = instance
	m.mu.Unlock()

	// 1. 调用官方 codex queue 入队，通知当前持有锁的宿主 App (ChatGPT.app) 接管推理
	args := []string{"queue", "--thread", task.NativeSessionID, "--message", promptMsg, "--resume"}
	qCtx, qCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer qCancel()
	cmd := exec.CommandContext(qCtx, codexPath, args...)
	cmd.WaitDelay = 2 * time.Second
	if task.RepoPath != "" {
		cmd.Dir = task.RepoPath
	} else if task.WorktreePath != "" {
		cmd.Dir = task.WorktreePath
	}
	out, err := cmd.CombinedOutput()
	log.Printf("📥 [CodexQueue] 会话 %s 消息入队执行结果: err=%v, out=%s", task.NativeSessionID, err, strings.TrimSpace(string(out)))
	if err != nil {
		m.mu.Lock()
		delete(m.processes, task.ID)
		m.mu.Unlock()
		m.ReleaseSlot(task.ID)

		errMsg := fmt.Sprintf("Codex 原生入队失败: %v (输出: %s)", err, strings.TrimSpace(string(out)))
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusFailed
			t.ErrorMessage = errMsg
			t.CurrentStage = fmt.Sprintf("❌ %s", errMsg)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("❌ [%s] %s", time.Now().Format("15:04:05"), errMsg))
			t.UpdatedAt = time.Now()
		})
		notifyStreamPublished()
		return fmt.Errorf("%s", errMsg)
	}

	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.Status = model.StatusRunning
		t.CurrentExecutionID = executionID
		t.CurrentStage = "🚀 指令已安全送达原生 App 会话队列，正在由本地引擎消费执行..."
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("📥 [%s] 指令已安全送达原生 App，由活跃宿主自动接管推理", time.Now().Format("15:04:05")))
	})
	notifyStreamPublished()

	// 2. 异步轮询监听协程，追踪最新 rollout 增量并更新至 store
	initialHistoryCount := len(task.ChatHistory)
	safego.Go(func() {
		hasConsumed := false
		defer func() {
			m.mu.Lock()
			delete(m.processes, task.ID)
			m.mu.Unlock()
			m.ReleaseSlot(task.ID)
			instance.DoneCh <- nil
			close(instance.DoneCh)
			notifyExecutionFinished(task.ID, instance.StopRequested.Load())
		}()

		startTime := time.Now()
		for time.Since(startTime) < 5*time.Minute {
			if instance.StopRequested.Load() {
				break
			}
			time.Sleep(500 * time.Millisecond)
			history, st, stage, err := discovery.InspectNativeSession("codex", task.NativeSessionID)
			if err == nil && len(history) > 0 {
				if len(history) > initialHistoryCount {
					hasConsumed = true
				}
				_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
					if t.CurrentExecutionID != executionID {
						return
					}
					t.ChatHistory = history
					t.Status = st
					t.CurrentStage = stage
				})
				notifyStreamPublished()
				if st == model.StatusFinished {
					break
				}
			}
		}

		diffDir := task.WorktreePath
		if diffDir == "" {
			diffDir = task.RepoPath
		}
		diff := collectExecutionDiff(task, diffDir)
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			if t.CurrentExecutionID != executionID {
				return
			}
			if hasConsumed {
				t.Status = model.StatusFinished
				t.CurrentStage = "✅ 本轮原生会话交互已完成"
			} else {
				t.CurrentStage = "⏳ 原生队列指令等待宿主 App 接管中 (已送达本地队列)"
			}
			if diff != "" {
				t.DiffSummary = diff
				for i := len(t.ChatHistory) - 1; i >= 0; i-- {
					if t.ChatHistory[i].Role == "assistant" {
						t.ChatHistory[i].DiffSummary = diff
						break
					}
				}
			}
		})
		notifyStreamPublished()
	})

	return nil
}
