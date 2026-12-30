package doctor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/binutil"
	"github.com/pandanrain/airhelm/local/claudeclient"
	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/daemonipc"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/plugins"
	"github.com/pandanrain/airhelm/proto"

	"gopkg.in/yaml.v3"
)

type doctorConfigSummary struct {
	WorkspaceRoot string `yaml:"workspace_root"`
	ApprovalMode  string `yaml:"approval_mode"`
	RemoteControl struct {
		ServerURL string `yaml:"server_url"`
	} `yaml:"remote_control"`
}

func loadDoctorConfigSummary(userHome string) doctorConfigSummary {
	var summary doctorConfigSummary
	cfgPath := paths.ConfigPath()
	if data, err := os.ReadFile(cfgPath); err == nil {
		_ = yaml.Unmarshal(data, &summary)
	}
	if strings.TrimSpace(summary.RemoteControl.ServerURL) == "" {
		if envURL := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_URL")); envURL != "" {
			summary.RemoteControl.ServerURL = strings.TrimRight(envURL, "/")
		}
	}
	if strings.TrimSpace(summary.WorkspaceRoot) == "" && userHome != "" {
		summary.WorkspaceRoot = filepath.Join(userHome, "workspace")
	}
	return summary
}

type CheckStatus = proto.CheckStatus

const (
	StatusOk    = proto.DoctorStatusOk
	StatusWarn  = proto.DoctorStatusWarn
	StatusError = proto.DoctorStatusError
	StatusInfo  = proto.DoctorStatusInfo
)

type CheckItem = proto.CheckItem
type CheckCategory = proto.CheckCategory
type DoctorReport = proto.DoctorReport

// UnifiedAuthData 全局统一授权凭据
type UnifiedAuthData struct {
	Version   int                       `json:"version"`
	UpdatedAt string                    `json:"updatedAt"`
	Relay     map[string]any            `json:"relay"`
	Providers map[string]map[string]any `json:"providers,omitempty"`
}

// LoadAndMigrateUnifiedAuth 从隔离凭据目录 <AIRHELM_DIR>/creds/<provider>.json 加载凭据
func LoadAndMigrateUnifiedAuth() (UnifiedAuthData, string) {
	all := creds.LoadAll()
	return UnifiedAuthData{
		Version:   1,
		Relay:     all.Relay,
		Providers: all.Providers,
	}, creds.Dir()
}

func getStableDeviceID() string {
	devFile := paths.DeviceIDPath()
	if data, err := os.ReadFile(devFile); err == nil {
		s := strings.TrimSpace(string(data))
		if s != "" {
			return s
		}
	}
	hostname, _ := os.Hostname()
	id := fmt.Sprintf("dev-%s-%d", hostname, time.Now().UnixNano()%100000)
	_ = os.MkdirAll(filepath.Dir(devFile), 0755)
	_ = os.WriteFile(devFile, []byte(id), 0644)
	return id
}

// tokenExpiryStatus reports local expiry only. The server validates signatures and revocation.
func tokenExpiryStatus(value any, now time.Time) (CheckStatus, string) {
	lang := ResolveDoctorLang("")
	L := func(zh, en string) string { return docL(lang, zh, en) }

	token, _ := value.(string)
	if token == "" {
		return StatusWarn, L("缺少凭据", "Missing credential")
	}
	parts := strings.Split(token, ".")
	var payload string
	switch len(parts) {
	case 2: // Signed token.
		payload = parts[0]
	case 3: // JWT.
		payload = parts[1]
	default:
		return StatusWarn, L("凭据格式无效", "Invalid credential format")
	}
	data, err := base64.RawURLEncoding.DecodeString(payload)
	var claims struct {
		Exp *int64 `json:"exp"`
	}
	if err != nil || json.Unmarshal(data, &claims) != nil || claims.Exp == nil {
		return StatusWarn, L("无法读取到期时间", "Unable to read expiration")
	}
	expires := time.Unix(*claims.Exp, 0).Format("2006-01-02 15:04:05 MST")
	if *claims.Exp <= now.Unix() {
		return StatusWarn, L("已过期 ("+expires+")", "Expired ("+expires+")")
	}
	return StatusOk, L("有效至 "+expires, "Valid until "+expires)
}

