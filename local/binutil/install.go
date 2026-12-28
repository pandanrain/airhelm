package binutil

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

const DefaultGitHubRepo = proto.DefaultGitHubRepo

var githubReleaseBaseURL = proto.GitHubReleaseBaseURL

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
		_, _, _ = SignBinary(tmpPath, signID, IsInteractiveSession())
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("原子替换文件失败: %w", err)
	}
	return nil
}

// ResolveInstallTargetDir 返回适合安装二进制的目标目录 (/usr/local/bin 或 ~/.local/bin)
func isDirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	probe, err := os.CreateTemp(dir, ".airhelm-write-check-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

func ResolveInstallTargetDir(home string) string {
	targetBinDir := "/usr/local/bin"
	if isDirWritable(targetBinDir) {
		return targetBinDir
	}
	return filepath.Join(home, ".local", "bin")
}

func resolveUpdateTargetPathForExec(execPath, binaryName, home string) string {
	if execPath != "" {
		if resolved, err := filepath.EvalSymlinks(execPath); err == nil && resolved != "" {
			execPath = resolved
		}
		base := filepath.Base(execPath)
		if base == binaryName || (runtime.GOOS == "windows" && strings.EqualFold(base, binaryName+".exe")) {
			if isDirWritable(filepath.Dir(execPath)) {
				return execPath
			}
		}
	}
	return filepath.Join(ResolveInstallTargetDir(home), binaryName)
}

// ResolveUpdateTargetPath prefers replacing the currently running binary in place
// (e.g. /Applications/Airhelm.app/Contents/MacOS/airhelm) when writable, falling back
// to the default install directory.
func ResolveUpdateTargetPath(binaryName, home string) string {
	execPath, _ := os.Executable()
	return resolveUpdateTargetPathForExec(execPath, binaryName, home)
}

func isLoopbackServerURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return true
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func resolveGitHubRepo() string {
	return proto.ResolveGitHubRepo()
}

func extractBinaryFromTarGz(archive []byte, binaryName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("解压发布包失败: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取 tar 归档失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) == binaryName {
			return io.ReadAll(io.LimitReader(tr, 128<<20))
		}
	}
	return nil, fmt.Errorf("发布包中未找到 %s 二进制", binaryName)
}

func installBinaryBytes(data []byte, binaryName, targetBin, signID string) error {
	if len(data) < 1<<20 {
		return fmt.Errorf("下载 %s 二进制大小异常 (%d bytes)", binaryName, len(data))
	}
	tmp, err := os.CreateTemp("", binaryName+"-dl-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return SafeInstallBinary(tmpPath, targetBin, signID)
}

func downloadFromRelay(client *http.Client, serverURL, binaryName string) ([]byte, error) {
	downloadURL := fmt.Sprintf("%s/downloads/%s?os=%s&arch=%s", strings.TrimRight(serverURL, "/"), binaryName, runtime.GOOS, runtime.GOARCH)
	resp, err := client.Get(downloadURL)
	if err != nil {
		return nil, fmt.Errorf("请求中继下载失败 (%s): %w", downloadURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("中继暂未发布 %s (%s/%s, HTTP %d)", binaryName, runtime.GOOS, runtime.GOARCH, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 128<<20))
}

// DownloadFromGitHubRelease downloads the named binary from the latest GitHub Release tarball.
func DownloadFromGitHubRelease(client *http.Client, binaryName string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	data, _, err := downloadFromGitHubRelease(client, binaryName)
	return data, err
}

func downloadFromGitHubRelease(client *http.Client, binaryName string) ([]byte, string, error) {
	repo := resolveGitHubRepo()
	assetName := fmt.Sprintf("airhelm-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	base := strings.TrimRight(githubReleaseBaseURL, "/")
	downloadURL := fmt.Sprintf("%s/%s/releases/latest/download/%s", base, repo, assetName)

	resp, err := client.Get(downloadURL)
	if err != nil {
		return nil, "", fmt.Errorf("请求 GitHub Release 失败 (%s): %w", downloadURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GitHub Release 暂未发布 %s (HTTP %d)", assetName, resp.StatusCode)
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return nil, "", fmt.Errorf("下载发布包失败: %w", err)
	}
	if err := verifyGitHubArchiveChecksum(client, base, repo, assetName, archive); err != nil {
		return nil, "", err
	}
	binData, err := extractBinaryFromTarGz(archive, binaryName)
	if err != nil {
		return nil, "", err
	}
	return binData, "github:" + repo, nil
}

func verifyGitHubArchiveChecksum(client *http.Client, base, repo, assetName string, archive []byte) error {
	checksumURL := fmt.Sprintf("%s/%s/releases/latest/download/checksums.txt", base, repo)
	resp, err := client.Get(checksumURL)
	if err != nil {
		return fmt.Errorf("failed to fetch release checksums.txt: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release checksums.txt unavailable (HTTP %d)", resp.StatusCode)
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	var expected string
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("checksum entry for %s not found in checksums.txt", assetName)
	}
	sum := sha256.Sum256(archive)
	actual := hex.EncodeToString(sum[:])
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", assetName, actual, expected)
	}
	return nil
}

// DownloadAndInstall downloads and atomically installs the specified binary.
// For remote non-loopback relays, it tries the HTTPS relay mirror first and falls back to GitHub Releases.
// For local/embedded setups, it pulls directly from GitHub Releases.
func DownloadAndInstall(binaryName, serverURL, signID string) (string, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", fmt.Errorf("无法获取用户主目录: %w", err)
	}
	targetBin := ResolveUpdateTargetPath(binaryName, home)
	client := &http.Client{Timeout: 60 * time.Second}

	trimmedURL := strings.TrimSpace(serverURL)
	if trimmedURL != "" && !isLoopbackServerURL(trimmedURL) {
		if parsed, pErr := url.Parse(trimmedURL); pErr == nil && strings.EqualFold(parsed.Scheme, "https") {
			if data, rErr := downloadFromRelay(client, trimmedURL, binaryName); rErr == nil {
				if err := installBinaryBytes(data, binaryName, targetBin, signID); err == nil {
					return targetBin, "relay", nil
				}
			}
		}
	}

	data, source, err := downloadFromGitHubRelease(client, binaryName)
	if err != nil {
		return "", "", err
	}
	if err := installBinaryBytes(data, binaryName, targetBin, signID); err != nil {
		return "", "", err
	}
	return targetBin, source, nil
}
