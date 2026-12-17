package paths

import (
	"path/filepath"
	"testing"
)

func TestRootDirAndForDirHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AIRHELM_DIR", "")

	wantDefault := filepath.Join(home, ".airhelm")
	if got := DefaultRootDir(); got != wantDefault {
		t.Fatalf("DefaultRootDir() = %q, want %q", got, wantDefault)
	}
	if got := RootDir(); got != wantDefault {
		t.Fatalf("RootDir() = %q, want %q", got, wantDefault)
	}
	if !IsDefaultRoot() {
		t.Fatal("expected IsDefaultRoot() == true")
	}

	custom := filepath.Join(t.TempDir(), ".airhelm-public")
	t.Setenv("AIRHELM_DIR", custom)
	if got := RootDir(); got != custom {
		t.Fatalf("RootDir() with AIRHELM_DIR = %q, want %q", got, custom)
	}
	if IsDefaultRoot() {
		t.Fatal("expected IsDefaultRoot() == false when AIRHELM_DIR is custom")
	}
	if got := ConfigPath(); got != filepath.Join(custom, "config.yaml") {
		t.Fatalf("ConfigPath() = %q", got)
	}
	if got := CredsDir(); got != filepath.Join(custom, "creds") {
		t.Fatalf("CredsDir() = %q", got)
	}
	if got := DaemonLogPath(); got != filepath.Join(custom, "logs", "daemon.log") {
		t.Fatalf("DaemonLogPath() = %q", got)
	}

	explicit := filepath.Join(t.TempDir(), "explicit")
	if got := ConfigPathForDir(explicit); got != filepath.Join(explicit, "config.yaml") {
		t.Fatalf("ConfigPathForDir() = %q", got)
	}
	if got := TaskSessionDirForDir(explicit, "T-1/2"); got != filepath.Join(explicit, "run", "sessions", "t-1_2") {
		t.Fatalf("TaskSessionDirForDir() = %q", got)
	}
}
