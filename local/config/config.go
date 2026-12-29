package config

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/claudeclient"
	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/worktree"
	"github.com/pandanrain/airhelm/proto"

	"gopkg.in/yaml.v3"
)

type RepoConfig struct {
	Path       string `yaml:"path" json:"path"`
	BaseBranch string `yaml:"base_branch" json:"base_branch"`
	TestCmd    string `yaml:"test_cmd" json:"test_cmd"`
}

type RemoteControlConfig struct {
	ServerURL          string `yaml:"server_url" json:"server_url"`
	SyncIntervalSec    int    `yaml:"sync_interval_sec" json:"sync_interval_sec"`
	TunnelMode         string `yaml:"tunnel_mode,omitempty" json:"tunnel_mode,omitempty"`
	CloudflaredTunnel  string `yaml:"cloudflared_tunnel,omitempty" json:"cloudflared_tunnel,omitempty"`
	CloudflaredToken   string `yaml:"cloudflared_token,omitempty" json:"cloudflared_token,omitempty"`
	PublicURL          string `yaml:"public_url,omitempty" json:"public_url,omitempty"`
	AllowInsecureHTTP  bool   `yaml:"allow_insecure_http,omitempty" json:"allow_insecure_http,omitempty"`
	CodexSocket        string `yaml:"codex_app_server_socket,omitempty" json:"-"`
	CodeBuddyAPI       string `yaml:"codebuddy_api_url,omitempty" json:"-"`
	CodeBuddyTokenFile string `yaml:"codebuddy_token_file,omitempty" json:"-"`
	// 远程 TLS 证书校验始终开启；如对接客户内网私有 CA，可显式配置 tls_ca_file。
	TLSCertFile string `yaml:"tls_ca_file,omitempty" json:"tls_ca_file,omitempty"`
}

