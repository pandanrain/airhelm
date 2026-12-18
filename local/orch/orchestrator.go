package orch

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/model"
)

const (
	DefaultMaxDepth       = 1
	DefaultMaxRounds      = 6
	MaxAllowedRounds      = 20
	MaxReportContentRunes = 8000

	MessageKindReport    = "orch_report"
	MessageKindDirective = "orch_directive"
)

// MessageMeta describes provenance metadata attached to orchestration turns.
type MessageMeta struct {
	MessageKind  string
	SenderTaskID string
	SenderEngine string
	SenderLabel  string
}

// SpawnTaskOptions are internal options passed to the runtime to create and start a child task.
type SpawnTaskOptions struct {
	ParentTaskID string
	Depth        int
	Label        string
	Title        string
	AutoReturn   bool
	MaxRounds    int
	Engine       string
	Model        string
	Effort       string
	RepoName     string
	RepoPath     string
	Env          string
	ApprovalMode string
	Prompt       string
	SenderEngine string
}

// Store abstracts task persistence for orchestration operations and unit testing.
type Store interface {
	GetTask(id string) (*model.Task, error)
	ListTasks() ([]*model.Task, error)
	UpdateTask(id string, updateFn func(*model.Task)) error
}

// Runtime abstracts daemon execution, queuing, pausing, and native wake-up operations.
type Runtime interface {
	SpawnTask(opts SpawnTaskOptions) (*model.Task, error)
	ResumeTask(taskID, prompt string, meta MessageMeta) (*model.Task, error)
	EnqueuePrompt(taskID string, item model.QueuedPromptItem) (*model.Task, error)
	IsTaskBusy(taskID string) bool
	PauseTask(taskID string) error
	ResolveNativeParent(taskID string) (*model.Task, error)
	WakeNativeParent(parentTaskID, prompt string, meta MessageMeta) error
	TriggerSync()
}

// SpawnRequest is the IPC/CLI payload for spawning a managed child agent task.
type SpawnRequest struct {
	ParentTaskID  string `json:"parentTaskId,omitempty"`
	CodexThreadID string `json:"codexThreadId,omitempty"`
	Engine        string `json:"engine"`
	Model         string `json:"model,omitempty"`
	Effort        string `json:"effort,omitempty"`
	Repo          string `json:"repo,omitempty"`
	RepoPath      string `json:"repoPath,omitempty"`
	Env           string `json:"env,omitempty"`
	Label         string `json:"label,omitempty"`
	Title         string `json:"title,omitempty"`
	Prompt        string `json:"prompt"`
	AutoReturn    *bool  `json:"autoReturn,omitempty"`
	MaxRounds     int    `json:"maxRounds,omitempty"`
	RequestID     string `json:"requestId,omitempty"`
}

// SpawnResult is returned immediately after a child task is created and scheduled.
type SpawnResult struct {
	ChildTaskID  string           `json:"childTaskId"`
	ParentTaskID string           `json:"parentTaskId"`
	Engine       string           `json:"engine"`
	Model        string           `json:"model,omitempty"`
	Label        string           `json:"label,omitempty"`
	Status       model.TaskStatus `json:"status"`
	Depth        int              `json:"depth"`
	Round        int              `json:"round"`
	MaxRounds    int              `json:"maxRounds"`
	AutoReturn   bool             `json:"autoReturn"`
	Deduplicated bool             `json:"deduplicated,omitempty"`
	NextHint     string           `json:"nextHint"`
}

// SendRequest sends a follow-up turn to an existing child task.
type SendRequest struct {
	CallerTaskID  string `json:"callerTaskId,omitempty"`
	CodexThreadID string `json:"codexThreadId,omitempty"`
	TargetTaskID  string `json:"targetTaskId"`
	Prompt        string `json:"prompt"`
	RequestID     string `json:"requestId,omitempty"`
}

// SendResult summarizes the delivery outcome for Send.
type SendResult struct {
	TargetTaskID string           `json:"targetTaskId"`
	ParentTaskID string           `json:"parentTaskId"`
	Delivery     string           `json:"delivery"` // "running" | "queued"
	Status       model.TaskStatus `json:"status"`
	Round        int              `json:"round"`
	MaxRounds    int              `json:"maxRounds"`
	Deduplicated bool             `json:"deduplicated,omitempty"`
	NextHint     string           `json:"nextHint"`
}

