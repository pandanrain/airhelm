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
	dshHome := t.TempDir()
	t.Setenv("DSH_HOME", dshHome)

	// Empty DSH_HOME should succeed cleanly with 0 sessions
	emptySessions, err := ScanSessions(time.Now().Add(-90 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("ScanSessions on empty home failed: %v", err)
	}
	if len(emptySessions) != 0 {
		t.Fatalf("expected 0 sessions on empty home, got %d", len(emptySessions))
	}

	sid := "sess-scan-test-1"
	projPath := ProjectionPath(sid)
	if err := os.MkdirAll(filepath.Dir(projPath), 0755); err != nil {
		t.Fatal(err)
	}
	createdMs := time.Now().Add(-10 * time.Minute).UnixMilli()
	projJSON := `{"version":7,"record":{"identity":{"formatVersion":4,"createdAt":` +
		strings.TrimSpace(time.UnixMilli(createdMs).Format("1794500000000")) +
		`,"cwd":"/tmp/demo-repo"},"rows":{"title":{"val":"Fix cache invalidation"},"turnOutline":{"val":{"turns":[{"turn":1,"prompt":"check bug","response":"done"}]}}}}}`
	if err := os.WriteFile(projPath, []byte(projJSON), 0644); err != nil {
		t.Fatal(err)
	}

	sessions, err := ScanSessions(time.Now().Add(-90 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("ScanSessions failed: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != sid || sessions[0].Title != "Fix cache invalidation" {
		t.Fatalf("unexpected scanned sessions: %#v", sessions)
	}

	detail, err := ReadSessionDetail(sessions[0].ID)
	if err != nil {
		t.Fatalf("ReadSessionDetail failed: %v", err)
	}
	if detail.Title != "Fix cache invalidation" || len(detail.Turns) != 1 {
		t.Fatalf("unexpected session detail: %#v", detail)
	}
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
