package hubclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// HubInfo 表示 Antigravity 官方 Language Server Hub 进程的运行期元数据
type HubInfo struct {
	PID       int    `json:"pid"`
	HTTPSPort int    `json:"httpsPort"`
	HTTPPort  int    `json:"httpPort"`
	LSVersion string `json:"lsVersion"`
	CSRFToken string `json:"csrfToken"`
	BaseURL   string `json:"-"`
}

// HubClient 是与 Antigravity Language Server Hub 通信的原生协议客户端
type HubClient struct {
	info       *HubInfo
	httpClient *http.Client
}

var (
	defaultClient *HubClient
	clientMu      sync.RWMutex
)

// DiscoverHub 探查本地正在运行的 Antigravity 官方 Language Server Hub
func DiscoverHub() (*HubInfo, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("获取用户 Home 目录失败: %w", err)
	}

	daemonDir := filepath.Join(home, ".gemini", "antigravity", "daemon")
	entries, err := os.ReadDir(daemonDir)
	if err != nil {
		return nil, fmt.Errorf("读取 Antigravity daemon 目录失败: %w", err)
	}

	type candidateFile struct {
		path    string
		modTime time.Time
	}

	var candidates []candidateFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "hub_") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(daemonDir, entry.Name())
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		candidates = append(candidates, candidateFile{path: fullPath, modTime: fi.ModTime()})
	}

	if len(candidates) == 0 {
		return nil, fmt.Errorf("未在 %s 下发现任何 hub_*.json 配置文件", daemonDir)
	}

	// 优先选用修改时间最新的候选
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime.After(candidates[j].modTime)
	})

	for _, cand := range candidates {
		data, err := os.ReadFile(cand.path)
		if err != nil {
			continue
		}

		var info HubInfo
		if err := json.Unmarshal(data, &info); err != nil {
			continue
		}

		if info.HTTPPort <= 0 || info.CSRFToken == "" || info.PID <= 0 {
			continue
		}

		// 检查 PID 是否依然存活
		process, pErr := os.FindProcess(info.PID)
		if pErr != nil {
			continue
		}
		if err := process.Signal(syscall.Signal(0)); err != nil {
			// 进程已退出，为避免遗留垃圾，清理失效的 json
			_ = os.Remove(cand.path)
			continue
		}

		info.BaseURL = fmt.Sprintf("http://127.0.0.1:%d", info.HTTPPort)
		return &info, nil
	}

	return nil, fmt.Errorf("未检测到活跃运行中的 Antigravity Language Server Hub 进程")
}

// GetActiveClient 获取或创建全局单例 HubClient (带自动探活与重连)
func GetActiveClient() (*HubClient, error) {
	clientMu.RLock()
	if defaultClient != nil && defaultClient.IsAlive() {
		defer clientMu.RUnlock()
		return defaultClient, nil
	}
	clientMu.RUnlock()

	clientMu.Lock()
	defer clientMu.Unlock()

	// Double-check
	if defaultClient != nil && defaultClient.IsAlive() {
		return defaultClient, nil
	}

	info, err := DiscoverHub()
	if err != nil {
		return nil, err
	}

	client := &HubClient{
		info: info,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}

	// 快速探测连通性
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.GetStatus(ctx); err != nil {
		return nil, fmt.Errorf("Hub 进程存在但状态检测失败: %w", err)
	}

	defaultClient = client
	log.Printf("🔌 [HubClient] 已成功连接 Antigravity 官方原生 Hub (PID: %d, 端口: %d, 版本: %s)", info.PID, info.HTTPPort, info.LSVersion)
	return defaultClient, nil
}

// Info 返回当前 Hub 连接信息
func (c *HubClient) Info() *HubInfo {
	if c == nil {
		return nil
	}
	return c.info
}