// BuildTLSConfig builds the relay TLS configuration with certificate verification always enabled.
func (c RemoteControlConfig) BuildTLSConfig() (*tls.Config, error) {
	tlsCfg := &tls.Config{}
	if caPath := strings.TrimSpace(c.TLSCertFile); caPath != "" {
		pemData, err := os.ReadFile(caPath)
		if err != nil {
			return tlsCfg, fmt.Errorf("read tls_ca_file %s: %w", caPath, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return tlsCfg, fmt.Errorf("parse tls_ca_file %s: no valid PEM certificates", caPath)
		}
		tlsCfg.RootCAs = pool
	}
	return tlsCfg, nil
}

type WebhookConfig struct {
	Name    string   `yaml:"name,omitempty" json:"name,omitempty"`
	URL     string   `yaml:"url" json:"url"`
	Type    string   `yaml:"type,omitempty" json:"type,omitempty"`       // "" (auto) | "feishu" | "slack" | "discord" | "webhook"
	Events  []string `yaml:"events,omitempty" json:"events,omitempty"`   // empty = all ("completed", "failed", "waiting_approval")
	Secret  string   `yaml:"secret,omitempty" json:"secret,omitempty"`   // optional HMAC-SHA256 for generic webhook
	Enabled *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"` // nil = enabled
}

type NotificationsConfig struct {
	Webhooks []WebhookConfig `yaml:"webhooks,omitempty" json:"webhooks,omitempty"`
}

// EmbeddedServerConfig configures the embedded relay started by `airhelm up`.
type EmbeddedServerConfig struct {
	EnrollMode      string   `yaml:"enroll_mode,omitempty" json:"enroll_mode,omitempty"`
	AdminDevices    []string `yaml:"admin_devices,omitempty" json:"admin_devices,omitempty"`
	AdminSessions   []string `yaml:"admin_sessions,omitempty" json:"admin_sessions,omitempty"`
	BootstrapSecret string   `yaml:"bootstrap_secret,omitempty" json:"bootstrap_secret,omitempty"`
	VAPIDSubject    string   `yaml:"vapid_subject,omitempty" json:"vapid_subject,omitempty"`
}

type AgentConfig struct {
	WorkspaceRoot        string                `yaml:"workspace_root" json:"workspace_root"`
	DefaultEngine        string                `yaml:"default_engine" json:"default_engine"`
	ApprovalMode         string                `yaml:"approval_mode,omitempty" json:"approval_mode,omitempty"` // "" | "auto" | "ask" | "read-only"
	HeadlessTimeoutSec   int                   `yaml:"headless_timeout_sec" json:"headless_timeout_sec"`
	MaxExecutionSec      int                   `yaml:"max_execution_sec,omitempty" json:"max_execution_sec,omitempty"` // 单轮总执行时长上限（秒，默认 0 表示不截断）
	EngineModels         map[string]string     `yaml:"engine_models" json:"engine_models"`
	EngineBalances       map[string]string     `yaml:"engine_balances" json:"engine_balances"`
	Repos                map[string]RepoConfig `yaml:"repos" json:"repos"`
	ProductRepoMap       map[int]string        `yaml:"product_repo_map" json:"product_repo_map"`
	KeywordRepoMap       map[string]string     `yaml:"keyword_repo_map" json:"keyword_repo_map"`
	RemoteControl        RemoteControlConfig   `yaml:"remote_control" json:"remote_control"`
	Server               EmbeddedServerConfig  `yaml:"server,omitempty" json:"server,omitempty"`
	Notifications        NotificationsConfig   `yaml:"notifications,omitempty" json:"notifications,omitempty"`
	MaxConcurrentSlots   int                   `yaml:"max_concurrent_slots" json:"max_concurrent_slots"`       // 设备执行槽上限 (控制并发进程，默认 3)
	MaxWorktrees         int                   `yaml:"max_worktrees" json:"max_worktrees"`                     // 活跃工作区物理配额上限 (默认 9)
	WorktreeIdleTTLHours int                   `yaml:"worktree_idle_ttl_hours" json:"worktree_idle_ttl_hours"` // 干净空闲工作区超时回收阈值 (默认 72h)

	reposCacheMu    sync.RWMutex
	cachedRepos     []string
	cachedSummaries []RepoSummary
	reposLoaded     bool
}

// DefaultConfig returns a clean, repo-agnostic default configuration.
func DefaultConfig() *AgentConfig {
	home, _ := os.UserHomeDir()
	workspace := filepath.Join(home, "workspace")
	if _, err := os.Stat(workspace); os.IsNotExist(err) {
		alt := filepath.Join(home, "www", "workspace")
		if _, altErr := os.Stat(alt); altErr == nil {
			workspace = alt
		}
	}

	return &AgentConfig{
		WorkspaceRoot:        workspace,
		DefaultEngine:        "antigravity",
		HeadlessTimeoutSec:   600,
		MaxConcurrentSlots:   3,
		MaxWorktrees:         9,
		WorktreeIdleTTLHours: 72,
		EngineModels: map[string]string{
			"antigravity": "gemini-4-hydrogen",
			"codex":       "gpt-6.2-astra",
			"codebuddy":   "hy4std",
			"deepseek":    "deepseek-v4.1-flash",
			"claude":      "claude-sonnet-4-6",
		},
		EngineBalances: map[string]string{},
		Repos:          map[string]RepoConfig{},
		ProductRepoMap: map[int]string{},
		KeywordRepoMap: map[string]string{},
		RemoteControl: RemoteControlConfig{
			ServerURL:       "",
			SyncIntervalSec: 12,
		},
	}
}

// GetConfigPath returns the local Airhelm config file path (<AIRHELM_DIR>/config.yaml).
func GetConfigPath() string {
	return paths.ConfigPath()
}

// LoadConfig 读取本地配置文件，若不存在则生成并返回默认配置
func LoadConfig() (*AgentConfig, error) {
	cfg := DefaultConfig()
	path := GetConfigPath()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			_ = SaveConfig(cfg)
			return cfg, nil
		}
		return nil, err
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	modified := false
	// 将早期默认 3 秒空闲心跳间隔平滑升级至 12 秒，避免空闲状态高频轮询（保留 SSE 即时唤醒与运行期 400ms 同步）
	if cfg.RemoteControl.SyncIntervalSec <= 0 || cfg.RemoteControl.SyncIntervalSec == 3 {
		cfg.RemoteControl.SyncIntervalSec = 12
		modified = true
	}
	// 清理历史版本写入的演示额度。额度状态只能来自实时探测，不能再由静态默认值覆盖。
	legacyBalances := map[string]string{
		"antigravity": "可用",
		"codex":       "Plus 订阅",
		"deepseek":    "余额 ¥33.84",
		"codebuddy":   "1,491.83 积分",
	}
	for engine, legacy := range legacyBalances {
		if c, ok := cfg.EngineBalances[engine]; ok && strings.TrimSpace(c) == legacy {
			delete(cfg.EngineBalances, engine)
			modified = true
		}
	}

	// 确立基线唯一性原则：校准已有仓库配置，对已知核心项目严格对齐权威线上分支 (拒绝瞎猜与错误残留)
	if cfg.Repos != nil {
		for name, repo := range cfg.Repos {
			canonical := worktree.ResolveRepoBaseBranch(name, repo.Path, repo.BaseBranch)
			if repo.BaseBranch != canonical {
				repo.BaseBranch = canonical
				cfg.Repos[name] = repo
				modified = true
			}
		}
	}
	if modified {
		_ = SaveConfig(cfg)
	}

	return cfg, nil
}

