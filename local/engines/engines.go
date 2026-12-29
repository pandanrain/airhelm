package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/sandbox"
	"github.com/pandanrain/airhelm/proto"
)

var validEngineIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

var reservedEngineIDs = map[string]bool{
	"antigravity": true,
	"agy":         true,
	"gemini":      true,
	"codex":       true,
	"cdx":         true,
	"deepseek":    true,
	"ds":          true,
	"codebuddy":   true,
	"cb":          true,
	"cbc":         true,
	"claude":      true,
	"claude-code": true,
	"claudecode":  true,
	"cc":          true,
}

const (
	defaultProbeTimeout = 8 * time.Second
	maxProbeTimeout     = 30 * time.Second
	maxProbeStdoutBytes = 1 << 20 // 1 MiB
	maxProbeStderrBytes = 64 << 10
)

// Manifest represents ~/.airhelm/engines/<id>/engine.yaml.
type Manifest struct {
	ID               string                    `yaml:"id"`
	Name             string                    `yaml:"name"`
	Description      string                    `yaml:"description,omitempty"`
	Icon             string                    `yaml:"icon,omitempty"`
	Command          []string                  `yaml:"command"`
	DefaultModel     string                    `yaml:"default_model,omitempty"`
	Models           []proto.EngineModelOption `yaml:"models,omitempty"`
	MaxConcurrency   int                       `yaml:"max_concurrency,omitempty"`
	ProbeTimeoutSec  int                       `yaml:"probe_timeout_sec,omitempty"`
	SupportsResume   bool                      `yaml:"supports_resume,omitempty"`
	SupportsReadOnly bool                      `yaml:"supports_read_only,omitempty"`
	Env              map[string]string         `yaml:"env,omitempty"`

	Dir string `yaml:"-"`
}

// ProbeResult is the JSON response emitted by `<command...> probe`.
type ProbeResult struct {
	Available    bool                      `json:"available"`
	Account      string                    `json:"account,omitempty"`
	Balance      string                    `json:"balance,omitempty"`
	BalanceType  string                    `json:"balanceType,omitempty"`
	QuotaDetails string                    `json:"quotaDetails,omitempty"`
	Model        string                    `json:"model,omitempty"`
	Models       []proto.EngineModelOption `json:"models,omitempty"`
	Reason       string                    `json:"reason,omitempty"`
}

// RunRequest is sent on stdin (as JSON) when invoking `<command...> run`.
type RunRequest struct {
	Action      string `json:"action"`
	TaskID      string `json:"task_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	Prompt      string `json:"prompt"`
	RepoPath    string `json:"repo_path,omitempty"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
	ReadOnly    bool   `json:"read_only,omitempty"`
	Interactive bool   `json:"interactive,omitempty"`
}

// Manager discovers, probes, and constructs commands for external engine plugins under <AIRHELM_DIR>/engines/.
type Manager struct {
	rootDir       string
	workspaceRoot string
}

// NewManager creates an external engine plugin manager rooted at paths.RootDir().
func NewManager(workspaceRoot string) *Manager {
	return &Manager{workspaceRoot: workspaceRoot}
}

// NewManagerForDir creates an external engine plugin manager rooted at rootDir.
func NewManagerForDir(rootDir, workspaceRoot string) *Manager {
	return &Manager{rootDir: rootDir, workspaceRoot: workspaceRoot}
}

// IsReservedID reports whether an ID conflicts with built-in Airhelm engine IDs or aliases.
func IsReservedID(id string) bool {
	return reservedEngineIDs[strings.ToLower(strings.TrimSpace(id))]
}