// IsAlive 检测 Hub 客户端当前是否存活
func (c *HubClient) IsAlive() bool {
	if c == nil || c.info == nil || c.info.PID <= 0 {
		return false
	}
	process, err := os.FindProcess(c.info.PID)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}

func (c *HubClient) callRPC(ctx context.Context, method string, reqBody interface{}, respBody interface{}) error {
	if c == nil || c.info == nil {
		return fmt.Errorf("HubClient 未初始化")
	}

	var jsonBytes []byte
	if reqBody != nil {
		var err error
		jsonBytes, err = json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("序列化 RPC 请求失败: %w", err)
		}
	} else {
		jsonBytes = []byte("{}")
	}

	url := fmt.Sprintf("%s/exa.language_server_pb.LanguageServerService/%s", c.info.BaseURL, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(jsonBytes))
	if err != nil {
		return fmt.Errorf("构建 HTTP 请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-codeium-csrf-token", c.info.CSRFToken)
	req.Header.Set("x-antigravity-csrf-token", c.info.CSRFToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Hub 接口 %s 失败: %w", method, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取响应失败: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Hub 接口 %s 返回异常 HTTP %d: %s", method, resp.StatusCode, string(respBytes))
	}

	// 检查业务错误 (Connect-RPC 可能会在 200 或其他状态码中返回 code / message 格式的 JSON 错误)
	var errCheck struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(respBytes, &errCheck) == nil && errCheck.Code != "" && errCheck.Code != "0" && errCheck.Code != "OK" {
		return fmt.Errorf("Hub RPC %s 报错 [%s]: %s", method, errCheck.Code, errCheck.Message)
	}

	if respBody != nil {
		if err := json.Unmarshal(respBytes, respBody); err != nil {
			return fmt.Errorf("反序列化 RPC 响应失败: %w, 原始输出: %s", err, string(respBytes))
		}
	}

	return nil
}

// GetStatus 请求 Hub 状态
func (c *HubClient) GetStatus(ctx context.Context) error {
	var resp map[string]interface{}
	return c.callRPC(ctx, "GetStatus", map[string]interface{}{}, &resp)
}

// ProjectResourceFolder 表示工程绑定的本地 Git 目录
type ProjectResourceFolder struct {
	FolderURI     string `json:"folderUri"`
	DefaultBranch string `json:"defaultBranch"`
}

// ProjectResourceItem 表示工程下的资源条目
type ProjectResourceItem struct {
	GitFolder ProjectResourceFolder `json:"gitFolder"`
}

// ProjectDetail 表示单个工程的完整元数据
type ProjectDetail struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	ProjectResources struct {
		Resources []ProjectResourceItem `json:"resources"`
	} `json:"projectResources"`
}

// TrajectoryWorkspace 表示轨迹关联的工作区
type TrajectoryWorkspace struct {
	WorkspaceFolderAbsoluteURI string `json:"workspaceFolderAbsoluteUri"`
	GitRootAbsoluteURI         string `json:"gitRootAbsoluteUri"`
	BranchName                 string `json:"branchName"`
}

// TrajectorySummary 表示 Hub 原生管理的一条 Cascade 完整摘要
type TrajectorySummary struct {
	Summary           string                `json:"summary"`
	StepCount         int                   `json:"stepCount"`
	LastModifiedTime  string                `json:"lastModifiedTime"`
	TrajectoryID      string                `json:"trajectoryId"`
	Status            string                `json:"status"`
	CreatedTime       string                `json:"createdTime"`
	Workspaces        []TrajectoryWorkspace `json:"workspaces"`
	LastUserInputTime string                `json:"lastUserInputTime"`
	Annotations       struct {
		Title            string `json:"title"`
		LastUserViewTime string `json:"lastUserViewTime"`
	} `json:"annotations"`
	TrajectoryMetadata struct {
		ProjectID          string   `json:"projectId"`
		RootConversationID string   `json:"rootConversationId"`
		WorkspaceURIs      []string `json:"workspaceUris"`
	} `json:"trajectoryMetadata"`
}

