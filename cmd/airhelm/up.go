package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/daemon"
	airpaths "github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
	agentserver "github.com/pandanrain/airhelm/server"
	agentweb "github.com/pandanrain/airhelm/web"
)

var (
	tryCloudflareURLRe  = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)
	tailscaleServeURLRe = regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ts\.net`)
)

func handleAgentUp(args []string) error {
	return runUpCommand(args, os.Stdout)
}

func normalizeUpArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--tunnel" || arg == "-tunnel" {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				out = append(out, arg, args[i+1])
				i++
			} else {
				out = append(out, "--tunnel=auto")
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func runUpCommand(args []string, out io.Writer) error {
	args = normalizeUpArgs(args)
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	fs.SetOutput(out)
	var (
		addr        string
		serverURL   string
		enrollToken string
		workspace   string
		engine      string
		mode        string
		tunnelMode  string
		localOnly   bool
		noPair      bool
		detach      bool
		daemonFlag  bool
	)
	fs.StringVar(&addr, "addr", "0.0.0.0:6790", "embedded relay listen address")
	fs.StringVar(&serverURL, "server", "", "connect to an existing remote relay URL instead of starting embedded relay")
	fs.StringVar(&enrollToken, "enroll-token", "", "one-time device enrollment token for invite-only relay")
	fs.StringVar(&workspace, "workspace", "", "root directory containing git repositories")
	fs.StringVar(&engine, "engine", "", "default AI coding engine (claude/codex/antigravity/deepseek/codebuddy)")
	fs.StringVar(&mode, "mode", "", "safety approval mode (ask/auto/read-only)")
	fs.StringVar(&tunnelMode, "tunnel", "", "expose HTTPS mobile URL via cloudflared or tailscale (auto|cloudflared|tailscale)")
	fs.BoolVar(&localOnly, "local-only", false, "bind embedded relay strictly to 127.0.0.1")
	fs.BoolVar(&noPair, "no-pair", false, "do not print pairing QR/code on startup")
	fs.BoolVar(&detach, "d", false, "run in background as an always-on user service (launchd / systemd --user)")
	fs.BoolVar(&daemonFlag, "daemon", false, "alias for -d")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if localOnly && addr == "0.0.0.0:6790" {
		addr = "127.0.0.1:6790"
	}

	rootDir := airpaths.RootDir()
	_ = os.MkdirAll(rootDir, 0755)

	cfg, err := ensureUpConfig(serverURL, workspace, engine, mode)
	if err != nil {
		return err
	}

	if strings.TrimSpace(enrollToken) != "" {
		_ = os.Setenv("AIRHELM_ENROLL_TOKEN", strings.TrimSpace(enrollToken))
	}

	if detach || daemonFlag {
		remoteURL := strings.TrimRight(strings.TrimSpace(cfg.RemoteControl.ServerURL), "/")
		tok := strings.TrimSpace(os.Getenv("AIRHELM_ENROLL_TOKEN"))
		needsEnrollCheck := remoteURL != "" && (tok != "" || (shouldUseExternalRelay(remoteURL) && fetchServerEnrollModeFunc(remoteURL) == "invite"))
		if needsEnrollCheck {
			hostname, _ := os.Hostname()
			if dc, dcErr := creds.EnsureDeviceCreds(remoteURL, hostname); dcErr == nil && dc != nil {
				code, data, reqErr := requestPairStartWithEnrollPrompt(
					out,
					remoteURL,
					dc,
					proto.PairStartRequest{DeviceID: dc.DeviceID, Hostname: dc.Hostname},
				)
				if reqErr != nil {
					return fmt.Errorf("enroll device with server: %w", reqErr)
				}
				if code != http.StatusOK {
					return fmt.Errorf("enroll device rejected (HTTP %d): %s", code, strings.TrimSpace(string(data)))
				}
			}
		}
		return runUpDetached(cfg, addr, serverURL, tunnelMode, localOnly, noPair, out)
	}

	if pid := daemon.GetDaemonPID(); pid > 0 && daemon.NewIPCClient().IsDaemonRunning() {
		return fmt.Errorf("airhelm daemon is already running (PID: %d); run `airhelm down` first or `airhelm pair` to add a device", pid)
	}

	// Start the embedded relay unless `--server` is set or config already points to a non-loopback remote relay.
	useEmbedded := strings.TrimSpace(serverURL) == "" && !shouldUseExternalRelay(cfg.RemoteControl.ServerURL)

	var (
		embeddedSrv   *agentserver.Server
		httpSrv       *http.Server
		tunnelCmd     *exec.Cmd
		localRelayURL string
		mobileURL     string
		tunnelNote    string
	)

	if useEmbedded {
		ln, actualAddr, err := listenAvailablePort(addr)
		if err != nil {
			return fmt.Errorf("bind embedded relay failed: %w", err)
		}
		_, port, _ := net.SplitHostPort(actualAddr)
		localRelayURL = "http://127.0.0.1:" + port
		cfg.RemoteControl.ServerURL = localRelayURL
		_ = config.SaveConfig(cfg)

		dataDir := filepath.Join(rootDir, "server-data")
		binDir := filepath.Join(rootDir, "bin")
		embeddedSrv = agentserver.New(agentserver.Config{
			DataDir:           dataDir,
			BinDir:            binDir,
			AllowGitHubUpdate: true,
			VAPIDSubject:      cfg.Server.VAPIDSubject,
			BootstrapSecret:   cfg.Server.BootstrapSecret,
			EnrollMode:        cfg.Server.EnrollMode,
			AdminDeviceIDs:    cfg.Server.AdminDevices,
			AdminSessionIDs:   cfg.Server.AdminSessions,
		})
		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		})
		mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
		})
		mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{"version": AppVersion})
		})
		embeddedSrv.RegisterRoutes(mux)
		agentweb.RegisterRoutes(mux, nil)

		httpSrv = &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
			WriteTimeout:      300 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		safego.Go(func() {
			if srvErr := httpSrv.Serve(ln); srvErr != nil && !errors.Is(srvErr, http.ErrServerClosed) {
				log.Printf("[airhelm up] embedded relay error: %v", srvErr)
			}
		})

		effectiveTunnelMode := strings.TrimSpace(tunnelMode)
		if effectiveTunnelMode == "" {
			effectiveTunnelMode = strings.TrimSpace(cfg.RemoteControl.TunnelMode)
		}
		if effectiveTunnelMode != "" && !strings.EqualFold(effectiveTunnelMode, "off") && !strings.EqualFold(effectiveTunnelMode, "none") {
			if tURL, cmd, tErr := startTunnel(effectiveTunnelMode, localRelayURL, cfg.RemoteControl); tErr == nil {
				mobileURL = tURL
				tunnelCmd = cmd
				tunnelMode = effectiveTunnelMode
			} else {
				tunnelNote = tErr.Error()
				fmt.Fprintf(out, "⚠️ Tunnel (%s) unavailable: %v (falling back to LAN URL)\n", effectiveTunnelMode, tErr)
			}
		}
		if mobileURL == "" {
			if pubURL := normalizePublicURL(cfg.RemoteControl.PublicURL); pubURL != "" && tunnelMode == "" {
				mobileURL = pubURL
			} else if lanIP := detectLANIPv4(); lanIP != "" && !localOnly {
				mobileURL = fmt.Sprintf("http://%s:%s", lanIP, port)
			} else {
				mobileURL = localRelayURL
			}
		}
	} else {
		localRelayURL = strings.TrimRight(cfg.RemoteControl.ServerURL, "/")
		mobileURL = localRelayURL
	}

	defer func() {
		clearUpRuntimeState(os.Getpid())
		if tunnelCmd != nil && tunnelCmd.Process != nil {
			_ = tunnelCmd.Process.Kill()
		}
		if httpSrv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = httpSrv.Shutdown(ctx)
			cancel()
		}
		if embeddedSrv != nil {
			_ = embeddedSrv.Close()
		}
	}()

	hostname, _ := os.Hostname()
	dc, err := creds.EnsureDeviceCreds(localRelayURL, hostname)
	if err != nil {
		return fmt.Errorf("init device credentials: %w", err)
	}
	if dc.ServerURL != localRelayURL {
		dc.ServerURL = localRelayURL
		_ = creds.SaveDeviceCreds(dc)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	daemonErrCh := make(chan error, 1)
	safego.Go(func() {
		daemonErrCh <- runDaemonWithConfig(cfg, sigCh, true, useEmbedded)
	})

	// Wait briefly for first local heartbeat / readiness before starting pair prompt
	waitForRelayReady(localRelayURL, 3*time.Second)

	_ = saveUpRuntimeState(upRuntimeState{
		PID:        os.Getpid(),
		WebURL:     localRelayURL,
		MobileURL:  mobileURL,
		TunnelMode: tunnelMode,
		TunnelNote: tunnelNote,
		UpdatedAt:  time.Now().Format(time.RFC3339),
	})

	engines := cfg.DiscoverEngines()
	repos := cfg.DiscoverRepoSummaries(true)
	availCount := 0
	for _, e := range engines {
		if e.Available {
			availCount++
		}
	}

	fmt.Fprintln(out, "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Fprintf(out, "🤖 Airhelm v%s is up!\n", AppVersion)
	fmt.Fprintf(out, "  Workspace : %s (%d git repos)\n", cfg.WorkspaceRoot, len(repos))
	fmt.Fprintf(out, "  Engine    : %s (%d/%d engines detected)\n", cfg.DefaultEngine, availCount, len(engines))
	fmt.Fprintf(out, "  Gate Mode : %s\n", cfg.ApprovalMode)
	if useEmbedded {
		fmt.Fprintf(out, "  Local     : %s\n", localRelayURL)
		if mobileURL != localRelayURL {
			fmt.Fprintf(out, "  Remote    : %s\n", mobileURL)
		}
	} else {
		fmt.Fprintf(out, "  Remote    : %s\n", mobileURL)
	}
	fmt.Fprintln(out, "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	if !noPair {
		pairStopCh := make(chan struct{})
		defer close(pairStopCh)
		safego.Go(func() {
			printAndAwaitPair(out, localRelayURL, mobileURL, dc, pairStopCh)
		})
	}

	fmt.Fprintln(out, "Press Ctrl+C to stop cleanly.")
	if err := <-daemonErrCh; err != nil {
		return err
	}
	return nil
}

func ensureUpConfig(serverOverride, workspaceOverride, engineOverride, modeOverride string) (*config.AgentConfig, error) {
	userHome, _ := os.UserHomeDir()
	cfgPath := config.GetConfigPath()
	_, statErr := os.Stat(cfgPath)
	needsSave := os.IsNotExist(statErr)

	cfg, err := config.LoadConfig()
	if err != nil {
		cfg = config.DefaultConfig()
		needsSave = true
	}

	if workspaceOverride != "" {
		cfg.WorkspaceRoot = expandHomePath(workspaceOverride, userHome)
		needsSave = true
	} else if strings.TrimSpace(cfg.WorkspaceRoot) == "" && userHome != "" {
		cfg.WorkspaceRoot = filepath.Join(userHome, "workspace")
		needsSave = true
	}

	engines := cfg.DiscoverEngines()
	if engineOverride != "" {
		cfg.DefaultEngine = proto.NormalizeEngine(engineOverride)
		needsSave = true
	} else if needsSave || strings.TrimSpace(cfg.DefaultEngine) == "" {
		cfg.DefaultEngine = pickBestEngine(cfg.DefaultEngine, engines)
		needsSave = true
	}

	if modeOverride != "" {
		cfg.ApprovalMode = normalizeInitApprovalMode(modeOverride)
		needsSave = true
	} else if strings.TrimSpace(cfg.ApprovalMode) == "" {
		cfg.ApprovalMode = "ask"
		needsSave = true
	}

	if serverOverride != "" {
		cfg.RemoteControl.ServerURL = strings.TrimRight(strings.TrimSpace(serverOverride), "/")
		needsSave = true
		if strings.HasPrefix(strings.ToLower(cfg.RemoteControl.ServerURL), "https://") {
			fmt.Printf("🔒 TLS certificate verification enabled for remote relay %s\n", cfg.RemoteControl.ServerURL)
		}
	}

	if needsSave {
		if err := config.SaveConfig(cfg); err != nil {
			return nil, fmt.Errorf("save config: %w", err)
		}
	}
	return cfg, nil
}

func shouldUseExternalRelay(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	if isLoopbackHost(rawURL) {
		return false
	}
	return true
}

func listenAvailablePort(preferredAddr string) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", preferredAddr)
	if err == nil {
		return ln, ln.Addr().String(), nil
	}
	host, portStr, splitErr := net.SplitHostPort(preferredAddr)
	if splitErr != nil {
		return nil, "", err
	}
	basePort, convErr := strconv.Atoi(portStr)
	if convErr != nil {
		return nil, "", err
	}
	for offset := 1; offset <= 10; offset++ {
		candidate := net.JoinHostPort(host, strconv.Itoa(basePort+offset))
		if nextLn, nextErr := net.Listen("tcp", candidate); nextErr == nil {
			return nextLn, nextLn.Addr().String(), nil
		}
	}
	return nil, "", err
}

func waitForRelayReady(relayURL string, timeout time.Duration) {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(strings.TrimRight(relayURL, "/") + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func detectLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return ""
}

func ensureCLIEnv(base []string) []string {
	hasTerm := false
	for _, kv := range base {
		if strings.HasPrefix(kv, "TERM=") && len(kv) > len("TERM=") {
			hasTerm = true
			break
		}
	}
	if hasTerm {
		return base
	}
	return append(append([]string(nil), base...), "TERM=dumb")
}

func runCommandWithTimeout(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = ensureCLIEnv(os.Environ())
	configureKillableCommand(cmd)
	return cmd.CombinedOutput()
}

func runCommandStdoutWithTimeout(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = ensureCLIEnv(os.Environ())
	configureKillableCommand(cmd)
	return cmd.Output()
}

func extractTailscaleURL(output string) string {
	return strings.TrimRight(tailscaleServeURLRe.FindString(output), "/")
}

func resolveTailscaleBinary() (string, error) {
	// On macOS, /usr/local/bin/tailscale is a #!/bin/sh wrapper without exec; prefer the real binary directly
	// so process management and output capture never orphan a grandchild.
	const macAppBin = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	if info, err := os.Stat(macAppBin); err == nil && !info.IsDir() {
		return macAppBin, nil
	}
	return exec.LookPath("tailscale")
}

func normalizePublicURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	if u.Scheme == "" {
		return "https://" + strings.TrimLeft(trimmed, "/")
	}
	if u.Host == "" {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}

func normalizeCloudflaredToken(raw string) string {
	token := strings.TrimSpace(raw)
	token = strings.Trim(token, `"'`)
	token = strings.TrimSpace(token)
	if idx := strings.Index(token, "--token"); idx >= 0 {
		rest := strings.TrimSpace(token[idx+len("--token"):])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "="))
		if fields := strings.Fields(rest); len(fields) > 0 {
			token = strings.Trim(fields[0], `"'`)
		}
	}
	return token
}

