package proto

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// TaskAttachment 用户或系统附件材料
type TaskAttachment struct {
	Name       string `json:"name"`
	Size       int64  `json:"size,omitempty"`
	Type       string `json:"type,omitempty"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Path       string `json:"path,omitempty"`
	Key        string `json:"key,omitempty"`
	URL        string `json:"url,omitempty"`
}

// TokenUsage 记录单轮执行的 Token 与费用消耗（由支持上报的引擎填充）
type TokenUsage struct {
	InputTokens     int     `json:"inputTokens,omitempty"`
	OutputTokens    int     `json:"outputTokens,omitempty"`
	CacheReadTokens int     `json:"cacheReadTokens,omitempty"`
	TotalTokens     int     `json:"totalTokens,omitempty"`
	CostUSD         float64 `json:"costUsd,omitempty"`
}

// ChatMessage 表示多轮交互中的一条消息
type ChatMessage struct {
	ID           string           `json:"id,omitempty"`
	ExecutionID  string           `json:"executionId,omitempty"`
	Role         string           `json:"role"`             // user | assistant | system
	Content      string           `json:"content"`          // 消息内容
	CreatedAt    time.Time        `json:"createdAt"`        // 发送时间
	Status       string           `json:"status,omitempty"` // running | completed | stopped | failed
	EndedAt      *time.Time       `json:"endedAt,omitempty"`
	Parts        []ChatPart       `json:"parts,omitempty"`
	Attachments  []TaskAttachment `json:"attachments,omitempty"`
	Usage        *TokenUsage      `json:"usage,omitempty"`
	Error        string           `json:"error,omitempty"`
	DiffSummary  string           `json:"diffSummary,omitempty"`
	MRURL        string           `json:"mrUrl,omitempty"`
	MRIID        int              `json:"mrIid,omitempty"`
	MRStatus     string           `json:"mrStatus,omitempty"`
	MessageKind  string           `json:"messageKind,omitempty"` // "" | "orch_report" | "orch_directive"
	SenderTaskID string           `json:"senderTaskId,omitempty"`
	SenderEngine string           `json:"senderEngine,omitempty"`
	SenderLabel  string           `json:"senderLabel,omitempty"`
}

// ChatPart is a display block within one execution. IDs remain stable across polling snapshots.
type ChatPart struct {
	ID         string     `json:"id"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	Kind       string     `json:"kind"` // text | tool | log
	Text       string     `json:"text,omitempty"`
	Name       string     `json:"name,omitempty"`
	Input      string     `json:"input,omitempty"`
	Output     string     `json:"output,omitempty"`
	Status     string     `json:"status,omitempty"` // running | completed | failed | interrupted
	StartedAt  time.Time  `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt,omitempty"`
}

func CloneChatMessage(m ChatMessage) ChatMessage {
	m.Parts = append([]ChatPart(nil), m.Parts...)
	m.Attachments = append([]TaskAttachment(nil), m.Attachments...)
	if m.Usage != nil {
		u := *m.Usage
		m.Usage = &u
	}
	return m
}

// EnrichOrchMessage populates orchestration provenance metadata on user messages
// recovered from native session histories (e.g. Antigravity Hub or Codex threads).
func EnrichOrchMessage(m *ChatMessage) {
	if m == nil || m.Role != "user" || m.MessageKind != "" {
		return
	}
	trimmed := strings.TrimSpace(m.Content)
	const reportPrefix = "【来自子 Agent ("
	const reportSuffix = ") 的协作回报】"
	if strings.HasPrefix(trimmed, reportPrefix) {
		rest := trimmed[len(reportPrefix):]
		if end := strings.Index(rest, reportSuffix); end != -1 {
			m.MessageKind = "orch_report"
			m.SenderLabel = strings.TrimSpace(rest[:end])
			for _, line := range strings.Split(rest[end+len(reportSuffix):], "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "- 子任务 ID:") {
					idVal := strings.TrimSpace(strings.TrimPrefix(line, "- 子任务 ID:"))
					idVal = strings.Trim(idVal, "` ")
					if idVal != "" {
						m.SenderTaskID = idVal
					}
					break
				}
			}
		}
	}
}

