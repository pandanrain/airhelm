package deepseekclient

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestScanSessions(t *testing.T) {
	if !IsAppInstalled() {
		t.Skip("本地未安装 DeepSeek Harness.app，跳过测试")
	}

	sessions, err := ScanSessions(time.Now().Add(-90 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("ScanSessions 失败: %v", err)
	}

	t.Logf("成功扫描到 %d 个 DeepSeek Harness 有效会话:", len(sessions))
	for _, s := range sessions {
		t.Logf(" - [%s] Title=%s | Cwd=%s | Model=%s | Turns=%d | UpdatedAt=%s",
			s.ID, s.Title, s.Cwd, s.Model, s.TurnsCount, s.UpdatedAt.Format("2006-01-02 15:04:05"))
	}

	if len(sessions) == 0 {
		t.Log("警告: 未检测到任何会话，请确保 DeepSeek Harness 曾启动过")
		return
	}

	// 验证第一个会话详情读取
	detail, err := ReadSessionDetail(sessions[0].ID)
	if err != nil {
		t.Fatalf("ReadSessionDetail 失败: %v", err)
	}
	t.Logf("读取详情成功: %s, 共 %d 轮对话", detail.Title, len(detail.Turns))
}

func TestLookDshPath(t *testing.T) {
	p, err := LookDshPath()
	if err != nil {
		t.Logf("LookDshPath 返回: %v", err)
	} else {
		t.Logf("成功探查到 dsh 路径: %s", p)
	}
}

func TestIsSessionLockedUpdateTitleAndDeleteSession(t *testing.T) {
	dshHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)

	cwd := "/Users/test/workspace/demo"
	sid := "session-flock-test-1"

	projPath := ProjectionPath(sid)
	if err := os.MkdirAll(filepath.Dir(projPath), 0755); err != nil {
		t.Fatal(err)
	}
	projJSON := `{"version":7,"record":{"identity":{"formatVersion":4,"createdAt":1794500000000,"cwd":"` + cwd + `"},"rows":{"title":{"val":"原标题"},"turnOutline":{"val":{"turns":[{"turn":1,"prompt":"hi","response":"ok"}]}}}}}`
	if err := os.WriteFile(projPath, []byte(projJSON), 0644); err != nil {
		t.Fatal(err)
	}

	lockPath := SessionLockPath(sid, cwd)
	if err := os.MkdirAll(filepath.Dir(lockPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockPath, nil, 0644); err != nil {
		t.Fatal(err)
	}

	// Leftover 0-byte lock file without an active flock must NOT report locked.
	if IsSessionLocked(sid, cwd) {
		t.Fatalf("stale unlocked session.lock should not be treated as locked")
	}

	// Hold an active advisory flock to simulate a live DeepSeek host process.
	holder, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = holder.Close()
		t.Fatalf("flock failed: %v", err)
	}

	if !IsSessionLocked(sid, cwd) {
		_ = syscall.Flock(int(holder.Fd()), syscall.LOCK_UN)
		_ = holder.Close()
		t.Fatalf("expected active flock to report locked")
	}
	if err := DeleteSession(sid, cwd); err == nil {
		_ = syscall.Flock(int(holder.Fd()), syscall.LOCK_UN)
		_ = holder.Close()
		t.Fatalf("expected DeleteSession to reject actively locked session")
	}

	_ = syscall.Flock(int(holder.Fd()), syscall.LOCK_UN)
	_ = holder.Close()

	if IsSessionLocked(sid, cwd) {
		t.Fatalf("expected released flock to report unlocked")
	}

	if err := UpdateSessionTitle(sid, "重命名后的标题"); err != nil {
		t.Fatalf("UpdateSessionTitle failed: %v", err)
	}
	detail, err := ReadSessionDetail(sid)
	if err != nil {
		t.Fatalf("ReadSessionDetail failed: %v", err)
	}
	if detail.Title != "重命名后的标题" || len(detail.Turns) != 1 || detail.Cwd != cwd {
		t.Fatalf("unexpected detail after title update: %#v", detail)
	}
	raw, err := os.ReadFile(projPath)
	if err != nil || !strings.Contains(string(raw), `"turnOutline"`) {
		t.Fatalf("expected projection fields to be preserved, got %q (%v)", string(raw), err)
	}

	if err := DeleteSession(sid, ""); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if _, err := os.Stat(projPath); !os.IsNotExist(err) {
		t.Fatalf("expected projection file to be deleted")
	}
	if _, err := os.Stat(filepath.Dir(lockPath)); !os.IsNotExist(err) {
		t.Fatalf("expected session directory to be deleted")
	}
}