func validateCloudflaredToken(token string) error {
	if token == "" {
		return nil
	}
	if strings.ContainsAny(token, " \t\r\n") || !strings.HasPrefix(token, "eyJ") || len(token) < 80 {
		return fmt.Errorf("invalid cloudflared_token format: expected the base64 JWT Tunnel Token starting with 'eyJ' from Cloudflare Zero Trust (not an API token or Tunnel ID)")
	}
	return nil
}

func buildCloudflaredArgs(localURL string, rcCfg config.RemoteControlConfig) (args []string, extraEnv []string, fixedURL string, err error) {
	if token := normalizeCloudflaredToken(rcCfg.CloudflaredToken); token != "" {
		if err := validateCloudflaredToken(token); err != nil {
			return nil, nil, "", err
		}
		return []string{"tunnel", "--no-autoupdate", "run"}, []string{"TUNNEL_TOKEN=" + token}, normalizePublicURL(rcCfg.PublicURL), nil
	}
	namedTunnel := strings.TrimSpace(rcCfg.CloudflaredTunnel)
	if namedTunnel != "" {
		pubURL := normalizePublicURL(rcCfg.PublicURL)
		if pubURL == "" {
			return nil, nil, "", fmt.Errorf("remote_control.public_url is required when remote_control.cloudflared_tunnel (%q) is set", namedTunnel)
		}
		return []string{"tunnel", "--no-autoupdate", "run", "--url", localURL, namedTunnel}, nil, pubURL, nil
	}
	return []string{"tunnel", "--no-autoupdate", "--url", localURL}, nil, "", nil
}

