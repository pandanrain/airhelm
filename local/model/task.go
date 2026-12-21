package model

import "github.com/pandanrain/airhelm/proto"

// ExtractSmartTitle 从用户输入或插件提示词中智能提炼高辨识度的问题标题
func ExtractSmartTitle(input string) string {
	return proto.ExtractSmartTitle(input)
}

// GenerateTaskID 生成全局高强唯一任务 ID (格式: TASK-MMDD-HHMMSS-8位随机hex)
func GenerateTaskID() string {
	return proto.GenerateTaskID()
}

type TaskAttachment = proto.TaskAttachment
type TokenUsage = proto.TokenUsage
type ChatMessage = proto.ChatMessage
type ChatPart = proto.ChatPart
type TaskStatus = proto.TaskStatus
type Task = proto.Task
type QueuedPromptItem = proto.QueuedPromptItem
type NativeCapabilities = proto.NativeCapabilities
type ActionSummary = proto.ActionSummary
type ActionCommand = proto.ActionCommand
type ActionACK = proto.ActionACK
type ApprovalRequest = proto.ApprovalRequest
type ApprovalRule = proto.ApprovalRule
type SourcePluginDescriptor = proto.SourcePluginDescriptor
type SourceItem = proto.SourceItem
type SourceQueryResult = proto.SourceQueryResult

const (
	StatusCreated         = proto.StatusCreated
	StatusUnassigned      = proto.StatusUnassigned
	StatusClaimed         = proto.StatusClaimed
	StatusRunning         = proto.StatusRunning
	StatusPaused          = proto.StatusPaused
	StatusTesting         = proto.StatusTesting
	StatusMRCreated       = proto.StatusMRCreated
	StatusResolved        = proto.StatusResolved
	StatusFinished        = proto.StatusFinished
	StatusFailed          = proto.StatusFailed
	StatusQueued          = proto.StatusQueued
	StatusWaitingDisk     = proto.StatusWaitingDisk
	StatusWaitingApproval = proto.StatusWaitingApproval
)

func CloneChatMessage(m ChatMessage) ChatMessage {
	return proto.CloneChatMessage(m)
}

func EnrichOrchMessage(m *ChatMessage) {
	proto.EnrichOrchMessage(m)
}

func IsNativeTaskID(taskID string) bool {
	return proto.IsNativeTaskID(taskID)
}

func StripEnginePrefix(taskID string) string {
	return proto.StripEnginePrefix(taskID)
}

func IsNativePromptAction(action string) bool {
	return proto.IsNativePromptAction(action)
}
