package binutil

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// SafeInstallBinary 安全原子替换二进制文件，并对 macOS (Darwin) 执行代码签名保护，避免 AMFI 杀进程
func SafeInstallBinary(srcPath, targetPath, signID string) error {
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("打开源文件失败: %w", err)
	}
	defer srcFile.Close()

	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return fmt.Errorf("创建目标目录失败: %w", err)
	}

	tmpFile, err := os.CreateTemp(targetDir, ".airhelm-install-*.tmp")
	if err != nil {
		return fmt.Errorf("创建暂存文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if _, err := os.Stat(tmpPath); err == nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, srcFile); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("写入暂存文件失败: %w", err)
	}
	if err := tmpFile.Chmod(0755); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("赋予执行权限失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭暂存文件失败: %w", err)
	}

	if runtime.GOOS == "darwin" && signID != "" {
		cmd := exec.Command("codesign", "-s", "-", "-f", "-i", signID, tmpPath)
		_ = cmd.Run()
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("原子替换文件失败: %w", err)
	}
	return nil
}

// ResolveInstallTargetDir 返回适合安装二进制的目标目录 (/usr/local/bin 或 ~/.local/bin)
func ResolveInstallTargetDir(home string) string {
	targetBinDir := "/usr/local/bin"
	if info, err := os.Stat(targetBinDir); err == nil && info.IsDir() {
		probe, err := os.CreateTemp(targetBinDir, ".airhelm-write-check-*")
		if err == nil {
			name := probe.Name()
			_ = probe.Close()
			_ = os.Remove(name)
			return targetBinDir
		}
	}
	return filepath.Join(home, ".local", "bin")
}

// DownloadAndInstall downloads and atomically installs the specified binary from the relay server.
func DownloadAndInstall(binaryName, serverURL, signID string) (string, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", fmt.Errorf("无法获取用户主目录: %w", err)
	}
	if serverURL == "" {
		return "", "", fmt.Errorf("未配置 Airhelm 服务端地址，请先执行 `airhelm pair --server <url>`")
	}

	targetBin := filepath.Join(ResolveInstallTargetDir(home), binaryName)

	downloadURL := fmt.Sprintf("%s/downloads/%s?os=%s&arch=%s", serverURL, binaryName, runtime.GOOS, runtime.GOARCH)
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return "", "", fmt.Errorf("请求下载失败 (%s): %w", downloadURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("远端暂未发布 %s (%s/%s, HTTP %d)", binaryName, runtime.GOOS, runtime.GOARCH, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil || len(data) < 1<<20 {
		return "", "", fmt.Errorf("下载 %s 二进制大小异常", binaryName)
	}

	tmp, err := os.CreateTemp("", binaryName+"-dl-*")
	if err != nil {
		return "", "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", "", err
	}
	_ = tmp.Close()

	if err := SafeInstallBinary(tmpPath, targetBin, signID); err != nil {
		return "", "", err
	}
	return targetBin, "remote", nil
}