// TaskStatus 任务生命周期状态
type TaskStatus string

const (
	StatusCreated         TaskStatus = "CREATED"
	StatusUnassigned      TaskStatus = "UNASSIGNED"
	StatusClaimed         TaskStatus = "CLAIMED"
	StatusRunning         TaskStatus = "RUNNING"
	StatusPaused          TaskStatus = "PAUSED"
	StatusTesting         TaskStatus = "TESTING"
	StatusMRCreated       TaskStatus = "MR_CREATED"
	StatusResolved        TaskStatus = "RESOLVED"
	StatusFinished        TaskStatus = "FINISHED"
	StatusFailed          TaskStatus = "FAILED"
	StatusQueued          TaskStatus = "QUEUED"
	StatusWaitingDisk     TaskStatus = "WAITING_DISK"
	StatusWaitingApproval TaskStatus = "WAITING_APPROVAL"
)

// ApprovalRule represents a fine-grained session-scoped approval memory rule.
type ApprovalRule struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // "readonly_test" | "write_dir"
	Pattern   string    `json:"pattern,omitempty"`
	Label     string    `json:"label,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// ApprovalRequest describes a pending human-in-the-loop gate confirmation shown on Web/Mobile.
type ApprovalRequest struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"` // "write_execution" | "push_mr" | "shell_command" | "tool_approval"
	Title        string    `json:"title"`
	Summary      string    `json:"summary"`
	ToolName     string    `json:"toolName,omitempty"`
	Command      string    `json:"command,omitempty"`
	SuggestedDir string    `json:"suggestedDir,omitempty"`
	Runtime      bool      `json:"runtime,omitempty"`
	RepoName     string    `json:"repoName,omitempty"`
	BranchName   string    `json:"branchName,omitempty"`
	Prompt       string    `json:"prompt,omitempty"`
	Version      int       `json:"version"`
	RequestedAt  time.Time `json:"requestedAt"`
}