func startTunnel(mode, localURL string, rcCfg config.RemoteControlConfig) (string, *exec.Cmd, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "off" || m == "none" {
		return "", nil, fmt.Errorf("tunnel disabled")
	}
	if m == "tailscale" || m == "auto" {
		if tsBin, err := resolveTailscaleBinary(); err == nil {
			out, tsErr := runCommandWithTimeout(8*time.Second, tsBin, "serve", "--bg", localURL)
			if tsErr == nil {
				if parsed := extractTailscaleURL(string(out)); parsed != "" {
					return parsed, nil, nil
				}
				stOut, stErr := runCommandStdoutWithTimeout(5*time.Second, tsBin, "status", "--json")
				var st struct {
					Self struct {
						DNSName string `json:"DNSName"`
					} `json:"Self"`
				}
				if stErr == nil && json.Unmarshal(stOut, &st) == nil && strings.TrimSuffix(st.Self.DNSName, ".") != "" {
					return "https://" + strings.TrimSuffix(st.Self.DNSName, "."), nil, nil
				}
				if m == "tailscale" {
					msg := strings.TrimSpace(string(out))
					if msg == "" && stErr != nil {
						msg = stErr.Error()
					}
					return "", nil, fmt.Errorf("tailscale serve succeeded but DNSName unavailable: %s", msg)
				}
			} else if m == "tailscale" {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = tsErr.Error()
				}
				// Even if Tailscale Serve HTTPS isn't enabled yet on the tailnet, fall back to direct Tailscale IP
				// while still surfacing the Tailscale Serve enable URL to the user.
				if stOut, stErr := runCommandStdoutWithTimeout(3*time.Second, tsBin, "status", "--json"); stErr == nil {
					var st struct {
						TailscaleIPs []string `json:"TailscaleIPs"`
					}
					if json.Unmarshal(stOut, &st) == nil && len(st.TailscaleIPs) > 0 {
						if u, uErr := url.Parse(localURL); uErr == nil && u.Port() != "" {
							return "", nil, fmt.Errorf("tailscale serve not ready (%s); direct Tailscale URL http://%s:%s is still reachable", msg, st.TailscaleIPs[0], u.Port())
						}
					}
				}
				return "", nil, fmt.Errorf("tailscale serve: %s", msg)
			}
		} else if m == "tailscale" {
			return "", nil, fmt.Errorf("tailscale binary not found in PATH")
		}
	}

	if m == "cloudflared" || m == "auto" {
		cfBin, err := exec.LookPath("cloudflared")
		if err != nil {
			return "", nil, fmt.Errorf("cloudflared binary not found in PATH")
		}
		cfArgs, cfEnv, fixedURL, err := buildCloudflaredArgs(localURL, rcCfg)
		if err != nil {
			return "", nil, err
		}
		cmd := exec.Command(cfBin, cfArgs...)
		if len(cfEnv) > 0 {
			cmd.Env = append(os.Environ(), cfEnv...)
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return "", nil, err
		}
		if err := cmd.Start(); err != nil {
			return "", nil, err
		}
		usesToken := len(cfEnv) > 0
		readyCh := make(chan string, 1)
		exitCh := make(chan error, 1)
		var tailLines []string
		safego.Go(func() {
			scanner := bufio.NewScanner(stderr)
			for scanner.Scan() {
				line := scanner.Text()
				if len(tailLines) >= 8 {
					tailLines = append(tailLines[1:], line)
				} else {
					tailLines = append(tailLines, line)
				}
				if fixedURL != "" || usesToken {
					if strings.Contains(line, "Registered tunnel connection") {
						select {
						case readyCh <- fixedURL:
						default:
						}
					}
				} else if match := tryCloudflareURLRe.FindString(line); match != "" {
					select {
					case readyCh <- match:
					default:
					}
				}
			}
			waitErr := cmd.Wait()
			if waitErr != nil && len(tailLines) > 0 {
				detail := tailLines[len(tailLines)-1]
				for i := len(tailLines) - 1; i >= 0; i-- {
					line := strings.TrimSpace(tailLines[i])
					if line == "" || strings.HasPrefix(line, "See '") {
						continue
					}
					detail = line
					break
				}
				waitErr = fmt.Errorf("%w: %s", waitErr, detail)
			}
			exitCh <- waitErr
		})
		timeout := 10 * time.Second
		if fixedURL != "" || usesToken {
			timeout = 15 * time.Second
		}
		select {
		case found := <-readyCh:
			return found, cmd, nil
		case waitErr := <-exitCh:
			return "", nil, fmt.Errorf("cloudflared exited before tunnel became ready: %v", waitErr)
		case <-time.After(timeout):
			_ = cmd.Process.Kill()
			return "", nil, fmt.Errorf("timed out waiting for cloudflared tunnel")
		}
	}
	return "", nil, fmt.Errorf("unsupported tunnel mode %q (use auto, cloudflared, or tailscale)", mode)
}

