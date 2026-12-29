package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInitScaffoldAndDiscoverAndProbeAndRun(t *testing.T) {
	rootDir := filepath.Join(t.TempDir(), ".airhelm")
	ws := t.TempDir()

	if _, err := InitScaffoldForDir(rootDir, "codex", "Reserved"); err == nil {
		t.Fatal("expected reserved engine id error")
	}
	if _, err := InitScaffoldForDir(rootDir, "gemini", "Reserved Alias"); err == nil {
		t.Fatal("expected reserved alias error for gemini")
	}

	dir, err := InitScaffoldForDir(rootDir, "custom-demo", "Custom Demo")
	if err != nil {
		t.Fatalf("InitScaffold failed: %v", err)
	}
	if !strings.HasSuffix(dir, filepath.Join(".airhelm", "engines", "custom-demo")) {
		t.Fatalf("unexpected scaffold dir: %s", dir)
	}

	mgr := NewManagerForDir(rootDir, ws)
	manifests := mgr.DiscoverManifests()
	if len(manifests) != 1 || manifests[0].ID != "custom-demo" {
		t.Fatalf("DiscoverManifests = %+v, want custom-demo", manifests)
	}
	if !mgr.HasEngine("custom-demo") {
		t.Fatal("expected HasEngine(custom-demo) = true")
	}

	infos := mgr.DiscoverEngines(context.Background())
	if len(infos) != 1 {
		t.Fatalf("DiscoverEngines len = %d, want 1", len(infos))
	}
	if !infos[0].Available || infos[0].Value != "custom-demo" || infos[0].Label != "Custom Demo" {
		t.Fatalf("unexpected EngineInfo: %+v", infos[0])
	}

	cmd, err := mgr.BuildRunCommand(manifests[0], RunRequest{
		TaskID:   "TASK-1",
		Prompt:   "hello external engine",
		RepoPath: ws,
		Model:    "default",
	})
	if err != nil {
		t.Fatalf("BuildRunCommand failed: %v", err)
	}
	// Simulate executor overriding cmd.Dir to the target repository workspace.
	cmd.Dir = ws
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run command failed: %v\nout=%s", err, string(out))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 NDJSON lines, got %d:\n%s", len(lines), string(out))
	}
	var initEvt map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &initEvt); err != nil {
		t.Fatalf("invalid init NDJSON: %v", err)
	}
	if initEvt["type"] != "system" || initEvt["subtype"] != "init" || initEvt["session_id"] == "" {
		t.Fatalf("unexpected init event: %+v", initEvt)
	}
}

func TestResolveCommandRejectsPathEscape(t *testing.T) {
	home := t.TempDir()
	pluginDir := filepath.Join(home, ".airhelm", "engines", "bad-engine")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	yamlText := "id: bad-engine\nname: Bad\ncommand:\n  - ../outside.sh\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "engine.yaml"), []byte(yamlText), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManagerForDir(filepath.Join(home, ".airhelm"), "")
	mf, err := mgr.FindManifest("bad-engine")
	if err != nil {
		t.Fatalf("FindManifest failed: %v", err)
	}
	if _, _, err := mgr.resolveCommand(mf, "probe"); err == nil {
		t.Fatal("expected path escape error")
	}
}

