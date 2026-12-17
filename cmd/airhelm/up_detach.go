package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/daemon"
	airpaths "github.com/pandanrain/airhelm/local/paths"
)

type upRuntimeState struct {
	PID        int    `json:"pid"`
	WebURL     string `json:"webUrl"`
	MobileURL  string `json:"mobileUrl"`
	TunnelMode string `json:"tunnelMode,omitempty"`
	TunnelNote string `json:"tunnelNote,omitempty"`
	UpdatedAt  string `json:"updatedAt"`
}

func upRuntimeStatePath() string {
	return filepath.Join(airpaths.RunDir(), "up-state.json")
}

func saveUpRuntimeState(st upRuntimeState) error {
	p := upRuntimeStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0600)
}

func loadUpRuntimeState() *upRuntimeState {
	raw, err := os.ReadFile(upRuntimeStatePath())
	if err != nil {
		return nil
	}
	var st upRuntimeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil
	}
	return &st
}

func clearUpRuntimeState(expectedPID int) {
	if expectedPID > 0 {
		if st := loadUpRuntimeState(); st != nil && st.PID != 0 && st.PID != expectedPID {
			return
		}
	}
	_ = os.Remove(upRuntimeStatePath())
}

func buildDetachedUpArgs(addr, serverURL, tunnelMode string, localOnly bool) []string {
	args := []string{"up", "--no-pair"}
	if strings.TrimSpace(addr) != "" && addr != "0.0.0.0:6790" {
		args = append(args, "--addr="+strings.TrimSpace(addr))
	}
	if strings.TrimSpace(serverURL) != "" {
		args = append(args, "--server="+strings.TrimSpace(serverURL))
	}
	if strings.TrimSpace(tunnelMode) != "" {
		args = append(args, "--tunnel="+strings.TrimSpace(tunnelMode))
	}
	if localOnly {
		args = append(args, "--local-only")
	}
	return args
}

func runUpDetached(cfg *config.AgentConfig, addr, serverURL, tunnelMode string, localOnly, noPair bool, out io.Writer) error {
	workerArgs := buildDetachedUpArgs(addr, serverURL, tunnelMode, localOnly)
	svc := localAgentService().withArgs(workerArgs)

	managedBy := ""
	if err := svc.install(); err == nil {
		managedBy = svc.managerLabel() + " (auto-start on login)"
	} else {
		// Graceful fallback for containers / environments without launchd or systemd --user.
		if pid := daemon.GetDaemonPID(); pid > 0 {
			_ = handleDaemonStop()
		}
		if _, detErr := startDetachedAgent(workerArgs[0], workerArgs[1:]...); detErr != nil {
			return fmt.Errorf("failed to start background service (%v) and detached fallback (%w)", err, detErr)
		}
		managedBy = "detached background process"
	}

	// Wait for the background `airhelm up` process to finish binding relay + tunnel and write up-state.json.
	var st *upRuntimeState
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pid := daemon.GetDaemonPID()
		if pid > 0 {
			if cur := loadUpRuntimeState(); cur != nil && cur.PID == pid && cur.WebURL != "" {
				st = cur
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}

	webURL := strings.TrimRight(cfg.RemoteControl.ServerURL, "/")
	mobileURL := webURL
	tunnelNote := ""
	pid := daemon.GetDaemonPID()
	if st != nil {
		webURL = st.WebURL
		if st.MobileURL != "" {
			mobileURL = st.MobileURL
		}
		tunnelNote = st.TunnelNote
	}
	if webURL != "" {
		waitForRelayReady(webURL, 3*time.Second)
	}

	engines := cfg.DiscoverEngines()
	repos := cfg.DiscoverRepoSummaries(true)
	availCount := 0
	for _, e := range engines {
		if e.Available {
			availCount++
		}
	}

	if tunnelNote != "" {
		fmt.Fprintf(out, "⚠️ Tunnel (%s): %s\n", tunnelMode, tunnelNote)
	}
	fmt.Fprintln(out, "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Fprintf(out, "🤖 Airhelm v%s is running in background! (PID: %d)\n", AppVersion, pid)
	fmt.Fprintf(out, "  Service   : %s\n", managedBy)
	fmt.Fprintf(out, "  Workspace : %s (%d git repos)\n", cfg.WorkspaceRoot, len(repos))
	fmt.Fprintf(out, "  Engine    : %s (%d/%d engines detected)\n", cfg.DefaultEngine, availCount, len(engines))
	fmt.Fprintf(out, "  Gate Mode : %s\n", cfg.ApprovalMode)
	if webURL != "" && isLoopbackHost(webURL) {
		fmt.Fprintf(out, "  Local     : %s\n", webURL)
		if mobileURL != "" && mobileURL != webURL {
			fmt.Fprintf(out, "  Remote    : %s\n", mobileURL)
		}
	} else if mobileURL != "" {
		fmt.Fprintf(out, "  Remote    : %s\n", mobileURL)
	} else if webURL != "" {
		fmt.Fprintf(out, "  Remote    : %s\n", webURL)
	}
	fmt.Fprintf(out, "  Logs      : airhelm logs\n")
	fmt.Fprintf(out, "  Stop      : airhelm down\n")
	fmt.Fprintln(out, "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	if !noPair && webURL != "" {
		hostname, _ := os.Hostname()
		if dc, err := creds.EnsureDeviceCreds(webURL, hostname); err == nil {
			printAndAwaitPair(out, webURL, mobileURL, dc, nil)
		}
	}
	return nil
}

func handleAgentDown() error {
	svc := localAgentService()
	stoppedAny := false

	if svc.installed() {
		if err := svc.uninstall(); err != nil {
			return err
		}
		stoppedAny = true
	}

	if pid := daemon.GetDaemonPID(); pid > 0 || daemon.NewIPCClient().IsDaemonRunning() {
		if err := handleDaemonStop(); err != nil {
			return err
		}
		stoppedAny = true
	}

	clearUpRuntimeState(0)
	if stoppedAny {
		fmt.Println("✓ Airhelm 后台服务已停止并移除常驻托管。")
	} else {
		fmt.Println("ℹ️ Airhelm 当前未在运行。")
	}
	return nil
}
