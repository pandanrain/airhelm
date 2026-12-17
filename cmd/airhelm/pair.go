package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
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

func printPairUsage() {
	fmt.Print(`📱 airhelm pair - 手机端扫码关联绑定

用法:
  airhelm pair [--server <url>] [--enroll-token <tok>]  生成二维码与短配对码，供手机扫码直接绑定本机
  airhelm pair list              查看当前已绑定的手机控制端会话
  airhelm pair revoke [id]       解除全部或指定的手机控制端会话绑定

选项:
  --server, --url <url>            指定并保存独立 agent-server 中继地址到设备凭据
  --enroll-token <token>           首次向开启准入限制的公共 Server 注册时使用的一次性准入码
`)
}

func handleAgentPair(args []string) error {
	hostname, _ := os.Hostname()
	serverOverride := ""
	enrollTokenOverride := ""
	rest := make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--server" || arg == "--url":
			if i+1 >= len(args) {
				return fmt.Errorf("%s 缺少 URL 参数", arg)
			}
			serverOverride = strings.TrimSpace(args[i+1])
			i++
		case strings.HasPrefix(arg, "--server="):
			serverOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--server="))
		case strings.HasPrefix(arg, "--url="):
			serverOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--url="))
		case arg == "--enroll-token":
			if i+1 >= len(args) {
				return fmt.Errorf("%s 缺少准入码参数", arg)
			}
			enrollTokenOverride = strings.TrimSpace(args[i+1])
			i++
		case strings.HasPrefix(arg, "--enroll-token="):
			enrollTokenOverride = strings.TrimSpace(strings.TrimPrefix(arg, "--enroll-token="))
		default:
			rest = append(rest, args[i])
		}
	}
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
			return fmt.Errorf("出于安全限制，自定义 --server 地址必须使用 https://（仅本机回环地址允许 http://）")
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
		case "-h", "--help", "help":
			printPairUsage()
			return nil
		case "list", "ls":
			return handlePairList(serverURL, dc)
		case "revoke", "unbind":
			return handlePairRevoke(serverURL, dc, rest[1:])
		default:
			printPairUsage()
			return fmt.Errorf("未知子命令: %s", rest[0])
		}
	}

	code, data, err := doDeviceRequest(
		http.MethodPost,
		serverURL+"/api/agent/pair/start",
		dc.DeviceID,
		dc.DeviceSecret,
		proto.PairStartRequest{DeviceID: dc.DeviceID, Hostname: dc.Hostname},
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
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("📱 请用手机系统相机扫码绑定设备: %s (%s)\n", dc.Hostname, dc.DeviceID)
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
		fmt.Printf("  • %s  (%s)  最近活跃: %s\n", s.SessionID, label, time.Unix(s.LastActiveAt, 0).Format("2006-01-02 15:04:05"))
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