// SaveConfig 保存配置到磁盘（0700 目录 / 0600 文件权限，防止同机用户读取 Webhook 密钥）
func SaveConfig(cfg *AgentConfig) error {
	path := GetConfigPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0700)

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	_ = os.Chmod(path, 0600)
	return nil
}

// GetEngineModel 获取引擎配置的模型名称，具备内置默认策略
func (c *AgentConfig) GetEngineModel(engine string) string {
	norm := strings.ToLower(strings.TrimSpace(engine))
	if norm == "gemini" {
		norm = "antigravity"
	}
	if c.EngineModels != nil {
		if m, ok := c.EngineModels[norm]; ok && strings.TrimSpace(m) != "" {
			return strings.TrimSpace(m)
		}
	}
	switch norm {
	case "antigravity":
		return "4 Hydrogen High"
	case "codex":
		return "6.2 Astra High"
	case "codebuddy", "cbc":
		return "hy4"
	case "deepseek", "ds":
		return "4.1-flash high"
	default:
		if mf, err := engines.NewManager(c.WorkspaceRoot).FindManifest(norm); err == nil {
			return strings.TrimSpace(mf.DefaultModel)
		}
		return ""
	}
}

// GetOrDiscoverRepo 获取指定仓库配置；若未显式配置，自动扫描 workspace_root 或 Codex 项目并持久化注册
func (c *AgentConfig) GetOrDiscoverRepo(repoName string) (*RepoConfig, error) {
	cleanName := strings.TrimSpace(repoName)
	if cleanName == "" {
		return nil, fmt.Errorf("仓库名称不能为空")
	}

	// 路径穿越防范：只允许合法字符，禁止 .. 或斜杠
	validRepoName := regexp.MustCompile(`^[a-zA-Z0-9_.\-]+$`)
	if cleanName == "." || cleanName == ".." || strings.Contains(cleanName, "..") || !validRepoName.MatchString(cleanName) {
		return nil, fmt.Errorf("非法仓库名称【%s】: 仅允许包含字母、数字、下划线、点与中划线，杜绝路径穿越", cleanName)
	}

	if c.Repos == nil {
		c.Repos = make(map[string]RepoConfig)
	}

	// 1. 已有配置且路径存在
	if cfg, ok := c.Repos[cleanName]; ok && !model.IsProtectedUserPath(cfg.Path) {
		if _, err := os.Stat(cfg.Path); err == nil {
			return &cfg, nil
		}
	}

	// 2. 检查 workspace_root 下的仓库目录（支持 1 层目录与非仓库分组下的 2 层目录）
	if targetDir, matched := lookupDiscoveredPath(c.discoverWorkspaceRepos(), cleanName); matched {
		cleanRoot := filepath.Clean(c.WorkspaceRoot)
		if !strings.HasPrefix(targetDir, cleanRoot+string(filepath.Separator)) {
			return nil, fmt.Errorf("仓库路径越界: %s 超出工作区根目录范围", targetDir)
		}
		cfg := c.registerDiscoveredRepo(cleanName, targetDir)
		return &cfg, nil
	}

	// 3. 尝试从 ~/.codex/.codex-global-state.json（local-projects / workspace-roots）中对齐
	if targetDir, matched := lookupDiscoveredPath(discoverCodexProjects(), cleanName); matched {
		cfg := c.registerDiscoveredRepo(cleanName, targetDir)
		return &cfg, nil
	}

	available := c.discoverAllReposUncached()
	return nil, fmt.Errorf("未在工作区或配置中找到仓库 %s (当前可用仓库: %s)", cleanName, strings.Join(available, ", "))
}

