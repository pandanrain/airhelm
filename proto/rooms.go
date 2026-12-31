package proto

import "time"

// Room 表示一个跨设备多 Agent 协作群聊房间
type Room struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	InviteCode         string    `json:"inviteCode"`
	CreatedBySessionID string    `json:"createdBySessionId"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// RoomMember 表示加入群聊的一位成员（对应一个 Web 配对会话）
type RoomMember struct {
	RoomID      string    `json:"roomId"`
	SessionID   string    `json:"sessionId"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"` // "owner" | "member"
	JoinedAt    time.Time `json:"joinedAt"`
}

// RoomAgent 表示挂载到群聊里的某个成员设备上的 Agent（可被 @mention 提问）
type RoomAgent struct {
	ID                string    `json:"id"`
	RoomID            string    `json:"roomId"`
	OwnerSessionID    string    `json:"ownerSessionId"`
	OwnerName         string    `json:"ownerName,omitempty"`
	DeviceID          string    `json:"deviceId"`
	DeviceName        string    `json:"deviceName,omitempty"`
	MentionName       string    `json:"mentionName"`
	Engine            string    `json:"engine"`
	Model             string    `json:"model,omitempty"`
	Effort            string    `json:"effort,omitempty"`
	RepoName          string    `json:"repoName,omitempty"`
	RepoNames         []string  `json:"repoNames,omitempty"`
	ApprovalMode      string    `json:"approvalMode"`         // "read-only"（默认）| "ask" | "auto"
	MaxReplies        int       `json:"maxReplies,omitempty"` // 0 表示不限制回复次数
	ReplyCount        int       `json:"replyCount,omitempty"` // 已消耗的群聊回复次数
	Online            bool      `json:"online"`
	LastSeenMessageID string    `json:"lastSeenMessageId,omitempty"`
	LocalTaskID       string    `json:"localTaskId,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// RoomMessage 表示群聊时间线中的一条消息或 Agent 最终回调回复
type RoomMessage struct {
	ID               string           `json:"id"`
	RoomID           string           `json:"roomId"`
	Kind             string           `json:"kind"`       // "user" | "agent_reply" | "system"
	SenderType       string           `json:"senderType"` // "user" | "agent" | "system"
	SenderSessionID  string           `json:"senderSessionId,omitempty"`
	SenderAgentID    string           `json:"senderAgentId,omitempty"`
	SenderName       string           `json:"senderName"`
	SenderEngine     string           `json:"senderEngine,omitempty"`
	MentionAgentIDs  []string         `json:"mentionAgentIds,omitempty"`
	ReplyToMessageID string           `json:"replyToMessageId,omitempty"`
	TargetAgentID    string           `json:"targetAgentId,omitempty"`
	Status           string           `json:"status,omitempty"` // "" | "pending" | "running" | "waiting_approval" | "completed" | "failed"
	Content          string           `json:"content"`
	Attachments      []TaskAttachment `json:"attachments,omitempty"`
	Error            string           `json:"error,omitempty"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
}

// RoomSummary 用于房间列表页展示摘要
type RoomSummary struct {
	Room             Room         `json:"room"`
	MemberCount      int          `json:"memberCount"`
	AgentCount       int          `json:"agentCount"`
	OnlineAgentCount int          `json:"onlineAgentCount"`
	RunningCount     int          `json:"runningCount"`
	LastMessage      *RoomMessage `json:"lastMessage,omitempty"`
	MyRole           string       `json:"myRole,omitempty"`
	MyDisplayName    string       `json:"myDisplayName,omitempty"`
}

// RoomSnapshot 返回单个群聊完整快照
type RoomSnapshot struct {
	Room          Room          `json:"room"`
	Members       []RoomMember  `json:"members"`
	Agents        []RoomAgent   `json:"agents"`
	Messages      []RoomMessage `json:"messages"`
	MySessionID   string        `json:"mySessionId"`
	MyRole        string        `json:"myRole"`
	MyDisplayName string        `json:"myDisplayName"`
}

type CreateRoomRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
}

type JoinRoomRequest struct {
	InviteCode  string `json:"inviteCode"`
	DisplayName string `json:"displayName,omitempty"`
}

type BindRoomAgentRequest struct {
	DeviceID     string   `json:"deviceId"`
	MentionName  string   `json:"mentionName"`
	Engine       string   `json:"engine"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	RepoName     string   `json:"repoName,omitempty"`
	RepoNames    []string `json:"repoNames,omitempty"`
	ApprovalMode string   `json:"approvalMode,omitempty"` // "read-only"（默认）| "ask" | "auto"
	MaxReplies   int      `json:"maxReplies,omitempty"`   // 0 表示不限
}

type UpdateRoomAgentRequest struct {
	AgentID         string    `json:"agentId"`
	MentionName     string    `json:"mentionName,omitempty"`
	Engine          string    `json:"engine,omitempty"`
	Model           *string   `json:"model,omitempty"`
	Effort          *string   `json:"effort,omitempty"`
	RepoName        *string   `json:"repoName,omitempty"`
	RepoNames       *[]string `json:"repoNames,omitempty"`
	ApprovalMode    string    `json:"approvalMode,omitempty"`
	MaxReplies      *int      `json:"maxReplies,omitempty"`
	ResetReplyCount bool      `json:"resetReplyCount,omitempty"`
}

type SendRoomMessageRequest struct {
	Content        string           `json:"content"`
	TargetAgentIDs []string         `json:"targetAgentIds,omitempty"`
	Attachments    []TaskAttachment `json:"attachments,omitempty"`
}

// RoomAgentCallbackRequest 由设备端守护进程在执行状态变化或完成后上报最终结果给群聊
type RoomAgentCallbackRequest struct {
	RoomID      string `json:"roomId"`
	MessageID   string `json:"messageId"`
	AgentID     string `json:"agentId"`
	LocalTaskID string `json:"localTaskId,omitempty"`
	Status      string `json:"status"` // "running" | "waiting_approval" | "completed" | "failed"
	Content     string `json:"content,omitempty"`
	Error       string `json:"error,omitempty"`
}
