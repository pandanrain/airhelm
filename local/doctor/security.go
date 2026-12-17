package doctor

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/plugins"
)

func isLoopbackRelay(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func buildSecurityCategory(home string, cfg doctorConfigSummary, relayURL string) (CheckCategory, string, bool) {
	return buildSecurityCategoryWithPlugins(home, cfg, relayURL, plugins.NewManager(home, "").DiscoverManifests())
}

func buildSecurityCategoryWithPlugins(home string, cfg doctorConfigSummary, relayURL string, manifests []plugins.Manifest) (CheckCategory, string, bool) {
	cat := CheckCategory{
		Key:    "security_posture",
		Title:  "安全边界与暴露自检",
		Icon:   "🛡️",
		Status: StatusOk,
		Items:  make([]CheckItem, 0, 5),
	}
	var buf strings.Builder
	hasWarn := false
	fmt.Fprintf(&buf, "\n🛡️ [5/5] 安全边界与暴露自检:\n")

	markWarn := func() {
		hasWarn = true
		cat.Status = StatusWarn
	}

	// 1. Default Approval Gate
	mode := strings.ToLower(strings.TrimSpace(cfg.ApprovalMode))
	switch mode {
	case "ask":
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_approval_gate",
			Title:   "写操作审批门控",
			Status:  StatusOk,
			Message: "默认开启审批门控 (approval_mode: ask)",
		})
		fmt.Fprintf(&buf, "  - 写操作门控:   ✓ 默认开启审批 (approval_mode: ask)\n")
	case "read-only", "readonly", "plan":
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_approval_gate",
			Title:   "写操作审批门控",
			Status:  StatusOk,
			Message: "默认全局只读模式 (approval_mode: read-only)",
		})
		fmt.Fprintf(&buf, "  - 写操作门控:   ✓ 默认只读模式 (approval_mode: read-only)\n")
	default:
		label := "未显式配置（默认回退 auto）"
		if mode != "" {
			label = "approval_mode: " + mode
		}
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_approval_gate",
			Title:   "写操作审批门控",
			Status:  StatusWarn,
			Message: fmt.Sprintf("当前为 %s，写操作与命令将免确认执行；建议开启 ask", label),
			Action:  "airhelm init --mode ask",
		})
		markWarn()
		fmt.Fprintf(&buf, "  - 写操作门控:   ⚠️ %s，建议执行 `airhelm init --mode ask`\n", label)
	}

	// 2. Relay TLS & StrictTLS
	if relayURL == "" {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_relay_tls",
			Title:   "中继传输加密",
			Status:  StatusInfo,
			Message: "尚未配置远端中继地址",
		})
		fmt.Fprintf(&buf, "  - 中继传输加密: ℹ️ 未配置远端中继\n")
	} else if isLoopbackRelay(relayURL) {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_relay_tls",
			Title:   "中继传输加密",
			Status:  StatusOk,
			Message: "仅连接本机回环地址，无明文外网暴露",
		})
		fmt.Fprintf(&buf, "  - 中继传输加密: ✓ 仅回环地址 (%s)\n", relayURL)
	} else if strings.HasPrefix(strings.ToLower(relayURL), "https://") {
		if cfg.RemoteControl.InsecureSkipVerify && !cfg.RemoteControl.StrictTLS {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_relay_tls",
				Title:   "中继传输加密",
				Status:  StatusWarn,
				Message: "已配置 insecure_skip_verify: true 跳过 TLS 证书校验；公网中继请移除或改用 tls_ca_file",
			})
			markWarn()
			fmt.Fprintf(&buf, "  - 中继传输加密: ⚠️ 已跳过 TLS 证书校验 (insecure_skip_verify: true)\n")
		} else {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_relay_tls",
				Title:   "中继传输加密",
				Status:  StatusOk,
				Message: "HTTPS + TLS 证书校验已默认开启",
			})
			fmt.Fprintf(&buf, "  - 中继传输加密: ✓ HTTPS + TLS 证书校验已默认开启\n")
		}
	} else {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_relay_tls",
			Title:   "中继传输加密",
			Status:  StatusWarn,
			Message: fmt.Sprintf("非回环中继 (%s) 使用明文 HTTP，建议改用 https:// 或 Tailscale / Cloudflared", relayURL),
		})
		markWarn()
		fmt.Fprintf(&buf, "  - 中继传输加密: ⚠️ 非回环地址使用明文 HTTP (%s)\n", relayURL)
	}

	// 3. Credentials Directory & Config File Permissions
	credsDir := creds.Dir(home)
	cfgPath := paths.ConfigPath(home)
	if runtime.GOOS == "windows" {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_creds_perm",
			Title:   "凭据与配置权限",
			Status:  StatusOk,
			Message: credsDir,
		})
		fmt.Fprintf(&buf, "  - 凭据配置权限: ✓ %s\n", credsDir)
	} else {
		var widePaths []string
		if info, err := os.Stat(credsDir); err == nil {
			if info.Mode().Perm()&0077 != 0 {
				widePaths = append(widePaths, credsDir)
			}
			if entries, err := os.ReadDir(credsDir); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					if fi, err := e.Info(); err == nil && fi.Mode().Perm()&0077 != 0 {
						widePaths = append(widePaths, filepath.Join(credsDir, e.Name()))
					}
				}
			}
		}
		if fi, err := os.Stat(cfgPath); err == nil && fi.Mode().Perm()&0077 != 0 {
			widePaths = append(widePaths, cfgPath)
		}
		if len(widePaths) > 0 {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_creds_perm",
				Title:   "凭据与配置权限",
				Status:  StatusWarn,
				Message: fmt.Sprintf("存在过宽权限 (%s)，建议执行 chmod 700/600 收紧保护凭据与 Webhook 密钥", strings.Join(widePaths, ", ")),
			})
			markWarn()
			fmt.Fprintf(&buf, "  - 凭据配置权限: ⚠️ 权限过宽 (%s)，建议收紧为 0700/0600\n", strings.Join(widePaths, ", "))
		} else if _, err := os.Stat(credsDir); err != nil {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_creds_perm",
				Title:   "凭据与配置权限",
				Status:  StatusInfo,
				Message: "凭据目录尚未初始化",
			})
			fmt.Fprintf(&buf, "  - 凭据配置权限: ℹ️ 尚未初始化 (%s)\n", credsDir)
		} else {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_creds_perm",
				Title:   "凭据与配置权限",
				Status:  StatusOk,
				Message: "仅当前用户可读写 (0700 / 0600)",
			})
			fmt.Fprintf(&buf, "  - 凭据配置权限: ✓ 权限严格 (0700 / 0600)\n")
		}
	}

	// 4. Local Source Plugins & Sandbox Isolation
	if len(manifests) == 0 {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_plugin_sandbox",
			Title:   "插件沙箱隔离",
			Status:  StatusInfo,
			Message: "未安装本地数据源插件",
		})
		fmt.Fprintf(&buf, "  - 插件沙箱隔离: ℹ️ 未安装可选插件\n")
	} else {
		customUICount := 0
		for _, mf := range manifests {
			if mf.Descriptor().HasUI {
				customUICount++
			}
		}
		var msg string
		if customUICount > 0 {
			msg = fmt.Sprintf("已加载 %d 个本地插件（其中 %d 个定制 ui.html 在 sandbox=\"allow-scripts\" + connect-src 'none' 隔离运行）", len(manifests), customUICount)
		} else {
			msg = fmt.Sprintf("已加载 %d 个本地插件（纯 JSON 只读透传，不离开本机）", len(manifests))
		}
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_plugin_sandbox",
			Title:   "插件沙箱隔离",
			Status:  StatusOk,
			Message: msg,
		})
		fmt.Fprintf(&buf, "  - 插件沙箱隔离: ✓ %s\n", msg)
	}

	// 5. Tunnel Exposure Notice
	statePath := filepath.Join(paths.RunDir(home), "up-state.json")
	if raw, err := os.ReadFile(statePath); err == nil {
		var st struct {
			TunnelMode string `json:"tunnelMode"`
			MobileURL  string `json:"mobileUrl"`
		}
		if json.Unmarshal(raw, &st) == nil {
			tm := strings.ToLower(strings.TrimSpace(st.TunnelMode))
			mob := strings.TrimSpace(st.MobileURL)
			switch {
			case tm == "tailscale" || strings.Contains(strings.ToLower(mob), ".ts.net"):
				cat.Items = append(cat.Items, CheckItem{
					Key:     "sec_tunnel_exposure",
					Title:   "隧道与配对审计",
					Status:  StatusOk,
					Message: "Tailscale 私有网络 HTTPS 保护中（可用 airhelm pair list 审计绑定设备）",
					Action:  "airhelm pair list",
				})
				fmt.Fprintf(&buf, "  - 隧道暴露审计: ✓ Tailscale 私有 HTTPS 保护中\n")
			case tm == "cloudflared" || (strings.HasPrefix(strings.ToLower(mob), "https://") && !isLoopbackRelay(mob)):
				cat.Items = append(cat.Items, CheckItem{
					Key:     "sec_tunnel_exposure",
					Title:   "隧道与配对审计",
					Status:  StatusInfo,
					Message: "公网隧道运行中，请确认仅授权本人手机；可用 `airhelm pair list / revoke` 管理会话",
					Action:  "airhelm pair list",
				})
				fmt.Fprintf(&buf, "  - 隧道暴露审计: ℹ️ 公网隧道运行中（可用 `airhelm pair list` 审计已配对终端）\n")
			default:
				cat.Items = append(cat.Items, CheckItem{
					Key:     "sec_tunnel_exposure",
					Title:   "隧道与配对审计",
					Status:  StatusOk,
					Message: "无公网隧道暴露",
				})
				fmt.Fprintf(&buf, "  - 隧道暴露审计: ✓ 无公网隧道暴露\n")
			}
		}
	} else {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_tunnel_exposure",
			Title:   "隧道与配对审计",
			Status:  StatusOk,
			Message: "无公网隧道暴露",
		})
		fmt.Fprintf(&buf, "  - 隧道暴露审计: ✓ 无公网隧道暴露\n")
	}

	return cat, buf.String(), hasWarn
}
