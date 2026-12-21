package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/creds"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if len(cfg.EngineBalances) != 0 {
		t.Fatalf("默认配置不应再写入静态演示额度: %#v", cfg.EngineBalances)
	}

	// 1. Verify clean generic defaults (no pre-seeded internal company repos or relay URLs)
	if len(cfg.Repos) != 0 {
		t.Fatalf("expected clean default Repos to be empty, got: %#v", cfg.Repos)
	}
	if len(cfg.KeywordRepoMap) != 0 || len(cfg.ProductRepoMap) != 0 {
		t.Fatalf("expected clean KeywordRepoMap/ProductRepoMap to be empty, got keyword=%#v product=%#v", cfg.KeywordRepoMap, cfg.ProductRepoMap)
	}
	if cfg.RemoteControl.ServerURL != "" {
		t.Fatalf("expected empty default server URL, got: %q", cfg.RemoteControl.ServerURL)
	}

	// 2. 验证模型映射
	if m := cfg.GetEngineModel("antigravity"); m != "gemini-4-hydrogen" {
		t.Fatalf("预期 antigravity 默认模型为 gemini-4-hydrogen，实际为: %s", m)
	}

	// 3. 验证驱动引擎与余额元数据探测
	engines := cfg.DiscoverEngines()
	if len(engines) < 4 {
		t.Fatalf("预期探测至少 4 个驱动引擎，实际探测到: %d", len(engines))
	}
	foundMap := make(map[string]EngineInfo)
	for _, e := range engines {
		foundMap[e.Value] = e
	}
	for _, engKey := range []string{"antigravity", "codex", "deepseek", "codebuddy", "claude"} {
		e, ok := foundMap[engKey]
		if !ok {
			t.Fatalf("缺少驱动引擎: %s", engKey)
		}
		if e.Balance == "" {
			t.Fatalf("驱动引擎 %s 的余额/配额描述不能为空", engKey)
		}
		if e.Balance == "余额 ¥33.84" || e.Balance == "1,491.83 积分" {
			t.Fatalf("驱动引擎 %s 仍返回历史硬编码额度: %s", engKey, e.Balance)
		}
		if e.CheckedAt != "" || e.BalanceSource != "" {
			t.Fatalf("安装探测不应标记为额度查询: %#v", e)
		}
		if e.Model == "" {
			t.Fatalf("驱动引擎 %s 的对应模型名称不能为空", engKey)
		}
	}
}

