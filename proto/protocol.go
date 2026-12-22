package proto

import "time"

const Version = "1.4.3"

// RepoSummary 描述仓库名称、本地物理路径与线上正式主干分支
type RepoSummary struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	BaseBranch string `json:"baseBranch"`
}

type EngineModelOption struct {
	Label         string   `json:"label"`
	Value         string   `json:"value"`
	Desc          string   `json:"desc,omitempty"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	EffortMode    string   `json:"effortMode,omitempty"` // "suffix" | "flag" | "none"
}

type EngineInfo struct {
	Label              string              `json:"label"`
	Value              string              `json:"value"`
	Desc               string              `json:"desc"`
	Icon               string              `json:"icon,omitempty"`
	Model              string              `json:"model"`
	Account            string              `json:"account,omitempty"`
	Balance            string              `json:"balance"`
	BalanceType        string              `json:"balanceType,omitempty"`
	Available          bool                `json:"available"`
	Models             []EngineModelOption `json:"models,omitempty"`
	ModelsSource       string              `json:"modelsSource,omitempty"`
	QuotaDetails       string              `json:"quotaDetails,omitempty"`
	CheckedAt          string              `json:"checkedAt,omitempty"`
	BalanceSource      string              `json:"balanceSource,omitempty"`
	ScopedQuotaRefresh bool                `json:"scopedQuotaRefresh,omitempty"`
}

type CheckStatus string

const (
	DoctorStatusOk    CheckStatus = "ok"
	DoctorStatusWarn  CheckStatus = "warn"
	DoctorStatusError CheckStatus = "error"
	DoctorStatusInfo  CheckStatus = "info"
)

type CheckItem struct {
	Key     string      `json:"key"`
	Title   string      `json:"title"`
	Status  CheckStatus `json:"status"`
	Message string      `json:"message"`
	Action  string      `json:"action,omitempty"`
}

type CheckCategory struct {
	Key    string      `json:"key"`
	Title  string      `json:"title"`
	Icon   string      `json:"icon"`
	Status CheckStatus `json:"status"`
	Items  []CheckItem `json:"items"`
}

type DoctorReport struct {
	Timestamp     int64           `json:"timestamp"`
	DeviceID      string          `json:"deviceId"`
	Hostname      string          `json:"hostname"`
	Version       string          `json:"version"`
	OverallStatus CheckStatus     `json:"overallStatus"`
	Summary       string          `json:"summary"`
	Categories    []CheckCategory `json:"categories"`
	RawOutput     string          `json:"rawOutput"`
}

// HeartbeatRequest 是端侧 airhelm 向 agentserver 上报的统一心跳协议
type HeartbeatRequest struct {
	AgentRuntime     *AgentRuntimeInfo        `json:"agentRuntime,omitempty"`
	DeviceID         string                   `json:"deviceId"`
	Hostname         string                   `json:"hostname"`
	Timestamp        int64                    `json:"timestamp"`
	Tasks            []*Task                  `json:"tasks"`
	CompletedActions []ActionACK              `json:"completedActions,omitempty"`
	AvailableRepos   []string                 `json:"availableRepos,omitempty"`
	RepoDetails      []RepoSummary            `json:"repoDetails,omitempty"`
	SourcePlugins    []SourcePluginDescriptor `json:"sourcePlugins,omitempty"`
	SourceItems      map[string][]SourceItem  `json:"sourceItems,omitempty"`
	SourceResults    []SourceQueryResult      `json:"sourceResults,omitempty"`
	Engines          []EngineInfo             `json:"engines,omitempty"`
	DoctorReport     *DoctorReport            `json:"doctorReport,omitempty"`
}

type HeartbeatResponse struct {
	AgentUpdate           *AgentUpdateOrder `json:"agentUpdate,omitempty"`
	Code                  int               `json:"code"`
	Message               string            `json:"message"`
	Actions               []*ActionCommand  `json:"actions"`
	ActiveSubscribedTasks []string          `json:"activeSubscribedTasks,omitempty"`
	NeedMetaSync          bool              `json:"needMetaSync,omitempty"`
}

const AgentUpdateAction = "update_agent"

type AgentRuntimeInfo struct {
	Version  string `json:"version,omitempty"`
	Revision string `json:"revision"`
	BootID   string `json:"bootId"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
}

