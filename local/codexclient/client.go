package codexclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

// jsonRPCRequest 定义 JSON-RPC 2.0 请求
type jsonRPCRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int64       `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

// jsonRPCNotification 定义 JSON-RPC 2.0 单向通知
type jsonRPCNotification struct {
	JSONRPC string      `json:"jsonrpc"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

// jsonRPCResponse 定义 JSON-RPC 2.0 响应
type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// RPCError is the exported JSON-RPC 2.0 error object used by ServerRequestHandler.
type RPCError = jsonRPCError

func (e *jsonRPCError) Error() string {
	return fmt.Sprintf("RPC Error %d: %s", e.Code, e.Message)
}

// ThreadInfo 表示 Codex 原生 Thread 元数据
type ThreadInfo struct {
	ID          string       `json:"id"`
	Name        string       `json:"name,omitempty"`
	Preview     string       `json:"preview,omitempty"`
	Cwd         string       `json:"cwd,omitempty"`
	Model       string       `json:"model,omitempty"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	Path        string       `json:"path,omitempty"`
	Status      string       `json:"status,omitempty"`
	ActiveFlags []string     `json:"-"`
	Turns       []NativeTurn `json:"-"`
	TurnsCount  int          `json:"turnsCount"`
}

// ThreadListParams 会话列表查询参数
type ThreadListParams struct {
	Cwd         string   `json:"cwd,omitempty"`
	Limit       int      `json:"limit,omitempty"`
	Archived    *bool    `json:"archived,omitempty"`
	SourceKinds []string `json:"sourceKinds,omitempty"`
}

// ServerRequestHandler handles incoming JSON-RPC 2.0 requests initiated by
// codex app-server (for example, tool/command approval callbacks).
type ServerRequestHandler func(ctx context.Context, method string, params json.RawMessage) (any, *RPCError)

// Client 是与 OpenAI 官方 codex app-server 交互的长连接客户端
type Client struct {
	cmd              *exec.Cmd
	shared           bool
	socketPath       string
	stdin            io.Closer
	readMessage      func() ([]byte, error)
	writeMessage     func([]byte) error
	pending          map[int64]chan *jsonRPCResponse
	nextID           int64
	mu               sync.Mutex
	closed           bool
	closeOnce        sync.Once
	doneCh           chan struct{}
	changes          chan struct{}
	serverReqHandler ServerRequestHandler
}

var ErrConnectionLost = errors.New("Codex 宿主连接在确认前中断")

var (
	defaultClient *Client
	clientMu      sync.RWMutex
)

var (
	codexSystemBinPaths = []string{"/opt/homebrew/bin/codex", "/usr/local/bin/codex"}
	codexSystemAppDirs  = []string{"/Applications"}
)

type codexCandidate struct {
	path     string
	ver      [3]int
	pre      string
	hasVer   bool
	rawVer   string
	priority int
}

// LookCodexPath 探查本地系统中的 codex 可执行文件路径，在所有可用候选中优先选择版本号最新的一份
// （例如 ChatGPT.app 内置新版 CLI 会自动优先于 PATH 中残留的旧版独立 CLI）。
func LookCodexPath() (string, error) {
	path, _, err := ResolveCodexBinary()
	return path, err
}

// ResolveCodexBinary 探查本地所有可用的 codex 候选路径，返回版本号最新的一份及其版本字符串。
func ResolveCodexBinary() (string, string, error) {
	home, _ := os.UserHomeDir()
	candidates := collectCodexCandidates(home)
	if len(candidates) == 0 {
		return "", "", fmt.Errorf("未找到 Codex CLI (codex)，请在当前设备安装 Codex CLI 或使用包含 Codex 的 ChatGPT 桌面 App")
	}

	best := candidates[0]
	for _, cand := range candidates[1:] {
		if isBetterCodexCandidate(cand, best) {
			best = cand
		}
	}
	return best.path, best.rawVer, nil
}

func collectCodexCandidates(home string) []codexCandidate {
	var rawPaths []string
	if p, err := exec.LookPath("codex"); err == nil {
		rawPaths = append(rawPaths, p)
	}
	if home != "" {
		rawPaths = append(rawPaths, filepath.Join(home, ".local", "bin", "codex"))
	}
	rawPaths = append(rawPaths, lookCodexDaemonReleases(home)...)
	rawPaths = append(rawPaths, codexSystemBinPaths...)
	if runtime.GOOS == "darwin" {
		appDirs := append([]string(nil), codexSystemAppDirs...)
		if home != "" {
			appDirs = append(appDirs, filepath.Join(home, "Applications"))
		}
		for _, dir := range appDirs {
			if strings.TrimSpace(dir) == "" {
				continue
			}
			rawPaths = append(rawPaths,
				filepath.Join(dir, "ChatGPT.app", "Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"),
				filepath.Join(dir, "ChatGPT.app", "Contents", "Resources", "codex-cli", "bin", "codex"),
				filepath.Join(dir, "ChatGPT.app", "Contents", "Resources", "codex"),
				filepath.Join(dir, "Codex.app", "Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"),
				filepath.Join(dir, "Codex.app", "Contents", "Resources", "codex-cli", "bin", "codex"),
				filepath.Join(dir, "Codex.app", "Contents", "Resources", "codex"),
			)
		}
	}

	seen := make(map[string]bool, len(rawPaths))
	var validPaths []string
	for _, candidate := range rawPaths {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		resolved, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		dedupKey := filepath.Clean(resolved)
		if realPath, err := filepath.EvalSymlinks(resolved); err == nil && realPath != "" {
			dedupKey = filepath.Clean(realPath)
		}
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true
		validPaths = append(validPaths, resolved)
	}
	if len(validPaths) == 0 {
		return nil
	}

	results := make([]codexCandidate, len(validPaths))
	if len(validPaths) == 1 {
		rawVer, ver, pre, ok := codexBinaryVersionInfo(validPaths[0])
		results[0] = codexCandidate{
			path:     validPaths[0],
			ver:      ver,
			pre:      pre,
			hasVer:   ok,
			rawVer:   rawVer,
			priority: 0,
		}
		return results
	}

	var wg sync.WaitGroup
	for i, p := range validPaths {
		wg.Add(1)
		go func(idx int, binPath string) {
			defer wg.Done()
			rawVer, ver, pre, ok := codexBinaryVersionInfo(binPath)
			results[idx] = codexCandidate{
				path:     binPath,
				ver:      ver,
				pre:      pre,
				hasVer:   ok,
				rawVer:   rawVer,
				priority: idx,
			}
		}(i, p)
	}
	wg.Wait()
	return results
}

func isBetterCodexCandidate(a, b codexCandidate) bool {
	if a.hasVer && !b.hasVer {
		return true
	}
	if !a.hasVer && b.hasVer {
		return false
	}
	if a.hasVer && b.hasVer {
		if cmp := compareCodexSemverPre(a.ver, a.pre, b.ver, b.pre); cmp != 0 {
			return cmp > 0
		}
	}
	return a.priority < b.priority
}

func lookCodexDaemonReleases(home string) []string {
	if home == "" {
		return nil
	}
	releasesDir := filepath.Join(home, ".codex", "packages", "app-server-daemon", "releases")
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return nil
	}
	binName := "codex"
	if runtime.GOOS == "windows" {
		binName = "codex.exe"
	}
	type releaseCandidate struct {
		path string
		ver  [3]int
		pre  string
	}
	var found []releaseCandidate
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate := filepath.Join(releasesDir, entry.Name(), "bin", binName)
		resolved, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		ver, pre, _ := parseCodexSemverPre(entry.Name())
		found = append(found, releaseCandidate{path: resolved, ver: ver, pre: pre})
	}
	sort.SliceStable(found, func(i, j int) bool {
		return compareCodexSemverPre(found[i].ver, found[i].pre, found[j].ver, found[j].pre) > 0
	})
	paths := make([]string, 0, len(found))
	for _, item := range found {
		paths = append(paths, item.path)
	}
	return paths
}

func codexBinaryVersionInfo(binPath string) (string, [3]int, string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binPath, "--version").Output()
	if err != nil {
		return "", [3]int{}, "", false
	}
	raw := strings.TrimSpace(string(out))
	ver, pre, ok := parseCodexSemverPre(raw)
	return raw, ver, pre, ok
}

func parseCodexSemverPre(raw string) ([3]int, string, bool) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return [3]int{}, "", false
	}
	token := fields[len(fields)-1]
	core := token
	pre := ""
	if idx := strings.IndexByte(token, '-'); idx >= 0 {
		core = token[:idx]
		suffix := strings.ToLower(token[idx+1:])
		if strings.Contains(suffix, "alpha") || strings.Contains(suffix, "beta") || strings.Contains(suffix, "rc") {
			pre = suffix
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) < 3 {
		return [3]int{}, "", false
	}
	var ver [3]int
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, "", false
		}
		ver[i] = n
	}
	return ver, pre, true
}

func compareCodexSemverPre(a [3]int, aPre string, b [3]int, bPre string) int {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return 1
			}
			return -1
		}
	}
	if aPre == bPre {
		return 0
	}
	if aPre == "" {
		return 1
	}
	if bPre == "" {
		return -1
	}
	aParts := strings.Split(aPre, ".")
	bParts := strings.Split(bPre, ".")
	maxLen := len(aParts)
	if len(bParts) > maxLen {
		maxLen = len(bParts)
	}
	for i := 0; i < maxLen; i++ {
		if i >= len(aParts) {
			return -1
		}
		if i >= len(bParts) {
			return 1
		}
		aNum, aErr := strconv.Atoi(aParts[i])
		bNum, bErr := strconv.Atoi(bParts[i])
		if aErr == nil && bErr == nil {
			if aNum != bNum {
				if aNum > bNum {
					return 1
				}
				return -1
			}
			continue
		}
		if aParts[i] != bParts[i] {
			if aParts[i] > bParts[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

// NewClient 启动官方 codex app-server --stdio 并完成原生 JSON-RPC 2.0 握手
func NewClient() (*Client, error) {
	codexPath, err := LookCodexPath()
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(codexPath, "app-server", "--stdio")
	cmd.Dir = model.SafeDaemonWorkDir()
	return startClient(cmd)
}

func startClient(cmd *exec.Cmd) (*Client, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("创建 codex app-server stdin 管道失败: %w", err)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("创建 codex app-server stdout 管道失败: %w", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutPipe.Close()
		return nil, fmt.Errorf("启动 codex app-server 进程失败: %w", err)
	}

	reader := bufio.NewReader(stdoutPipe)
	c := &Client{
		cmd:         cmd,
		stdin:       stdin,
		readMessage: func() ([]byte, error) { return reader.ReadBytes('\n') },
		writeMessage: func(data []byte) error {
			_, err := stdin.Write(append(data, '\n'))
			return err
		},
	}
	if err := c.initialize(); err != nil {
		return nil, err
	}
	log.Printf("🔌 [Codex AppServer] 已建立 JSON-RPC 通道 (PID: %d)", cmd.Process.Pid)
	return c, nil
}

func (c *Client) initialize() error {
	c.pending = make(map[int64]chan *jsonRPCResponse)
	c.doneCh = make(chan struct{})
	c.changes = make(chan struct{}, 1)

	// 启动后台事件流读取循环
	go c.readLoop()

	// 执行官方初始化协议握手
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	initParams := map[string]interface{}{
		"clientInfo": map[string]string{
			"name":    "airhelm",
			"version": "1.0.0",
		},
		"capabilities": map[string]interface{}{
			"experimentalApi": true,
		},
	}

	var initResp json.RawMessage
	if err := c.Call(ctx, "initialize", initParams, &initResp); err != nil {
		_ = c.Close()
		return fmt.Errorf("codex app-server 初始化握手失败: %w", err)
	}

	// 发送 initialized 单向通知确认就绪
	if err := c.Notify("initialized", map[string]interface{}{}); err != nil {
		_ = c.Close()
		return fmt.Errorf("发送 initialized 通知失败: %w", err)
	}

	return nil
}

// IsShared reports whether this client is attached to the shared Codex daemon socket.
func (c *Client) IsShared() bool {
	return c != nil && c.shared
}

// HasAliveClient reports whether a Codex AppServer client or shared socket is already
// active without spawning a new background app-server process.
func HasAliveClient() bool {
	if DetectSharedSocket() != "" {
		return true
	}
	clientMu.RLock()
	alive := defaultClient != nil && defaultClient.IsAlive()
	clientMu.RUnlock()
	return alive
}

// ResetDefaultClientForTest closes and clears the cached singleton client for test isolation.
func ResetDefaultClientForTest() {
	clientMu.Lock()
	c := defaultClient
	defaultClient = nil
	clientMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// GetActiveClient 获取或创建全局单例 Client (优先复用共享宿主 socket，不存在时回退本地 app-server --stdio)
func GetActiveClient() (*Client, error) {
	sharedSock := DetectSharedSocket()

	clientMu.RLock()
	if defaultClient != nil && defaultClient.IsAlive() && ((defaultClient.IsShared() && defaultClient.socketPath == sharedSock) || sharedSock == "") {
		defer clientMu.RUnlock()
		return defaultClient, nil
	}
	clientMu.RUnlock()

	clientMu.Lock()
	defer clientMu.Unlock()

	if defaultClient != nil && defaultClient.IsAlive() && ((defaultClient.IsShared() && defaultClient.socketPath == sharedSock) || sharedSock == "") {
		return defaultClient, nil
	}

	if sharedSock != "" {
		if sharedClient, err := OpenShared(sharedSock); err == nil {
			if defaultClient != nil {
				_ = defaultClient.Close()
			}
			defaultClient = sharedClient
			return defaultClient, nil
		}
	}

	if defaultClient != nil && defaultClient.IsAlive() && sharedSock == "" {
		return defaultClient, nil
	}

	c, err := NewClient()
	if err != nil {
		return nil, err
	}
	defaultClient = c
	return defaultClient, nil
}

// readLoop 监听 stdout 并分发响应与通知
func (c *Client) readLoop() {
	defer func() {
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.doneCh)
	}()

	for {
		data, err := c.readMessage()
		if err != nil {
			return
		}
		if len(data) == 0 {
			continue
		}

		// 解析基础结构判断是否包含 ID
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			continue
		}

		if methodRaw, ok := raw["method"]; ok {
			var method string
			_ = json.Unmarshal(methodRaw, &method)
			if idRaw, isRequest := raw["id"]; isRequest && len(idRaw) > 0 && string(idRaw) != "null" {
				paramsRaw := raw["params"]
				c.mu.Lock()
				handler := c.serverReqHandler
				c.mu.Unlock()
				if handler != nil {
					go func(reqID json.RawMessage, reqMethod string, reqParams json.RawMessage) {
						res, rpcErr := handler(context.Background(), reqMethod, reqParams)
						_ = c.Respond(reqID, res, rpcErr)
					}(append(json.RawMessage(nil), idRaw...), method, append(json.RawMessage(nil), paramsRaw...))
				}
			} else if strings.HasPrefix(method, "thread/") || strings.HasPrefix(method, "turn/") || strings.HasPrefix(method, "item/") {
				select {
				case c.changes <- struct{}{}:
				default:
				}
			}
		} else if idRaw, ok := raw["id"]; ok && len(idRaw) > 0 {
			var resp jsonRPCResponse
			if err := json.Unmarshal(data, &resp); err == nil {
				c.mu.Lock()
				if ch, exists := c.pending[resp.ID]; exists {
					ch <- &resp
					delete(c.pending, resp.ID)
				}
				c.mu.Unlock()
			}
		}
	}
}

// Call 发送 JSON-RPC 2.0 请求并等待响应
func (c *Client) Call(ctx context.Context, method string, params interface{}, result interface{}) error {
	reqID := atomic.AddInt64(&c.nextID, 1)
	req := jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      reqID,
		Method:  method,
		Params:  params,
	}

	data, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("序列化 RPC 请求失败: %w", err)
	}

	respCh := make(chan *jsonRPCResponse, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("codex app-server 连接已关闭")
	}
	c.pending[reqID] = respCh

	wErr := c.writeMessage(data)
	c.mu.Unlock()

	if wErr != nil {
		c.mu.Lock()
		delete(c.pending, reqID)
		c.mu.Unlock()
		return fmt.Errorf("向 codex app-server 发送请求失败: %w", wErr)
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, reqID)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.doneCh:
		return ErrConnectionLost
	case resp, ok := <-respCh:
		if !ok || resp == nil {
			return ErrConnectionLost
		}
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, result); err != nil {
				return fmt.Errorf("反序列化 RPC 响应失败: %w", err)
			}
		}
		return nil
	}
}

// Notify 发送 JSON-RPC 2.0 单向通知
func (c *Client) Notify(method string, params interface{}) error {
	notif := jsonRPCNotification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
	}
	data, err := json.Marshal(notif)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return fmt.Errorf("codex app-server 连接已关闭")
	}
	return c.writeMessage(data)
}

// SetServerRequestHandler registers a callback for JSON-RPC 2.0 requests initiated
// by codex app-server (such as runtime command or file-change approval callbacks).
func (c *Client) SetServerRequestHandler(fn ServerRequestHandler) {
	c.mu.Lock()
	c.serverReqHandler = fn
	c.mu.Unlock()
}

// Respond writes a JSON-RPC 2.0 response for a server-initiated request ID.
func (c *Client) Respond(id json.RawMessage, result any, rpcErr *RPCError) error {
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
	}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return fmt.Errorf("codex app-server 连接已关闭")
	}
	return c.writeMessage(data)
}

// IsAlive 检查底层进程是否存活
func (c *Client) IsAlive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	select {
	case <-c.doneCh:
		return false
	default:
		return true
	}
}

// Close 关闭客户端连接并终止子进程
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		if c.stdin != nil {
			_ = c.stdin.Close()
			c.stdin = nil
		}
		c.mu.Unlock()
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
			_ = c.cmd.Wait()
		}
	})
	return nil
}

// ListThreads 查询 Codex 官方 Thread 列表
func (c *Client) ListThreads(ctx context.Context, p *ThreadListParams) ([]*ThreadInfo, error) {
	reqMap := make(map[string]interface{})
	if p != nil {
		if p.Cwd != "" {
			reqMap["cwd"] = p.Cwd
		}
		if p.Limit > 0 {
			reqMap["limit"] = p.Limit
		}
		if p.Archived != nil {
			reqMap["archived"] = *p.Archived
		}
		if len(p.SourceKinds) > 0 {
			reqMap["sourceKinds"] = p.SourceKinds
		}
	}

	var resp struct {
		Data []struct {
			ID        string                 `json:"id"`
			Name      *string                `json:"name"`
			Preview   string                 `json:"preview"`
			Cwd       string                 `json:"cwd"`
			Model     string                 `json:"model"`
			CreatedAt int64                  `json:"createdAt"`
			UpdatedAt int64                  `json:"updatedAt"`
			Path      string                 `json:"path"`
			Status    map[string]interface{} `json:"status"`
			Turns     []interface{}          `json:"turns"`
		} `json:"data"`
	}

	if err := c.Call(ctx, "thread/list", reqMap, &resp); err != nil {
		return nil, err
	}

	var results []*ThreadInfo
	for _, item := range resp.Data {
		name := ""
		if item.Name != nil && *item.Name != "" {
			name = *item.Name
		} else {
			name = item.Preview
		}

		st := "idle"
		if item.Status != nil {
			if t, ok := item.Status["type"].(string); ok && t != "" {
				st = t
			}
		}

		results = append(results, &ThreadInfo{
			ID:         item.ID,
			Name:       name,
			Preview:    item.Preview,
			Cwd:        item.Cwd,
			Model:      item.Model,
			CreatedAt:  time.Unix(item.CreatedAt, 0),
			UpdatedAt:  time.Unix(item.UpdatedAt, 0),
			Path:       item.Path,
			Status:     st,
			TurnsCount: len(item.Turns),
		})
	}

	return results, nil
}

// ReadThread 读取指定 Thread 详情
func (c *Client) ReadThread(ctx context.Context, threadID string, includeTurns bool) (*ThreadInfo, error) {
	params := map[string]interface{}{
		"threadId":     threadID,
		"includeTurns": includeTurns,
	}

	var resp struct {
		Thread struct {
			ID        string  `json:"id"`
			Name      *string `json:"name"`
			Preview   string  `json:"preview"`
			Cwd       string  `json:"cwd"`
			Model     string  `json:"model"`
			CreatedAt int64   `json:"createdAt"`
			UpdatedAt int64   `json:"updatedAt"`
			Path      string  `json:"path"`
			Status    struct {
				Type        string   `json:"type"`
				ActiveFlags []string `json:"activeFlags"`
			} `json:"status"`
			Turns []NativeTurn `json:"turns"`
		} `json:"thread"`
	}

	if err := c.Call(ctx, "thread/read", params, &resp); err != nil {
		return nil, err
	}

	item := resp.Thread
	name := ""
	if item.Name != nil && *item.Name != "" {
		name = *item.Name
	} else {
		name = item.Preview
	}

	st := item.Status.Type
	if st == "" {
		st = "unknown"
	}

	return &ThreadInfo{
		ID:          item.ID,
		Name:        name,
		Preview:     item.Preview,
		Cwd:         item.Cwd,
		Model:       item.Model,
		CreatedAt:   time.Unix(item.CreatedAt, 0),
		UpdatedAt:   time.Unix(item.UpdatedAt, 0),
		Path:        item.Path,
		Status:      st,
		ActiveFlags: item.Status.ActiveFlags,
		Turns:       item.Turns,
		TurnsCount:  len(item.Turns),
	}, nil
}

// StartThread 原生创建新 Thread
func (c *Client) StartThread(ctx context.Context, cwd, model string) (*ThreadInfo, error) {
	return c.StartThreadWithPolicy(ctx, cwd, model, "")
}

// StartThreadWithPolicy creates a Codex thread with an explicit approval policy.
func (c *Client) StartThreadWithPolicy(ctx context.Context, cwd, model, approvalPolicy string) (*ThreadInfo, error) {
	return c.StartThreadWithOptions(ctx, cwd, model, approvalPolicy, nil)
}

// StartThreadWithOptions creates a Codex thread with optional approval policy and per-thread config overrides.
func (c *Client) StartThreadWithOptions(ctx context.Context, cwd, model, approvalPolicy string, configOverrides map[string]any) (*ThreadInfo, error) {
	return c.StartThreadWithSandbox(ctx, cwd, model, approvalPolicy, "", configOverrides)
}

// StartThreadWithSandbox creates a Codex thread with optional approval policy, sandbox mode, and per-thread config overrides.
func (c *Client) StartThreadWithSandbox(ctx context.Context, cwd, model, approvalPolicy, sandbox string, configOverrides map[string]any) (*ThreadInfo, error) {
	params := map[string]interface{}{}
	if cwd != "" {
		params["cwd"] = cwd
	}
	if model != "" {
		params["model"] = model
	}
	if approvalPolicy != "" {
		params["approvalPolicy"] = approvalPolicy
	}
	if sandbox != "" {
		params["sandbox"] = sandbox
	}
	if len(configOverrides) > 0 {
		params["config"] = configOverrides
	}

	var resp struct {
		Thread struct {
			ID        string                 `json:"id"`
			Name      *string                `json:"name"`
			Preview   string                 `json:"preview"`
			Cwd       string                 `json:"cwd"`
			Model     string                 `json:"model"`
			CreatedAt int64                  `json:"createdAt"`
			UpdatedAt int64                  `json:"updatedAt"`
			Path      string                 `json:"path"`
			Status    map[string]interface{} `json:"status"`
			Turns     []interface{}          `json:"turns"`
		} `json:"thread"`
	}

	if err := c.Call(ctx, "thread/start", params, &resp); err != nil {
		return nil, err
	}

	item := resp.Thread
	return &ThreadInfo{
		ID:        item.ID,
		Name:      "",
		Cwd:       item.Cwd,
		Model:     item.Model,
		CreatedAt: time.Unix(item.CreatedAt, 0),
		UpdatedAt: time.Unix(item.UpdatedAt, 0),
		Path:      item.Path,
	}, nil
}

// SetThreadName 通过官方 thread/name/set 方法原生更新会话标题
func (c *Client) SetThreadName(ctx context.Context, threadID, name string) error {
	params := map[string]interface{}{
		"threadId": threadID,
		"name":     name,
	}
	return c.Call(ctx, "thread/name/set", params, nil)
}

// DeleteThread 通过官方 thread/delete 原生删除 Thread
func (c *Client) DeleteThread(ctx context.Context, threadID string) error {
	params := map[string]interface{}{
		"threadId": threadID,
	}
	return c.Call(ctx, "thread/delete", params, nil)
}

// ---------------- 快捷与兜底函数 ----------------

// SetThreadNameSafe 安全更新 Codex 标题 (优先官方 app-server，若未启动或失败返回错误供调用方走离线兜底)
func SetThreadNameSafe(ctx context.Context, threadID, name string) error {
	if threadID == "" || name == "" {
		return nil
	}
	client, err := GetActiveClient()
	if err == nil {
		if rpcErr := client.SetThreadName(ctx, threadID, name); rpcErr == nil {
			log.Printf("✨ [Codex AppServer] 已通过原生 thread/name/set 广播更新会话标题: %s -> %s", threadID, name)
			return nil
		} else {
			return rpcErr
		}
	}
	return err
}

// DeleteThreadSafe 安全删除 Codex 会话 (优先官方 app-server，失败自动回退官方 CLI codex delete --force)
func DeleteThreadSafe(ctx context.Context, threadID string) error {
	if threadID == "" {
		return nil
	}
	client, err := GetActiveClient()
	if err == nil {
		if rpcErr := client.DeleteThread(ctx, threadID); rpcErr == nil {
			log.Printf("🗑️ [Codex AppServer] 已通过原生 thread/delete 彻底删除底座会话: %s", threadID)
			return nil
		}
	}

	// 官方 CLI 兜底
	codexPath, cErr := LookCodexPath()
	if cErr == nil {
		cmd := exec.CommandContext(ctx, codexPath, "delete", "--force", threadID)
		if out, dErr := cmd.CombinedOutput(); dErr == nil {
			log.Printf("🗑️ [Codex CLI] 已通过 codex delete --force 删除底座会话: %s", threadID)
			return nil
		} else {
			log.Printf("⚠️ [Codex CLI] 删除会话 %s 失败: %v, out: %s", threadID, dErr, string(out))
		}
	}
	return nil
}