// InitWorkspaceProject 在指定路径或工作区根目录下创建/绑定项目并写入 config.yaml。
// 若传入自定义路径：
//   - 目录已存在：直接注册为托管项目（不破坏现有文件与 Git 历史）；
//   - 目录不存在：创建目录并初始化 Git 仓库（main 分支 + 初始提交）。
//
// 若未传入路径：默认在 workspace_root/<name> 下新建并初始化空 Git 项目。
func (c *AgentConfig) InitWorkspaceProject(name string, customPath ...string) (RepoConfig, error) {
	if c == nil {
		return RepoConfig{}, fmt.Errorf("配置未初始化")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || len(cleanName) > 64 {
		return RepoConfig{}, fmt.Errorf("项目名称需为 1-64 个字符")
	}
	validRepoName := regexp.MustCompile(`^[a-zA-Z0-9_.\-]+$`)
	if cleanName == "." || cleanName == ".." || strings.Contains(cleanName, "..") || !validRepoName.MatchString(cleanName) {
		return RepoConfig{}, fmt.Errorf("项目名称仅支持字母、数字、下划线、点与中划线")
	}
	if c.Repos == nil {
		c.Repos = make(map[string]RepoConfig)
	}
	if _, exists := c.Repos[cleanName]; exists {
		return RepoConfig{}, fmt.Errorf("项目【%s】已在配置中存在", cleanName)
	}

	rawCustomPath := ""
	if len(customPath) > 0 {
		rawCustomPath = strings.TrimSpace(customPath[0])
	}

	var targetDir string
	if rawCustomPath != "" {
		if strings.ContainsAny(rawCustomPath, "\r\n\t\x00") {
			return RepoConfig{}, fmt.Errorf("项目路径包含非法字符")
		}
		expanded := rawCustomPath
		if expanded == "~" || strings.HasPrefix(expanded, "~/") || strings.HasPrefix(expanded, `~\`) {
			home, err := os.UserHomeDir()
			if err != nil || strings.TrimSpace(home) == "" {
				return RepoConfig{}, fmt.Errorf("无法解析用户主目录路径")
			}
			if expanded == "~" {
				expanded = home
			} else {
				expanded = filepath.Join(home, expanded[2:])
			}
		}
		if !filepath.IsAbs(expanded) {
			cleanRoot := strings.TrimSpace(c.WorkspaceRoot)
			if cleanRoot == "" {
				return RepoConfig{}, fmt.Errorf("请填写绝对路径（如 ~/workspace/%s 或 /Users/...）", cleanName)
			}
			expanded = filepath.Join(filepath.Clean(cleanRoot), expanded)
		}
		targetDir = filepath.Clean(expanded)
		if model.IsProtectedUserPath(targetDir) {
			return RepoConfig{}, fmt.Errorf("目标路径属于受保护目录，请选择具体项目文件夹")
		}

		if fi, err := os.Stat(targetDir); err == nil {
			if !fi.IsDir() {
				return RepoConfig{}, fmt.Errorf("指定路径不是文件夹: %s", targetDir)
			}
			newCfg := c.registerDiscoveredRepo(cleanName, targetDir)
			c.InvalidateReposCache()
			c.DiscoverRepoSummaries(true)
			return newCfg, nil
		} else if !os.IsNotExist(err) {
			return RepoConfig{}, fmt.Errorf("检查目录失败: %w", err)
		}
	} else {
		cleanRoot := strings.TrimSpace(c.WorkspaceRoot)
		if cleanRoot == "" {
			return RepoConfig{}, fmt.Errorf("本地未配置 workspace_root，请填写项目路径")
		}
		cleanRoot = filepath.Clean(cleanRoot)
		if err := os.MkdirAll(cleanRoot, 0755); err != nil {
			return RepoConfig{}, fmt.Errorf("工作区根目录不可访问: %w", err)
		}
		targetDir = filepath.Join(cleanRoot, cleanName)
		if !strings.HasPrefix(targetDir, cleanRoot+string(filepath.Separator)) || model.IsProtectedUserPath(targetDir) {
			return RepoConfig{}, fmt.Errorf("目标路径越界或属于受保护目录")
		}
		if _, err := os.Stat(targetDir); err == nil {
			return RepoConfig{}, fmt.Errorf("工作区目录下已存在同名文件夹【%s】", cleanName)
		} else if !os.IsNotExist(err) {
			return RepoConfig{}, fmt.Errorf("检查目录失败: %w", err)
		}
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return RepoConfig{}, fmt.Errorf("创建项目目录失败: %w", err)
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			_ = os.RemoveAll(targetDir)
		}
	}()

	readme := filepath.Join(targetDir, "README.md")
	if err := os.WriteFile(readme, []byte(fmt.Sprintf("# %s\n", cleanName)), 0644); err != nil {
		return RepoConfig{}, fmt.Errorf("写入 README.md 失败: %w", err)
	}
	cmdInit := exec.Command("git", "init", "-b", "main")
	cmdInit.Dir = targetDir
	if _, err := cmdInit.CombinedOutput(); err != nil {
		fallback := exec.Command("git", "init")
		fallback.Dir = targetDir
		if out2, err2 := fallback.CombinedOutput(); err2 != nil {
			return RepoConfig{}, fmt.Errorf("git init 失败: %v (%s)", err2, strings.TrimSpace(string(out2)))
		}
		sym := exec.Command("git", "symbolic-ref", "HEAD", "refs/heads/main")
		sym.Dir = targetDir
		if out3, err3 := sym.CombinedOutput(); err3 != nil {
			return RepoConfig{}, fmt.Errorf("git 初始化主分支失败: %v (%s)", err3, strings.TrimSpace(string(out3)))
		}
	}
	addCmd := exec.Command("git", "add", "README.md")
	addCmd.Dir = targetDir
	if out, err := addCmd.CombinedOutput(); err != nil {
		return RepoConfig{}, fmt.Errorf("git add 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	commitCmd := exec.Command("git", "-c", "user.name=Airhelm", "-c", "user.email=airhelm@local", "commit", "-m", "chore: init empty project")
	commitCmd.Dir = targetDir
	if out, err := commitCmd.CombinedOutput(); err != nil {
		return RepoConfig{}, fmt.Errorf("git 初始提交失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	newCfg := RepoConfig{
		Path:       targetDir,
		BaseBranch: "main",
	}
	c.Repos[cleanName] = newCfg
	if err := SaveConfig(c); err != nil {
		delete(c.Repos, cleanName)
		return RepoConfig{}, fmt.Errorf("保存本地配置失败: %w", err)
	}
	cleanupOnErr = false
	c.InvalidateReposCache()
	c.DiscoverRepoSummaries(true)
	return newCfg, nil
}

func (c *AgentConfig) registerDiscoveredRepo(repoName, targetDir string) RepoConfig {
	baseBranch := worktree.ResolveRepoBaseBranch(repoName, targetDir, "")
	testCmd := ""
	if _, err := os.Stat(filepath.Join(targetDir, "go.mod")); err == nil {
		testCmd = "go test ./..."
	} else if _, err := os.Stat(filepath.Join(targetDir, "package.json")); err == nil {
		testCmd = "npm test"
	}
	newCfg := RepoConfig{
		Path:       targetDir,
		BaseBranch: baseBranch,
		TestCmd:    testCmd,
	}
	c.Repos[repoName] = newCfg
	_ = SaveConfig(c)
	return newCfg
}

func lookupDiscoveredPath(paths map[string]string, repoName string) (string, bool) {
	if p, ok := paths[repoName]; ok && p != "" {
		return p, true
	}
	for name, p := range paths {
		if strings.EqualFold(name, repoName) && p != "" {
			return p, true
		}
	}
	return "", false
}

// GetRepoPath 获取指定仓库的本地物理路径
func (c *AgentConfig) GetRepoPath(repoName string) string {
	if c == nil {
		return ""
	}
	if r, err := c.GetOrDiscoverRepo(repoName); err == nil && r != nil {
		return r.Path
	}
	return ""
}

type RepoSummary = proto.RepoSummary
type EngineModelOption = proto.EngineModelOption
type EngineInfo = proto.EngineInfo

// DiscoverEngines checks installed engines and account state on the agent device.
func (c *AgentConfig) DiscoverEngines() []EngineInfo {
	engines := c.EngineCatalog()
	home, _ := os.UserHomeDir()
	agy := &engines[0]
	_, err := LookAntigravityPath()
	agy.Available = err == nil
	if home != "" {
		if data, err := os.ReadFile(filepath.Join(home, ".gemini", "google_accounts.json")); err == nil {
			var account struct {
				Active string `json:"active"`
			}
			if json.Unmarshal(data, &account) == nil {
				agy.Account = account.Active
			}
		}
	}
	setEngineStatus(agy, "")

	codex := &engines[1]
	_, err = codexclient.LookCodexPath()
	codex.Available = err == nil || c.RemoteControl.CodexSocket != "" || codexclient.DetectSharedSocket() != ""
	var plan string
	codex.Account, plan = codexAccount()
	setEngineStatus(codex, plan)

	deepseek := &engines[2]
	_, err = deepseekclient.LookDshPath()
	deepseek.Available = err == nil || deepseekclient.IsAppInstalled()
	deepseek.Account = deepseekclient.GetAccountInfo()
	setEngineStatus(deepseek, "")

	codebuddy := &engines[3]
	_, err = codebuddyclient.LookCodeBuddyPath()
	codebuddy.Available = err == nil
	setEngineStatus(codebuddy, "")
	codebuddy.QuotaDetails = "在 CodeBuddy 官网的套餐与用量页查看积分。"

	if len(engines) > 4 {
		claude := &engines[4]
		_, err = claudeclient.LookClaudePath()
		claude.Available = err == nil
		if strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "" {
			claude.Account = "API Key"
		} else if home != "" {
			if _, statErr := os.Stat(filepath.Join(home, ".claude.json")); statErr == nil {
				claude.Account = "Claude CLI"
			}
		}
		setEngineStatus(claude, "")
	}
	for i := range engines {
		engines[i].ScopedQuotaRefresh = SupportsEngineQuotaRefresh(engines[i].Value)
	}
	c.applyLocalAndCachedModels(engines)

	probeCtx, probeCancel := context.WithTimeout(context.Background(), 10*time.Second)
	extEngines := externalEnginesDiscover(probeCtx, c.WorkspaceRoot)
	probeCancel()
	for i := range extEngines {
		extEngines[i].ScopedQuotaRefresh = true
		if c.EngineModels != nil {
			if selected := strings.TrimSpace(c.EngineModels[extEngines[i].Value]); selected != "" {
				extEngines[i].Model = selected
			}
		}
	}
	engines = append(engines, extEngines...)
	return engines
}

func externalEnginesDiscover(ctx context.Context, workspaceRoot string) []EngineInfo {
	return engines.NewManager(workspaceRoot).DiscoverEngines(ctx)
}

func setEngineStatus(engine *EngineInfo, label string) {
	engine.BalanceType = "warning"
	if !engine.Available {
		engine.Balance, engine.BalanceType = "未安装", "insufficient"
	} else if label != "" {
		engine.Balance = label
	} else if engine.Value == "codebuddy" {
		engine.Balance = "官网查看积分"
	} else if engine.Account != "" && engine.Value != "deepseek" {
		engine.Balance = "已登录"
	}
}

func codexAccount() (email, plan string) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil || userHome == "" {
			return "", ""
		}
		home = filepath.Join(userHome, ".codex")
	}
	data, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil {
		return "", ""
	}
	var auth struct {
		Tokens struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(data, &auth) != nil {
		return "", ""
	}
	parts := strings.Split(auth.Tokens.IDToken, ".")
	if len(parts) != 3 {
		return "", ""
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ""
	}
	var payload struct {
		Email string `json:"email"`
		Auth  struct {
			PlanType string `json:"chatgpt_plan_type"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(decoded, &payload) != nil {
		return "", ""
	}
	if planType := payload.Auth.PlanType; planType != "" {
		plan = strings.ToUpper(planType[:1]) + planType[1:] + " 订阅"
	}
	return payload.Email, plan
}

// EngineCatalog returns the configured models without inspecting the server's accounts.
func (c *AgentConfig) EngineCatalog() []EngineInfo {
	var models map[string]string
	if c != nil {
		models = c.EngineModels
	}
	return proto.DefaultEngineCatalog(models)
}

// InvalidateReposCache 标记仓库缓存失效，下次请求或显式刷新时重新探测
func (c *AgentConfig) InvalidateReposCache() {
	c.reposCacheMu.Lock()
	defer c.reposCacheMu.Unlock()
	c.reposLoaded = false
	c.cachedRepos = nil
	c.cachedSummaries = nil
}

// DiscoverRepoSummaries 获取可用仓库元信息（纯内存静态常驻，杜绝轮询扫盘与跑 git；仅在初次启动或显式要求刷新时探查）
func (c *AgentConfig) DiscoverRepoSummaries(forceRefresh ...bool) []RepoSummary {
	forced := len(forceRefresh) > 0 && forceRefresh[0]

	c.reposCacheMu.RLock()
	if !forced && c.reposLoaded {
		res := make([]RepoSummary, len(c.cachedSummaries))
		copy(res, c.cachedSummaries)
		c.reposCacheMu.RUnlock()
		return res
	}
	c.reposCacheMu.RUnlock()

	c.reposCacheMu.Lock()
	defer c.reposCacheMu.Unlock()
	if !forced && c.reposLoaded {
		res := make([]RepoSummary, len(c.cachedSummaries))
		copy(res, c.cachedSummaries)
		return res
	}

	names := c.discoverAllReposUncached()
	var res []RepoSummary
	for _, name := range names {
		path := ""
		baseBranch := ""
		if r, err := c.GetOrDiscoverRepo(name); err == nil && r != nil {
			path = r.Path
			baseBranch = r.BaseBranch
		}
		baseBranch = worktree.ResolveRepoBaseBranch(name, path, baseBranch)
		res = append(res, RepoSummary{
			Name:       name,
			Path:       path,
			BaseBranch: baseBranch,
		})
	}

	c.cachedRepos = names
	c.cachedSummaries = res
	c.reposLoaded = true

	return res
}

func (c *AgentConfig) DiscoverAllRepos(forceRefresh ...bool) []string {
	forced := len(forceRefresh) > 0 && forceRefresh[0]

	c.reposCacheMu.RLock()
	if !forced && c.reposLoaded {
		res := make([]string, len(c.cachedRepos))
		copy(res, c.cachedRepos)
		c.reposCacheMu.RUnlock()
		return res
	}
	c.reposCacheMu.RUnlock()

	// 强制或首次加载时刷新汇总
	c.DiscoverRepoSummaries(forced)

	c.reposCacheMu.RLock()
	defer c.reposCacheMu.RUnlock()
	res := make([]string, len(c.cachedRepos))
	copy(res, c.cachedRepos)
	return res
}

func (c *AgentConfig) discoverAllReposUncached() []string {
	repoSet := make(map[string]bool)

	// 1. 已配置仓库 (过滤 macOS TCC 受保护目录)
	for name, rc := range c.Repos {
		if !model.IsProtectedUserPath(rc.Path) {
			repoSet[name] = true
		}
	}

	// 2. workspace_root 下的仓库（支持 1 层目录与非仓库分组下的 2 层嵌套目录）
	for name := range c.discoverWorkspaceRepos() {
		repoSet[name] = true
	}

	// 3. Codex 项目（兼容 local-projects 与新版 workspace-roots，跳过受保护路径）
	for name := range discoverCodexProjects() {
		repoSet[name] = true
	}

	var res []string
	for r := range repoSet {
		res = append(res, r)
	}
	sort.Strings(res)
	return res
}

func (c *AgentConfig) discoverWorkspaceRepos() map[string]string {
	repos := make(map[string]string)
	if c == nil || strings.TrimSpace(c.WorkspaceRoot) == "" {
		return repos
	}
	cleanRoot := filepath.Clean(c.WorkspaceRoot)
	entries, err := os.ReadDir(cleanRoot)
	if err != nil {
		return repos
	}
	var groupDirs []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dirPath := filepath.Join(cleanRoot, entry.Name())
		if model.IsProtectedUserPath(dirPath) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dirPath, ".git")); err == nil {
			repos[entry.Name()] = dirPath
			continue
		}
		groupDirs = append(groupDirs, dirPath)
	}
	for _, groupDir := range groupDirs {
		subEntries, err := os.ReadDir(groupDir)
		if err != nil {
			continue
		}
		for _, sub := range subEntries {
			if !sub.IsDir() || strings.HasPrefix(sub.Name(), ".") {
				continue
			}
			subPath := filepath.Join(groupDir, sub.Name())
			if model.IsProtectedUserPath(subPath) {
				continue
			}
			if _, err := os.Stat(filepath.Join(subPath, ".git")); err == nil {
				if _, exists := repos[sub.Name()]; !exists {
					repos[sub.Name()] = subPath
				}
			}
		}
	}
	return repos
}