type AgentUpdateOrder struct {
	ID        string    `json:"id"`
	Revision  string    `json:"revision"`
	SHA256    string    `json:"sha256"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// DeviceGrant 描述某个会话对某台设备的授权范围（owner 为全量权限，share 为受限分享）
type DeviceGrant struct {
	Role            string   `json:"role"`                      // "owner" | "share"
	AllowedRepos    []string `json:"allowedRepos,omitempty"`    // 允许访问的仓库/项目名；空表示不限
	AllowedEngines  []string `json:"allowedEngines,omitempty"`  // 允许使用的引擎；空表示不限
	ApprovalCeiling string   `json:"approvalCeiling,omitempty"` // "read-only" | "ask" | "auto"（share 默认 read-only）
	ExpiresAt       int64    `json:"expiresAt,omitempty"`       // 可选：过期时间戳（秒，0 表示不过期）
}

// PairStartRequest 由本地 airhelm 发起，申请一次性扫码配对码
type PairStartRequest struct {
	DeviceID   string       `json:"deviceId"`
	Hostname   string       `json:"hostname"`
	ShareGrant *DeviceGrant `json:"shareGrant,omitempty"`
}

type PairStartResponse struct {
	Code       string `json:"code"`
	ShortCode  string `json:"shortCode"`
	PairURL    string `json:"pairUrl,omitempty"`
	QRDataURL  string `json:"qrDataUrl,omitempty"`
	ExpiresAt  int64  `json:"expiresAt"`
	ExpiresSec int    `json:"expiresSec"`
}

type PairInfoResponse struct {
	Kind        string       `json:"kind,omitempty"`
	Code        string       `json:"code"`
	ShortCode   string       `json:"shortCode"`
	DeviceID    string       `json:"deviceId"`
	Hostname    string       `json:"hostname"`
	DeviceCount int          `json:"deviceCount,omitempty"`
	DeviceNames []string     `json:"deviceNames,omitempty"`
	ShareGrant  *DeviceGrant `json:"shareGrant,omitempty"`
	ExpiresAt   int64        `json:"expiresAt"`
	Confirmed   bool         `json:"confirmed"`
}

type PairSyncStartResponse struct {
	Code        string   `json:"code"`
	ShortCode   string   `json:"shortCode"`
	SyncURL     string   `json:"syncUrl,omitempty"`
	QRDataURL   string   `json:"qrDataUrl,omitempty"`
	DeviceCount int      `json:"deviceCount"`
	DeviceNames []string `json:"deviceNames,omitempty"`
	ExpiresAt   int64    `json:"expiresAt"`
	ExpiresSec  int      `json:"expiresSec"`
}

type PairConfirmRequest struct {
	Code  string `json:"code"`
	Label string `json:"label,omitempty"`
}

type PairedDeviceInfo struct {
	DeviceID        string       `json:"deviceId"`
	Hostname        string       `json:"hostname"`
	Name            string       `json:"name,omitempty"`
	Online          bool         `json:"online"`
	LastSeen        int64        `json:"lastSeen,omitempty"`
	Revision        string       `json:"revision,omitempty"`
	UpdateAvailable bool         `json:"updateAvailable,omitempty"`
	UpdateStatus    string       `json:"updateStatus,omitempty"`
	Grant           *DeviceGrant `json:"grant,omitempty"`
}

type PairConfirmResponse struct {
	SessionToken string             `json:"sessionToken"`
	SessionID    string             `json:"sessionId"`
	Device       PairedDeviceInfo   `json:"device"`
	Devices      []PairedDeviceInfo `json:"devices"`
}

type PairStatusResponse struct {
	Confirmed    bool   `json:"confirmed"`
	Expired      bool   `json:"expired"`
	BoundCount   int    `json:"boundCount"`
	SessionLabel string `json:"sessionLabel,omitempty"`
}

type PairedSessionSummary struct {
	SessionID    string                  `json:"sessionId"`
	Label        string                  `json:"label,omitempty"`
	CreatedAt    int64                   `json:"createdAt"`
	LastActiveAt int64                   `json:"lastActiveAt"`
	Current      bool                    `json:"current,omitempty"`
	DeviceIDs    []string                `json:"deviceIds,omitempty"`
	Grants       map[string]*DeviceGrant `json:"grants,omitempty"`
}

type SessionStatusResponse struct {
	Authenticated bool               `json:"authenticated"`
	SessionID     string             `json:"sessionId,omitempty"`
	IsAdmin       bool               `json:"isAdmin,omitempty"`
	EnrollMode    string             `json:"enrollMode,omitempty"`
	Devices       []PairedDeviceInfo `json:"devices"`
}

type CreateEnrollTokenRequest struct {
	Label      string `json:"label,omitempty"`
	TTLMinutes int    `json:"ttlMinutes,omitempty"`
}

type EnrollTokenInfo struct {
	ID        string `json:"id"`
	Label     string `json:"label,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

type CreateEnrollTokenResponse struct {
	Token     string          `json:"token"`
	Info      EnrollTokenInfo `json:"info"`
	ExpiresIn int             `json:"expiresIn"`
}

type AdminDeviceInfo struct {
	DeviceID     string `json:"deviceId"`
	Hostname     string `json:"hostname"`
	Online       bool   `json:"online"`
	LastSeen     int64  `json:"lastSeen,omitempty"`
	CreatedAt    int64  `json:"createdAt"`
	SessionCount int    `json:"sessionCount"`
	IsSelf       bool   `json:"isSelf,omitempty"`
}

type AdminRevokeDeviceRequest struct {
	DeviceID string `json:"deviceId"`
}

type RevokePairRequest struct {
	DeviceID  string `json:"deviceId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	All       bool   `json:"all,omitempty"`
}

type UpdatePairGrantRequest struct {
	SessionID       string   `json:"sessionId"`
	DeviceID        string   `json:"deviceId"`
	AllowedRepos    []string `json:"allowedRepos,omitempty"`
	AllowedEngines  []string `json:"allowedEngines,omitempty"`
	ApprovalCeiling string   `json:"approvalCeiling,omitempty"`
	ExpiresAt       *int64   `json:"expiresAt,omitempty"`
}
