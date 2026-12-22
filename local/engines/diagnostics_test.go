package engines

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverWithDiagnostics(t *testing.T) {
	root := t.TempDir()
	enginesRoot := filepath.Join(root, "engines")

	// 1. Healthy engine
	okDir := filepath.Join(enginesRoot, "custom_ok")
	if err := os.MkdirAll(okDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(okDir, "run.sh"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(okDir, "engine.yaml"), []byte("id: custom_ok\nname: Custom OK\ncommand: [sh, ./run.sh]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 2. Reserved ID
	reservedDir := filepath.Join(enginesRoot, "reserved_codex")
	if err := os.MkdirAll(reservedDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reservedDir, "engine.yaml"), []byte("id: codex\ncommand: [sh, ./run.sh]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 3. Missing script
	missingScriptDir := filepath.Join(enginesRoot, "missing_script")
	if err := os.MkdirAll(missingScriptDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(missingScriptDir, "engine.yaml"), []byte("id: missing_script\ncommand: [sh, ./nope.sh]\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManagerForDir(root, "")
	manifests, issues := mgr.DiscoverWithDiagnostics()

	if len(manifests) != 2 {
		t.Fatalf("expected 2 manifests (custom_ok + missing_script with diagnostic warning), got %d", len(manifests))
	}

	issueByDir := make(map[string]string)
	for _, iss := range issues {
		issueByDir[iss.DirName] = iss.Code
	}
	if issueByDir["reserved_codex"] != "reserved_id" {
		t.Errorf("expected reserved_id for reserved_codex, got %q", issueByDir["reserved_codex"])
	}
	if issueByDir["missing_script"] != "missing_script" {
		t.Errorf("expected missing_script for missing_script, got %q", issueByDir["missing_script"])
	}
}