func discoverCodexProjects() map[string]string {
	projects := make(map[string]string)
	home, _ := os.UserHomeDir()
	if home == "" {
		return projects
	}
	codexStateFile := filepath.Join(home, ".codex", ".codex-global-state.json")
	codexData, err := os.ReadFile(codexStateFile)
	if err != nil {
		return projects
	}
	var state map[string]any
	if json.Unmarshal(codexData, &state) != nil {
		return projects
	}

	addProject := func(name, rawPath string) {
		cleanPath := filepath.Clean(strings.TrimSpace(rawPath))
		if cleanPath == "" || !filepath.IsAbs(cleanPath) || model.IsProtectedUserPath(cleanPath) {
			return
		}
		fi, err := os.Stat(cleanPath)
		if err != nil || !fi.IsDir() {
			return
		}
		cleanName := strings.TrimSpace(name)
		if cleanName == "" {
			cleanName = filepath.Base(cleanPath)
		}
		if cleanName == "" || cleanName == "." || cleanName == ".." || strings.ContainsAny(cleanName, `/\`) {
			return
		}
		if prev, exists := projects[cleanName]; exists {
			if _, err := os.Stat(filepath.Join(prev, ".git")); err == nil {
				return
			}
		}
		projects[cleanName] = cleanPath
	}

	if localProjects, ok := state["local-projects"].(map[string]any); ok {
		for _, p := range localProjects {
			projMap, ok := p.(map[string]any)
			if !ok {
				continue
			}
			name, _ := projMap["name"].(string)
			rootPaths, ok := projMap["rootPaths"].([]any)
			if !ok || len(rootPaths) == 0 {
				continue
			}
			if pStr, ok := rootPaths[0].(string); ok {
				addProject(name, pStr)
			}
		}
	}

	for key, val := range state {
		if !isCodexWorkspaceRootsKey(key) {
			continue
		}
		roots, ok := val.([]any)
		if !ok {
			continue
		}
		for _, raw := range roots {
			if pStr, ok := raw.(string); ok {
				addProject("", pStr)
			}
		}
	}
	return projects
}

func isCodexWorkspaceRootsKey(key string) bool {
	return key == "electron-saved-workspace-roots" ||
		key == "active-workspace-roots" ||
		strings.HasPrefix(key, "electron-owner-value:electron-saved-workspace-roots:") ||
		strings.HasPrefix(key, "electron-owner-value:active-workspace-roots:")
}

// GetMaxConcurrentSlots 获取设备并发执行槽上限 (默认 3)
func (c *AgentConfig) GetMaxConcurrentSlots() int {
	if c != nil && c.MaxConcurrentSlots > 0 {
		return c.MaxConcurrentSlots
	}
	return 3
}

// GetMaxWorktrees 获取活跃工作区配额上限 (默认 9)
func (c *AgentConfig) GetMaxWorktrees() int {
	if c != nil && c.MaxWorktrees > 0 {
		return c.MaxWorktrees
	}
	return 9
}

// GetWorktreeIdleTTL 获取无改动空闲工作区超时清理阈值 (默认 72h)
func (c *AgentConfig) GetWorktreeIdleTTL() time.Duration {
	if c != nil && c.WorktreeIdleTTLHours > 0 {
		return time.Duration(c.WorktreeIdleTTLHours) * time.Hour
	}
	return 72 * time.Hour
}