// TaskBrief is a concise summary of a child task returned by List.
type TaskBrief struct {
	TaskID       string           `json:"taskId"`
	ParentTaskID string           `json:"parentTaskId"`
	Engine       string           `json:"engine"`
	Model        string           `json:"model,omitempty"`
	Label        string           `json:"label,omitempty"`
	Status       model.TaskStatus `json:"status"`
	Stage        string           `json:"stage,omitempty"`
	Round        int              `json:"round"`
	MaxRounds    int              `json:"maxRounds"`
	AutoReturn   bool             `json:"autoReturn"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	LastReply    string           `json:"lastReply,omitempty"`
}

// ReadResult returns status and recent conversation turns of a child task.
type ReadResult struct {
	TaskID       string              `json:"taskId"`
	ParentTaskID string              `json:"parentTaskId"`
	Engine       string              `json:"engine"`
	Model        string              `json:"model,omitempty"`
	Label        string              `json:"label,omitempty"`
	Status       model.TaskStatus    `json:"status"`
	Stage        string              `json:"stage,omitempty"`
	ErrorMessage string              `json:"errorMessage,omitempty"`
	DiffSummary  string              `json:"diffSummary,omitempty"`
	Round        int                 `json:"round"`
	MaxRounds    int                 `json:"maxRounds"`
	Messages     []model.ChatMessage `json:"messages"`
}

// Manager coordinates parent/child multi-agent workflows and enforces guardrails.
type Manager struct {
	store     Store
	runtime   Runtime
	maxDepth  int
	maxRounds int

	mu             sync.Mutex
	requestResults map[string]string // requestId -> target taskID
	reportedExecs  map[string]string // childTaskID -> last reported executionID
	suppressed     map[string]bool   // childTaskID -> suppress next auto-return
}

// NewManager creates an orchestration manager with safe defaults.
func NewManager(st Store, rt Runtime) *Manager {
	return &Manager{
		store:          st,
		runtime:        rt,
		maxDepth:       DefaultMaxDepth,
		maxRounds:      DefaultMaxRounds,
		requestResults: make(map[string]string),
		reportedExecs:  make(map[string]string),
		suppressed:     make(map[string]bool),
	}
}

// SetMaxDepth overrides the maximum allowed nesting depth (minimum 1).
func (m *Manager) SetMaxDepth(depth int) {
	if depth < 1 {
		depth = 1
	}
	m.mu.Lock()
	m.maxDepth = depth
	m.mu.Unlock()
}

// MaxDepth returns the configured maximum nesting depth.
func (m *Manager) MaxDepth() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.maxDepth
}

func isAllowedEngine(engine string) bool {
	norm := strings.ToLower(strings.TrimSpace(engine))
	switch norm {
	case "antigravity", "codex", "deepseek", "codebuddy":
		return true
	default:
		return engines.NewManager("").HasEngine(norm)
	}
}

func normalizeEnv(env string) string {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "prod":
		return "prod"
	case "test":
		return "test"
	default:
		return ""
	}
}

// ResolveCaller resolves the calling task ID and optional task snapshot from explicit ID or CODEX_THREAD_ID.
func (m *Manager) ResolveCaller(explicitID, codexThreadID string) (string, *model.Task, error) {
	callerID := strings.TrimSpace(explicitID)
	threadID := strings.TrimSpace(codexThreadID)

	if callerID == "" && threadID != "" {
		if tasks, err := m.store.ListTasks(); err == nil {
			for _, t := range tasks {
				if t != nil && strings.TrimSpace(t.NativeSessionID) == threadID {
					callerID = t.ID
					return callerID, t, nil
				}
			}
		}
		callerID = "codex:" + threadID
	}

	if callerID == "" {
		return "", nil, fmt.Errorf("无法识别发起调用的主控任务 ID：请确保处于 airhelm 托管会话内，或通过 --parent <taskId|agy:<id>|codex:<id>> 显式指定")
	}

	if task, err := m.store.GetTask(callerID); err == nil && task != nil {
		return callerID, task, nil
	}

	if model.IsNativeTaskID(callerID) {
		if m.runtime != nil {
			if nativeTask, err := m.runtime.ResolveNativeParent(callerID); err == nil && nativeTask != nil {
				return callerID, nativeTask, nil
			}
		}
		// Allow native parent IDs even if not yet in cache; repo/env may be passed explicitly.
		eng, sid, _ := strings.Cut(callerID, ":")
		return callerID, &model.Task{
			ID:               callerID,
			NativeSessionID:  sid,
			Engine:           model.NormalizeEngine(eng),
			IsExternalMirror: true,
		}, nil
	}

	return "", nil, fmt.Errorf("未找到主控任务 %s", callerID)
}

// Spawn creates and starts a clean-context child agent task linked to the caller.
func (m *Manager) Spawn(req SpawnRequest) (*SpawnResult, error) {
	if m.store == nil || m.runtime == nil {
		return nil, fmt.Errorf("编排服务尚未初始化")
	}

	engine := model.NormalizeEngine(req.Engine)
	if !isAllowedEngine(engine) {
		return nil, fmt.Errorf("不支持的目标引擎 %q（内置支持: antigravity, codex, deepseek, codebuddy；或 ~/.airhelm/engines/ 下已安装的外部引擎插件）", req.Engine)
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("prompt 不能为空")
	}

	callerID, parentTask, err := m.ResolveCaller(req.ParentTaskID, req.CodexThreadID)
	if err != nil {
		return nil, err
	}

	// Idempotency check by requestId scoped to caller.
	reqKey := ""
	if rid := strings.TrimSpace(req.RequestID); rid != "" {
		reqKey = "spawn:" + callerID + ":" + rid
		m.mu.Lock()
		existingID := m.requestResults[reqKey]
		m.mu.Unlock()
		if existingID != "" {
			if existing, gErr := m.store.GetTask(existingID); gErr == nil && existing != nil {
				return &SpawnResult{
					ChildTaskID:  existing.ID,
					ParentTaskID: existing.ParentTaskID,
					Engine:       existing.Engine,
					Model:        existing.Model,
					Label:        existing.OrchLabel,
					Status:       existing.Status,
					Depth:        existing.OrchDepth,
					Round:        existing.OrchRound,
					MaxRounds:    existing.OrchMaxRounds,
					AutoReturn:   existing.OrchAutoReturn,
					Deduplicated: true,
					NextHint:     "该 requestId 已创建过子任务，无需重复派生；请结束当前回合等待子任务自动回传。",
				}, nil
			}
		}
	}

	parentDepth := 0
	if parentTask != nil {
		parentDepth = parentTask.OrchDepth
	}
	childDepth := parentDepth + 1
	maxDepth := m.MaxDepth()
	if childDepth > maxDepth {
		return nil, fmt.Errorf("已达到最大编排嵌套深度限制 (%d 层)，当前任务 (depth=%d) 不允许继续派生子 Agent，请在当前会话直接完成任务", maxDepth, parentDepth)
	}

	// Resolve inherited repo and environment with strict no-escalation guard.
	repoName := strings.TrimSpace(req.Repo)
	repoPath := strings.TrimSpace(req.RepoPath)
	parentEnv := ""
	parentEngine := ""
	if parentTask != nil {
		if repoName == "" {
			repoName = strings.TrimSpace(parentTask.RepoName)
		}
		if repoPath == "" {
			repoPath = strings.TrimSpace(parentTask.RepoPath)
		}
		parentEnv = normalizeEnv(parentTask.Env)
		parentEngine = parentTask.Engine
	}

	reqEnv := normalizeEnv(req.Env)
	if strings.TrimSpace(req.Env) != "" && reqEnv == "" {
		return nil, fmt.Errorf("无效的环境参数 %q（仅支持 test 或 prod）", req.Env)
	}
	resolvedEnv := reqEnv
	if resolvedEnv == "" {
		resolvedEnv = parentEnv
	}
	if resolvedEnv == "" {
		resolvedEnv = "test"
	}
	if parentEnv != "prod" && resolvedEnv == "prod" {
		return nil, fmt.Errorf("安全限制：非 prod 作用域的主控任务不允许派生 prod 环境子 Agent")
	}

	autoReturn := true
	if req.AutoReturn != nil {
		autoReturn = *req.AutoReturn
	}
	maxRounds := req.MaxRounds
	if maxRounds <= 0 {
		maxRounds = m.maxRounds
	}
	if maxRounds > MaxAllowedRounds {
		maxRounds = MaxAllowedRounds
	}

	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = engine
	}
	title := FormatOrchChildTitle(label, req.Title, prompt)

	parentApprovalMode := ""
	if parentTask != nil {
		parentApprovalMode = strings.TrimSpace(parentTask.ApprovalMode)
	}

	child, err := m.runtime.SpawnTask(SpawnTaskOptions{
		ParentTaskID: callerID,
		Depth:        childDepth,
		Label:        label,
		Title:        title,
		AutoReturn:   autoReturn,
		MaxRounds:    maxRounds,
		Engine:       engine,
		Model:        strings.TrimSpace(req.Model),
		Effort:       strings.TrimSpace(req.Effort),
		RepoName:     repoName,
		RepoPath:     repoPath,
		Env:          resolvedEnv,
		ApprovalMode: parentApprovalMode,
		Prompt:       prompt,
		SenderEngine: parentEngine,
	})
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	delete(m.suppressed, child.ID)
	if reqKey != "" {
		m.requestResults[reqKey] = child.ID
	}
	m.mu.Unlock()

	m.runtime.TriggerSync()

	hint := "子任务已异步启动，请立即结束当前回合等待守护进程在子任务完成后自动唤醒你（严禁 sleep 轮询）。"
	if !autoReturn {
		hint = "子任务已启动（已关闭自动回传），可通过 airhelm orch read --id " + child.ID + " 查看状态。"
	}

	return &SpawnResult{
		ChildTaskID:  child.ID,
		ParentTaskID: child.ParentTaskID,
		Engine:       child.Engine,
		Model:        child.Model,
		Label:        child.OrchLabel,
		Status:       child.Status,
		Depth:        child.OrchDepth,
		Round:        child.OrchRound,
		MaxRounds:    child.OrchMaxRounds,
		AutoReturn:   child.OrchAutoReturn,
		NextHint:     hint,
	}, nil
}

// Send delivers a follow-up prompt to an existing child task owned by the caller.
func (m *Manager) Send(req SendRequest) (*SendResult, error) {
	if m.store == nil || m.runtime == nil {
		return nil, fmt.Errorf("编排服务尚未初始化")
	}
	targetID := strings.TrimSpace(req.TargetTaskID)
	prompt := strings.TrimSpace(req.Prompt)
	if targetID == "" {
		return nil, fmt.Errorf("targetTaskId (--to) 不能为空")
	}
	if prompt == "" {
		return nil, fmt.Errorf("prompt 不能为空")
	}

	callerID, parentTask, err := m.ResolveCaller(req.CallerTaskID, req.CodexThreadID)
	if err != nil {
		return nil, err
	}

	target, err := m.store.GetTask(targetID)
	if err != nil || target == nil {
		return nil, fmt.Errorf("目标子任务 %s 不存在", targetID)
	}
	if target.ParentTaskID != callerID {
		return nil, fmt.Errorf("拒绝越权操作：任务 %s 不属于当前主控 %s", targetID, callerID)
	}

	reqKey := ""
	if rid := strings.TrimSpace(req.RequestID); rid != "" {
		reqKey = "send:" + callerID + ":" + targetID + ":" + rid
		m.mu.Lock()
		already := m.requestResults[reqKey]
		m.mu.Unlock()
		if already != "" {
			return &SendResult{
				TargetTaskID: target.ID,
				ParentTaskID: target.ParentTaskID,
				Delivery:     "deduplicated",
				Status:       target.Status,
				Round:        target.OrchRound,
				MaxRounds:    target.OrchMaxRounds,
				Deduplicated: true,
				NextHint:     "该 requestId 已投递，无需重复发送；请结束当前回合等待子任务回传。",
			}, nil
		}
	}

	maxRounds := target.OrchMaxRounds
	if maxRounds <= 0 {
		maxRounds = m.maxRounds
	}
	currentRound := target.OrchRound
	if currentRound <= 0 {
		currentRound = 1
	}
	if currentRound >= maxRounds {
		return nil, fmt.Errorf("子任务 %s 已达到自动协作轮次上限 (%d/%d)，请不要继续自动追问，直接汇总当前结论交由用户决策", targetID, currentRound, maxRounds)
	}

	nextRound := currentRound + 1
	_ = m.store.UpdateTask(targetID, func(t *model.Task) {
		t.OrchRound = nextRound
		t.OrchMaxRounds = maxRounds
	})

	m.mu.Lock()
	delete(m.suppressed, targetID)
	m.mu.Unlock()

	senderEngine := ""
	if parentTask != nil {
		senderEngine = parentTask.Engine
	}
	meta := MessageMeta{
		MessageKind:  MessageKindDirective,
		SenderTaskID: callerID,
		SenderEngine: senderEngine,
		SenderLabel:  "主控指令",
	}

	delivery := "running"
	var updated *model.Task
	if m.runtime.IsTaskBusy(targetID) {
		delivery = "queued"
		updated, err = m.runtime.EnqueuePrompt(targetID, model.QueuedPromptItem{
			ID:           fmt.Sprintf("orch-dir-%d", time.Now().UnixNano()),
			Prompt:       prompt,
			Engine:       target.Engine,
			Model:        target.Model,
			Env:          target.Env,
			Effort:       target.ReasoningEffort,
			CreatedAt:    time.Now(),
			MessageKind:  meta.MessageKind,
			SenderTaskID: meta.SenderTaskID,
			SenderEngine: meta.SenderEngine,
			SenderLabel:  meta.SenderLabel,
		})
	} else {
		updated, err = m.runtime.ResumeTask(targetID, prompt, meta)
	}
	if err != nil {
		// Roll back round counter on delivery error.
		_ = m.store.UpdateTask(targetID, func(t *model.Task) {
			t.OrchRound = currentRound
		})
		return nil, err
	}

	if reqKey != "" {
		m.mu.Lock()
		m.requestResults[reqKey] = targetID
		m.mu.Unlock()
	}

	m.runtime.TriggerSync()

	status := target.Status
	if updated != nil {
		status = updated.Status
	}

	return &SendResult{
		TargetTaskID: targetID,
		ParentTaskID: callerID,
		Delivery:     delivery,
		Status:       status,
		Round:        nextRound,
		MaxRounds:    maxRounds,
		NextHint:     "指令已投递给子任务，请结束当前回合等待子任务完成后自动唤醒你。",
	}, nil
}

// List returns all child tasks belonging to the caller.
func (m *Manager) List(callerID, codexThreadID string) ([]TaskBrief, error) {
	if m.store == nil {
		return nil, fmt.Errorf("编排服务尚未初始化")
	}
	resolvedCaller, _, err := m.ResolveCaller(callerID, codexThreadID)
	if err != nil {
		return nil, err
	}

	tasks, err := m.store.ListTasks()
	if err != nil {
		return nil, err
	}

	var out []TaskBrief
	for _, t := range tasks {
		if t == nil || t.ParentTaskID != resolvedCaller {
			continue
		}
		reply := extractLatestAssistantReply(t)
		reply = truncateRunes(reply, 240)
		out = append(out, TaskBrief{
			TaskID:       t.ID,
			ParentTaskID: t.ParentTaskID,
			Engine:       t.Engine,
			Model:        t.Model,
			Label:        t.OrchLabel,
			Status:       t.Status,
			Stage:        t.CurrentStage,
			Round:        t.OrchRound,
			MaxRounds:    t.OrchMaxRounds,
			AutoReturn:   t.OrchAutoReturn,
			UpdatedAt:    t.UpdatedAt,
			LastReply:    reply,
		})
	}
	return out, nil
}

// Read returns status and recent messages for a child task owned by the caller.
func (m *Manager) Read(callerID, codexThreadID, targetID string, maxMessages int) (*ReadResult, error) {
	if m.store == nil {
		return nil, fmt.Errorf("编排服务尚未初始化")
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return nil, fmt.Errorf("taskId (--id) 不能为空")
	}
	resolvedCaller, _, err := m.ResolveCaller(callerID, codexThreadID)
	if err != nil {
		return nil, err
	}

	target, err := m.store.GetTask(targetID)
	if err != nil || target == nil {
		return nil, fmt.Errorf("目标子任务 %s 不存在", targetID)
	}
	if target.ParentTaskID != resolvedCaller {
		return nil, fmt.Errorf("拒绝越权读取：任务 %s 不属于当前主控 %s", targetID, resolvedCaller)
	}

	if maxMessages <= 0 {
		maxMessages = 6
	}
	msgs := target.ChatHistory
	if len(msgs) > maxMessages {
		msgs = msgs[len(msgs)-maxMessages:]
	}
	cloned := make([]model.ChatMessage, len(msgs))
	for i, msg := range msgs {
		cloned[i] = model.CloneChatMessage(msg)
	}

	return &ReadResult{
		TaskID:       target.ID,
		ParentTaskID: target.ParentTaskID,
		Engine:       target.Engine,
		Model:        target.Model,
		Label:        target.OrchLabel,
		Status:       target.Status,
		Stage:        target.CurrentStage,
		ErrorMessage: target.ErrorMessage,
		DiffSummary:  target.DiffSummary,
		Round:        target.OrchRound,
		MaxRounds:    target.OrchMaxRounds,
		Messages:     cloned,
	}, nil
}

// Stop pauses a child task owned by the caller and disables its auto-return.
func (m *Manager) Stop(callerID, codexThreadID, targetID string) error {
	if m.store == nil || m.runtime == nil {
		return fmt.Errorf("编排服务尚未初始化")
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return fmt.Errorf("taskId (--id) 不能为空")
	}
	resolvedCaller, _, err := m.ResolveCaller(callerID, codexThreadID)
	if err != nil {
		return err
	}

	target, err := m.store.GetTask(targetID)
	if err != nil || target == nil {
		return fmt.Errorf("目标子任务 %s 不存在", targetID)
	}
	if target.ParentTaskID != resolvedCaller {
		return fmt.Errorf("拒绝越权停止：任务 %s 不属于当前主控 %s", targetID, resolvedCaller)
	}

	m.mu.Lock()
	m.suppressed[targetID] = true
	m.mu.Unlock()

	_ = m.store.UpdateTask(targetID, func(t *model.Task) {
		t.OrchAutoReturn = false
		t.QueuedPrompts = nil
	})
	_ = m.runtime.PauseTask(targetID)
	m.runtime.TriggerSync()
	return nil
}

// CancelChildren cascades pause and auto-return suppression to all descendant child tasks.
func (m *Manager) CancelChildren(parentTaskID string) []string {
	if m.store == nil || m.runtime == nil || strings.TrimSpace(parentTaskID) == "" {
		return nil
	}
	tasks, err := m.store.ListTasks()
	if err != nil {
		return nil
	}

	childrenByParent := make(map[string][]*model.Task)
	for _, t := range tasks {
		if t != nil && t.ParentTaskID != "" {
			childrenByParent[t.ParentTaskID] = append(childrenByParent[t.ParentTaskID], t)
		}
	}

	var cancelled []string
	queue := []string{parentTaskID}
	visited := map[string]bool{parentTaskID: true}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for _, child := range childrenByParent[curr] {
			if visited[child.ID] {
				continue
			}
			visited[child.ID] = true
			queue = append(queue, child.ID)

			m.mu.Lock()
			m.suppressed[child.ID] = true
			m.mu.Unlock()

			_ = m.store.UpdateTask(child.ID, func(t *model.Task) {
				t.OrchAutoReturn = false
				t.QueuedPrompts = nil
			})
			if m.runtime.IsTaskBusy(child.ID) || child.Status == model.StatusRunning || child.Status == model.StatusQueued {
				_ = m.runtime.PauseTask(child.ID)
			}
			cancelled = append(cancelled, child.ID)
		}
	}
	if len(cancelled) > 0 {
		m.runtime.TriggerSync()
	}
	return cancelled
}

// HandleTaskExecutionFinished automatically reports a finished child task's output back to its parent.
func (m *Manager) HandleTaskExecutionFinished(childTaskID string, stopped bool) {
	if m.store == nil || m.runtime == nil {
		return
	}

	m.mu.Lock()
	suppressed := m.suppressed[childTaskID]
	delete(m.suppressed, childTaskID)
	m.mu.Unlock()

	if stopped || suppressed {
		return
	}

	child, err := m.store.GetTask(childTaskID)
	if err != nil || child == nil {
		return
	}
	if child.ParentTaskID == "" || !child.OrchAutoReturn {
		return
	}
	// If child still has queued directives of its own, wait until its queue drains.
	if len(child.QueuedPrompts) > 0 {
		return
	}

	execKey := child.CurrentExecutionID
	if execKey == "" {
		execKey = fmt.Sprintf("v%d-%d", child.CurrentVersion, len(child.ChatHistory))
	}
	m.mu.Lock()
	if m.reportedExecs[childTaskID] == execKey {
		m.mu.Unlock()
		return
	}
	m.reportedExecs[childTaskID] = execKey
	m.mu.Unlock()

	reportPrompt := buildChildReportPrompt(child)
	meta := MessageMeta{
		MessageKind:  MessageKindReport,
		SenderTaskID: child.ID,
		SenderEngine: child.Engine,
		SenderLabel:  child.OrchLabel,
	}

	parentID := child.ParentTaskID
	parentTask, _ := m.store.GetTask(parentID)
	isNativeParent := (parentTask == nil && model.IsNativeTaskID(parentID)) || (parentTask != nil && parentTask.IsExternalMirror)

	if isNativeParent {
		if err := m.runtime.WakeNativeParent(parentID, reportPrompt, meta); err != nil {
			log.Printf("⚠️ [Orch] 唤醒原生主控 %s 失败 (子任务 %s): %v", parentID, child.ID, err)
		} else {
			log.Printf("🤝 [Orch] 已将子任务 %s (%s) 回报投递至原生主控 %s", child.ID, child.Engine, parentID)
		}
		m.runtime.TriggerSync()
		return
	}

	if parentTask == nil {
		log.Printf("⚠️ [Orch] 父任务 %s 已不存在，跳过子任务 %s 的自动回传", parentID, child.ID)
		return
	}

	if m.runtime.IsTaskBusy(parentID) || parentTask.Status == model.StatusRunning || len(parentTask.QueuedPrompts) > 0 {
		_, err = m.runtime.EnqueuePrompt(parentID, model.QueuedPromptItem{
			ID:           fmt.Sprintf("orch-rep-%s-%d", child.ID, time.Now().UnixNano()),
			Prompt:       reportPrompt,
			Engine:       parentTask.Engine,
			Model:        parentTask.Model,
			Env:          parentTask.Env,
			Effort:       parentTask.ReasoningEffort,
			CreatedAt:    time.Now(),
			MessageKind:  meta.MessageKind,
			SenderTaskID: meta.SenderTaskID,
			SenderEngine: meta.SenderEngine,
			SenderLabel:  meta.SenderLabel,
		})
		if err != nil {
			log.Printf("⚠️ [Orch] 子任务 %s 回报入队父任务 %s 失败: %v", child.ID, parentID, err)
		} else {
			log.Printf("⏳ [Orch] 父任务 %s 正在忙碌，子任务 %s (%s) 回报已入队等待本轮结束自动唤醒", parentID, child.ID, child.Engine)
		}
	} else {
		_, err = m.runtime.ResumeTask(parentID, reportPrompt, meta)
		if err != nil {
			log.Printf("⚠️ [Orch] 唤醒父任务 %s 失败 (子任务 %s): %v", parentID, child.ID, err)
		} else {
			log.Printf("🤝 [Orch] 子任务 %s (%s) 执行完成，已自动唤醒父任务 %s", child.ID, child.Engine, parentID)
		}
	}
	m.runtime.TriggerSync()
}

func extractLatestAssistantReply(task *model.Task) string {
	if task == nil {
		return ""
	}
	if task.CurrentExecutionID != "" {
		for i := len(task.ChatHistory) - 1; i >= 0; i-- {
			msg := task.ChatHistory[i]
			if msg.Role == "assistant" && msg.ExecutionID == task.CurrentExecutionID {
				return extractMessageText(msg)
			}
		}
	}
	for i := len(task.ChatHistory) - 1; i >= 0; i-- {
		msg := task.ChatHistory[i]
		if msg.Role == "assistant" {
			return extractMessageText(msg)
		}
	}
	return ""
}

func extractMessageText(msg model.ChatMessage) string {
	if s := strings.TrimSpace(msg.Content); s != "" {
		return s
	}
	var parts []string
	for _, p := range msg.Parts {
		if p.Kind == "text" {
			if t := strings.TrimSpace(p.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "\n...(内容过长已截断)"
}

// FormatOrchChildTitle builds a concise, labeled title for a spawned child task
// (and its native thread name in Codex App) instead of truncating a raw long prompt.
func FormatOrchChildTitle(label, explicitTitle, prompt string) string {
	base := strings.TrimSpace(explicitTitle)
	if base == "" {
		base = model.ExtractSmartTitle(prompt)
	}
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		return base
	}
	prefix := "[" + cleanLabel + "] "
	if strings.HasPrefix(base, prefix) {
		return base
	}
	return prefix + base
}

func buildChildReportPrompt(child *model.Task) string {
	round := child.OrchRound
	if round <= 0 {
		round = 1
	}
	maxRounds := child.OrchMaxRounds
	if maxRounds <= 0 {
		maxRounds = DefaultMaxRounds
	}

	reply := extractLatestAssistantReply(child)
	truncated := false
	if len([]rune(reply)) > MaxReportContentRunes {
		reply = truncateRunes(reply, MaxReportContentRunes)
		truncated = true
	}

	var b strings.Builder
	labelPart := child.Engine
	if child.OrchLabel != "" && !strings.EqualFold(child.OrchLabel, child.Engine) {
		labelPart = fmt.Sprintf("%s / %s", child.Engine, child.OrchLabel)
	}
	b.WriteString(fmt.Sprintf("【来自子 Agent (%s) 的协作回报】\n", labelPart))
	b.WriteString(fmt.Sprintf("- 子任务 ID: `%s`\n", child.ID))
	b.WriteString(fmt.Sprintf("- 引擎 / 模型: %s", child.Engine))
	if child.Model != "" {
		b.WriteString(" / " + child.Model)
	}
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("- 执行状态: %s（第 %d/%d 轮）\n", child.Status, round, maxRounds))
	if strings.TrimSpace(child.ErrorMessage) != "" {
		b.WriteString(fmt.Sprintf("- 错误信息: %s\n", strings.TrimSpace(child.ErrorMessage)))
	}
	b.WriteString("\n### 子 Agent 输出\n")
	if reply != "" {
		b.WriteString(reply)
		b.WriteString("\n")
	} else {
		b.WriteString("（子 Agent 未产生正文输出，请查看状态或错误信息）\n")
	}
	if truncated {
		b.WriteString(fmt.Sprintf("\n> 如需查看完整历史输出，可执行 `airhelm orch read --id %s`。\n", child.ID))
	}
	b.WriteString("\n### 下一步指引\n")
	if round >= maxRounds {
		b.WriteString(fmt.Sprintf("⚠️ 已达到自动协作轮次上限 (%d/%d)。请不要再向该子 Agent 发送新轮次，直接汇总当前结果、改动与未决问题向用户汇报。\n", round, maxRounds))
	} else {
		b.WriteString(fmt.Sprintf("- 若需基于反馈修正后再复审，请修改后执行 `airhelm orch send --to %s --prompt \"...\"` 并结束当前回合；\n", child.ID))
		b.WriteString("- 若问题已解决或审查通过，请直接向用户输出最终总结（不要再调用 orch 命令）。\n")
	}
	return b.String()
}