// ListProjects 获取 Hub 内部注册的所有工程列表
func (c *HubClient) ListProjects(ctx context.Context) ([]string, error) {
	var resp struct {
		ProjectIDs []string `json:"projectIds"`
	}
	if err := c.callRPC(ctx, "ListProjects", map[string]interface{}{}, &resp); err != nil {
		return nil, err
	}
	return resp.ProjectIDs, nil
}

// ReadProject 获取指定 Project ID 的详细配置
func (c *HubClient) ReadProject(ctx context.Context, id string) (*ProjectDetail, error) {
	if id == "" {
		return nil, fmt.Errorf("project ID 不能为空")
	}
	req := map[string]interface{}{
		"id": id,
	}
	var resp struct {
		Project ProjectDetail `json:"project"`
	}
	if err := c.callRPC(ctx, "ReadProject", req, &resp); err != nil {
		return nil, err
	}
	return &resp.Project, nil
}

// ResolveProjectID 智能通过 Hub 原生工程资源解析指定工作区对应的 Project ID
func (c *HubClient) ResolveProjectID(ctx context.Context, workspacePath string) (string, error) {
	clean := filepath.Clean(workspacePath)
	targetURI := "file://" + clean
	baseName := filepath.Base(clean)

	pids, err := c.ListProjects(ctx)
	if err != nil {
		return "", err
	}
	sort.Strings(pids)

	var prefixMatch, nameMatch string
	for _, pid := range pids {
		if pid == "default-cli-project" || pid == "outside-of-project" {
			continue
		}
		proj, pErr := c.ReadProject(ctx, pid)
		if pErr != nil || proj == nil {
			continue
		}
		for _, r := range proj.ProjectResources.Resources {
			folderURI := strings.TrimRight(r.GitFolder.FolderURI, "/")
			if folderURI == "" {
				continue
			}
			if folderURI == targetURI {
				return proj.ID, nil
			}
			if prefixMatch == "" && strings.HasPrefix(targetURI, folderURI+"/") {
				prefixMatch = proj.ID
			}
		}
		if nameMatch == "" && proj.Name == baseName {
			nameMatch = proj.ID
		}
	}
	if prefixMatch != "" {
		return prefixMatch, nil
	}
	if nameMatch != "" {
		return nameMatch, nil
	}
	return "", fmt.Errorf("未找到与路径 %s 匹配的原生工程", workspacePath)
}

// GetAllCascadeTrajectories 获取 Hub 原生内存与注册表中全量活跃 Cascade 会话
func (c *HubClient) GetAllCascadeTrajectories(ctx context.Context) (map[string]TrajectorySummary, error) {
	var resp struct {
		TrajectorySummaries map[string]TrajectorySummary `json:"trajectorySummaries"`
	}
	if err := c.callRPC(ctx, "GetAllCascadeTrajectories", map[string]interface{}{}, &resp); err != nil {
		return nil, err
	}
	return resp.TrajectorySummaries, nil
}

// StartCascade 在 Hub 原生进程中创建一条全新的 Cascade 会话
func (c *HubClient) StartCascade(ctx context.Context, workspacePath, projectID string) (string, error) {
	req := map[string]interface{}{
		"source": "CORTEX_TRAJECTORY_SOURCE_CASCADE_CLIENT",
	}
	if workspacePath != "" {
		clean := filepath.Clean(workspacePath)
		req["workspaceUris"] = []string{"file://" + clean}
	}
	if projectID != "" {
		req["projectId"] = projectID
		req["projectEnvConfig"] = map[string]interface{}{
			"projectId": projectID,
		}
	}

	var resp struct {
		CascadeID string `json:"cascadeId"`
	}
	if err := c.callRPC(ctx, "StartCascade", req, &resp); err != nil {
		return "", err
	}
	if resp.CascadeID == "" {
		return "", fmt.Errorf("Hub StartCascade 返回空会话 ID")
	}

	log.Printf("✨ [HubClient] 已通过原生 Hub 协议成功创建会话: %s (工程: %s, 工作区: %s)", resp.CascadeID, projectID, workspacePath)
	return resp.CascadeID, nil
}