// Task 表示一个研发排障/开发任务
type Task struct {
	ID                   string              `json:"id"`
	SourceType           string              `json:"sourceType"`
	SourceID             string              `json:"sourceId"`
	BugID                int                 `json:"bugId"`
	Title                string              `json:"title"`
	Severity             string              `json:"severity"`
	Priority             string              `json:"priority"`
	Status               TaskStatus          `json:"status"`
	ActionPending        string              `json:"actionPending"`
	Engine               string              `json:"engine"`
	Model                string              `json:"model,omitempty"`
	Env                  string              `json:"env,omitempty"`
	RepoName             string              `json:"repoName"`
	RepoPath             string              `json:"repoPath"`
	BaseBranch           string              `json:"baseBranch,omitempty"`
	BranchName           string              `json:"branchName"`
	WorktreePath         string              `json:"worktreePath"`
	BaseCommitSHA        string              `json:"baseCommitSha"`
	CurrentVersion       int                 `json:"currentVersion"`
	CurrentStage         string              `json:"currentStage"`
	LogSummary           []string            `json:"logSummary"`
	DiffSummary          string              `json:"diffSummary"`
	MRURL                string              `json:"mrUrl"`
	MRIID                int                 `json:"mrIid,omitempty"`
	MRTargetBranch       string              `json:"mrTargetBranch,omitempty"`
	MRSourceBranch       string              `json:"mrSourceBranch,omitempty"`
	MRStatus             string              `json:"mrStatus,omitempty"`
	MRMerged             bool                `json:"mrMerged,omitempty"`
	MRClosed             bool                `json:"mrClosed,omitempty"`
	ResolutionComment    string              `json:"resolutionComment,omitempty"`
	VerificationEvidence string              `json:"verificationEvidence,omitempty"`
	Assignee             string              `json:"assignee"`
	ErrorMessage         string              `json:"errorMessage"`
	CurrentExecutionID   string              `json:"currentExecutionId,omitempty"`
	RawContent           string              `json:"rawContent,omitempty"`
	CurrentPrompt        string              `json:"currentPrompt,omitempty"`
	Attachments          []TaskAttachment    `json:"attachments,omitempty"`
	ChatHistory          []ChatMessage       `json:"chatHistory,omitempty"`
	QueuedPrompts        []QueuedPromptItem  `json:"queuedPrompts,omitempty"`
	LastAction           *ActionSummary      `json:"lastAction,omitempty"`
	IsPinned             bool                `json:"isPinned,omitempty"`
	IsArchived           bool                `json:"isArchived,omitempty"`
	NativeSessionID      string              `json:"nativeSessionId,omitempty"`
	IsExternalMirror     bool                `json:"isExternalMirror,omitempty"`
	NativeControl        string              `json:"nativeControl,omitempty"`
	NativeCapabilities   *NativeCapabilities `json:"nativeCapabilities,omitempty"`
	NativeControlReason  string              `json:"nativeControlReason,omitempty"`
	NativeActiveTurnID   string              `json:"nativeActiveTurnId,omitempty"`
	NativeHistoryReady   bool                `json:"nativeHistoryReady,omitempty"`
	NativeHistoryCursor  string              `json:"nativeHistoryCursor,omitempty"`
	DetailOmitted        bool                `json:"detailOmitted,omitempty"`
	ReasoningEffort      string              `json:"reasoningEffort,omitempty"`
	SyncRevision         uint64              `json:"syncRevision,omitempty"`
	ArchivedMRIID        int                 `json:"archivedMrIid,omitempty"`
	LastUsedAt           time.Time           `json:"lastUsedAt,omitempty"`
	CreatedAt            time.Time           `json:"createdAt"`
	UpdatedAt            time.Time           `json:"updatedAt"`
	LastMessageAt        time.Time           `json:"lastMessageAt,omitempty"`
	LastMessageRole      string              `json:"lastMessageRole,omitempty"`
	DeviceID             string              `json:"deviceId,omitempty"`
	ClientHostname       string              `json:"clientHostname,omitempty"`
	ParentTaskID         string              `json:"parentTaskId,omitempty"`
	OrchDepth            int                 `json:"orchDepth,omitempty"`
	OrchLabel            string              `json:"orchLabel,omitempty"`
	OrchAutoReturn       bool                `json:"orchAutoReturn,omitempty"`
	OrchRound            int                 `json:"orchRound,omitempty"`
	OrchMaxRounds        int                 `json:"orchMaxRounds,omitempty"`
	ApprovalMode         string              `json:"approvalMode,omitempty"` // "" | "auto" | "ask" | "read-only"
	ApprovedVersion      int                 `json:"approvedVersion,omitempty"`
	PendingApproval      *ApprovalRequest    `json:"pendingApproval,omitempty"`
	ApprovalRules        []ApprovalRule      `json:"approvalRules,omitempty"`
	RoomID               string              `json:"roomId,omitempty"`
	RoomAgentID          string              `json:"roomAgentId,omitempty"`
	RoomReplyMessageID   string              `json:"roomReplyMessageId,omitempty"`
	RoomMentionName      string              `json:"roomMentionName,omitempty"`
}

func (t *Task) SyncLastMessageMeta() {
	if t == nil {
		return
	}
	if len(t.ChatHistory) > 0 {
		last := t.ChatHistory[len(t.ChatHistory)-1]
		if !last.CreatedAt.IsZero() {
			t.LastMessageAt = last.CreatedAt
		} else if !t.UpdatedAt.IsZero() {
			t.LastMessageAt = t.UpdatedAt
		}
		t.LastMessageRole = last.Role
	}
}

func (t *Task) GetLastUsedAt() time.Time {
	if !t.LastUsedAt.IsZero() {
		return t.LastUsedAt
	}
	if !t.UpdatedAt.IsZero() {
		return t.UpdatedAt
	}
	return t.CreatedAt
}

