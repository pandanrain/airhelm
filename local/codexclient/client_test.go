package codexclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func isolateCodexSystemPaths(t *testing.T, appDirs ...string) {
	t.Helper()
	origBins := codexSystemBinPaths
	origApps := codexSystemAppDirs
	codexSystemBinPaths = nil
	codexSystemAppDirs = appDirs
	t.Cleanup(func() {
		codexSystemBinPaths = origBins
		codexSystemAppDirs = origApps
	})
}

func TestLookCodexPathFindsUserInstallWithMinimalPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX executable permissions")
	}
	isolateCodexSystemPaths(t)
	userDir := t.TempDir()
	t.Setenv("HOME", userDir)
	t.Setenv("PATH", t.TempDir())
	userCLI := filepath.Join(userDir, ".local", "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(userCLI), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userCLI, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if path, err := LookCodexPath(); err != nil || path != userCLI {
		t.Fatalf("LookCodexPath() = %q, %v, want %q", path, err, userCLI)
	}
}

func TestLookCodexPathPrefersNewerDaemonReleaseOverPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell scripts")
	}
	isolateCodexSystemPaths(t)
	homeDir := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("PATH", pathDir)

	oldBin := filepath.Join(pathDir, "codex")
	if err := os.WriteFile(oldBin, []byte("#!/bin/sh\necho 'codex-cli 0.171.0'\n"), 0700); err != nil {
		t.Fatal(err)
	}

	newerDaemonBin := filepath.Join(homeDir, ".codex", "packages", "app-server-daemon", "releases", "0.172.0-aarch64-apple-darwin", "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(newerDaemonBin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newerDaemonBin, []byte("#!/bin/sh\necho 'codex-cli 0.172.0'\n"), 0700); err != nil {
		t.Fatal(err)
	}

	if path, err := LookCodexPath(); err != nil || path != newerDaemonBin {
		t.Fatalf("LookCodexPath() = %q, %v, want %q", path, err, newerDaemonBin)
	}

	// 若 PATH 中版本更新，则应继续优先 PATH 中的新版
	if err := os.WriteFile(oldBin, []byte("#!/bin/sh\necho 'codex-cli 0.173.0'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if path, err := LookCodexPath(); err != nil || path != oldBin {
		t.Fatalf("LookCodexPath() = %q, %v, want %q", path, err, oldBin)
	}
}

func TestLookCodexPathPrefersNewerBundledChatGPTCLIOverPATH(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS app bundle lookup test")
	}
	homeDir := t.TempDir()
	pathDir := t.TempDir()
	appsDir := t.TempDir()
	isolateCodexSystemPaths(t, appsDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("PATH", pathDir)

	oldBin := filepath.Join(pathDir, "codex")
	if err := os.WriteFile(oldBin, []byte("#!/bin/sh\necho 'codex-cli 0.133.0'\n"), 0700); err != nil {
		t.Fatal(err)
	}

	bundledBin := filepath.Join(appsDir, "ChatGPT.app", "Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex")
	if err := os.MkdirAll(filepath.Dir(bundledBin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundledBin, []byte("#!/bin/sh\necho 'codex-cli 0.180.0-alpha.5.1'\n"), 0700); err != nil {
		t.Fatal(err)
	}

	path, ver, err := ResolveCodexBinary()
	if err != nil {
		t.Fatalf("ResolveCodexBinary() error = %v", err)
	}
	if path != bundledBin {
		t.Fatalf("ResolveCodexBinary() path = %q, want %q", path, bundledBin)
	}
	if ver != "codex-cli 0.180.0-alpha.5.1" {
		t.Fatalf("ResolveCodexBinary() ver = %q, want %q", ver, "codex-cli 0.180.0-alpha.5.1")
	}

	// 若 PATH 中版本更新，则切回 PATH
	if err := os.WriteFile(oldBin, []byte("#!/bin/sh\necho 'codex-cli 0.181.0'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got, err := LookCodexPath(); err != nil || got != oldBin {
		t.Fatalf("LookCodexPath() = %q, %v, want %q", got, err, oldBin)
	}
}

func TestCodexClientLive(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil {
		t.Skip("本地未安装 codex，跳过集成测试")
	}

	client, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient 失败: %v", err)
	}
	defer client.Close()

	if !client.IsAlive() {
		t.Fatalf("client.IsAlive 应为 true")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. ListThreads
	threads, err := client.ListThreads(ctx, &ThreadListParams{Limit: 5})
	if err != nil {
		t.Fatalf("ListThreads 失败: %v", err)
	}
	t.Logf("成功通过 app-server 检索到 %d 条原生会话", len(threads))
	for _, th := range threads {
		t.Logf(" - [%s] %s (model: %s, turns: %d)", th.ID, th.Name, th.Model, th.TurnsCount)
	}

	// 2. StartThread
	newThread, err := client.StartThread(ctx, "/tmp", "gpt-5.6-terra")
	if err != nil {
		// 某些模型可能需要特定权限，尝试默认
		newThread, err = client.StartThread(ctx, "/tmp", "")
	}
	if err != nil {
		t.Fatalf("StartThread 失败: %v", err)
	}
	t.Logf("成功通过 app-server 创建新 Thread: %s", newThread.ID)

	// 3. SetThreadName
	testTitle := "自动化测试会话-AppServer"
	if err := client.SetThreadName(ctx, newThread.ID, testTitle); err != nil {
		t.Fatalf("SetThreadName 失败: %v", err)
	}
	t.Logf("成功原生重命名会话: %s", testTitle)

	// 4. ReadThread
	detail, err := client.ReadThread(ctx, newThread.ID, false)
	if err != nil {
		t.Fatalf("ReadThread 失败: %v", err)
	}
	if detail.Name != testTitle {
		t.Errorf("ReadThread 标题期望 %s, 实际 %s", testTitle, detail.Name)
	}
	t.Logf("成功原生校验会话属性: ID=%s, Title=%s", detail.ID, detail.Name)

	// 5. DeleteThread
	if err := client.DeleteThread(ctx, newThread.ID); err != nil {
		t.Fatalf("DeleteThread 失败: %v", err)
	}
	t.Logf("成功原生删除测试会话: %s", newThread.ID)
}
