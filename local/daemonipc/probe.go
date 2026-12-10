package daemonipc

import (
	"context"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/paths"
)

// GetSocketPath 获取本地 IPC Unix Domain Socket 路径 (~/.governance/run/daemon.sock)
func GetSocketPath() string {
	return paths.SocketPath("")
}

// GetLockPath 获取单实例排他文件锁路径 (~/.governance/run/daemon.lock)
func GetLockPath() string {
	return paths.LockPath("")
}

// GetLogPath 获取守护进程运行日志路径 (~/.governance/logs/daemon.log)
func GetLogPath() string {
	return paths.DaemonLogPath("")
}

// GetDaemonPID 读取锁文件中记录的活跃守护进程 PID (若未运行、未持锁或进程不存在返回 0)
func GetDaemonPID() int {
	lockPath := GetLockPath()
	if _, err := os.Stat(lockPath); os.IsNotExist(err) {
		return 0
	}

	probeFile, err := os.OpenFile(lockPath, os.O_RDWR, 0600)
	if err != nil {
		return 0
	}
	defer probeFile.Close()

	if err := syscall.Flock(int(probeFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(probeFile.Fd()), syscall.LOCK_UN)
		return 0
	}

	pidBytes, err := os.ReadFile(lockPath)
	if err != nil {
		return 0
	}
	pidStr := strings.TrimSpace(string(pidBytes))
	if pidStr == "" {
		return 0
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return 0
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return 0
	}
	return pid
}

// IsDaemonRunning 通过本地 Unix Socket 快速探测守护进程是否健康运行
func IsDaemonRunning() bool {
	sockPath := GetSocketPath()
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 600 * time.Millisecond,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/api/ipc/ping", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