func printAndAwaitPair(out io.Writer, relayURL, displayBaseURL string, dc *creds.DeviceCreds, stopCh <-chan struct{}) {
	code, data, err := requestPairStartWithEnrollPrompt(
		out,
		relayURL,
		dc,
		proto.PairStartRequest{DeviceID: dc.DeviceID, Hostname: dc.Hostname},
	)
	if err != nil {
		fmt.Fprintf(out, "⚠️ Failed to generate pairing code: %v\n", err)
		return
	}
	if code != http.StatusOK {
		fmt.Fprintf(out, "⚠️ Failed to generate pairing code (HTTP %d): %s\n", code, strings.TrimSpace(string(data)))
		return
	}
	var startResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	if err := json.Unmarshal(data, &startResp); err != nil || startResp.Data.Code == "" {
		return
	}

	pairURL := fmt.Sprintf("%s/?pair=%s", strings.TrimRight(displayBaseURL, "/"), url.QueryEscape(startResp.Data.Code))
	fmt.Fprintf(out, "📱 Scan QR or open Remote URL to pair (%s):\n\n", dc.Hostname)
	if qrStr := renderTerminalQR(pairURL); qrStr != "" {
		fmt.Fprint(out, qrStr)
	}
	fmt.Fprintf(out, "\n🔗 Pair URL : %s\n", pairURL)
	fmt.Fprintf(out, "🔑 Pair Code: %s (valid %ds)\n\n", startResp.Data.ShortCode, startResp.Data.ExpiresSec)

	if stopCh == nil {
		return
	}

	deadline := time.Unix(startResp.Data.ExpiresAt, 0)
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			stCode, stData, stErr := doDeviceRequest(
				http.MethodGet,
				fmt.Sprintf("%s/api/agent/pair/status?code=%s", relayURL, url.QueryEscape(startResp.Data.Code)),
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
			if json.Unmarshal(stData, &stOut) == nil && stOut.Data.Confirmed {
				fmt.Fprintf(out, "✓ Device paired! (%d active browser/mobile sessions)\n", stOut.Data.BoundCount)
				return
			}
		}
	}
}