// UpdateConversationAnnotations 调用 Hub 原生 RPC 强制更新会话标题等元数据
func (c *HubClient) UpdateConversationAnnotations(ctx context.Context, cascadeID, title string) error {
	if cascadeID == "" {
		return fmt.Errorf("cascadeID 不能为空")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}

	req := map[string]interface{}{
		"cascadeId": cascadeID,
		"annotations": map[string]interface{}{
			"title": title,
		},
		"mergeAnnotations": true,
	}

	var resp map[string]interface{}
	if err := c.callRPC(ctx, "UpdateConversationAnnotations", req, &resp); err != nil {
		return err
	}

	log.Printf("✨ [HubClient] 已通过原生 Hub RPC 成功广播更新会话标题: %s -> %s", cascadeID, title)
	return nil
}

// CascadeTrajectoryResponse 表示 GetCascadeTrajectory RPC 返回的完整轨迹状态与步骤列表
type CascadeTrajectoryResponse struct {
	Trajectory                CascadeTrajectory `json:"trajectory"`
	Status                    string            `json:"status"`
	NumTotalSteps             int               `json:"numTotalSteps"`
	NumTotalGeneratorMetadata int               `json:"numTotalGeneratorMetadata"`
	NumTotalExecutorMetadata  int               `json:"numTotalExecutorMetadata"`
}

// CascadeTrajectory 表示单条 Cascade 会话在 Hub 内存中的权威轨迹
type CascadeTrajectory struct {
	CascadeID      string        `json:"cascadeId"`
	TrajectoryID   string        `json:"trajectoryId"`
	TrajectoryType string        `json:"trajectoryType"`
	Source         string        `json:"source"`
	Steps          []CascadeStep `json:"steps"`
}

// CascadeStep 表示 Hub 轨迹中的单个执行步骤
type CascadeStep struct {
	Type            string                   `json:"type"`
	Status          string                   `json:"status"`
	Metadata        CascadeStepMetadata      `json:"metadata"`
	UserInput       *CascadeUserInput        `json:"userInput,omitempty"`
	PlannerResponse *CascadePlannerResponse  `json:"plannerResponse,omitempty"`
	Generic         *CascadeGenericStep      `json:"generic,omitempty"`
	ErrorMessage    *CascadeErrorMessageStep `json:"errorMessage,omitempty"`
}

// CascadeStepMetadata 表示步骤的时间戳与来源元数据
type CascadeStepMetadata struct {
	CreatedAt   string `json:"createdAt"`
	CompletedAt string `json:"completedAt"`
	StartedAt   string `json:"startedAt"`
	Source      string `json:"source"`
}

// CascadeUserInput 表示用户输入步骤内容与附件
type CascadeUserInput struct {
	ClientMessageID string                  `json:"clientMessageId"`
	Items           []CascadeUserInputItem  `json:"items"`
	Media           []CascadeUserInputMedia `json:"media"`
}

// CascadeUserInputItem 表示用户输入中的文本片段
type CascadeUserInputItem struct {
	Text string `json:"text"`
}

// CascadeUserInputMedia 表示用户输入附带的媒体附件
type CascadeUserInputMedia struct {
	URI         string `json:"uri"`
	MimeType    string `json:"mimeType"`
	Description string `json:"description"`
}

// CascadePlannerResponse 表示模型规划与回复步骤
type CascadePlannerResponse struct {
	Response         string            `json:"response"`
	ModifiedResponse string            `json:"modifiedResponse"`
	ToolCalls        []CascadeToolCall `json:"toolCalls"`
	MessageID        string            `json:"messageId"`
}

