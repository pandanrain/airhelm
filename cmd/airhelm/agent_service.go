package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/daemon"
	airpaths "github.com/pandanrain/airhelm/local/paths"
)

const (
	agentServiceLabel = "io.airhelm.agent"
	agentSystemdUnit  = "airhelm.service"
)

type agentService struct {
	home        string
	rootDir     string
	label       string
	unitName    string
	domain      string
	plist       string
	systemdUnit string
	args        []string
}

func (s agentService) withArgs(args []string) agentService {
	cp := s
	cp.args = append([]string(nil), args...)
	return cp
}

func (s agentService) effectiveArgs() []string {
	if len(s.args) > 0 {
		return s.args
	}
	return []string{"up", "--no-pair"}
}

func (s agentService) managerLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS launchd"
	case "linux":
		return "systemd --user"
	default:
		return runtime.GOOS
	}
}

func sanitizeServiceSlug(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 24 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "instance"
	}
	return slug
}

func serviceNamesForDir(home, rootDir string) (label, unit string) {
	cleanRoot := filepath.Clean(rootDir)
	if home != "" && cleanRoot == filepath.Join(filepath.Clean(home), ".airhelm") {
		return agentServiceLabel, agentSystemdUnit
	}
	sum := sha256.Sum256([]byte(cleanRoot))
	suffix := sanitizeServiceSlug(filepath.Base(cleanRoot)) + "-" + hex.EncodeToString(sum[:4])
	return agentServiceLabel + "." + suffix, "airhelm-" + suffix + ".service"
}

func localAgentService() agentService {
	home, _ := os.UserHomeDir()
	return agentServiceForDir(home, airpaths.RootDir())
}

func agentServiceForDir(home, rootDir string) agentService {
	if strings.TrimSpace(rootDir) == "" {
		if home != "" {
			rootDir = filepath.Join(home, ".airhelm")
		} else {
			rootDir = airpaths.RootDir()
		}
	}
	cleanRoot := filepath.Clean(rootDir)
	label, unitName := serviceNamesForDir(home, cleanRoot)
	return agentService{
		home:        home,
		rootDir:     cleanRoot,
		label:       label,
		unitName:    unitName,
		domain:      fmt.Sprintf("gui/%d", os.Getuid()),
		plist:       filepath.Join(home, "Library", "LaunchAgents", label+".plist"),
		systemdUnit: filepath.Join(home, ".config", "systemd", "user", unitName),
	}
}

func (s agentService) isCustomRoot() bool {
	return s.label != agentServiceLabel
}

func (s agentService) effectiveLogPath() string {
	return filepath.Join(s.rootDir, "logs", "daemon.log")
}

func (s agentService) installed() bool {
	if s.home == "" {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		_, err := os.Stat(s.plist)
		return err == nil
	case "linux":
		_, err := os.Stat(s.systemdUnit)
		return err == nil
	default:
		return false
	}
}

func (s agentService) target() string {
	return s.domain + "/" + s.label
}