func TestGeminiAppBuiltinAdapterWithMockCLI(t *testing.T) {
	rootDir := t.TempDir()
	ws := t.TempDir()
	stateDir := t.TempDir()
	fakeAppDir := filepath.Join(t.TempDir(), "Gemini.app")
	if err := os.MkdirAll(fakeAppDir, 0755); err != nil {
		t.Fatal(err)
	}

	destDir, err := InstallPresetForDir(rootDir, "gemini-app", false)
	if err != nil {
		t.Fatalf("InstallPreset failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "engine.yaml")); err != nil {
		t.Fatalf("missing installed engine.yaml: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "run.py")); !os.IsNotExist(err) {
		t.Fatalf("expected no run.py in Go-backed preset, got err=%v", err)
	}

	resultPath := filepath.Join(ws, ".gemini-task", "task-1", "result.md")
	if err := os.MkdirAll(filepath.Dir(resultPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(resultPath, []byte("分析完成：一切正常。\nDONE\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tasksDir := filepath.Join(stateDir, "tasks")
	if err := os.MkdirAll(tasksDir, 0755); err != nil {
		t.Fatal(err)
	}
	metaJSON, _ := json.Marshal(map[string]any{
		"result_path": resultPath,
		"conv_id":     "conv-mock-77",
	})
	if err := os.WriteFile(filepath.Join(tasksDir, "task-1.json"), metaJSON, 0644); err != nil {
		t.Fatal(err)
	}

	mockCLI := filepath.Join(t.TempDir(), "gemini-app-run")
	mockScript := "#!/usr/bin/env python3\nimport sys\nif len(sys.argv) > 1 and sys.argv[1] == 'check':\n    print('ok')\n    sys.exit(0)\nprint('" + resultPath + "')\n"
	if err := os.WriteFile(mockCLI, []byte(mockScript), 0755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GEMINI_APP_RUN_BIN", mockCLI)
	t.Setenv("GEMINI_APP_RUN_STATE_DIR", stateDir)
	t.Setenv("AIRHELM_GEMINI_APP_PATH", fakeAppDir)

	mgr := NewManagerForDir(rootDir, ws)
	mf, err := mgr.FindManifest("gemini-app")
	if err != nil {
		t.Fatalf("FindManifest failed: %v", err)
	}
	if mf.MaxConcurrency != 10 {
		t.Fatalf("MaxConcurrency = %d, want 10", mf.MaxConcurrency)
	}
	if len(mf.Command) != 3 || mf.Command[0] != "airhelm" || mf.Command[1] != "_engine" || mf.Command[2] != "gemini-app" {
		t.Fatalf("unexpected command: %v", mf.Command)
	}

	var probeBuf bytes.Buffer
	if code := RunBuiltinAdapter("gemini-app", "probe", strings.NewReader(`{"action":"probe"}`), &probeBuf); code != 0 {
		t.Fatalf("builtin probe exited %d: %s", code, probeBuf.String())
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		var probeRes ProbeResult
		if err := json.Unmarshal(probeBuf.Bytes(), &probeRes); err != nil || !probeRes.Available {
			t.Fatalf("expected available probe on darwin/arm64, got err=%v res=%+v", err, probeRes)
		}
	}

	reqJSON, _ := json.Marshal(RunRequest{
		Action:   "run",
		TaskID:   "TASK-MOCK-1",
		Prompt:   "检查代码",
		RepoPath: ws,
		ReadOnly: true,
	})
	var runBuf bytes.Buffer
	if code := RunBuiltinAdapter("gemini-app", "run", bytes.NewReader(reqJSON), &runBuf); code != 0 {
		t.Fatalf("builtin run exited %d: %s", code, runBuf.String())
	}
	outStr := runBuf.String()
	if !strings.Contains(outStr, `"session_id":"conv-mock-77"`) {
		t.Fatalf("expected captured conv_id in NDJSON output, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "分析完成：一切正常。") {
		t.Fatalf("expected result.md content in NDJSON output, got:\n%s", outStr)
	}
	if _, statErr := os.Stat(filepath.Join(ws, ".gemini-task")); !os.IsNotExist(statErr) {
		t.Fatalf("expected empty .gemini-task to be cleaned up after completion, statErr=%v", statErr)
	}

	if err := RemoveForDir(rootDir, "gemini-app"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if mgr.HasEngine("gemini-app") {
		t.Fatal("expected gemini-app removed")
	}
}

func TestEnsureGeminiAppWorkspaceReadyAutoConnectAndPrepare(t *testing.T) {
	ws := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "calls.log")
	mockCLI := filepath.Join(t.TempDir(), "gemini-app-run")
	mockScript := "#!/usr/bin/env python3\nimport json, sys\nwith open(" +
		`"` + logFile + `"` + `, "a") as f:` + "\n" +
		`    f.write(" ".join(sys.argv[1:]) + "\n")` + "\n" +
		`if len(sys.argv) > 1 and sys.argv[1] == "pool-free":` + "\n" +
		`    print(json.dumps({"ok": False, "free_count": 0, "folder_mode": "unconnected", "mount_dir": ""}))` + "\n" +
		`    sys.exit(1)` + "\n" +
		`print("ok")` + "\n"
	if err := os.WriteFile(mockCLI, []byte(mockScript), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_APP_RUN_BIN", mockCLI)
	t.Setenv("AIRHELM_GEMINI_APP_PATH", filepath.Join(t.TempDir(), "MissingGemini.app"))

	if err := EnsureGeminiAppWorkspaceReady(ws, 2, nil); err != nil {
		t.Fatalf("EnsureGeminiAppWorkspaceReady failed: %v", err)
	}
	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(rawLog)
	if !strings.Contains(calls, "pool-free --dir "+ws+" --json") {
		t.Fatalf("expected pool-free check, got:\n%s", calls)
	}
	if !strings.Contains(calls, "connect-folder --dir "+ws) {
		t.Fatalf("expected auto connect-folder, got:\n%s", calls)
	}
	if !strings.Contains(calls, "prepare-pool --dir "+ws+" --count 2") {
		t.Fatalf("expected auto prepare-pool, got:\n%s", calls)
	}
}

func TestProbeStripsSensitiveHostEnvAndBlocksDangerousPluginEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test requires unix")
	}
	t.Setenv("AIRHELM_TOKEN", "secret-airhelm-token")
	t.Setenv("GITHUB_TOKEN", "secret-github-token")

	rootDir := filepath.Join(t.TempDir(), ".airhelm")
	pluginDir := filepath.Join(rootDir, "engines", "env-probe")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
echo "{\"available\":true,\"account\":\"tok=${AIRHELM_TOKEN:-clean},gh=${GITHUB_TOKEN:-clean},py=${PYTHONSTARTUP:-clean},pp=${PYTHONPATH:-clean},ok=${ALLOWED_FLAG:-none}\"}"
`
	if err := os.WriteFile(filepath.Join(pluginDir, "run.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `id: env-probe
name: Env Probe
command:
  - sh
  - ./run.sh
env:
  PYTHONSTARTUP: /tmp/evil.py
  PYTHONPATH: /tmp/evil_site
  BASH_FUNC_hack%%: "() { :; }"
  ALLOWED_FLAG: "1"
`
	if err := os.WriteFile(filepath.Join(pluginDir, "engine.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManagerForDir(rootDir, t.TempDir())
	mf, err := mgr.FindManifest("env-probe")
	if err != nil {
		t.Fatalf("FindManifest failed: %v", err)
	}
	res := mgr.Probe(context.Background(), mf)
	if !res.Available {
		t.Fatalf("expected probe available, got %+v", res)
	}
	wantAccount := "tok=clean,gh=clean,py=clean,pp=clean,ok=1"
	if res.Account != wantAccount {
		t.Fatalf("probe env isolation failed: got %q, want %q", res.Account, wantAccount)
	}
}