// RunDoctor 执行环境自适应体检 (装了什么查什么，杜绝无关干扰)
func RunDoctor(appVersion string) *DoctorReport {
	return RunDoctorWithLang(appVersion, "")
}

// RunDoctorWithLang executes the adaptive environment check in the specified language ("zh" or "en").
func RunDoctorWithLang(appVersion, lang string) *DoctorReport {
	lang = ResolveDoctorLang(lang)
	L := func(zh, en string) string { return docL(lang, zh, en) }

	home, _ := os.UserHomeDir()
	cfg := loadDoctorConfigSummary(home)
	hostname, _ := os.Hostname()
	if appVersion == "" {
		appVersion = "1.0.0"
	}

	var rawBuf bytes.Buffer
	fmt.Fprintf(&rawBuf, "🩺 Airhelm Environment & Runtime Health Check (airhelm doctor v%s)\n", appVersion)
	fmt.Fprintf(&rawBuf, "==================================================================\n")

	categories := make([]CheckCategory, 0, 5)
	hasError := false
	hasWarn := false

	// 并发执行耗时探针 (Relay /healthz, Git, CodeBuddy/Claude/DeepSeek CLI, 外部引擎插件, codesign)
	var (
		probeWG         sync.WaitGroup
		relayStatus     = -1
		relayLatencyMs  int64
		relayErr        error
		gitUser         string
		cbPath          string
		cbVer           string
		ccPath          string
		ccVer           string
		hasDsh          bool
		dshAccount      string
		extInfos        []proto.EngineInfo
		hasExtManifests bool
		needsCodesign   bool
		resolvedBin     string
	)
	installedPlugins, pluginIssues := plugins.NewManager("").DiscoverWithDiagnostics()

	relayURL := strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/")
	if relayURL != "" {
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			startTime := time.Now()
			client := http.Client{Timeout: 2 * time.Second}
			resp, err := client.Get(relayURL + "/healthz")
			relayLatencyMs = time.Since(startTime).Milliseconds()
			if err != nil {
				relayErr = err
				return
			}
			relayStatus = resp.StatusCode
			_ = resp.Body.Close()
		}()
	}

	probeWG.Add(1)
	go func() {
		defer probeWG.Done()
		gitCtx, gitCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer gitCancel()
		if gitOut, err := exec.CommandContext(gitCtx, "git", "config", "user.name").Output(); err == nil {
			gitUser = string(bytes.TrimSpace(gitOut))
		}
	}()

	probeWG.Add(1)
	go func() {
		defer probeWG.Done()
		if p, err := codebuddyclient.LookCodeBuddyPath(); err == nil {
			cbPath = p
			cbVer = codebuddyclient.GetVersion()
		}
	}()

	probeWG.Add(1)
	go func() {
		defer probeWG.Done()
		if p, err := claudeclient.LookClaudePath(); err == nil {
			ccPath = p
			ccVer = claudeclient.GetVersion()
		}
	}()

	probeWG.Add(1)
	go func() {
		defer probeWG.Done()
		hasDsh = deepseekclient.IsAppInstalled()
		if !hasDsh {
			if _, err := deepseekclient.LookDshPath(); err == nil {
				hasDsh = true
			}
		}
		if hasDsh {
			dshAccount = deepseekclient.GetAccountInfo()
		}
	}()

	extMgr := engines.NewManager(cfg.WorkspaceRoot)
	extManifests, engineIssues := extMgr.DiscoverWithDiagnostics()
	if len(extManifests) > 0 {
		hasExtManifests = true
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			probeCtx, probeCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer probeCancel()
			extInfos = extMgr.DiscoverEngines(probeCtx)
		}()
	}

	agentBinPath, _ := exec.LookPath("airhelm")
	if agentBinPath == "" {
		for _, cand := range []string{"/usr/local/bin/airhelm", filepath.Join(home, ".local", "bin", "airhelm")} {
			if _, err := os.Stat(cand); err == nil {
				agentBinPath = cand
				break
			}
		}
	}
	if runtime.GOOS == "darwin" && agentBinPath != "" {
		resolvedBin = agentBinPath
		if realPath, rErr := filepath.EvalSymlinks(agentBinPath); rErr == nil && realPath != "" {
			resolvedBin = realPath
		}
		probeWG.Add(1)
		go func() {
			defer probeWG.Done()
			needsCodesign = binutil.BinaryNeedsStableSignature(resolvedBin)
		}()
	}

	probeWG.Wait()

	// ==========================================
	// 1. Core Connectivity & Device Credentials
	// ==========================================
	cat1 := CheckCategory{
		Key:    "core_connectivity",
		Title:  L("核心基础与中继连通性", "Core & Relay Connectivity"),
		Icon:   "🌐",
		Status: StatusOk,
		Items:  make([]CheckItem, 0),
	}
	fmt.Fprintf(&rawBuf, "🌐 [1/4] %s:\n", cat1.Title)

	// 1.1 Airhelm CLI
	cliBinPath := "airhelm (not in PATH)"
	cliStatus := StatusWarn
	if agentBinPath != "" {
		cliBinPath = agentBinPath
		cliStatus = StatusOk
	} else if exe, err := os.Executable(); err == nil {
		cliBinPath = exe
		cliStatus = StatusOk
	}
	cat1.Items = append(cat1.Items, CheckItem{
		Key:     "airhelm_cli",
		Title:   "Airhelm CLI",
		Status:  cliStatus,
		Message: fmt.Sprintf("%s (v%s)", cliBinPath, appVersion),
	})
	fmt.Fprintf(&rawBuf, "  - Airhelm CLI:  ✓ %s (v%s)\n", cliBinPath, appVersion)

	// 1.2 Relay Server Connectivity
	if relayURL == "" {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "relay_server",
			Title:   L("中继服务端", "Relay Server"),
			Status:  StatusWarn,
			Message: L("未配置中继地址，可执行 `airhelm pair --server <url>` 绑定", "No relay server configured; run `airhelm pair --server <url>` to bind"),
			Action:  "airhelm pair --server <url>",
		})
		cat1.Status = StatusWarn
		hasWarn = true
		fmt.Fprintf(&rawBuf, "  - %s: ⚠️ %s\n", L("中继服务端", "Relay Server"), L("未配置中继地址，可执行 `airhelm pair --server <url>`", "Not configured; run `airhelm pair --server <url>`"))
	} else if relayErr == nil {
		if relayStatus == http.StatusOK {
			cat1.Items = append(cat1.Items, CheckItem{
				Key:     "relay_server",
				Title:   L("中继服务端", "Relay Server"),
				Status:  StatusOk,
				Message: fmt.Sprintf("%s (HTTP 200 · %dms)", relayURL, relayLatencyMs),
			})
			fmt.Fprintf(&rawBuf, "  - %s: ✓ %s (HTTP 200 · %dms)\n", L("中继服务端", "Relay Server"), relayURL, relayLatencyMs)
		} else {
			cat1.Items = append(cat1.Items, CheckItem{
				Key:     "relay_server",
				Title:   L("中继服务端", "Relay Server"),
				Status:  StatusWarn,
				Message: fmt.Sprintf(L("%s (状态码: %d · %dms)", "%s (HTTP %d · %dms)"), relayURL, relayStatus, relayLatencyMs),
			})
			cat1.Status = StatusWarn
			hasWarn = true
			fmt.Fprintf(&rawBuf, "  - %s: ⚠️ %s (HTTP %d · %dms)\n", L("中继服务端", "Relay Server"), relayURL, relayStatus, relayLatencyMs)
		}
	} else {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "relay_server",
			Title:   L("中继服务端", "Relay Server"),
			Status:  StatusError,
			Message: fmt.Sprintf(L("%s 连通失败 (%v)", "%s unreachable (%v)"), relayURL, relayErr),
		})
		cat1.Status = StatusError
		hasError = true
		fmt.Fprintf(&rawBuf, "  - %s: ❌ %s (%v)\n", L("中继服务端", "Relay Server"), relayURL, relayErr)
	}

	// 1.3 设备凭据目录 (<AIRHELM_DIR>/creds/)
	auth, credsDir := LoadAndMigrateUnifiedAuth()
	if dc, dcErr := creds.LoadDeviceCreds(); dcErr == nil && dc != nil && dc.DeviceID != "" {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "device_creds",
			Title:   L("设备配对凭据", "Device Pairing Credentials"),
			Status:  StatusOk,
			Message: fmt.Sprintf("DeviceID=%s (%s)", dc.DeviceID, credsDir),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ✓ DeviceID=%s (%s)\n", L("设备配对凭据", "Device Credentials"), dc.DeviceID, credsDir)
	} else {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "device_creds",
			Title:   L("设备配对凭据", "Device Pairing Credentials"),
			Status:  StatusWarn,
			Message: L("尚未绑定中继设备，请执行 `airhelm pair --server <url>`", "Device not paired yet; run `airhelm pair --server <url>`"),
			Action:  "airhelm pair --server <url>",
		})
		if cat1.Status == StatusOk {
			cat1.Status = StatusWarn
		}
		hasWarn = true
		fmt.Fprintf(&rawBuf, "  - %s: ⚠️ %s\n", L("设备配对凭据", "Device Credentials"), L("尚未绑定中继设备，请执行 `airhelm pair --server <url>`", "Not paired; run `airhelm pair --server <url>`"))
	}

	// 可选插件凭据 (~/.airhelm/creds/<provider>.json)
	for name := range auth.Providers {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "auth_" + name,
			Title:   fmt.Sprintf(L("插件凭据 (%s)", "Plugin Credential (%s)"), name),
			Status:  StatusOk,
			Message: L("凭据就绪", "Credential ready"),
		})
		fmt.Fprintf(&rawBuf, "  - %s (%s): ✓ %s\n", L("插件凭据", "Plugin Credential"), name, L("就绪", "Ready"))
	}

	// Git 身份检测
	if gitUser != "" {
		cat1.Items = append(cat1.Items, CheckItem{
			Key:     "auth_git",
			Title:   L("Git 身份配置", "Git Identity"),
			Status:  StatusOk,
			Message: fmt.Sprintf(L("本地 Git 用户已就绪 (user.name: %s)", "Local Git user configured (user.name: %s)"), gitUser),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ✓ %s (%s)\n", L("Git 身份配置", "Git Identity"), L("已就绪", "Ready"), gitUser)
	}
	categories = append(categories, cat1)

	// ==========================================
	// 2. 受控 MCP 协议与 IDE 配置 (自适应检测)
	// ==========================================
	cat2 := CheckCategory{
		Key:    "mcp_protocols",
		Title:  L("受控 MCP 协议与 IDE 配置", "Managed MCP & IDE Config"),
		Icon:   "🔌",
		Status: StatusOk,
		Items:  make([]CheckItem, 0),
	}
	fmt.Fprintf(&rawBuf, "\n🔌 [2/4] %s:\n", cat2.Title)

	// 检查本地数据源插件 (~/.airhelm/plugins/*/plugin.yaml)
	if len(installedPlugins) > 0 {
		names := make([]string, 0, len(installedPlugins))
		for _, p := range installedPlugins {
			names = append(names, p.ID)
		}
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "source_plugins",
			Title:   L("本地数据源插件", "Local Source Plugins"),
			Status:  StatusOk,
			Message: fmt.Sprintf(L("已加载 %d 个插件: %s", "%d loaded: %s"), len(installedPlugins), strings.Join(names, ", ")),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ✓ %s (%s)\n", L("本地数据源插件", "Source Plugins"), fmt.Sprintf(L("已加载 %d 个", "%d loaded"), len(installedPlugins)), strings.Join(names, ", "))
	} else if len(pluginIssues) == 0 {
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "source_plugins",
			Title:   L("本地数据源插件", "Local Source Plugins"),
			Status:  StatusInfo,
			Message: L("未安装可选插件 (可在 ~/.airhelm/plugins/ 添加)", "No optional plugins installed (add under ~/.airhelm/plugins/)"),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ℹ️ %s\n", L("本地数据源插件", "Source Plugins"), L("未安装可选插件 (~/.airhelm/plugins/)", "None installed (~/.airhelm/plugins/)"))
	}
	for _, iss := range pluginIssues {
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "source_plugin_issue_" + iss.DirName + "_" + iss.Code,
			Title:   fmt.Sprintf(L("数据源插件异常 (%s)", "Source Plugin Issue (%s)"), iss.DirName),
			Status:  StatusWarn,
			Message: iss.Message,
			Action:  "airhelm plugin check",
		})
		if cat2.Status == StatusOk {
			cat2.Status = StatusWarn
		}
		hasWarn = true
		fmt.Fprintf(&rawBuf, "  - %s (%s): ⚠️ %s (%s)\n", L("数据源插件异常", "Source Plugin Issue"), iss.DirName, iss.Message, L("运行 `airhelm plugin check` 查看详情", "run `airhelm plugin check` for details"))
	}
	for _, iss := range engineIssues {
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "engine_plugin_issue_" + iss.DirName + "_" + iss.Code,
			Title:   fmt.Sprintf(L("外部引擎插件异常 (%s)", "External Engine Issue (%s)"), iss.DirName),
			Status:  StatusWarn,
			Message: iss.Message,
			Action:  "airhelm engine check",
		})
		if cat2.Status == StatusOk {
			cat2.Status = StatusWarn
		}
		hasWarn = true
		fmt.Fprintf(&rawBuf, "  - %s (%s): ⚠️ %s (%s)\n", L("外部引擎插件异常", "External Engine Issue"), iss.DirName, iss.Message, L("运行 `airhelm engine check` 查看详情", "run `airhelm engine check` for details"))
	}

	// 动态检测本机已安装的 IDE 并检查其 MCP 注入状态
	detectedIDECount := 0

	// 1. Antigravity / Gemini CLI
	hasAGY := false
	if _, err := os.Stat("/Applications/Antigravity.app"); err == nil {
		hasAGY = true
	} else if _, err := os.Stat(filepath.Join(home, ".gemini")); err == nil {
		hasAGY = true
	}
	if hasAGY {
		detectedIDECount++
		agyMCPDir := filepath.Join(home, ".gemini", "antigravity", "mcp")
		agyLegacyCfg := filepath.Join(home, ".gemini", "mcp.json")
		if _, err := os.Stat(agyMCPDir); err == nil {
			cat2.Items = append(cat2.Items, CheckItem{
				Key:     "ide_antigravity",
				Title:   "Antigravity",
				Status:  StatusOk,
				Message: L("已注入受控 MCP 配置", "Managed MCP configured"),
			})
			fmt.Fprintf(&rawBuf, "  - Antigravity:  ✓ %s\n", L("已检测并注入受控 MCP 配置", "Detected with managed MCP config"))
		} else if _, err := os.Stat(agyLegacyCfg); err == nil {
			cat2.Items = append(cat2.Items, CheckItem{
				Key:     "ide_antigravity",
				Title:   "Antigravity",
				Status:  StatusOk,
				Message: L("已注入通用 MCP 配置", "General MCP configured"),
			})
			fmt.Fprintf(&rawBuf, "  - Antigravity:  ✓ %s\n", L("已检测并注入受控 MCP 配置", "Detected with MCP config"))
		} else {
			cat2.Items = append(cat2.Items, CheckItem{
				Key:     "ide_antigravity",
				Title:   "Antigravity",
				Status:  StatusInfo,
				Message: L("已安装（未检测到自定义 MCP 配置）", "Installed (no custom MCP config detected)"),
			})
			fmt.Fprintf(&rawBuf, "  - Antigravity:  ℹ️ %s\n", L("已安装（未检测到自定义 MCP 配置）", "Installed (no custom MCP config detected)"))
		}
	}

	// 2. Cursor
	hasCursor := false
	if _, err := os.Stat("/Applications/Cursor.app"); err == nil {
		hasCursor = true
	} else if _, err := os.Stat(filepath.Join(home, ".cursor")); err == nil {
		hasCursor = true
	}
	if hasCursor {
		detectedIDECount++
		cursorCfg := filepath.Join(home, ".cursor", "mcp.json")
		if _, err := os.Stat(cursorCfg); err == nil {
			cat2.Items = append(cat2.Items, CheckItem{
				Key:     "ide_cursor",
				Title:   "Cursor",
				Status:  StatusOk,
				Message: L("已注入受控 MCP 配置", "Managed MCP configured"),
			})
			fmt.Fprintf(&rawBuf, "  - Cursor:       ✓ %s\n", L("已检测并注入受控 MCP 配置", "Detected with managed MCP config"))
		} else {
			cat2.Items = append(cat2.Items, CheckItem{
				Key:     "ide_cursor",
				Title:   "Cursor",
				Status:  StatusInfo,
				Message: L("已安装（未检测到自定义 MCP 配置）", "Installed (no custom MCP config detected)"),
			})
			fmt.Fprintf(&rawBuf, "  - Cursor:       ℹ️ %s\n", L("已安装（未检测到自定义 MCP 配置）", "Installed (no custom MCP config detected)"))
		}
	}

	// 3. OpenAI Codex
	hasCodex := false
	codexBinPath, codexBinVer, codexBinErr := codexclient.ResolveCodexBinary()
	if codexBinErr == nil {
		hasCodex = true
	} else if _, err := os.Stat(filepath.Join(home, ".codex")); err == nil {
		hasCodex = true
	}
	if hasCodex {
		detectedIDECount++
		codexMsg := L("就绪", "Ready")
		if codexclient.HasAliveClient() {
			codexMsg = L("已连接原生 AppServer", "Connected to native AppServer")
		}
		if codexBinVer != "" && codexBinPath != "" {
			codexMsg = fmt.Sprintf("%s (%s · %s)", codexMsg, codexBinVer, codexBinPath)
		} else if codexBinPath != "" {
			codexMsg = fmt.Sprintf("%s (%s)", codexMsg, codexBinPath)
		}
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "ide_codex",
			Title:   "OpenAI Codex",
			Status:  StatusOk,
			Message: codexMsg,
		})
		fmt.Fprintf(&rawBuf, "  - OpenAI Codex: ✓ %s\n", codexMsg)
	}

	// 4. DeepSeek Harness
	if hasDsh {
		detectedIDECount++
		dshMsg := L("已就绪", "Ready")
		if dshAccount != "" {
			dshMsg = fmt.Sprintf("%s (%s)", dshMsg, dshAccount)
		}
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "ide_deepseek",
			Title:   "DeepSeek Harness",
			Status:  StatusOk,
			Message: dshMsg,
		})
		fmt.Fprintf(&rawBuf, "  - DeepSeek:     ✓ %s\n", dshMsg)
	}

	// 5. CodeBuddy
	if cbPath != "" {
		detectedIDECount++
		cbMsg := L("已就绪", "Ready")
		if cbVer != "" {
			cbMsg = fmt.Sprintf("%s (v%s)", cbMsg, cbVer)
		}
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "ide_codebuddy",
			Title:   "CodeBuddy",
			Status:  StatusOk,
			Message: cbMsg,
		})
		fmt.Fprintf(&rawBuf, "  - CodeBuddy:    ✓ %s\n", cbMsg)
	}

	// 6. Claude Code
	if ccPath != "" {
		detectedIDECount++
		ccMsg := L("已就绪", "Ready")
		if ccVer != "" {
			ccMsg = fmt.Sprintf("%s (%s)", ccMsg, ccVer)
		}
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "ide_claude",
			Title:   "Claude Code",
			Status:  StatusOk,
			Message: ccMsg,
		})
		fmt.Fprintf(&rawBuf, "  - Claude Code:  ✓ %s\n", ccMsg)
	}

	// 7. 外部引擎插件 (~/.airhelm/engines/*/engine.yaml)
	if hasExtManifests {
		for _, eng := range extInfos {
			if eng.Available {
				detectedIDECount++
				msg := eng.Balance
				if eng.Account != "" {
					msg = fmt.Sprintf(L("%s (账号: %s)", "%s (Account: %s)"), msg, eng.Account)
				}
				cat2.Items = append(cat2.Items, CheckItem{
					Key:     "engine_plugin_" + eng.Value,
					Title:   L("外部引擎: ", "External Engine: ") + eng.Label,
					Status:  StatusOk,
					Message: msg,
				})
				fmt.Fprintf(&rawBuf, "  - %s (%s): ✓ %s\n", L("外部引擎", "External Engine"), eng.Value, msg)
			} else {
				cat2.Items = append(cat2.Items, CheckItem{
					Key:     "engine_plugin_" + eng.Value,
					Title:   L("外部引擎: ", "External Engine: ") + eng.Label,
					Status:  StatusWarn,
					Message: eng.Balance,
				})
				if cat2.Status == StatusOk {
					cat2.Status = StatusWarn
				}
				hasWarn = true
				fmt.Fprintf(&rawBuf, "  - %s (%s): ⚠️ %s\n", L("外部引擎", "External Engine"), eng.Value, eng.Balance)
			}
		}
	}

	if detectedIDECount == 0 {
		cat2.Items = append(cat2.Items, CheckItem{
			Key:     "ide_none",
			Title:   "Coding CLI / IDE",
			Status:  StatusWarn,
			Message: L("未检测到支持的引擎 CLI（Codex / Antigravity / DeepSeek / CodeBuddy）", "No supported engine CLI detected (Claude Code / Codex / Antigravity / DeepSeek / CodeBuddy)"),
		})
		cat2.Status = StatusWarn
		hasWarn = true
		fmt.Fprintf(&rawBuf, "  - %s: %s\n", L("提示", "Hint"), L("暂未检测到支持的编码引擎 CLI", "No supported coding engine CLI detected"))
	}
	categories = append(categories, cat2)

	// ==========================================
	// 3. 本地 Airhelm 守护节点
	// ==========================================
	cat4 := CheckCategory{
		Key:    "agent_node",
		Title:  L("Airhelm 本地守护节点", "Airhelm Local Daemon"),
		Icon:   "🤖",
		Status: StatusOk,
		Items:  make([]CheckItem, 0),
	}
	fmt.Fprintf(&rawBuf, "\n🤖 [3/4] %s:\n", cat4.Title)

	pid := daemonipc.GetDaemonPID()
	isRunning := pid > 0 && daemonipc.IsDaemonRunning()

	if isRunning {
		cat4.Items = append(cat4.Items, CheckItem{
			Key:     "agent_status",
			Title:   L("运行状态", "Status"),
			Status:  StatusOk,
			Message: fmt.Sprintf(L("正在运行 (PID: %d, 通信中枢在线)", "Running (PID: %d, IPC online)"), pid),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ✓ %s (PID: %d)\n", L("运行状态", "Status"), L("正在运行", "Running"), pid)
		fmt.Fprintf(&rawBuf, "  - IPC Socket:   ✓ unix://%s\n", daemonipc.GetSocketPath())
		fmt.Fprintf(&rawBuf, "  - %s: ✓ %s\n", L("运行日志", "Log File"), daemonipc.GetLogPath())

		// 代码工作区
		wsRoot := cfg.WorkspaceRoot
		if wsRoot == "" {
			wsRoot = filepath.Join(home, "workspace")
		}
		if _, err := os.Stat(wsRoot); err == nil {
			fmt.Fprintf(&rawBuf, "  - %s: ✓ %s\n", L("代码工作区", "Workspace"), wsRoot)
		}
	} else if agentBinPath != "" {
		cat4.Items = append(cat4.Items, CheckItem{
			Key:     "agent_status",
			Title:   L("运行状态", "Status"),
			Status:  StatusInfo,
			Message: fmt.Sprintf(L("已安装 %s，当前未启动 (执行 airhelm up -d 开启)", "Installed at %s, currently stopped (run `airhelm up -d` to start)"), agentBinPath),
			Action:  "airhelm up -d",
		})
		fmt.Fprintf(&rawBuf, "  - %s: ℹ️ %s (%s)\n", L("运行状态", "Status"), L("已安装但当前未启动 (执行 `airhelm up -d`)", "Installed but stopped (run `airhelm up -d`)"), agentBinPath)
	} else {
		cat4.Items = append(cat4.Items, CheckItem{
			Key:     "agent_status",
			Title:   L("运行状态", "Status"),
			Status:  StatusInfo,
			Message: L("未在 PATH 中检测到 airhelm 二进制", "airhelm binary not found in PATH"),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ℹ️ %s\n", L("运行状态", "Status"), L("未在 PATH 中检测到 airhelm 二进制", "airhelm binary not found in PATH"))
	}

	if runtime.GOOS == "darwin" && agentBinPath != "" {
		if needsCodesign {
			cat4.Items = append(cat4.Items, CheckItem{
				Key:     "agent_codesign",
				Title:   L("代码签名", "Code Signing"),
				Status:  StatusInfo,
				Message: L("临时 ad-hoc 签名（若使用 macOS 辅助功能建议签发固定证书）", "Ad-hoc signature (sign with a stable certificate if using macOS Accessibility)"),
				Action:  "airhelm _codesign --target " + resolvedBin,
			})
			fmt.Fprintf(&rawBuf, "  - %s: ℹ️ %s\n", L("代码签名", "Code Signing"), L("临时 ad-hoc 签名", "Ad-hoc signature"))
		} else {
			cat4.Items = append(cat4.Items, CheckItem{
				Key:     "agent_codesign",
				Title:   L("代码签名", "Code Signing"),
				Status:  StatusOk,
				Message: L("固定本地证书签名（升级无需重授辅助功能）", "Stable local certificate (no Accessibility re-grant on upgrade)"),
			})
			fmt.Fprintf(&rawBuf, "  - %s: ✓ %s\n", L("代码签名", "Code Signing"), L("固定本地证书签名", "Stable local certificate"))
		}
	}

	if dc, err := creds.LoadDeviceCreds(); err == nil && dc != nil && strings.TrimSpace(dc.DeviceID) != "" {
		nodeRelayURL := relayURL
		if nodeRelayURL == "" {
			nodeRelayURL = strings.TrimSpace(dc.ServerURL)
		}
		cat4.Items = append(cat4.Items, CheckItem{
			Key:     "agent_device",
			Title:   L("设备配对凭据", "Device Credentials"),
			Status:  StatusOk,
			Message: fmt.Sprintf(L("%s (中继: %s)", "%s (Relay: %s)"), dc.DeviceID, nodeRelayURL),
		})
		fmt.Fprintf(&rawBuf, "  - %s: ✓ %s (%s)\n", L("设备配对凭据", "Device Credentials"), dc.DeviceID, nodeRelayURL)
	} else if agentBinPath != "" {
		cat4.Items = append(cat4.Items, CheckItem{
			Key:     "agent_device",
			Title:   L("设备配对凭据", "Device Credentials"),
			Status:  StatusInfo,
			Message: L("尚未配对手机控制台 (执行 airhelm pair 生成二维码并注册设备密钥)", "Not paired with a mobile console yet (run `airhelm pair` to generate a QR code)"),
			Action:  "airhelm pair",
		})
		fmt.Fprintf(&rawBuf, "  - %s: ℹ️ %s\n", L("设备配对凭据", "Device Credentials"), L("尚未初始化，执行 `airhelm pair` 完成配对", "Not paired; run `airhelm pair`"))
	}
	categories = append(categories, cat4)

	// ==========================================
	// 5. 安全边界与暴露自检
	// ==========================================
	cat5, secLog, secWarn := buildSecurityCategoryWithPlugins(cfg, relayURL, installedPlugins, lang)
	categories = append(categories, cat5)
	rawBuf.WriteString(secLog)
	if secWarn {
		hasWarn = true
	}

	// ==========================================
	// 汇总判定
	// ==========================================
	overall := StatusOk
	summary := L("🎉 本地研发环境已处于最佳状态！", "Local environment is healthy and ready.")
	if hasError {
		overall = StatusError
		summary = L("❌ 存在关键依赖或网络异常，请参照上方未通过项修复。", "Critical issues found. Please resolve the errors below.")
	} else if hasWarn {
		overall = StatusWarn
		summary = L("⚠️ 存在部分待配置项目，可根据提示执行对应命令补齐。", "Some items need attention. Review the warnings below.")
	}

	fmt.Fprintf(&rawBuf, "==================================================================\n")
	fmt.Fprintf(&rawBuf, "%s\n", summary)

	return &DoctorReport{
		Timestamp:     time.Now().Unix(),
		DeviceID:      getStableDeviceID(),
		Hostname:      hostname,
		Version:       appVersion,
		OverallStatus: overall,
		Summary:       summary,
		Categories:    categories,
		RawOutput:     rawBuf.String(),
	}
}