func TestDiscoverReposDoesNotDeadlockOnProtectedCodexProject(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	wsRoot := filepath.Join(tmpHome, "www", "workspace")
	validRepo := filepath.Join(wsRoot, "demo-repo")
	if err := os.MkdirAll(filepath.Join(validRepo, ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	codexDir := filepath.Join(tmpHome, ".codex")
	if err := os.MkdirAll(codexDir, 0755); err != nil {
		t.Fatal(err)
	}
	protectedPath := filepath.Join(tmpHome, "Documents", "local")
	stateJSON := `{"local-projects":{"p1":{"name":"local","rootPaths":["` + filepath.ToSlash(protectedPath) + `"]},"p2":{"name":"demo-repo","rootPaths":["` + filepath.ToSlash(validRepo) + `"]}}}`
	if err := os.WriteFile(filepath.Join(codexDir, ".codex-global-state.json"), []byte(stateJSON), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := DefaultConfig()
	cfg.WorkspaceRoot = wsRoot
	cfg.Repos = map[string]RepoConfig{
		"protected-cfg": {Path: protectedPath},
	}

	done := make(chan []string, 1)
	go func() {
		done <- cfg.DiscoverAllRepos(true)
	}()

	var repos []string
	select {
	case repos = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("DiscoverAllRepos deadlocked on protected project path")
	}

	if len(repos) != 1 || repos[0] != "demo-repo" {
		t.Fatalf("unexpected discovered repos: %#v", repos)
	}
	if _, err := cfg.GetOrDiscoverRepo("local"); err == nil {
		t.Fatal("expected protected codex project lookup to fail")
	}
}

func TestDiscoverNestedAndCodexWorkspaceRootProjects(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	wsRoot := filepath.Join(tmpHome, "www", "workspace")
	nestedRepo := filepath.Join(wsRoot, "ai_gratewall_plan", "ai_novel")
	if err := os.MkdirAll(filepath.Join(nestedRepo, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	// A 1-level git repo whose internal subdirectory also contains .git should not be descended into.
	topRepo := filepath.Join(wsRoot, "kubernetes")
	if err := os.MkdirAll(filepath.Join(topRepo, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(topRepo, "vendor", "ignored-sub", ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	// Non-git project recorded only in Codex electron-saved-workspace-roots.
	codexOnlyProject := filepath.Join(tmpHome, "projects", "novel_draft")
	if err := os.MkdirAll(codexOnlyProject, 0755); err != nil {
		t.Fatal(err)
	}
	codexDir := filepath.Join(tmpHome, ".codex")
	if err := os.MkdirAll(codexDir, 0755); err != nil {
		t.Fatal(err)
	}
	stateJSON := `{"electron-owner-value:electron-saved-workspace-roots:abc":{"0":"ignored"},"electron-owner-value:active-workspace-roots:abc":["` + filepath.ToSlash(codexOnlyProject) + `"]}`
	if err := os.WriteFile(filepath.Join(codexDir, ".codex-global-state.json"), []byte(stateJSON), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &AgentConfig{
		WorkspaceRoot: wsRoot,
		Repos:         map[string]RepoConfig{},
	}

	summaries := cfg.DiscoverRepoSummaries(true)
	byName := make(map[string]RepoSummary, len(summaries))
	for _, s := range summaries {
		byName[s.Name] = s
	}

	if byName["ai_novel"].Path != nestedRepo {
		t.Fatalf("expected nested ai_novel path %q, got %+v", nestedRepo, byName["ai_novel"])
	}
	if byName["kubernetes"].Path != topRepo {
		t.Fatalf("expected top-level kubernetes path %q, got %+v", topRepo, byName["kubernetes"])
	}
	if _, exists := byName["ignored-sub"]; exists {
		t.Fatalf("did not expect subdirectory inside git repo to be discovered: %+v", byName["ignored-sub"])
	}
	if byName["novel_draft"].Path != codexOnlyProject {
		t.Fatalf("expected Codex workspace root novel_draft path %q, got %+v", codexOnlyProject, byName["novel_draft"])
	}
}

func TestLoadConfigMigratesLegacySyncInterval(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	cfgPath := GetConfigPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
		t.Fatal(err)
	}
	legacyYAML := "workspace_root: " + tmpHome + "\nremote_control:\n  server_url: https://airhelm.example.com\n  sync_interval_sec: 3\n"
	if err := os.WriteFile(cfgPath, []byte(legacyYAML), 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg.RemoteControl.SyncIntervalSec != 12 {
		t.Fatalf("expected legacy SyncIntervalSec=3 migrated to 12, got %d", cfg.RemoteControl.SyncIntervalSec)
	}
}

func TestSaveConfigPermissions(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)

	cfgPath := GetConfigPath()
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0755)
	_ = os.WriteFile(cfgPath, []byte("workspace_root: /tmp\n"), 0644)

	cfg := DefaultConfig()
	cfg.Notifications.Webhooks = []WebhookConfig{{URL: "https://hook.test", Secret: "s3cr3t"}}
	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	fi, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm&0077 != 0 {
		t.Fatalf("expected strict 0600 permissions on %s, got %o", cfgPath, perm)
	}
	di, err := os.Stat(filepath.Dir(cfgPath))
	if err != nil {
		t.Fatal(err)
	}
	if perm := di.Mode().Perm(); perm&0077 != 0 {
		t.Fatalf("expected strict 0700 permissions on config dir, got %o", perm)
	}
}

func TestRemoteControlBuildTLSConfigDefaultsStrict(t *testing.T) {
	var rc RemoteControlConfig
	tlsCfg, err := rc.BuildTLSConfig()
	if err != nil {
		t.Fatalf("BuildTLSConfig default failed: %v", err)
	}
	if tlsCfg.InsecureSkipVerify {
		t.Fatal("expected TLS certificate verification enabled by default")
	}

	rc.InsecureSkipVerify = true
	tlsCfgSkip, err := rc.BuildTLSConfig()
	if err != nil || !tlsCfgSkip.InsecureSkipVerify {
		t.Fatalf("expected explicit InsecureSkipVerify opt-in to apply, got err=%v skip=%v", err, tlsCfgSkip.InsecureSkipVerify)
	}

	rc.StrictTLS = true
	tlsCfgStrictOverride, err := rc.BuildTLSConfig()
	if err != nil || tlsCfgStrictOverride.InsecureSkipVerify {
		t.Fatalf("expected StrictTLS to override InsecureSkipVerify, got err=%v skip=%v", err, tlsCfgStrictOverride.InsecureSkipVerify)
	}
}

func TestLoadConfigRespectsExplicitServerURLAndAirhelmDir(t *testing.T) {
	tmpHome := t.TempDir()
	isolatedDir := filepath.Join(t.TempDir(), "public")
	t.Setenv("HOME", tmpHome)
	t.Setenv("AIRHELM_DIR", "")

	// Default dir has a loopback device credential that must not affect AIRHELM_DIR or config.yaml.
	if err := creds.SaveDeviceCredsForDir(filepath.Join(tmpHome, ".airhelm"), &creds.DeviceCreds{
		ServerURL:    "http://127.0.0.1:6790",
		DeviceID:     "default-dev",
		DeviceSecret: "sec-default",
	}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("AIRHELM_DIR", isolatedDir)
	if err := creds.SaveDeviceCreds(&creds.DeviceCreds{
		ServerURL:    "http://127.0.0.1:6791",
		DeviceID:     "pub-dev",
		DeviceSecret: "sec-pub",
	}); err != nil {
		t.Fatal(err)
	}

	cfgPath := GetConfigPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
		t.Fatal(err)
	}
	yamlCfg := "workspace_root: " + tmpHome + "\nremote_control:\n  server_url: https://relay.example.com\n  sync_interval_sec: 12\n"
	if err := os.WriteFile(cfgPath, []byte(yamlCfg), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if cfg.RemoteControl.ServerURL != "https://relay.example.com" {
		t.Fatalf("ServerURL = %q, want https://relay.example.com", cfg.RemoteControl.ServerURL)
	}

	// config.yaml is the single source of truth: omitting server_url must stay empty rather than reading agent-device.json.
	yamlNoURL := "workspace_root: " + tmpHome + "\nremote_control:\n  sync_interval_sec: 12\n"
	if err := os.WriteFile(cfgPath, []byte(yamlNoURL), 0600); err != nil {
		t.Fatal(err)
	}
	cfgEmpty, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig empty server_url failed: %v", err)
	}
	if cfgEmpty.RemoteControl.ServerURL != "" {
		t.Fatalf("ServerURL = %q, want empty when config.yaml omits server_url", cfgEmpty.RemoteControl.ServerURL)
	}
}

func TestInitWorkspaceProject(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("AIRHELM_DIR", "")

	wsRoot := filepath.Join(tmpHome, "workspace")
	cfg := DefaultConfig()
	cfg.WorkspaceRoot = wsRoot
	cfg.Repos = map[string]RepoConfig{}

	// Reject traversal / invalid names.
	for _, bad := range []string{"", ".", "..", "../evil", "foo/bar", "a\\b"} {
		if _, err := cfg.InitWorkspaceProject(bad); err == nil {
			t.Fatalf("expected error for invalid name %q", bad)
		}
	}

	rc, err := cfg.InitWorkspaceProject("brand-new-app")
	if err != nil {
		t.Fatalf("InitWorkspaceProject failed: %v", err)
	}
	wantDir := filepath.Join(wsRoot, "brand-new-app")
	if rc.Path != wantDir || rc.BaseBranch != "main" {
		t.Fatalf("unexpected repo config: %+v", rc)
	}
	if _, err := os.Stat(filepath.Join(wantDir, ".git")); err != nil {
		t.Fatalf("expected initialized .git directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wantDir, "README.md")); err != nil {
		t.Fatalf("expected README.md in initialized repo: %v", err)
	}

	// Verify duplicate / existing directory fails safely.
	if _, err := cfg.InitWorkspaceProject("brand-new-app"); err == nil {
		t.Fatalf("expected duplicate InitWorkspaceProject to fail")
	}

	// Verify persisted config reloads with the new repo and DiscoverAllRepos includes it.
	reloaded, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if reloaded.Repos["brand-new-app"].Path != wantDir {
		t.Fatalf("reloaded config missing new repo: %+v", reloaded.Repos)
	}
	found := false
	for _, r := range reloaded.DiscoverAllRepos(true) {
		if r == "brand-new-app" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("DiscoverAllRepos did not return newly initialized project")
	}

	// Register an existing local folder via custom path (must not clobber existing files).
	existingDir := filepath.Join(tmpHome, "custom-projects", "legacy-app")
	if err := os.MkdirAll(existingDir, 0755); err != nil {
		t.Fatal(err)
	}
	markerFile := filepath.Join(existingDir, "keep.txt")
	if err := os.WriteFile(markerFile, []byte("keep-me"), 0644); err != nil {
		t.Fatal(err)
	}
	existingRC, err := cfg.InitWorkspaceProject("legacy-app", existingDir)
	if err != nil {
		t.Fatalf("InitWorkspaceProject existing custom path failed: %v", err)
	}
	if existingRC.Path != existingDir {
		t.Fatalf("existingRC.Path = %q, want %q", existingRC.Path, existingDir)
	}
	if data, err := os.ReadFile(markerFile); err != nil || string(data) != "keep-me" {
		t.Fatalf("expected existing file untouched, got data=%q err=%v", string(data), err)
	}

	// Initialize a brand-new folder at a custom ~/ path.
	newCustomRC, err := cfg.InitWorkspaceProject("custom-new-app", "~/custom-projects/custom-new-app")
	if err != nil {
		t.Fatalf("InitWorkspaceProject new custom path failed: %v", err)
	}
	wantCustomDir := filepath.Join(tmpHome, "custom-projects", "custom-new-app")
	if newCustomRC.Path != wantCustomDir || newCustomRC.BaseBranch != "main" {
		t.Fatalf("unexpected custom new repo config: %+v", newCustomRC)
	}
	if _, err := os.Stat(filepath.Join(wantCustomDir, ".git")); err != nil {
		t.Fatalf("expected initialized .git in custom new dir: %v", err)
	}
}