// CascadeToolCall 表示模型发起的单次工具调用
type CascadeToolCall struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ArgumentsJSON string `json:"argumentsJson"`
}

// CascadeGenericStep 表示通用工具步骤及其执行回执
type CascadeGenericStep struct {
	Args   map[string]interface{} `json:"args"`
	Result struct {
		Result         string `json:"result"`
		FullOutputURI  string `json:"fullOutputUri"`
		StepRenderInfo struct {
			Hidden bool   `json:"hidden"`
			Title  string `json:"title"`
		} `json:"stepRenderInfo"`
	} `json:"result"`
}

// CascadeErrorMessageStep 表示步骤执行期间产生的错误消息
type CascadeErrorMessageStep struct {
	Error struct {
		Details   string `json:"details"`
		ErrorCode int    `json:"errorCode"`
		FullError string `json:"fullError"`
	} `json:"error"`
	UserErrorMessage string `json:"userErrorMessage"`
}

// GetCascadeTrajectory 获取或唤醒加载指定会话的完整轨迹 (使 Hub 将其载入内存与 Summaries 注册表)
func (c *HubClient) GetCascadeTrajectory(ctx context.Context, cascadeID string) error {
	_, err := c.GetCascadeTrajectoryData(ctx, cascadeID)
	return err
}

// GetCascadeTrajectoryData 获取指定 Cascade 会话的完整权威轨迹与运行状态
func (c *HubClient) GetCascadeTrajectoryData(ctx context.Context, cascadeID string) (*CascadeTrajectoryResponse, error) {
	if cascadeID == "" {
		return nil, fmt.Errorf("cascadeID 不能为空")
	}
	req := map[string]interface{}{
		"cascadeId": cascadeID,
	}
	var resp CascadeTrajectoryResponse
	if err := c.callRPC(ctx, "GetCascadeTrajectory", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetConversationMetadata 获取会话的官方全量元数据
func (c *HubClient) GetConversationMetadata(ctx context.Context, conversationID string) (map[string]interface{}, error) {
	if conversationID == "" {
		return nil, fmt.Errorf("conversationID 不能为空")
	}
	req := map[string]interface{}{
		"conversationId": conversationID,
	}
	var resp map[string]interface{}
	if err := c.callRPC(ctx, "GetConversationMetadata", req, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CancelCascade 取消正在运行的 Cascade 会话调用
func (c *HubClient) CancelCascade(ctx context.Context, cascadeID string) error {
	if cascadeID == "" {
		return fmt.Errorf("cascadeID 不能为空")
	}
	req := map[string]interface{}{
		"cascadeId": cascadeID,
	}
	var resp map[string]interface{}
	return c.callRPC(ctx, "CancelCascadeInvocation", req, &resp)
}

// DeleteCascadeTrajectory 从 Hub 中删除指定 Cascade 会话
func (c *HubClient) DeleteCascadeTrajectory(ctx context.Context, cascadeID string) error {
	if cascadeID == "" {
		return fmt.Errorf("cascadeID 不能为空")
	}
	req := map[string]interface{}{
		"cascadeId": cascadeID,
	}
	var resp map[string]interface{}
	return c.callRPC(ctx, "DeleteCascadeTrajectory", req, &resp)
}

// FormatEnvVars 导出与 Hub 对接所需的环境变量
func (c *HubClient) FormatEnvVars() []string {
	if c == nil || c.info == nil {
		return nil
	}
	return []string{
		fmt.Sprintf("ANTIGRAVITY_LS_ADDRESS=127.0.0.1:%d", c.info.HTTPPort),
		fmt.Sprintf("ANTIGRAVITY_CSRF_TOKEN=%s", c.info.CSRFToken),
		fmt.Sprintf("ANTIGRAVITY_LS_VERSION=%s", c.info.LSVersion),
	}
}

// Helper: 抑制编译器 unused 警告
var _ = strconv.Itoa
