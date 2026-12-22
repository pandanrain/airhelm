package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverWithDiagnostics(t *testing.T) {
	root := t.TempDir()
	pluginsRoot := filepath.Join(root, "plugins")

	// 1. Healthy plugin
	healthyDir := filepath.Join(pluginsRoot, "healthy")
	if err := os.MkdirAll(healthyDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(healthyDir, "run.sh"), []byte("#!/bin/sh\necho '[]'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(healthyDir, "plugin.yaml"), []byte("id: healthy\nname: Healthy\ncommand: [sh, ./run.sh]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 2. Missing manifest dir
	if err := os.MkdirAll(filepath.Join(pluginsRoot, "empty_dir"), 0755); err != nil {
		t.Fatal(err)
	}

	// 3. Invalid YAML
	badYAMLDir := filepath.Join(pluginsRoot, "bad_yaml")
	if err := os.MkdirAll(badYAMLDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badYAMLDir, "plugin.yaml"), []byte("id: [broken\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 4. Escaping command arg
	escapeDir := filepath.Join(pluginsRoot, "escape_cmd")
	if err := os.MkdirAll(escapeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "plugin.yaml"), []byte("id: escape_cmd\ncommand: [sh, ../outside.sh]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 5. Missing UI file when ui is configured
	badUIDir := filepath.Join(pluginsRoot, "bad_ui")
	if err := os.MkdirAll(badUIDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badUIDir, "run.sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badUIDir, "plugin.yaml"), []byte("id: bad_ui\ncommand: [sh, ./run.sh]\nui: ./missing.html\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManagerForDir(root, "")
	manifests, issues := mgr.DiscoverWithDiagnostics()

	if len(manifests) != 2 {
		t.Fatalf("expected 2 loadable manifests (healthy + bad_ui with warning), got %d", len(manifests))
	}

	issueByDir := make(map[string]string)
	for _, iss := range issues {
		issueByDir[iss.DirName] = iss.Code
	}
	expected := map[string]string{
		"empty_dir":  "missing_manifest",
		"bad_yaml":   "invalid_yaml",
		"escape_cmd": "invalid_command",
		"bad_ui":     "invalid_ui",
	}
	for dir, code := range expected {
		if got := issueByDir[dir]; got != code {
			t.Errorf("dir %q: expected issue code %q, got %q (all issues: %+v)", dir, code, got, issues)
		}
	}
}