func launchctl(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func systemctlUser(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	fullArgs := append([]string{"--user"}, args...)
	out, err := exec.CommandContext(ctx, "systemctl", fullArgs...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s agentService) install() error {
	switch runtime.GOOS {
	case "darwin":
		if s.home == "" || os.Getuid() == 0 {
			return fmt.Errorf("请使用当前登录 macOS 的普通用户安装 Agent 服务")
		}
		if err := launchctl("print", s.domain); err != nil {
			return err
		}
		changed, err := s.ensurePlist()
		if err != nil {
			return err
		}
		if changed && launchctl("print", s.target()) == nil {
			return s.reload()
		}
		return s.start()
	case "linux":
		if s.home == "" {
			return fmt.Errorf("无法定位当前用户 HOME 目录")
		}
		changed, err := s.ensureSystemdUnit()
		if err != nil {
			return err
		}
		if err := systemctlUser("daemon-reload"); err != nil {
			return err
		}
		if err := systemctlUser("enable", s.unitName); err != nil {
			return err
		}
		if changed {
			return s.restart()
		}
		return s.start()
	default:
		return fmt.Errorf("当前系统 %s 暂不支持自动注册后台服务，请使用 `airhelm up` 或 Docker Compose", runtime.GOOS)
	}
}

func (s agentService) collectServicePATH() []string {
	paths := []string{
		filepath.Join(s.home, ".local", "bin"),
		filepath.Join(s.home, "go", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	}
	for _, name := range []string{"claude", "codex", "agy", "deepseek", "codebuddy", "node", "git", "tailscale", "cloudflared"} {
		if path, err := exec.LookPath(name); err == nil && filepath.IsAbs(path) {
			dir := filepath.Dir(path)
			if !slices.Contains(paths, dir) {
				paths = append(paths, dir)
			}
		}
	}
	if runtime.GOOS == "darwin" {
		const tsMacDir = "/Applications/Tailscale.app/Contents/MacOS"
		if info, err := os.Stat(tsMacDir); err == nil && info.IsDir() && !slices.Contains(paths, tsMacDir) {
			paths = append(paths, tsMacDir)
		}
	}
	return paths
}

func (s agentService) renderPlist(bin string) string {
	logPath := s.effectiveLogPath()
	paths := s.collectServicePATH()
	escape := func(value string) string {
		var buf bytes.Buffer
		_ = xml.EscapeText(&buf, []byte(value))
		return buf.String()
	}
	var argXML strings.Builder
	argXML.WriteString("<string>")
	argXML.WriteString(escape(bin))
	argXML.WriteString("</string>")
	for _, a := range s.effectiveArgs() {
		argXML.WriteString("<string>")
		argXML.WriteString(escape(a))
		argXML.WriteString("</string>")
	}
	extraEnv := ""
	if s.isCustomRoot() {
		extraEnv = fmt.Sprintf("\n    <key>AIRHELM_DIR</key><string>%s</string>", escape(s.rootDir))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array>%s</array>
  <key>KeepAlive</key><true/>
  <key>ExitTimeOut</key><integer>15</integer>
  <key>WorkingDirectory</key><string>%s</string>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
  <key>EnvironmentVariables</key><dict>
    <key>HOME</key><string>%s</string>
    <key>PATH</key><string>%s</string>%s
  </dict>
</dict>
</plist>
`, escape(s.label), argXML.String(), escape(s.rootDir), escape(logPath), escape(logPath), escape(s.home), escape(strings.Join(paths, ":")), extraEnv)
}

func quoteSystemdArg(arg string) string {
	if !strings.ContainsAny(arg, " \t\n\"'\\") {
		return arg
	}
	escaped := strings.ReplaceAll(arg, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func (s agentService) renderSystemdUnit(bin string) string {
	paths := s.collectServicePATH()
	cmdParts := make([]string, 0, 1+len(s.effectiveArgs()))
	cmdParts = append(cmdParts, quoteSystemdArg(bin))
	for _, a := range s.effectiveArgs() {
		cmdParts = append(cmdParts, quoteSystemdArg(a))
	}
	extraEnv := ""
	if s.isCustomRoot() {
		extraEnv = fmt.Sprintf("Environment=\"AIRHELM_DIR=%s\"\n", s.rootDir)
	}
	return fmt.Sprintf(`[Unit]
Description=Airhelm Local Coding Agent Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
WorkingDirectory=%s
Restart=always
RestartSec=3
Environment="HOME=%s"
Environment="PATH=%s"
%s
[Install]
WantedBy=default.target
`, strings.Join(cmdParts, " "), s.rootDir, s.home, strings.Join(paths, ":"), extraEnv)
}

func (s agentService) ensurePlist() (bool, error) {
	if runtime.GOOS != "darwin" || s.home == "" {
		return false, nil
	}
	bin, err := os.Executable()
	if err != nil {
		return false, err
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil && resolved != "" {
		bin = resolved
	}
	desired := s.renderPlist(bin)
	if existing, err := os.ReadFile(s.plist); err == nil && string(existing) == desired {
		return false, nil
	}
	if err := s.writeServiceFile(s.plist, desired); err != nil {
		return false, err
	}
	return true, nil
}

func (s agentService) ensureSystemdUnit() (bool, error) {
	if s.home == "" {
		return false, nil
	}
	bin, err := os.Executable()
	if err != nil {
		return false, err
	}
	if resolved, err := filepath.EvalSymlinks(bin); err == nil && resolved != "" {
		bin = resolved
	}
	desired := s.renderSystemdUnit(bin)
	if existing, err := os.ReadFile(s.systemdUnit); err == nil && string(existing) == desired {
		return false, nil
	}
	if err := s.writeServiceFile(s.systemdUnit, desired); err != nil {
		return false, err
	}
	return true, nil
}

func (s agentService) writePlist(bin string) error {
	return s.writeServiceFile(s.plist, s.renderPlist(bin))
}

func (s agentService) writeServiceFile(targetPath, data string) error {
	logPath := s.effectiveLogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(s.rootDir, 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(targetPath), ".airhelm-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), targetPath)
}

func (s agentService) reload() error {
	if runtime.GOOS == "linux" {
		return s.restart()
	}
	if launchctl("print", s.target()) == nil {
		if err := launchctl("bootout", s.target()); err != nil {
			return err
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			if launchctl("print", s.target()) != nil && daemon.GetDaemonPID() == 0 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	return s.start()
}

func (s agentService) start() error {
	if runtime.GOOS == "linux" {
		if !s.installed() {
			if _, err := s.ensureSystemdUnit(); err != nil {
				return err
			}
			_ = systemctlUser("daemon-reload")
		}
		if daemon.GetDaemonPID() > 0 && systemctlUser("is-active", "--quiet", s.unitName) != nil {
			if err := handleDaemonStop(); err != nil {
				return err
			}
		}
		if err := systemctlUser("start", s.unitName); err != nil {
			return err
		}
		return waitForManagedAgent(0)
	}
	if !s.installed() {
		if _, err := s.ensurePlist(); err != nil {
			return err
		}
	}
	if err := launchctl("enable", s.target()); err != nil {
		return err
	}
	if launchctl("print", s.target()) == nil {
		if daemon.GetDaemonPID() > 0 && daemon.NewIPCClient().IsDaemonRunning() {
			return waitForManagedAgent(0)
		}
		return s.reload()
	}
	if daemon.GetDaemonPID() > 0 {
		if err := handleDaemonStop(); err != nil {
			return err
		}
	}
	if err := launchctl("bootstrap", s.domain, s.plist); err != nil {
		return err
	}
	return waitForManagedAgent(0)
}

func (s agentService) stop() error {
	if runtime.GOOS == "linux" {
		if err := systemctlUser("stop", s.unitName); err != nil {
			return err
		}
		return handleDaemonStop()
	}
	if err := launchctl("disable", s.target()); err != nil {
		return err
	}
	if launchctl("print", s.target()) == nil {
		if err := launchctl("bootout", s.target()); err != nil {
			return err
		}
	}
	return handleDaemonStop()
}

func (s agentService) restart() error {
	if runtime.GOOS == "linux" {
		if len(s.args) > 0 || !s.installed() {
			if _, err := s.ensureSystemdUnit(); err != nil {
				return err
			}
			_ = systemctlUser("daemon-reload")
		}
		pid := daemon.GetDaemonPID()
		if err := systemctlUser("restart", s.unitName); err != nil {
			return err
		}
		return waitForManagedAgent(pid)
	}
	if len(s.args) > 0 || !s.installed() {
		if _, err := s.ensurePlist(); err != nil {
			return err
		}
	}
	pid := daemon.GetDaemonPID()
	if pid == 0 || launchctl("print", s.target()) != nil {
		return s.start()
	}
	return s.reload()
}

func waitForManagedAgent(previousPID int) error {
	ipc := daemon.NewIPCClient()
	for deadline := time.Now().Add(22 * time.Second); time.Now().Before(deadline); {
		pid := daemon.GetDaemonPID()
		if pid > 0 && pid != previousPID && ipc.IsDaemonRunning() {
			mgr := "launchd"
			if runtime.GOOS == "linux" {
				mgr = "systemd --user"
			}
			fmt.Printf("✓ Airhelm 守护节点已由 %s 托管 (PID: %d)\n", mgr, pid)
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("守护节点服务启动超时 (日志: %s)", daemon.GetLogPath())
}

func (s agentService) uninstall() error {
	if !s.installed() {
		return nil
	}
	if runtime.GOOS == "linux" {
		_ = systemctlUser("disable", "--now", s.unitName)
		_ = os.Remove(s.systemdUnit)
		_ = handleDaemonStop()
		return nil
	}
	if err := s.stop(); err != nil {
		return err
	}
	if err := os.Remove(s.plist); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