func IsNativeTaskID(taskID string) bool {
	id := strings.ToLower(strings.TrimSpace(taskID))
	return strings.HasPrefix(id, "agy:") ||
		strings.HasPrefix(id, "antigravity:") ||
		strings.HasPrefix(id, "codex:") ||
		strings.HasPrefix(id, "deepseek:") ||
		strings.HasPrefix(id, "ds:") ||
		strings.HasPrefix(id, "codebuddy:") ||
		strings.HasPrefix(id, "cb:")
}

func StripEnginePrefix(taskID string) string {
	idx := strings.Index(taskID, ":")
	if idx >= 0 {
		return taskID[idx+1:]
	}
	return taskID
}

type QueuedPromptItem struct {
	ID                 string           `json:"id"`
	Prompt             string           `json:"prompt"`
	Repo               string           `json:"repo,omitempty"`
	Engine             string           `json:"engine,omitempty"`
	Model              string           `json:"model,omitempty"`
	Env                string           `json:"env,omitempty"`
	Effort             string           `json:"effort,omitempty"`
	Attachments        []TaskAttachment `json:"attachments,omitempty"`
	CreatedAt          time.Time        `json:"createdAt"`
	MessageKind        string           `json:"messageKind,omitempty"`
	SenderTaskID       string           `json:"senderTaskId,omitempty"`
	SenderEngine       string           `json:"senderEngine,omitempty"`
	SenderLabel        string           `json:"senderLabel,omitempty"`
	RoomReplyMessageID string           `json:"roomReplyMessageId,omitempty"`
	ApprovalMode       string           `json:"approvalMode,omitempty"`
}

type NativeCapabilities struct {
	Send          bool   `json:"send"`
	Queue         bool   `json:"queue"`
	CancelQueue   bool   `json:"cancelQueue"`
	StartQueue    bool   `json:"startQueue"`
	Steer         bool   `json:"steer"`
	Stop          bool   `json:"stop"`
	HostConnected bool   `json:"hostConnected"`
	SessionLoaded bool   `json:"sessionLoaded"`
	Reason        string `json:"reason,omitempty"`
}

type ActionSummary struct {
	ID           string    `json:"id"`
	Action       string    `json:"action"`
	Status       string    `json:"status"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	CompletedAt  time.Time `json:"completedAt,omitempty"`
}

type ActionCommand struct {
	ID           string         `json:"id"`
	TaskID       string         `json:"taskId"`
	Action       string         `json:"action"`
	Payload      map[string]any `json:"payload"`
	Status       string         `json:"status"`
	ErrorMessage string         `json:"errorMessage,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
	CompletedAt  time.Time      `json:"completedAt,omitempty"`
}

