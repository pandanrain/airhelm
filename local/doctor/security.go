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

func buildSecurityCategory(cfg doctorConfigSummary, relayURL string) (CheckCategory, string, bool) {
	return buildSecurityCategoryWithPlugins(cfg, relayURL, plugins.NewManager("").DiscoverManifests(), ResolveDoctorLang(""))
}

func buildSecurityCategoryWithPlugins(cfg doctorConfigSummary, relayURL string, manifests []plugins.Manifest, lang string) (CheckCategory, string, bool) {
	lang = ResolveDoctorLang(lang)
	L := func(zh, en string) string { return docL(lang, zh, en) }
	httpsScheme := "https" + "://"

	cat := CheckCategory{
		Key:    "security_posture",
		Title:  L("安全边界与暴露自检", "Security & Exposure Check"),
		Icon:   "🛡️",
		Status: StatusOk,
		Items:  make([]CheckItem, 0, 5),
	}
	var buf strings.Builder
	hasWarn := false
	fmt.Fprintf(&buf, "\n🛡️ [4/4] %s:\n", cat.Title)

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
			Title:   L("写操作审批门控", "Write Approval Gate"),
			Status:  StatusOk,
			Message: L("默认开启审批门控 (approval_mode: ask)", "Approval gate enabled by default (approval_mode: ask)"),
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("写操作门控", "Approval Gate"), L("默认开启审批 (approval_mode: ask)", "Enabled by default (approval_mode: ask)"))
	case "read-only", "readonly", "plan":
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_approval_gate",
			Title:   L("写操作审批门控", "Write Approval Gate"),
			Status:  StatusOk,
			Message: L("默认全局只读模式 (approval_mode: read-only)", "Global read-only mode by default (approval_mode: read-only)"),
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("写操作门控", "Approval Gate"), L("默认只读模式 (approval_mode: read-only)", "Read-only by default (approval_mode: read-only)"))
	default:
		label := L("未显式配置（默认回退 auto）", "not explicitly configured (defaults to auto)")
		if mode != "" {
			label = "approval_mode: " + mode
		}
		cat.Items = append(cat.Items, CheckItem{
			Key:    "sec_approval_gate",
			Title:  L("写操作审批门控", "Write Approval Gate"),
			Status: StatusWarn,
			Message: fmt.Sprintf(
				L("当前为 %s，写操作与命令将免确认执行；建议开启 ask", "Currently %s; file writes and commands run without confirmation. Recommended: ask"),
				label,
			),
			Action: "airhelm init --mode ask",
		})
		markWarn()
		fmt.Fprintf(&buf, "  - %s: ⚠️ %s (%s)\n", L("写操作门控", "Approval Gate"), label, L("建议执行 `airhelm init --mode ask`", "run `airhelm init --mode ask`"))
	}

	// 2. Relay TLS & StrictTLS
	if relayURL == "" {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_relay_tls",
			Title:   L("中继传输加密", "Relay Transport TLS"),
			Status:  StatusInfo,
			Message: L("尚未配置远端中继地址", "No remote relay URL configured"),
		})
		fmt.Fprintf(&buf, "  - %s: ℹ️ %s\n", L("中继传输加密", "Relay TLS"), L("未配置远端中继", "No remote relay configured"))
	} else if isLoopbackRelay(relayURL) {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_relay_tls",
			Title:   L("中继传输加密", "Relay Transport TLS"),
			Status:  StatusOk,
			Message: L("仅连接本机回环地址，无明文外网暴露", "Local loopback only; no plaintext external exposure"),
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s (%s)\n", L("中继传输加密", "Relay TLS"), L("仅回环地址", "Loopback only"), relayURL)
	} else if strings.HasPrefix(strings.ToLower(relayURL), httpsScheme) {
		if cfg.RemoteControl.InsecureSkipVerify && !cfg.RemoteControl.StrictTLS {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_relay_tls",
				Title:   L("中继传输加密", "Relay Transport TLS"),
				Status:  StatusWarn,
				Message: L("已配置 insecure_skip_verify: true 跳过 TLS 证书校验；公网中继请移除或改用 tls_ca_file", "insecure_skip_verify: true skips TLS verification; remove it or use tls_ca_file for public relays"),
			})
			markWarn()
			fmt.Fprintf(&buf, "  - %s: ⚠️ %s\n", L("中继传输加密", "Relay TLS"), L("已跳过 TLS 证书校验 (insecure_skip_verify: true)", "TLS verification skipped (insecure_skip_verify: true)"))
		} else {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_relay_tls",
				Title:   L("中继传输加密", "Relay Transport TLS"),
				Status:  StatusOk,
				Message: L("HTTPS + TLS 证书校验已默认开启", "HTTPS with TLS certificate verification enabled"),
			})
			fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("中继传输加密", "Relay TLS"), L("HTTPS + TLS 证书校验已默认开启", "HTTPS + TLS verification enabled"))
		}
	} else {
		cat.Items = append(cat.Items, CheckItem{
			Key:    "sec_relay_tls",
			Title:  L("中继传输加密", "Relay Transport TLS"),
			Status: StatusWarn,
			Message: fmt.Sprintf(
				L("非回环中继 (%s) 使用明文 HTTP，建议改用 %s 或 Tailscale / Cloudflared", "Non-loopback relay (%s) uses plaintext HTTP; switch to %s or Tailscale / Cloudflared"),
				relayURL, httpsScheme,
			),
		})
		markWarn()
		fmt.Fprintf(&buf, "  - %s: ⚠️ %s (%s)\n", L("中继传输加密", "Relay TLS"), L("非回环地址使用明文 HTTP", "Plaintext HTTP on non-loopback relay"), relayURL)
	}

	// 3. Credentials Directory & Config File Permissions
	credsDir := creds.Dir()
	cfgPath := paths.ConfigPath()
	if runtime.GOOS == "windows" {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_creds_perm",
			Title:   L("凭据与配置权限", "Credentials & Config Permissions"),
			Status:  StatusOk,
			Message: credsDir,
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("凭据配置权限", "Creds Perms"), credsDir)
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
				Key:    "sec_creds_perm",
				Title:  L("凭据与配置权限", "Credentials & Config Permissions"),
				Status: StatusWarn,
				Message: fmt.Sprintf(
					L("存在过宽权限 (%s)，建议执行 chmod 700/600 收紧保护凭据与 Webhook 密钥", "Overly broad permissions (%s); tighten with chmod 700/600 to protect credentials and webhook secrets"),
					strings.Join(widePaths, ", "),
				),
			})
			markWarn()
			fmt.Fprintf(&buf, "  - %s: ⚠️ %s (%s)\n", L("凭据配置权限", "Creds Perms"), L("权限过宽，建议收紧为 0700/0600", "Too open; tighten to 0700/0600"), strings.Join(widePaths, ", "))
		} else if _, err := os.Stat(credsDir); err != nil {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_creds_perm",
				Title:   L("凭据与配置权限", "Credentials & Config Permissions"),
				Status:  StatusInfo,
				Message: L("凭据目录尚未初始化", "Credentials directory not initialized yet"),
			})
			fmt.Fprintf(&buf, "  - %s: ℹ️ %s (%s)\n", L("凭据配置权限", "Creds Perms"), L("尚未初始化", "Not initialized"), credsDir)
		} else {
			cat.Items = append(cat.Items, CheckItem{
				Key:     "sec_creds_perm",
				Title:   L("凭据与配置权限", "Credentials & Config Permissions"),
				Status:  StatusOk,
				Message: L("仅当前用户可读写 (0700 / 0600)", "Current user only (0700 / 0600)"),
			})
			fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("凭据配置权限", "Creds Perms"), L("权限严格 (0700 / 0600)", "Restricted (0700 / 0600)"))
		}
	}

	// 4. Local Source Plugins & Sandbox Isolation
	if len(manifests) == 0 {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_plugin_sandbox",
			Title:   L("插件沙箱隔离", "Plugin Sandbox Isolation"),
			Status:  StatusInfo,
			Message: L("未安装本地数据源插件", "No local source plugins installed"),
		})
		fmt.Fprintf(&buf, "  - %s: ℹ️ %s\n", L("插件沙箱隔离", "Plugin Sandbox"), L("未安装可选插件", "No optional plugins installed"))
	} else {
		customUICount := 0
		for _, mf := range manifests {
			if mf.Descriptor().HasUI {
				customUICount++
			}
		}
		var msg string
		if customUICount > 0 {
			msg = fmt.Sprintf(
				L("已加载 %d 个本地插件（其中 %d 个定制 ui.html 在 sandbox=\"allow-scripts\" + connect-src 'none' 隔离运行）", "%d local plugins loaded (%d custom ui.html isolated in sandbox=\"allow-scripts\" + connect-src 'none')"),
				len(manifests), customUICount,
			)
		} else {
			msg = fmt.Sprintf(
				L("已加载 %d 个本地插件（纯 JSON 只读透传，不离开本机）", "%d local plugins loaded (read-only JSON pass-through, stays local)"),
				len(manifests),
			)
		}
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_plugin_sandbox",
			Title:   L("插件沙箱隔离", "Plugin Sandbox Isolation"),
			Status:  StatusOk,
			Message: msg,
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("插件沙箱隔离", "Plugin Sandbox"), msg)
	}

	// 5. Tunnel Exposure Notice
	statePath := filepath.Join(paths.RunDir(), "up-state.json")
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
					Title:   L("隧道与配对审计", "Tunnel & Pairing Audit"),
					Status:  StatusOk,
					Message: L("Tailscale 私有网络 HTTPS 保护中（可用 airhelm pair list 审计绑定设备）", "Protected by private Tailscale HTTPS (run `airhelm pair list` to audit paired devices)"),
					Action:  "airhelm pair list",
				})
				fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("隧道暴露审计", "Tunnel Audit"), L("Tailscale 私有 HTTPS 保护中", "Protected by private Tailscale HTTPS"))
			case tm == "cloudflared" || (strings.HasPrefix(strings.ToLower(mob), httpsScheme) && !isLoopbackRelay(mob)):
				cat.Items = append(cat.Items, CheckItem{
					Key:     "sec_tunnel_exposure",
					Title:   L("隧道与配对审计", "Tunnel & Pairing Audit"),
					Status:  StatusInfo,
					Message: L("公网隧道运行中，请确认仅授权本人手机；可用 `airhelm pair list / revoke` 管理会话", "Public tunnel active; ensure only your devices are paired (`airhelm pair list / revoke`)"),
					Action:  "airhelm pair list",
				})
				fmt.Fprintf(&buf, "  - %s: ℹ️ %s\n", L("隧道暴露审计", "Tunnel Audit"), L("公网隧道运行中（可用 `airhelm pair list` 审计已配对终端）", "Public tunnel active (run `airhelm pair list` to audit sessions)"))
			default:
				cat.Items = append(cat.Items, CheckItem{
					Key:     "sec_tunnel_exposure",
					Title:   L("隧道与配对审计", "Tunnel & Pairing Audit"),
					Status:  StatusOk,
					Message: L("无公网隧道暴露", "No public tunnel exposure"),
				})
				fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("隧道暴露审计", "Tunnel Audit"), L("无公网隧道暴露", "No public tunnel exposure"))
			}
		}
	} else {
		cat.Items = append(cat.Items, CheckItem{
			Key:     "sec_tunnel_exposure",
			Title:   L("隧道与配对审计", "Tunnel & Pairing Audit"),
			Status:  StatusOk,
			Message: L("无公网隧道暴露", "No public tunnel exposure"),
		})
		fmt.Fprintf(&buf, "  - %s: ✓ %s\n", L("隧道暴露审计", "Tunnel Audit"), L("无公网隧道暴露", "No public tunnel exposure"))
	}

	return cat, buf.String(), hasWarn
}