// ManifestIssue describes a validation or runtime readiness problem discovered
// in a local external engine directory under <AIRHELM_DIR>/engines/.
type ManifestIssue struct {
	DirName  string `json:"dirName"`
	EngineID string `json:"engineId,omitempty"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Hint     string `json:"hint,omitempty"`
}

// DiscoverManifests loads all valid external engine manifests from <AIRHELM_DIR>/engines/*/engine.yaml.
func (m *Manager) DiscoverManifests() []Manifest {
	manifests, _ := m.DiscoverWithDiagnostics()
	return manifests
}

// DiscoverWithDiagnostics loads all valid external engine manifests and returns
// structured diagnostics for broken or misconfigured engine plugin directories.
func (m *Manager) DiscoverWithDiagnostics() ([]Manifest, []ManifestIssue) {
	root := paths.EnginesDirForDir(m.rootDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil
	}

	var manifests []Manifest
	var issues []ManifestIssue
	seen := make(map[string]bool)
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dirName := entry.Name()
		dir := filepath.Join(root, dirName)
		manifestPath := filepath.Join(dir, "engine.yaml")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			issues = append(issues, ManifestIssue{
				DirName: dirName,
				Code:    "missing_manifest",
				Message: fmt.Sprintf("missing engine.yaml in %s", dirName),
				Hint:    "Add a valid engine.yaml or run `airhelm engine init <id>`",
			})
			continue
		}
		var mf Manifest
		if err := yaml.Unmarshal(raw, &mf); err != nil {
			issues = append(issues, ManifestIssue{
				DirName: dirName,
				Code:    "invalid_yaml",
				Message: fmt.Sprintf("engine.yaml parse error: %v", err),
				Hint:    "Fix YAML syntax in " + manifestPath,
			})
			continue
		}
		mf.ID = strings.ToLower(strings.TrimSpace(mf.ID))
		if mf.ID == "" {
			mf.ID = strings.ToLower(strings.TrimSpace(dirName))
		}
		if !validEngineIDRe.MatchString(mf.ID) {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				EngineID: mf.ID,
				Code:     "invalid_id",
				Message:  fmt.Sprintf("invalid engine id %q (use lowercase letters, digits, '-' or '_')", mf.ID),
				Hint:     "Update `id` in " + manifestPath,
			})
			continue
		}
		if IsReservedID(mf.ID) {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				EngineID: mf.ID,
				Code:     "reserved_id",
				Message:  fmt.Sprintf("engine id %q conflicts with a built-in Airhelm engine", mf.ID),
				Hint:     "Choose a different `id` in " + manifestPath,
			})
			continue
		}
		if seen[mf.ID] {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				EngineID: mf.ID,
				Code:     "duplicate_id",
				Message:  fmt.Sprintf("duplicate engine id %q", mf.ID),
				Hint:     "Assign a unique `id` in " + manifestPath,
			})
			continue
		}
		if len(mf.Command) == 0 || strings.TrimSpace(mf.Command[0]) == "" {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				EngineID: mf.ID,
				Code:     "empty_command",
				Message:  fmt.Sprintf("external engine %q has empty command", mf.ID),
				Hint:     "Set `command: [python3, ./run.py]` in " + manifestPath,
			})
			continue
		}
		if strings.TrimSpace(mf.Name) == "" {
			mf.Name = mf.ID
		}
		mf.Dir = dir
		if exe, resolvedArgs, cmdErr := m.resolveCommand(mf); cmdErr != nil {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				EngineID: mf.ID,
				Code:     "invalid_command",
				Message:  cmdErr.Error(),
				Hint:     "Ensure command paths stay inside the engine plugin directory",
			})
		} else {
			if filepath.IsAbs(exe) || strings.Contains(exe, string(filepath.Separator)) {
				if _, statErr := os.Stat(exe); statErr != nil {
					issues = append(issues, ManifestIssue{
						DirName:  dirName,
						EngineID: mf.ID,
						Code:     "missing_executable",
						Message:  fmt.Sprintf("command executable %q not found", exe),
						Hint:     "Verify the engine executable path exists",
					})
				}
			} else if _, lookErr := exec.LookPath(exe); lookErr != nil {
				issues = append(issues, ManifestIssue{
					DirName:  dirName,
					EngineID: mf.ID,
					Code:     "missing_executable",
					Message:  fmt.Sprintf("executable %q not found in PATH", exe),
					Hint:     "Install the runtime binary or use an absolute/relative path",
				})
			}
			for i, rawArg := range mf.Command[1:] {
				trimmed := strings.TrimSpace(rawArg)
				if (strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../")) && i < len(resolvedArgs) {
					if _, statErr := os.Stat(resolvedArgs[i]); statErr != nil {
						issues = append(issues, ManifestIssue{
							DirName:  dirName,
							EngineID: mf.ID,
							Code:     "missing_script",
							Message:  fmt.Sprintf("script %q not found", trimmed),
							Hint:     "Ensure the referenced script exists inside " + dir,
						})
					}
				}
			}
		}
		seen[mf.ID] = true
		manifests = append(manifests, mf)
	}

	sort.Slice(manifests, func(i, j int) bool {
		return manifests[i].ID < manifests[j].ID
	})
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].DirName != issues[j].DirName {
			return issues[i].DirName < issues[j].DirName
		}
		return issues[i].Code < issues[j].Code
	})
	return manifests, issues
}

// FindManifest finds a valid installed external engine plugin by ID.
func (m *Manager) FindManifest(engineID string) (Manifest, error) {
	id := strings.ToLower(strings.TrimSpace(engineID))
	if !validEngineIDRe.MatchString(id) || IsReservedID(id) {
		return Manifest{}, fmt.Errorf("invalid external engine id %q", engineID)
	}
	for _, mf := range m.DiscoverManifests() {
		if mf.ID == id {
			return mf, nil
		}
	}
	return Manifest{}, fmt.Errorf("external engine %q not installed in %s", id, paths.EnginesDirForDir(m.rootDir))
}

// HasEngine reports whether an external engine plugin with the given ID is installed.
func (m *Manager) HasEngine(engineID string) bool {
	_, err := m.FindManifest(engineID)
	return err == nil
}

func resolvePluginPathArg(baseAbs, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "./") && !strings.HasPrefix(trimmed, "../") {
		return trimmed, nil
	}
	resolved := filepath.Clean(filepath.Join(baseAbs, trimmed))
	targetAbs, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		targetAbs = resolved
	}
	rel, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("path %q escapes plugin directory", raw)
	}
	return targetAbs, nil
}

func (m *Manager) resolveCommand(mf Manifest, extraArgs ...string) (string, []string, error) {
	if len(mf.Command) == 0 || strings.TrimSpace(mf.Command[0]) == "" {
		return "", nil, fmt.Errorf("external engine %q has empty command", mf.ID)
	}
	baseAbs, err := filepath.EvalSymlinks(mf.Dir)
	if err != nil {
		baseAbs, err = filepath.Abs(mf.Dir)
		if err != nil {
			return "", nil, err
		}
	}
	exe, err := resolvePluginPathArg(baseAbs, mf.Command[0])
	if err != nil {
		return "", nil, fmt.Errorf("external engine %q: %w", mf.ID, err)
	}
	if exe == "airhelm" {
		if selfExe, selfErr := os.Executable(); selfErr == nil && filepath.Base(selfExe) == "airhelm" {
			exe = selfExe
		} else if _, lookErr := exec.LookPath("airhelm"); lookErr != nil {
			if _, statErr := os.Stat("/usr/local/bin/airhelm"); statErr == nil {
				exe = "/usr/local/bin/airhelm"
			}
		}
	}
	args := make([]string, 0, len(mf.Command)-1+len(extraArgs))
	for _, rawArg := range mf.Command[1:] {
		resolvedArg, err := resolvePluginPathArg(baseAbs, rawArg)
		if err != nil {
			return "", nil, fmt.Errorf("external engine %q: %w", mf.ID, err)
		}
		args = append(args, resolvedArg)
	}
	args = append(args, extraArgs...)
	return exe, args, nil
}

var blockedEngineEnvKeys = map[string]bool{
	"LD_PRELOAD":            true,
	"LD_LIBRARY_PATH":       true,
	"DYLD_INSERT_LIBRARIES": true,
	"DYLD_LIBRARY_PATH":     true,
	"DYLD_FRAMEWORK_PATH":   true,
	"PATH":                  true,
	"IFS":                   true,
	"BASH_ENV":              true,
	"ENV":                   true,
	"NODE_OPTIONS":          true,
	"PYTHONSTARTUP":         true,
	"PYTHONPATH":            true,
	"RUBYOPT":               true,
	"PERL5OPT":              true,
	"GIT_SSH_COMMAND":       true,
}

func isBlockedEngineEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return true
	}
	if blockedEngineEnvKeys[upper] {
		return true
	}
	return strings.HasPrefix(upper, "BASH_FUNC_")
}

func (m *Manager) buildEnv(mf Manifest, action string, extra ...string) []string {
	env := sandbox.StripSensitiveEnv(os.Environ())
	for k, v := range mf.Env {
		key := strings.TrimSpace(k)
		if isBlockedEngineEnvKey(key) {
			continue
		}
		env = append(env, key+"="+v)
	}
	env = append(env,
		"AIRHELM_ENGINE_ID="+mf.ID,
		"AIRHELM_ENGINE_ACTION="+action,
		"AIRHELM_ENGINE_DIR="+mf.Dir,
		"AIRHELM_DIR="+paths.ResolveDir(m.rootDir),
	)
	if m.workspaceRoot != "" {
		env = append(env, "AIRHELM_WORKSPACE_ROOT="+m.workspaceRoot)
	}
	return append(env, extra...)
}

// Probe executes `<command...> probe` to check availability, account, and dynamic models.
func (m *Manager) Probe(ctx context.Context, mf Manifest) ProbeResult {
	timeout := time.Duration(mf.ProbeTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	if timeout > maxProbeTimeout {
		timeout = maxProbeTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	exe, args, err := m.resolveCommand(mf, "probe")
	if err != nil {
		return ProbeResult{Available: false, Reason: err.Error()}
	}

	payload, _ := json.Marshal(map[string]any{
		"action":         "probe",
		"engine_id":      mf.ID,
		"workspace_root": m.workspaceRoot,
	})
	cmd := exec.CommandContext(runCtx, exe, args...)
	cmd.Dir = mf.Dir
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = m.buildEnv(mf, "probe")
	cmd.WaitDelay = 2 * time.Second

	var stdout, stderr limitedWriteBuffer
	stdout.limit = maxProbeStdoutBytes
	stderr.limit = maxProbeStderrBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		reason := strings.TrimSpace(stderr.String())
		if reason == "" {
			reason = err.Error()
		}
		return ProbeResult{Available: false, Reason: reason}
	}

	raw := bytes.TrimSpace(stdout.Bytes())
	if len(raw) == 0 {
		return ProbeResult{Available: true}
	}
	var res ProbeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ProbeResult{Available: false, Reason: fmt.Sprintf("invalid probe JSON: %v", err)}
	}
	return res
}

// DiscoverEngines probes all installed external engines concurrently and returns normalized EngineInfo entries.
func (m *Manager) DiscoverEngines(ctx context.Context) []proto.EngineInfo {
	manifests := m.DiscoverManifests()
	if len(manifests) == 0 {
		return nil
	}
	out := make([]proto.EngineInfo, len(manifests))
	var wg sync.WaitGroup
	for i := range manifests {
		idx := i
		mf := manifests[idx]
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			probe := m.Probe(ctx, mf)
			out[idx] = toEngineInfo(mf, probe)
		})
	}
	wg.Wait()
	return out
}

// ProbeModels probes a single external engine plugin for its model catalog.
func (m *Manager) ProbeModels(ctx context.Context, engineID string) ([]proto.EngineModelOption, string) {
	mf, err := m.FindManifest(engineID)
	if err != nil {
		return nil, ""
	}
	res := m.Probe(ctx, mf)
	models := res.Models
	source := "external_plugin_probe"
	if len(models) == 0 {
		models = mf.Models
		source = "external_plugin_manifest"
	}
	if len(models) == 0 {
		return nil, ""
	}
	return models, source
}

// BuildRunCommand constructs an exec.Cmd for `<command...> run` with JSON payload on stdin.
func (m *Manager) BuildRunCommand(mf Manifest, req RunRequest) (*exec.Cmd, error) {
	exe, args, err := m.resolveCommand(mf, "run")
	if err != nil {
		return nil, err
	}
	req.Action = "run"
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	readOnlyFlag := "0"
	if req.ReadOnly {
		readOnlyFlag = "1"
	}
	extraEnv := []string{
		"AIRHELM_ENGINE_TASK_ID=" + req.TaskID,
		"AIRHELM_ENGINE_SESSION_ID=" + req.SessionID,
		"AIRHELM_ENGINE_REPO_PATH=" + req.RepoPath,
		"AIRHELM_ENGINE_MODEL=" + req.Model,
		"AIRHELM_ENGINE_EFFORT=" + req.Effort,
		"AIRHELM_ENGINE_READ_ONLY=" + readOnlyFlag,
	}

	cmd := exec.Command(exe, args...)
	cmd.Dir = mf.Dir
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = m.buildEnv(mf, "run", extraEnv...)
	return cmd, nil
}

func toEngineInfo(mf Manifest, probe ProbeResult) proto.EngineInfo {
	models := mf.Models
	modelsSource := ""
	if len(models) > 0 {
		modelsSource = "external_plugin_manifest"
	}
	if len(probe.Models) > 0 {
		models = probe.Models
		modelsSource = "external_plugin_probe"
	}

	modelVal := strings.TrimSpace(probe.Model)
	if modelVal == "" {
		modelVal = strings.TrimSpace(mf.DefaultModel)
	}
	if modelVal == "" && len(models) > 0 {
		modelVal = models[0].Value
	}

	balance := strings.TrimSpace(probe.Balance)
	balanceType := strings.TrimSpace(probe.BalanceType)
	if !probe.Available {
		if balance == "" {
			if strings.TrimSpace(probe.Reason) != "" {
				balance = probe.Reason
			} else {
				balance = "不可用"
			}
		}
		if balanceType == "" {
			balanceType = "insufficient"
		}
	} else {
		if balance == "" {
			balance = "插件已就绪"
		}
		if balanceType == "" {
			balanceType = "ok"
		}
	}

	desc := strings.TrimSpace(mf.Description)
	if desc == "" {
		desc = "外部引擎插件 (" + mf.ID + ")"
	}
	quotaDetails := strings.TrimSpace(probe.QuotaDetails)
	if !probe.Available && quotaDetails == "" {
		quotaDetails = strings.TrimSpace(probe.Reason)
	}
	return proto.EngineInfo{
		Label:        mf.Name,
		Value:        mf.ID,
		Desc:         desc,
		Icon:         strings.TrimSpace(mf.Icon),
		Model:        modelVal,
		Account:      strings.TrimSpace(probe.Account),
		Balance:      balance,
		BalanceType:  balanceType,
		Available:    probe.Available,
		Models:       models,
		ModelsSource: modelsSource,
		QuotaDetails: quotaDetails,
	}
}

// InitScaffold creates a starter external engine plugin under <AIRHELM_DIR>/engines/<id>.
func InitScaffold(id, name string) (string, error) {
	return InitScaffoldForDir("", id, name)
}

// InitScaffoldForDir creates a starter external engine plugin under <rootDir>/engines/<id>.
func InitScaffoldForDir(rootDir, id, name string) (string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !validEngineIDRe.MatchString(id) {
		return "", fmt.Errorf("invalid engine plugin id %q (use lowercase letters, digits, '-' or '_')", id)
	}
	if IsReservedID(id) {
		return "", fmt.Errorf("engine id %q is reserved for a built-in engine", id)
	}
	if strings.TrimSpace(name) == "" {
		name = id
	}

	dir := filepath.Join(paths.EnginesDirForDir(rootDir), id)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("engine plugin %q already exists at %s", id, dir)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	scaffoldManifest := Manifest{
		ID:               id,
		Name:             name,
		Description:      "Custom external engine plugin",
		Icon:             "🤖",
		Command:          []string{"python3", "./run.py"},
		DefaultModel:     "default",
		MaxConcurrency:   1,
		ProbeTimeoutSec:  8,
		SupportsResume:   true,
		SupportsReadOnly: false,
		Models: []proto.EngineModelOption{
			{
				Label:      "Default",
				Value:      "default",
				Desc:       "Default model provided by " + name,
				EffortMode: "none",
			},
		},
	}
	yamlBytes, err := yaml.Marshal(scaffoldManifest)
	if err != nil {
		return "", err
	}
	yamlContent := string(yamlBytes)

	scriptContent := `#!/usr/bin/env python3
import json
import sys
import uuid

def handle_probe():
    print(json.dumps({
        "available": True,
        "balance": "插件就绪",
        "balanceType": "ok",
        "model": "default",
    }, ensure_ascii=False))

def handle_run(req):
    sid = (req.get("session_id") or "").strip() or f"ext-{uuid.uuid4().hex[:12]}"
    prompt = (req.get("prompt") or "").strip()
    print(json.dumps({"type": "system", "subtype": "init", "session_id": sid}), flush=True)
    reply = f"[%s] 已收到任务，请在此处接入实际引擎执行逻辑。\\n\\nPrompt 摘要: {prompt[:200]}"
    print(json.dumps({"type": "text", "text": reply}, ensure_ascii=False), flush=True)
    print(json.dumps({"type": "result", "result": reply}, ensure_ascii=False), flush=True)

def main():
    action = sys.argv[1] if len(sys.argv) > 1 else "probe"
    raw = sys.stdin.read().strip()
    req = json.loads(raw) if raw else {}
    if action == "probe":
        handle_probe()
    elif action == "run":
        handle_run(req)
    else:
        print(f"unknown action: {action}", file=sys.stderr)
        sys.exit(2)

if __name__ == "__main__":
    main()
`
	scriptContent = fmt.Sprintf(scriptContent, id)

	if err := os.WriteFile(filepath.Join(dir, "engine.yaml"), []byte(yamlContent), 0644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "run.py"), []byte(scriptContent), 0755); err != nil {
		return "", err
	}
	return dir, nil
}

type limitedWriteBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (w *limitedWriteBuffer) Write(p []byte) (int, error) {
	if w.limit > 0 && w.buf.Len() < w.limit {
		remain := w.limit - w.buf.Len()
		if len(p) > remain {
			w.buf.Write(p[:remain])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func (w *limitedWriteBuffer) String() string {
	return w.buf.String()
}

func (w *limitedWriteBuffer) Bytes() []byte {
	return w.buf.Bytes()
}