type ActionACK struct {
	ID        string          `json:"id"`
	TaskID    string          `json:"taskId"`
	Action    string          `json:"action"`
	Status    string          `json:"status"`
	Error     string          `json:"error,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Timestamp int64           `json:"timestamp"`
}

type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsGit bool   `json:"isGit,omitempty"`
}

type ListDirsResponse struct {
	Path          string     `json:"path"`
	Parent        string     `json:"parent,omitempty"`
	Home          string     `json:"home,omitempty"`
	WorkspaceRoot string     `json:"workspaceRoot,omitempty"`
	Entries       []DirEntry `json:"entries"`
}

type DeviceWebhookConfig struct {
	Name      string   `json:"name,omitempty"`
	URL       string   `json:"url"`
	Type      string   `json:"type,omitempty"`
	Events    []string `json:"events,omitempty"`
	Secret    string   `json:"secret,omitempty"`
	HasSecret bool     `json:"hasSecret,omitempty"`
	Enabled   bool     `json:"enabled"`
}

type DeviceConfig struct {
	WorkspaceRoot        string                `json:"workspaceRoot"`
	DefaultEngine        string                `json:"defaultEngine"`
	ApprovalMode         string                `json:"approvalMode"`
	HeadlessTimeoutSec   int                   `json:"headlessTimeoutSec"`
	MaxConcurrentSlots   int                   `json:"maxConcurrentSlots"`
	MaxWorktrees         int                   `json:"maxWorktrees"`
	WorktreeIdleTTLHours int                   `json:"worktreeIdleTtlHours"`
	Webhooks             []DeviceWebhookConfig `json:"webhooks"`
}

type WorktreeItem struct {
	Name         string  `json:"name"`
	Path         string  `json:"path"`
	RepoName     string  `json:"repoName,omitempty"`
	RepoPath     string  `json:"repoPath,omitempty"`
	Branch       string  `json:"branch,omitempty"`
	SizeBytes    int64   `json:"sizeBytes"`
	LastModified int64   `json:"lastModified"`
	TaskID       string  `json:"taskId,omitempty"`
	TaskTitle    string  `json:"taskTitle,omitempty"`
	TaskStatus   string  `json:"taskStatus,omitempty"`
	Running      bool    `json:"running,omitempty"`
	Dirty        bool    `json:"dirty,omitempty"`
	Idle         bool    `json:"idle,omitempty"`
	Prunable     bool    `json:"prunable,omitempty"`
	IdleHours    float64 `json:"idleHours,omitempty"`
}

type WorktreesResponse struct {
	DeviceID       string         `json:"deviceId,omitempty"`
	WorkspaceRoot  string         `json:"workspaceRoot"`
	WorktreesDir   string         `json:"worktreesDir"`
	MaxWorktrees   int            `json:"maxWorktrees"`
	IdleTTLHours   int            `json:"idleTtlHours"`
	TotalCount     int            `json:"totalCount"`
	IdleCount      int            `json:"idleCount"`
	PrunableCount  int            `json:"prunableCount"`
	TotalSizeBytes int64          `json:"totalSizeBytes"`
	Items          []WorktreeItem `json:"items"`
}

type PruneWorktreesResult struct {
	RemovedCount int                `json:"removedCount"`
	FreedBytes   int64              `json:"freedBytes"`
	RemovedPaths []string           `json:"removedPaths,omitempty"`
	SkippedPaths []string           `json:"skippedPaths,omitempty"`
	Errors       []string           `json:"errors,omitempty"`
	Snapshot     *WorktreesResponse `json:"snapshot,omitempty"`
}

type WeeklyStatsBucket struct {
	Key             string  `json:"key"`
	Label           string  `json:"label"`
	Tasks           int     `json:"tasks"`
	Turns           int     `json:"turns"`
	DurationSec     float64 `json:"durationSec"`
	InputTokens     int     `json:"inputTokens"`
	OutputTokens    int     `json:"outputTokens"`
	CacheReadTokens int     `json:"cacheReadTokens"`
	TotalTokens     int     `json:"totalTokens"`
	CostUSD         float64 `json:"costUsd"`
}

type WeeklyStatsResponse struct {
	DeviceID             string              `json:"deviceId,omitempty"`
	Days                 int                 `json:"days"`
	FromTimestamp        int64               `json:"fromTimestamp"`
	ToTimestamp          int64               `json:"toTimestamp"`
	TotalTasks           int                 `json:"totalTasks"`
	TotalTurns           int                 `json:"totalTurns"`
	TotalDurationSec     float64             `json:"totalDurationSec"`
	TotalInputTokens     int                 `json:"totalInputTokens"`
	TotalOutputTokens    int                 `json:"totalOutputTokens"`
	TotalCacheReadTokens int                 `json:"totalCacheReadTokens"`
	TotalTokens          int                 `json:"totalTokens"`
	TotalCostUSD         float64             `json:"totalCostUsd"`
	ByEngine             []WeeklyStatsBucket `json:"byEngine"`
	ByProject            []WeeklyStatsBucket `json:"byProject"`
}

func IsNativePromptAction(action string) bool {
	switch action {
	case "prompt", "chat", "correct", "steer":
		return true
	}
	return false
}

func (t *Task) AllowsNativeAction(action string) bool {
	switch action {
	case "pin", "unpin", "archive", "unarchive", "rename", "switch_env", "update_env", "update_runtime":
		return true
	case "history_page":
		return t.NativeHistoryCursor != ""
	}
	if caps := t.NativeCapabilities; caps != nil {
		switch action {
		case "prompt", "chat", "correct":
			return caps.Send
		case "steer":
			return caps.Steer
		case "pause", "stop":
			return caps.Stop
		case "start_queue":
			return caps.StartQueue
		case "cancel_queue", "cancel_queued_prompt":
			return caps.CancelQueue
		}
		return false
	}
	switch t.NativeControl {
	case "readonly":
		return false
	case "codex":
		if action == "steer" || action == "pause" || action == "stop" {
			return t.NativeActiveTurnID != ""
		}
		return IsNativePromptAction(action) || action == "start_queue" || action == "cancel_queue" || action == "cancel_queued_prompt"
	case "codebuddy":
		if action == "pause" || action == "stop" {
			return t.NativeActiveTurnID != ""
		}
		return IsNativePromptAction(action) && action != "steer"
	case "idle", "":
		return IsNativePromptAction(action) && action != "steer"
	}
	return false
}

var antigravityEfforts = []string{"low", "medium", "high", "xhigh", "max"}

func NormalizeEngine(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "":
		return ""
	case "antigravity", "agy", "gemini":
		return "antigravity"
	case "codebuddy", "cb", "cbc":
		return "codebuddy"
	case "deepseek", "ds":
		return "deepseek"
	case "codex":
		return "codex"
	case "claude", "claude-code", "claudecode", "cc":
		return "claude"
	default:
		return strings.ToLower(strings.TrimSpace(engine))
	}
}

func ResolveEngine(taskID, engine string) string {
	if norm := NormalizeEngine(engine); norm != "" {
		return norm
	}
	if prefix, _, ok := strings.Cut(strings.TrimSpace(taskID), ":"); ok {
		if norm := NormalizeEngine(prefix); norm != "" {
			return norm
		}
	}
	return "antigravity"
}

func NormalizeRuntime(engine, modelName, effort string) (string, string) {
	modelName = strings.TrimSpace(modelName)
	effort = strings.ToLower(strings.TrimSpace(effort))
	if NormalizeEngine(engine) != "antigravity" {
		return modelName, effort
	}

	lowerModel := strings.ToLower(modelName)
	if strings.Contains(lowerModel, "orchestrator") || lowerModel == "gpt-oss-120b-medium" {
		return modelName, effort
	}
	for _, candidate := range antigravityEfforts {
		suffix := "-" + candidate
		if strings.HasSuffix(lowerModel, suffix) {
			modelName = strings.TrimSuffix(modelName, modelName[len(modelName)-len(suffix):])
			if effort == "" {
				effort = candidate
			}
			break
		}
	}
	return modelName, effort
}

// ResolveModelEffort clamps a requested reasoning effort to the option's supported efforts.
func ResolveModelEffort(opt EngineModelOption, requested string) string {
	if opt.EffortMode == "none" || len(opt.Efforts) == 0 {
		return ""
	}
	contains := func(target string) bool {
		for _, e := range opt.Efforts {
			if strings.EqualFold(e, target) {
				return true
			}
		}
		return false
	}
	req := strings.ToLower(strings.TrimSpace(requested))
	if req != "" && contains(req) {
		return req
	}
	// Graceful downgrade chain when a higher effort isn't supported by this model
	downgrades := map[string][]string{
		"ultra":  {"max", "xhigh", "high", "medium", "low"},
		"max":    {"xhigh", "high", "medium", "low"},
		"xhigh":  {"high", "medium", "low"},
		"high":   {"medium", "low"},
		"medium": {"high", "low"},
		"low":    {"medium", "high"},
	}
	for _, fallback := range downgrades[req] {
		if contains(fallback) {
			return fallback
		}
	}
	if def := strings.ToLower(strings.TrimSpace(opt.DefaultEffort)); def != "" && contains(def) {
		return def
	}
	if contains("medium") {
		return "medium"
	}
	if contains("high") {
		return "high"
	}
	return strings.ToLower(strings.TrimSpace(opt.Efforts[0]))
}

// AntigravityCLIModelWithCatalog resolves an Antigravity CLI --model value using discovered catalog metadata when available.
func AntigravityCLIModelWithCatalog(modelName, effort string, catalog []EngineModelOption) string {
	rawModel := strings.TrimSpace(modelName)
	rawEffort := strings.ToLower(strings.TrimSpace(effort))
	if rawModel == "" {
		return ""
	}
	baseModel, resolvedEffort := NormalizeRuntime("antigravity", rawModel, rawEffort)
	for _, opt := range catalog {
		if strings.EqualFold(opt.Value, rawModel) && opt.EffortMode == "none" {
			return opt.Value
		}
		if strings.EqualFold(opt.Value, baseModel) {
			if opt.EffortMode == "none" || len(opt.Efforts) == 0 {
				return opt.Value
			}
			if opt.EffortMode == "suffix" {
				eff := ResolveModelEffort(opt, resolvedEffort)
				if eff != "" {
					return opt.Value + "-" + eff
				}
				return opt.Value
			}
			return opt.Value
		}
	}
	return AntigravityCLIModel(rawModel, rawEffort)
}

func AntigravityCLIModel(modelName, effort string) string {
	rawModel := strings.TrimSpace(modelName)
	baseModel, resolvedEffort := NormalizeRuntime("antigravity", rawModel, effort)
	lowerModel := strings.ToLower(baseModel)
	if strings.Contains(lowerModel, "orchestrator") || lowerModel == "gpt-oss-120b-medium" {
		return rawModel
	}
	hadEffortSuffix := !strings.EqualFold(rawModel, baseModel)
	if resolvedEffort == "" {
		return baseModel
	}
	if strings.HasPrefix(lowerModel, "gemini-") {
		if (strings.HasPrefix(lowerModel, "gemini-3.8-flash") || strings.HasPrefix(lowerModel, "gemini-4-carbon")) &&
			(resolvedEffort == "xhigh" || resolvedEffort == "max") {
			resolvedEffort = "high"
		} else if resolvedEffort == "max" {
			resolvedEffort = "xhigh"
		}
		return baseModel + "-" + resolvedEffort
	}
	if hadEffortSuffix || strings.HasPrefix(lowerModel, "claude-opus-5") || strings.HasPrefix(lowerModel, "claude-sonnet-5") {
		if resolvedEffort == "xhigh" || resolvedEffort == "max" {
			resolvedEffort = "high"
		}
		return baseModel + "-" + resolvedEffort
	}
	return baseModel
}

// ParseTaskAttachments 将用户端或指令传入的附件参数标准化为 TaskAttachment 实体列表
func ParseTaskAttachments(raw any) []TaskAttachment {
	if raw == nil {
		return nil
	}
	if atts, ok := raw.([]TaskAttachment); ok {
		return atts
	}
	if attsPtr, ok := raw.(*[]TaskAttachment); ok && attsPtr != nil {
		return *attsPtr
	}

	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	var res []TaskAttachment
	for idx, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		typ, _ := m["type"].(string)
		key, _ := m["key"].(string)
		fileURL, _ := m["url"].(string)
		previewURL, _ := m["previewUrl"].(string)
		if fileURL == "" && key != "" {
			fileURL = fmt.Sprintf("/api/agent/assets/view?key=%s", url.QueryEscape(key))
		}
		if previewURL == "" {
			previewURL = fileURL
		}
		var sz int64
		switch v := m["size"].(type) {
		case float64:
			sz = int64(v)
		case int:
			sz = int64(v)
		case int64:
			sz = v
		}
		safeName := filepath.Base(name)
		if safeName == "" || safeName == "." || safeName == "/" {
			safeName = fmt.Sprintf("attachment_%d.png", idx+1)
		}
		res = append(res, TaskAttachment{
			Name:       safeName,
			Size:       sz,
			Type:       typ,
			PreviewURL: previewURL,
			Path:       filepath.Join(".agent_task_assets", safeName),
			Key:        key,
			URL:        fileURL,
		})
	}
	return res
}
