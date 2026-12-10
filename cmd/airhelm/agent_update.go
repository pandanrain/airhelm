package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/binutil"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/proto"
)

const daemonUpdateRestartWorker = "_update-restart-worker"
const agentRollbackPrefix = ".airhelm-rollback-"
const maxAgentReleaseSize = 128 << 20

func runningAgentPath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func downloadAgentRelease(client *http.Client, relay string, order proto.AgentUpdateOrder) (string, error) {
	endpoint, err := url.Parse(relay)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return "", fmt.Errorf("远程更新需要受信任的 HTTPS 中继")
	}
	endpoint = endpoint.JoinPath("downloads", "airhelm")
	endpoint.RawQuery = url.Values{"os": {runtime.GOOS}, "arch": {runtime.GOARCH}}.Encode()
	resp, err := client.Get(endpoint.String())
	if err != nil {
		return "", fmt.Errorf("下载 Agent 更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 Agent 更新包失败 (HTTP %d)", resp.StatusCode)
	}

	tmp, err := os.CreateTemp("", "airhelm-release-*")
	if err != nil {
		return "", err
	}
	valid := false
	defer func() {
		if !valid {
			_ = os.Remove(tmp.Name())
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(resp.Body, maxAgentReleaseSize+1))
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || n > maxAgentReleaseSize || n < 1<<20 ||
		hex.EncodeToString(hash.Sum(nil)) != order.SHA256 {
		return "", fmt.Errorf("Agent 更新包下载不完整或校验不匹配")
	}
	info, err := buildinfo.ReadFile(tmp.Name())
	if err != nil || info.Path != "github.com/pandanrain/airhelm/cmd/airhelm" {
		return "", fmt.Errorf("Agent 更新包无法识别")
	}
	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if settings["GOOS"] != runtime.GOOS || settings["GOARCH"] != runtime.GOARCH ||
		settings["vcs.revision"] != order.Revision || settings["vcs.modified"] == "true" {
		return "", fmt.Errorf("Agent 更新包与目标版本或平台不匹配")
	}
	valid = true
	return tmp.Name(), nil
}

func installRemoteAgentUpdate(relay string, order proto.AgentUpdateOrder) error {
	path, err := runningAgentPath()
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	release, err := downloadAgentRelease(client, relay, order)
	if err != nil {
		return err
	}
	defer os.Remove(release)
	if !time.Now().Before(order.ExpiresAt) {
		return fmt.Errorf("设备更新指令已过期")
	}
	if executor.GetManager().HasPendingWork() {
		return fmt.Errorf("设备有运行中或排队的任务，请在空闲时重试")
	}

	backup, err := os.CreateTemp(filepath.Dir(path), agentRollbackPrefix)
	if err != nil {
		return fmt.Errorf("无法写入当前 Agent 安装目录: %w", err)
	}
	backupPath := backup.Name()
	_ = backup.Close()
	if err := os.Remove(backupPath); err != nil {
		return err
	}
	if err := os.Link(path, backupPath); err != nil {
		return fmt.Errorf("备份当前 Agent 失败: %w", err)
	}
	if err := binutil.SafeInstallBinary(release, path, agentServiceLabel); err != nil {
		_ = os.Remove(backupPath)
		return err
	}
	cmd, err := startDetachedAgent(daemonUpdateRestartWorker, backupPath)
	if err != nil {
		return errors.Join(err, os.Rename(backupPath, path))
	}
	_ = cmd.Process.Release()
	return nil
}

func restartUpdatedAgent(backupPath string) error {
	path, err := runningAgentPath()
	if err != nil {
		return err
	}
	if filepath.Dir(backupPath) != filepath.Dir(path) || !strings.HasPrefix(filepath.Base(backupPath), agentRollbackPrefix) {
		return fmt.Errorf("Agent 更新恢复文件无效")
	}
	if err := restartAgent(); err != nil {
		if restoreErr := os.Rename(backupPath, path); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("恢复旧版 Agent 失败: %w", restoreErr))
		}
		return errors.Join(err, restartAgent())
	}
	return os.Remove(backupPath)
}
