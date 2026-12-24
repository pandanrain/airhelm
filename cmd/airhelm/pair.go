package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/proto"

	qrcode "github.com/skip2/go-qrcode"
)

func resolveAgentServerURL() string {
	if cfg, err := config.LoadConfig(); err == nil && cfg != nil && strings.TrimSpace(cfg.RemoteControl.ServerURL) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/")
	}
	if envURL := strings.TrimSpace(os.Getenv("AIRHELM_SERVER_URL")); envURL != "" {
		return strings.TrimRight(envURL, "/")
	}
	return ""
}

func renderTerminalQR(content string) string {
	qr, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		return ""
	}
	qr.DisableBorder = true
	bm := qr.Bitmap()
	n := len(bm)
	if n == 0 {
		return ""
	}

	// Add a crisp 1-module quiet zone around the QR matrix (compact and scannable on both light & dark terminals).
	const border = 1
	total := n + border*2
	isDark := func(y, x int) bool {
		my, mx := y-border, x-border
		if my < 0 || mx < 0 || my >= n || mx >= n {
			return false
		}
		return bm[my][mx]
	}

	useColor := strings.TrimSpace(os.Getenv("NO_COLOR")) == ""
	var sb strings.Builder
	for y := 0; y < total; y += 2 {
		sb.WriteString("  ")
		if useColor {
			// Black foreground on bright-white background: looks crisp on both Light and Dark terminal themes.
			sb.WriteString("\x1b[30;107m")
		}
		for x := 0; x < total; x++ {
			top := isDark(y, x)
			bot := false
			if y+1 < total {
				bot = isDark(y+1, x)
			}
			switch {
			case top && bot:
				sb.WriteRune('█')
			case top && !bot:
				sb.WriteRune('▀')
			case !top && bot:
				sb.WriteRune('▄')
			default:
				sb.WriteRune(' ')
			}
		}
		if useColor {
			sb.WriteString("\x1b[0m")
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func normalizeOrigin(rawURL string) (string, string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", "", false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", "", false
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme, net.JoinHostPort(host, port), true
	}
	return scheme, host, true
}

func sameOriginURL(a, b string) bool {
	sa, ha, okA := normalizeOrigin(a)
	sb, hb, okB := normalizeOrigin(b)
	return okA && okB && sa == sb && ha == hb
}

func isLoopbackHost(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func trustedRelayOrigins() []string {
	origins := []string{creds.LoadServerURL()}
	if cfg, err := config.LoadConfig(); err == nil && cfg != nil && strings.TrimSpace(cfg.RemoteControl.ServerURL) != "" {
		origins = append(origins, cfg.RemoteControl.ServerURL)
	}
	return origins
}

func isTrustedRelayTarget(rawURL string, trustedOrigins []string) bool {
	for _, origin := range trustedOrigins {
		if sameOriginURL(rawURL, origin) {
			return true
		}
	}
	return false
}

func doDeviceRequest(method, rawURL, deviceID, secret string, body any) (int, []byte, error) {
	return doDeviceRequestWithTrustedOrigins(method, rawURL, trustedRelayOrigins(), deviceID, secret, body)
}

func doDeviceRequestWithTrustedOrigins(method, rawURL string, trustedOrigins []string, deviceID, secret string, body any) (int, []byte, error) {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Agent-Device-ID", deviceID)
	req.Header.Set("Authorization", "Bearer "+secret)
	if isTrustedRelayTarget(rawURL, trustedOrigins) {
		if relaySession := strings.TrimSpace(creds.LoadRelayToken()); relaySession != "" {
			req.Header.Set("X-Airhelm-Session", relaySession)
		}
		if bootstrap := strings.TrimSpace(os.Getenv("AGENT_BOOTSTRAP_SECRET")); bootstrap != "" {
			req.Header.Set("X-Agent-Bootstrap-Token", bootstrap)
		}
	}
	if enrollTok := strings.TrimSpace(os.Getenv("AIRHELM_ENROLL_TOKEN")); enrollTok != "" {
		req.Header.Set("X-Agent-Enroll-Token", enrollTok)
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if !sameOriginURL(nextReq.URL.String(), rawURL) {
				nextReq.Header.Del("Authorization")
				nextReq.Header.Del("X-Airhelm-Session")
				nextReq.Header.Del("X-Agent-Bootstrap-Token")
				nextReq.Header.Del("X-Agent-Enroll-Token")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return resp.StatusCode, data, err
}

var (
	doDeviceRequestFunc       = doDeviceRequest
	fetchServerEnrollModeFunc = fetchServerEnrollMode
	promptEnrollTokenFunc     = promptEnrollTokenInteractive
)

func isInteractiveStdin() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func fetchServerEnrollMode(serverURL string) string {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		return ""
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/api/agent/session")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var out struct {
		Data struct {
			EnrollMode string `json:"enrollMode"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ToLower(out.Data.EnrollMode))
}

func promptEnrollTokenInteractive(out io.Writer, serverURL string, attempt int) (string, bool) {
	if !isInteractiveStdin() {
		return "", false
	}
	if out == nil {
		out = os.Stderr
	}
	if attempt == 1 {
		fmt.Fprintf(out, "\n🔐 服务器 %s 开启了邀请制准入（invite），首次接入需输入管理员签发的一次性 Enroll Token。\n", serverURL)
		fmt.Fprintln(out, "   （可联系管理员在服务端执行 airhelm-server invite，或在 Pro 版 /admin 页面生成；留空直接回车可取消）")
	} else {
		fmt.Fprintln(out, "⚠️  Enroll Token 无效或已过期，请重新输入（留空直接回车取消）：")
	}
	fmt.Fprint(out, "👉 请输入 Enroll Token: ")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(strings.TrimSpace(line)) == 0 {
		return "", false
	}
	tok := strings.TrimSpace(line)
	if tok == "" {
		return "", false
	}
	return tok, true
}

func requestPairStartWithEnrollPrompt(out io.Writer, serverURL string, dc *creds.DeviceCreds, req proto.PairStartRequest) (int, []byte, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(serverURL), "/") + "/api/agent/pair/start"
	code, data, err := doDeviceRequestFunc(http.MethodPost, endpoint, dc.DeviceID, dc.DeviceSecret, req)
	if err != nil {
		return code, data, err
	}
	if code == http.StatusOK {
		_ = os.Unsetenv("AIRHELM_ENROLL_TOKEN")
		return code, data, nil
	}
	if code != http.StatusUnauthorized && code != http.StatusForbidden {
		return code, data, nil
	}
	bodyLower := strings.ToLower(string(data))
	isInvite := fetchServerEnrollModeFunc(serverURL) == "invite" ||
		strings.Contains(bodyLower, "invite") ||
		strings.Contains(bodyLower, "enroll") ||
		strings.Contains(string(data), "准入")
	if !isInvite {
		return code, data, nil
	}
	for attempt := 1; attempt <= 2; attempt++ {
		tok, ok := promptEnrollTokenFunc(out, serverURL, attempt)
		if !ok || strings.TrimSpace(tok) == "" {
			break
		}
		_ = os.Setenv("AIRHELM_ENROLL_TOKEN", strings.TrimSpace(tok))
		code, data, err = doDeviceRequestFunc(http.MethodPost, endpoint, dc.DeviceID, dc.DeviceSecret, req)
		if err != nil {
			return code, data, err
		}
		if code == http.StatusOK {
			_ = os.Unsetenv("AIRHELM_ENROLL_TOKEN")
			return code, data, nil
		}
		if code != http.StatusUnauthorized && code != http.StatusForbidden {
			return code, data, nil
		}
	}
	return code, data, nil
}

func printPairUsage() {
	fmt.Print(`📱 airhelm pair - 手机端扫码关联绑定

用法:
  airhelm pair [--server <url>] [--enroll-token <tok>]                    生成全量控制权(owner)配对二维码与短码
  airhelm pair --share [--repos r1,r2] [--engines e1,e2] [--mode read-only|ask|auto] [--ttl 2h]
                                                                          生成受限分享(share)配对二维码与短码
  airhelm pair list                                                       查看当前已绑定的控制端会话及权限
  airhelm pair revoke [id]                                                解除全部或指定的控制端会话绑定

选项:
  --server, --url <url>            指定并保存独立 agent-server 中继地址到设备凭据
  --allow-insecure-http            允许非本机纯 IP/HTTP 地址（明文传输，扫码/PWA/推送将被浏览器禁用）
  --enroll-token <token>           首次向开启准入限制的公共 Server 注册时使用的一次性准入码
  --share, -share                  以受限分享身份配对（禁止删任务、远程升级、数据源插件、拉入群聊及服务器管理）
  --repos <r1,r2>                  [配合 --share] 限定允许访问的项目/仓库，留空表示不限
  --engines <e1,e2>                [配合 --share] 限定允许使用的引擎，留空表示不限
  --mode <read-only|ask|auto>      [配合 --share] 最高执行权限：read-only(默认只读)、ask(写入需确认) 或 auto(授权项目内自动执行)
  --ttl <duration>                 [配合 --share] 授权有效期（如 30m、4h、7d），留空表示长期有效
  --json                           以 JSON 格式输出配对链接与短码后立即返回（适合桌面端/脚本集成）
`)
}

type pairCLIOptions struct {
	ServerOverride      string
	EnrollTokenOverride string
	AllowInsecureHTTP   bool
	ShareMode           bool
	ShareGrant          *proto.DeviceGrant
	JSONOutput          bool
	ShowHelp            bool
	Rest                []string
}

func splitCommaList(raw string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		clean := strings.TrimSpace(part)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

func parseFlexibleDuration(raw string) (time.Duration, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return 0, fmt.Errorf("时长不能为空")
	}
	if strings.HasSuffix(clean, "d") && !strings.ContainsAny(clean[:len(clean)-1], "hms") {
		daysStr := strings.TrimSuffix(clean, "d")
		days, err := strconv.ParseFloat(daysStr, 64)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("无效时长 %q（示例：30m、4h、7d）", raw)
		}
		return time.Duration(days * float64(24*time.Hour)), nil
	}
	d, err := time.ParseDuration(clean)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("无效时长 %q（示例：30m、4h、7d）", raw)
	}
	return d, nil
}

func parsePairArgs(args []string, now time.Time) (*pairCLIOptions, error) {
	opts := &pairCLIOptions{
		Rest: make([]string, 0, len(args)),
	}
	var (
		reposRaw   string
		enginesRaw string
		modeRaw    string
		ttlRaw     string
		hasScope   bool
	)

	consumeVal := func(flag string, idx *int) (string, error) {
		if *idx+1 >= len(args) {
			return "", fmt.Errorf("%s 缺少参数值", flag)
		}
		*idx++
		return strings.TrimSpace(args[*idx]), nil
	}

	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "-h" || arg == "--help" || arg == "help":
			opts.ShowHelp = true
		case arg == "--json" || arg == "-json":
			opts.JSONOutput = true
		case arg == "--server" || arg == "--url" || arg == "-server" || arg == "-url":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			opts.ServerOverride = v
		case strings.HasPrefix(arg, "--server="):
			opts.ServerOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--server="))
		case strings.HasPrefix(arg, "--url="):
			opts.ServerOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--url="))
		case arg == "--enroll-token" || arg == "-enroll-token":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			opts.EnrollTokenOverride = v
		case strings.HasPrefix(arg, "--enroll-token="):
			opts.EnrollTokenOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--enroll-token="))
		case arg == "--allow-insecure-http" || arg == "-allow-insecure-http":
			opts.AllowInsecureHTTP = true
		case arg == "--share" || arg == "-share":
			opts.ShareMode = true
		case arg == "--repos" || arg == "-repos":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			reposRaw = v
			hasScope = true
		case strings.HasPrefix(arg, "--repos="):
			reposRaw = strings.TrimSpace(strings.TrimPrefix(arg, "--repos="))
			hasScope = true
		case strings.HasPrefix(arg, "-repos="):
			reposRaw = strings.TrimSpace(strings.TrimPrefix(arg, "-repos="))
			hasScope = true
		case arg == "--engines" || arg == "-engines":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			enginesRaw = v
			hasScope = true
		case strings.HasPrefix(arg, "--engines="):
			enginesRaw = strings.TrimSpace(strings.TrimPrefix(arg, "--engines="))
			hasScope = true
		case strings.HasPrefix(arg, "-engines="):
			enginesRaw = strings.TrimSpace(strings.TrimPrefix(arg, "-engines="))
			hasScope = true
		case arg == "--mode" || arg == "-mode":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			modeRaw = v
			hasScope = true
		case strings.HasPrefix(arg, "--mode="):
			modeRaw = strings.TrimSpace(strings.TrimPrefix(arg, "--mode="))
			hasScope = true
		case strings.HasPrefix(arg, "-mode="):
			modeRaw = strings.TrimSpace(strings.TrimPrefix(arg, "-mode="))
			hasScope = true
		case arg == "--ttl" || arg == "-ttl":
			v, err := consumeVal(arg, &i)
			if err != nil {
				return nil, err
			}
			ttlRaw = v
			hasScope = true
		case strings.HasPrefix(arg, "--ttl="):
			ttlRaw = strings.TrimSpace(strings.TrimPrefix(arg, "--ttl="))
			hasScope = true
		case strings.HasPrefix(arg, "-ttl="):
			ttlRaw = strings.TrimSpace(strings.TrimPrefix(arg, "-ttl="))
			hasScope = true
		default:
			opts.Rest = append(opts.Rest, args[i])
		}
	}

	if hasScope && !opts.ShareMode {
		return nil, fmt.Errorf("--repos / --engines / --mode / --ttl 需配合 --share 使用")
	}
	if opts.ShareMode {
		ceiling := "read-only"
		if modeRaw != "" {
			switch strings.ToLower(strings.TrimSpace(modeRaw)) {
			case "read-only":
				ceiling = "read-only"
			case "ask":
				ceiling = "ask"
			case "auto":
				ceiling = "auto"
			default:
				return nil, fmt.Errorf("不支持的 --mode 值 %q，仅支持 read-only、ask 或 auto", modeRaw)
			}
		}
		var expiresAt int64
		if ttlRaw != "" {
			d, err := parseFlexibleDuration(ttlRaw)
			if err != nil {
				return nil, err
			}
			expiresAt = now.Add(d).Unix()
		}
		opts.ShareGrant = &proto.DeviceGrant{
			Role:            "share",
			AllowedRepos:    splitCommaList(reposRaw),
			AllowedEngines:  splitCommaList(enginesRaw),
			ApprovalCeiling: ceiling,
			ExpiresAt:       expiresAt,
		}
	}
	return opts, nil
}

func formatShareGrantSummary(g *proto.DeviceGrant) string {
	if g == nil || g.Role != "share" {
		return "owner (全量权限)"
	}
	repos := "不限项目"
	if len(g.AllowedRepos) > 0 {
		repos = strings.Join(g.AllowedRepos, ", ")
	}
	engines := "不限引擎"
	if len(g.AllowedEngines) > 0 {
		engines = strings.Join(g.AllowedEngines, ", ")
	}
	ceiling := g.ApprovalCeiling
	if ceiling == "" {
		ceiling = "read-only"
	}
	ttlText := "长期有效"
	if g.ExpiresAt > 0 {
		ttlText = "截止 " + time.Unix(g.ExpiresAt, 0).Format("2006-01-02 15:04")
	}
	return fmt.Sprintf("share | 审批上限: %s | 项目: %s | 引擎: %s | 有效期: %s", ceiling, repos, engines, ttlText)
}

func handleAgentPair(args []string) error {
	hostname, _ := os.Hostname()
	opts, err := parsePairArgs(args, time.Now())
	if err != nil {
		return err
	}
	if opts.ShowHelp && len(opts.Rest) == 0 {
		printPairUsage()
		return nil
	}
	serverOverride := opts.ServerOverride
	enrollTokenOverride := opts.EnrollTokenOverride
	rest := opts.Rest
	if enrollTokenOverride != "" {
		_ = os.Setenv("AIRHELM_ENROLL_TOKEN", enrollTokenOverride)
	}

	serverURL := resolveAgentServerURL()
	if serverOverride != "" {
		u, err := url.Parse(serverOverride)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("无效的服务端地址 %q，请提供完整 http(s):// URL", serverOverride)
		}
		if u.Scheme != "https" && !isLoopbackHost(serverOverride) {
			cfgAllow := false
			if cfg, cErr := config.LoadConfig(); cErr == nil && cfg != nil {
				cfgAllow = cfg.RemoteControl.AllowInsecureHTTP
			}
			if !opts.AllowInsecureHTTP && !cfgAllow {
				return fmt.Errorf("出于安全限制，自定义 --server 地址默认必须使用 https://（纯 IP 或内网 HTTP 请显式添加 --allow-insecure-http）")
			}
			fmt.Fprintln(os.Stderr, "⚠️  当前使用明文 HTTP 连接远程服务端：凭据与代码片段未加密传输，且手机浏览器将禁用扫码、PWA 安装与 Web Push 推送。")
		}
		serverURL = strings.TrimRight(serverOverride, "/")
		if existingDC, lErr := creds.LoadDeviceCreds(); lErr == nil && existingDC != nil &&
			strings.TrimSpace(existingDC.ServerURL) != "" &&
			!sameOriginURL(existingDC.ServerURL, serverURL) &&
			!isTrustedRelayTarget(serverURL, trustedRelayOrigins()) {
			return fmt.Errorf("拒绝将已绑定的设备凭据跨源发送到未受信任地址 %s（当前绑定服务端为 %s）；如需更换服务端，请先解除原绑定或清理 agent-device.json", serverURL, existingDC.ServerURL)
		}
	}
	if strings.TrimSpace(serverURL) == "" {
		return fmt.Errorf("未配置 Airhelm 中继地址，请通过 `--server https://your-airhelm-server` 指定，或设置 `AIRHELM_SERVER_URL`")
	}

	dc, err := creds.EnsureDeviceCreds(serverURL, hostname)
	if err != nil {
		return fmt.Errorf("初始化设备凭据失败: %w", err)
	}
	if serverOverride != "" {
		if dc.ServerURL != serverURL {
			dc.ServerURL = serverURL
			if err := creds.SaveDeviceCreds(dc); err != nil {
				return fmt.Errorf("保存设备绑定源失败: %w", err)
			}
		}
		if cfg, cErr := config.LoadConfig(); cErr == nil && cfg != nil && strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/") != serverURL {
			cfg.RemoteControl.ServerURL = serverURL
			_ = config.SaveConfig(cfg)
		}
	}

	if len(rest) > 0 {
		switch rest[0] {
		case "list", "ls":
			return handlePairList(serverURL, dc)
		case "revoke", "unbind":
			return handlePairRevoke(serverURL, dc, rest[1:])
		default:
			printPairUsage()
			return fmt.Errorf("未知子命令: %s", rest[0])
		}
	}

	code, data, err := requestPairStartWithEnrollPrompt(
		os.Stdout,
		serverURL,
		dc,
		proto.PairStartRequest{
			DeviceID:   dc.DeviceID,
			Hostname:   dc.Hostname,
			ShareGrant: opts.ShareGrant,
		},
	)
	if err != nil {
		return fmt.Errorf("请求配对码失败: %w", err)
	}
	if code != http.StatusOK {
		return fmt.Errorf("服务端返回 HTTP %d: %s", code, strings.TrimSpace(string(data)))
	}

	var startResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	if err := json.Unmarshal(data, &startResp); err != nil || startResp.Data.Code == "" {
		return fmt.Errorf("解析配对响应失败: %s", string(data))
	}

	displayURL := serverURL
	if serverOverride == "" && isLoopbackHost(serverURL) {
		if upState := loadUpRuntimeState(); upState != nil && strings.TrimSpace(upState.MobileURL) != "" {
			displayURL = strings.TrimRight(strings.TrimSpace(upState.MobileURL), "/")
		}
	}
	pairURL := fmt.Sprintf("%s/?pair=%s", displayURL, url.QueryEscape(startResp.Data.Code))
	if opts.JSONOutput {
		payload := struct {
			PairURL    string `json:"pairUrl"`
			ShortCode  string `json:"shortCode"`
			Code       string `json:"code"`
			ExpiresSec int    `json:"expiresSec"`
			ExpiresAt  int64  `json:"expiresAt"`
			Hostname   string `json:"hostname"`
			DeviceID   string `json:"deviceId"`
			ServerURL  string `json:"serverUrl"`
		}{
			PairURL:    pairURL,
			ShortCode:  startResp.Data.ShortCode,
			Code:       startResp.Data.Code,
			ExpiresSec: startResp.Data.ExpiresSec,
			ExpiresAt:  startResp.Data.ExpiresAt,
			Hostname:   dc.Hostname,
			DeviceID:   dc.DeviceID,
			ServerURL:  displayURL,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		return enc.Encode(payload)
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	if opts.ShareGrant != nil {
		fmt.Printf("🔐 即将生成【受限分享】配对码: %s (%s)\n", dc.Hostname, dc.DeviceID)
		fmt.Printf("   %s\n", formatShareGrantSummary(opts.ShareGrant))
	} else {
		fmt.Printf("📱 请用手机系统相机扫码绑定设备: %s (%s)\n", dc.Hostname, dc.DeviceID)
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	if qrStr := renderTerminalQR(pairURL); qrStr != "" {
		fmt.Print(qrStr)
	}
	fmt.Printf("\n🔗 绑定链接: %s\n", pairURL)
	fmt.Printf("🔑 短配对码: %s  (有效期 %d 秒)\n", startResp.Data.ShortCode, startResp.Data.ExpiresSec)
	fmt.Println("💡 提示: 也可在手机浏览器打开控制台后直接输入上方 8 位短配对码。")
	fmt.Print("\n⏳ 正在等待手机端确认绑定...")

	deadline := time.Unix(startResp.Data.ExpiresAt, 0)
	for time.Now().Before(deadline) {
		time.Sleep(1200 * time.Millisecond)
		stCode, stData, stErr := doDeviceRequest(
			http.MethodGet,
			fmt.Sprintf("%s/api/agent/pair/status?code=%s", serverURL, url.QueryEscape(startResp.Data.Code)),
			dc.DeviceID,
			dc.DeviceSecret,
			nil,
		)
		if stErr != nil || stCode != http.StatusOK {
			continue
		}
		var stOut struct {
			Data proto.PairStatusResponse `json:"data"`
		}
		if json.Unmarshal(stData, &stOut) != nil {
			continue
		}
		if stOut.Data.Confirmed {
			fmt.Println(" ✓")
			fmt.Printf("🎉 手机端已成功绑定到本机！当前共 %d 个已绑定手机会话。\n", stOut.Data.BoundCount)
			return nil
		}
		if stOut.Data.Expired {
			break
		}
	}
	fmt.Println(" ⌛")
	return fmt.Errorf("配对码已超时，请重新执行 `airhelm pair`")
}

func handlePairList(serverURL string, dc *creds.DeviceCreds) error {
	code, data, err := doDeviceRequest(http.MethodGet, serverURL+"/api/agent/pair/list", dc.DeviceID, dc.DeviceSecret, nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", code, strings.TrimSpace(string(data)))
	}
	var out struct {
		Data struct {
			DeviceID string                       `json:"deviceId"`
			Sessions []proto.PairedSessionSummary `json:"sessions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	fmt.Printf("📱 设备 %s 当前已绑定的手机控制端 (%d):\n", dc.DeviceID, len(out.Data.Sessions))
	if len(out.Data.Sessions) == 0 {
		fmt.Println("  (暂无已绑定的手机会话，执行 `airhelm pair` 即可扫码绑定)")
		return nil
	}
	for _, s := range out.Data.Sessions {
		label := s.Label
		if label == "" {
			label = "未命名手机浏览器"
		}
		grantInfo := formatShareGrantSummary(s.Grants[dc.DeviceID])
		fmt.Printf("  • %s  (%s)  [%s]  最近活跃: %s\n", s.SessionID, label, grantInfo, time.Unix(s.LastActiveAt, 0).Format("2006-01-02 15:04:05"))
	}
	return nil
}

func handlePairRevoke(serverURL string, dc *creds.DeviceCreds, args []string) error {
	reqBody := proto.RevokePairRequest{All: true}
	if len(args) > 0 && args[0] != "--all" && args[0] != "-a" {
		reqBody = proto.RevokePairRequest{SessionID: args[0], All: false}
	}
	code, data, err := doDeviceRequest(http.MethodPost, serverURL+"/api/agent/pair/revoke", dc.DeviceID, dc.DeviceSecret, reqBody)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", code, strings.TrimSpace(string(data)))
	}
	var out struct {
		Data struct {
			Revoked int `json:"revoked"`
		} `json:"data"`
	}
	_ = json.Unmarshal(data, &out)
	fmt.Printf("✓ 已解除 %d 个手机控制端绑定。\n", out.Data.Revoked)
	return nil
}
