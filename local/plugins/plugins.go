package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/proto"
)

var validPluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// Manifest represents a ~/.airhelm/plugins/<id>/plugin.yaml file.
type Manifest struct {
	ID               string   `yaml:"id"`
	Name             string   `yaml:"name"`
	Description      string   `yaml:"description,omitempty"`
	Icon             string   `yaml:"icon,omitempty"`
	Command          []string `yaml:"command"`
	HasDetail        bool     `yaml:"has_detail,omitempty"`
	SupportsQuery    bool     `yaml:"supports_query,omitempty"`
	QueryLabel       string   `yaml:"query_label,omitempty"`
	QueryPlaceholder string   `yaml:"query_placeholder,omitempty"`
	Fields           any      `yaml:"fields,omitempty"`
	PromptTemplate   string   `yaml:"prompt_template,omitempty"`
	UI               string   `yaml:"ui,omitempty"`
	TimeoutSec       int      `yaml:"timeout_sec,omitempty"`

	Dir string `yaml:"-"`
}

const maxPluginUIBytes = 1 << 20 // 1 MiB

func (m Manifest) resolveUIFile() (string, error) {
	uiRel := strings.TrimSpace(m.UI)
	if uiRel == "" {
		return "", fmt.Errorf("plugin %q does not declare a ui file", m.ID)
	}
	if filepath.IsAbs(uiRel) {
		return "", fmt.Errorf("plugin %q ui path must be relative", m.ID)
	}
	ext := strings.ToLower(filepath.Ext(uiRel))
	if ext != ".html" && ext != ".htm" {
		return "", fmt.Errorf("plugin %q ui file must be .html or .htm", m.ID)
	}
	baseAbs, err := filepath.EvalSymlinks(m.Dir)
	if err != nil {
		baseAbs, err = filepath.Abs(m.Dir)
		if err != nil {
			return "", err
		}
	}
	candidate := filepath.Clean(filepath.Join(baseAbs, uiRel))
	targetAbs, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("plugin %q ui file escapes plugin directory", m.ID)
	}
	info, err := os.Stat(targetAbs)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("plugin %q ui path is not a regular file", m.ID)
	}
	if info.Size() > maxPluginUIBytes {
		return "", fmt.Errorf("plugin %q ui file exceeds %d bytes", m.ID, maxPluginUIBytes)
	}
	return targetAbs, nil
}

func (m Manifest) Descriptor() proto.SourcePluginDescriptor {
	var rawFields json.RawMessage
	if m.Fields != nil {
		if encoded, err := json.Marshal(m.Fields); err == nil && string(encoded) != "null" {
			rawFields = encoded
		}
	}
	_, uiErr := m.resolveUIFile()
	return proto.SourcePluginDescriptor{
		ID:               m.ID,
		Name:             m.Name,
		Description:      m.Description,
		Icon:             m.Icon,
		HasDetail:        m.HasDetail,
		SupportsQuery:    m.SupportsQuery,
		QueryLabel:       m.QueryLabel,
		QueryPlaceholder: m.QueryPlaceholder,
		Fields:           rawFields,
		PromptTemplate:   m.PromptTemplate,
		HasUI:            uiErr == nil,
	}
}

// Manager discovers and executes local Source Plugins under <AIRHELM_DIR>/plugins/.
type Manager struct {
	rootDir       string
	workspaceRoot string
}

// NewManager creates a source plugin manager rooted at paths.RootDir().
func NewManager(workspaceRoot string) *Manager {
	return &Manager{workspaceRoot: workspaceRoot}
}

// NewManagerForDir creates a source plugin manager rooted at rootDir.
func NewManagerForDir(rootDir, workspaceRoot string) *Manager {
	return &Manager{rootDir: rootDir, workspaceRoot: workspaceRoot}
}

// ManifestIssue describes a validation or runtime readiness problem discovered
// in a local source plugin directory under <AIRHELM_DIR>/plugins/.
type ManifestIssue struct {
	DirName  string `json:"dirName"`
	PluginID string `json:"pluginId,omitempty"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Hint     string `json:"hint,omitempty"`
}

// DiscoverManifests loads all valid plugin manifests from <AIRHELM_DIR>/plugins/*/plugin.yaml.
func (m *Manager) DiscoverManifests() []Manifest {
	manifests, _ := m.DiscoverWithDiagnostics()
	return manifests
}

// DiscoverWithDiagnostics loads all valid plugin manifests and returns structured
// diagnostics for any broken, misconfigured, or unreadable plugin directories.
func (m *Manager) DiscoverWithDiagnostics() ([]Manifest, []ManifestIssue) {
	root := paths.PluginsDirForDir(m.rootDir)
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
		pluginDir := filepath.Join(root, dirName)
		manifestPath := filepath.Join(pluginDir, "plugin.yaml")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			issues = append(issues, ManifestIssue{
				DirName: dirName,
				Code:    "missing_manifest",
				Message: fmt.Sprintf("missing plugin.yaml in %s", dirName),
				Hint:    "Add a valid plugin.yaml or run `airhelm plugin init <id>`",
			})
			continue
		}
		var mf Manifest
		if err := yaml.Unmarshal(raw, &mf); err != nil {
			issues = append(issues, ManifestIssue{
				DirName: dirName,
				Code:    "invalid_yaml",
				Message: fmt.Sprintf("plugin.yaml parse error: %v", err),
				Hint:    "Fix YAML syntax in " + manifestPath,
			})
			continue
		}
		mf.ID = strings.ToLower(strings.TrimSpace(mf.ID))
		if mf.ID == "" {
			mf.ID = strings.ToLower(strings.TrimSpace(dirName))
		}
		if !validPluginIDRe.MatchString(mf.ID) {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				PluginID: mf.ID,
				Code:     "invalid_id",
				Message:  fmt.Sprintf("invalid plugin id %q (use lowercase letters, digits, '-' or '_')", mf.ID),
				Hint:     "Update `id` in " + manifestPath,
			})
			continue
		}
		if seen[mf.ID] {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				PluginID: mf.ID,
				Code:     "duplicate_id",
				Message:  fmt.Sprintf("duplicate plugin id %q", mf.ID),
				Hint:     "Assign a unique `id` in " + manifestPath,
			})
			continue
		}
		if len(mf.Command) == 0 || strings.TrimSpace(mf.Command[0]) == "" {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				PluginID: mf.ID,
				Code:     "empty_command",
				Message:  fmt.Sprintf("plugin %q has empty command", mf.ID),
				Hint:     "Set `command: [node, ./run.mjs]` in " + manifestPath,
			})
			continue
		}
		if strings.TrimSpace(mf.Name) == "" {
			mf.Name = mf.ID
		}
		mf.Dir = pluginDir
		if exe, resolvedArgs, cmdErr := m.resolveCommand(mf); cmdErr != nil {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				PluginID: mf.ID,
				Code:     "invalid_command",
				Message:  cmdErr.Error(),
				Hint:     "Ensure command paths stay inside the plugin directory",
			})
			continue
		} else if missingMsg := validateResolvedCommand(exe, resolvedArgs, mf.Command[1:]); missingMsg != "" {
			issues = append(issues, ManifestIssue{
				DirName:  dirName,
				PluginID: mf.ID,
				Code:     "missing_executable",
				Message:  missingMsg,
				Hint:     "Verify the runtime binary is in PATH and relative scripts exist",
			})
		}
		if strings.TrimSpace(mf.UI) != "" {
			if _, uiErr := mf.resolveUIFile(); uiErr != nil {
				issues = append(issues, ManifestIssue{
					DirName:  dirName,
					PluginID: mf.ID,
					Code:     "invalid_ui",
					Message:  uiErr.Error(),
					Hint:     "Fix `ui` path in " + manifestPath + " (must be a regular file <= 512 KiB inside plugin dir)",
				})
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

// DiscoverDescriptors returns descriptors suitable for reporting to the relay and Web UI.
func (m *Manager) DiscoverDescriptors() []proto.SourcePluginDescriptor {
	manifests := m.DiscoverManifests()
	out := make([]proto.SourcePluginDescriptor, 0, len(manifests))
	for _, mf := range manifests {
		out = append(out, mf.Descriptor())
	}
	return out
}

func (m *Manager) findManifest(pluginID string) (Manifest, error) {
	id := strings.ToLower(strings.TrimSpace(pluginID))
	if !validPluginIDRe.MatchString(id) {
		return Manifest{}, fmt.Errorf("invalid plugin id: %q", pluginID)
	}
	for _, mf := range m.DiscoverManifests() {
		if mf.ID == id {
			return mf, nil
		}
	}
	return Manifest{}, fmt.Errorf("source plugin %q not installed in %s", id, paths.PluginsDirForDir(m.rootDir))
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

func validateResolvedCommand(exe string, resolvedArgs, rawArgs []string) string {
	if filepath.IsAbs(exe) || strings.Contains(exe, string(filepath.Separator)) {
		if _, err := os.Stat(exe); err != nil {
			return fmt.Sprintf("command executable %q not found", exe)
		}
	} else {
		if _, err := exec.LookPath(exe); err != nil {
			return fmt.Sprintf("executable %q not found in PATH", exe)
		}
	}
	for i, raw := range rawArgs {
		trimmed := strings.TrimSpace(raw)
		if (strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../")) && i < len(resolvedArgs) {
			if _, err := os.Stat(resolvedArgs[i]); err != nil {
				return fmt.Sprintf("script %q not found", trimmed)
			}
		}
	}
	return ""
}

func (m *Manager) resolveCommand(mf Manifest, extraArgs ...string) (string, []string, error) {
	if len(mf.Command) == 0 || strings.TrimSpace(mf.Command[0]) == "" {
		return "", nil, fmt.Errorf("plugin %q has empty command", mf.ID)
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
		return "", nil, fmt.Errorf("plugin %q: %w", mf.ID, err)
	}
	args := make([]string, 0, len(mf.Command)-1+len(extraArgs))
	for _, rawArg := range mf.Command[1:] {
		resolvedArg, err := resolvePluginPathArg(baseAbs, rawArg)
		if err != nil {
			return "", nil, fmt.Errorf("plugin %q: %w", mf.ID, err)
		}
		args = append(args, resolvedArg)
	}
	args = append(args, extraArgs...)
	return exe, args, nil
}

const (
	maxPluginStdinBytes  = 1 << 20  // 1 MiB
	maxPluginStdoutBytes = 4 << 20  // 4 MiB
	maxPluginStderrBytes = 64 << 10 // 64 KiB
)

type limitedBuffer struct {
	mu         sync.Mutex
	buf        bytes.Buffer
	storeLimit int
	killLimit  int
	total      int
	overflowed bool
	onOverflow func()
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.total += len(p)
	if remain := l.storeLimit - l.buf.Len(); remain > 0 {
		if len(p) <= remain {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:remain])
		}
	}
	shouldKill := false
	if l.killLimit > 0 && l.total > l.killLimit && !l.overflowed {
		l.overflowed = true
		shouldKill = l.onOverflow != nil
	}
	cb := l.onOverflow
	l.mu.Unlock()
	if shouldKill {
		cb()
	}
	return len(p), nil
}

func (l *limitedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]byte(nil), l.buf.Bytes()...)
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *limitedBuffer) Overflowed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.overflowed
}

func (m *Manager) runPlugin(ctx context.Context, mf Manifest, action string, reqPayload map[string]any, extraArgs ...string) ([]byte, error) {
	timeout := time.Duration(mf.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if timeout > 60*time.Second {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	exe, args, err := m.resolveCommand(mf, extraArgs...)
	if err != nil {
		return nil, err
	}

	stdinBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return nil, err
	}
	if len(stdinBytes) > maxPluginStdinBytes {
		return nil, fmt.Errorf("plugin %s %s request payload exceeds %d bytes", mf.ID, action, maxPluginStdinBytes)
	}

	cmd := exec.CommandContext(runCtx, exe, args...)
	cmd.Dir = mf.Dir
	cmd.Stdin = bytes.NewReader(stdinBytes)

	pluginCredsDir := filepath.Join(paths.CredsDirForDir(m.rootDir), "plugins", mf.ID)
	_ = os.MkdirAll(pluginCredsDir, 0700)
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"AIRHELM_PLUGIN_ID="+mf.ID,
		"AIRHELM_PLUGIN_ACTION="+action,
		"AIRHELM_PLUGIN_DIR="+mf.Dir,
		"AIRHELM_DIR="+paths.ResolveDir(m.rootDir),
		"AIRHELM_CREDS_DIR="+pluginCredsDir,
	)
	if m.workspaceRoot != "" {
		env = append(env, "AIRHELM_WORKSPACE_ROOT="+m.workspaceRoot)
	}
	if q, ok := reqPayload["query"].(string); ok {
		env = append(env, "AIRHELM_PLUGIN_QUERY="+q)
	}
	if rawParams, ok := reqPayload["params"].(json.RawMessage); ok && len(rawParams) > 0 && json.Valid(rawParams) {
		env = append(env, "AIRHELM_PLUGIN_PARAMS="+string(rawParams))
	}
	if lim, ok := reqPayload["limit"].(int); ok && lim > 0 {
		env = append(env, "AIRHELM_PLUGIN_LIMIT="+strconv.Itoa(lim))
	}
	if itemID, ok := reqPayload["id"].(string); ok && itemID != "" {
		env = append(env, "AIRHELM_PLUGIN_ITEM_ID="+itemID)
	}
	cmd.Env = env

	stdout := &limitedBuffer{
		storeLimit: maxPluginStdoutBytes,
		killLimit:  maxPluginStdoutBytes,
		onOverflow: cancel,
	}
	stderr := &limitedBuffer{
		storeLimit: maxPluginStderrBytes,
		killLimit:  maxPluginStdoutBytes,
		onOverflow: cancel,
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Run(); err != nil {
		if stdout.Overflowed() {
			return nil, fmt.Errorf("plugin %s %s stdout exceeded %d bytes", mf.ID, action, maxPluginStdoutBytes)
		}
		if stderr.Overflowed() {
			return nil, fmt.Errorf("plugin %s %s stderr exceeded %d bytes", mf.ID, action, maxPluginStdoutBytes)
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return nil, fmt.Errorf("plugin %s %s failed: %s", mf.ID, action, errMsg)
	}
	if stdout.Overflowed() {
		return nil, fmt.Errorf("plugin %s %s stdout exceeded %d bytes", mf.ID, action, maxPluginStdoutBytes)
	}
	return bytes.TrimSpace(stdout.Bytes()), nil
}

// ListItems invokes the plugin's `list` action and returns normalized SourceItems.
func (m *Manager) ListItems(ctx context.Context, pluginID, query string, limit int) ([]proto.SourceItem, error) {
	return m.ListItemsWithParams(ctx, pluginID, query, nil, limit)
}

// ListItemsWithParams invokes the plugin's `list` action with optional query string and raw JSON params.
func (m *Manager) ListItemsWithParams(ctx context.Context, pluginID, query string, rawParams json.RawMessage, limit int) ([]proto.SourceItem, error) {
	items, _, err := m.ListWithMeta(ctx, pluginID, query, rawParams, limit)
	return items, err
}

// ListWithMeta invokes the plugin's `list` action and preserves any extra top-level metadata fields returned alongside `items`.
func (m *Manager) ListWithMeta(ctx context.Context, pluginID, query string, rawParams json.RawMessage, limit int) ([]proto.SourceItem, json.RawMessage, error) {
	mf, err := m.findManifest(pluginID)
	if err != nil {
		return nil, nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	payload := map[string]any{
		"action": "list",
		"query":  query,
		"limit":  limit,
	}
	trimmed := bytes.TrimSpace(rawParams)
	if len(trimmed) > 0 && json.Valid(trimmed) {
		payload["params"] = json.RawMessage(trimmed)
	}
	raw, err := m.runPlugin(ctx, mf, "list", payload, "list")
	if err != nil {
		return nil, nil, err
	}
	if len(raw) == 0 {
		return []proto.SourceItem{}, nil, nil
	}

	var items []proto.SourceItem
	var meta json.RawMessage
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, nil, fmt.Errorf("plugin %s returned invalid JSON array: %w", mf.ID, err)
		}
	} else {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, nil, fmt.Errorf("plugin %s returned invalid JSON object: %w", mf.ID, err)
		}
		if rawItems, ok := obj["items"]; ok && len(bytes.TrimSpace(rawItems)) > 0 && string(bytes.TrimSpace(rawItems)) != "null" {
			if err := json.Unmarshal(rawItems, &items); err != nil {
				return nil, nil, fmt.Errorf("plugin %s returned invalid items array: %w", mf.ID, err)
			}
		}
		delete(obj, "items")
		if len(obj) > 0 {
			if encoded, err := json.Marshal(obj); err == nil {
				meta = encoded
			}
		}
	}
	for i := range items {
		if items[i].PluginID == "" {
			items[i].PluginID = mf.ID
		}
	}
	return items, meta, nil
}

// GetUI reads the plugin's declared local HTML UI bundle within its directory and returns the content and short SHA-256 hash.
func (m *Manager) GetUI(pluginID string) (string, string, error) {
	mf, err := m.findManifest(pluginID)
	if err != nil {
		return "", "", err
	}
	target, err := mf.resolveUIFile()
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", "", err
	}
	if len(data) > maxPluginUIBytes {
		return "", "", fmt.Errorf("plugin %q ui file exceeds %d bytes", mf.ID, maxPluginUIBytes)
	}
	sum := sha256.Sum256(data)
	return string(data), hex.EncodeToString(sum[:8]), nil
}

// InitScaffold creates a starter local source plugin under <AIRHELM_DIR>/plugins/<id>/.
func InitScaffold(pluginID, displayName string, withUI bool) (string, error) {
	return InitScaffoldForDir("", pluginID, displayName, withUI)
}

// InitScaffoldForDir creates a starter local source plugin under <rootDir>/plugins/<id>/.
func InitScaffoldForDir(rootDir, pluginID, displayName string, withUI bool) (string, error) {
	id := strings.ToLower(strings.TrimSpace(pluginID))
	if !validPluginIDRe.MatchString(id) {
		return "", fmt.Errorf("invalid plugin id %q (must match ^[a-z0-9][a-z0-9_-]{0,47}$)", pluginID)
	}
	name := strings.TrimSpace(displayName)
	if name == "" {
		name = id
	}
	dir := filepath.Join(paths.PluginsDirForDir(rootDir), id)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("plugin directory already exists: %s", dir)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	mf := Manifest{
		ID:               id,
		Name:             name,
		Description:      "Custom local source plugin",
		Icon:             "🔌",
		Command:          []string{"node", "run.mjs"},
		HasDetail:        false,
		SupportsQuery:    true,
		QueryLabel:       "Filter",
		QueryPlaceholder: "Search items...",
		TimeoutSec:       20,
		PromptTemplate:   fmt.Sprintf("[%s] #{{id}}: {{title}}\n{{body}}\n\nInvestigate this item in the selected repository and propose a fix.\n", name),
	}
	if withUI {
		mf.UI = "ui.html"
	}
	manifestBytes, err := yaml.Marshal(mf)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), manifestBytes, 0644); err != nil {
		return "", err
	}

	script := fmt.Sprintf(`#!/usr/bin/env node
const query = (process.env.AIRHELM_PLUGIN_QUERY || '').trim()
const limit = parseInt(process.env.AIRHELM_PLUGIN_LIMIT || '15', 10) || 15

const demoItems = [
  {
    id: '101',
    title: 'Sample item from %s',
    summary: query ? 'Filtered by: ' + query : 'Replace run.mjs with your own API or CLI call.',
    body: 'Full context passed to your coding agent when dispatched.',
    author: 'local-plugin',
    status: 'open',
    tags: ['sample'],
    updatedAt: new Date().toISOString()
  }
].slice(0, limit)

process.stdout.write(JSON.stringify({ items: demoItems }))
`, id)

	if err := os.WriteFile(filepath.Join(dir, "run.mjs"), []byte(script), 0755); err != nil {
		return "", err
	}

	if withUI {
		uiHTML := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>%s</title>
<style>
  * { box-sizing: border-box; }
  html, body { margin: 0; height: 100%%; background: var(--agent-surface, #fff); color: var(--agent-text, #0f172a); font-family: -apple-system, BlinkMacSystemFont, sans-serif; font-size: 13px; }
  .wrap { display: flex; flex-direction: column; height: 100%%; padding: 12px 16px; gap: 10px; }
  .bar { display: flex; gap: 8px; }
  input { flex: 1; height: 34px; padding: 0 10px; border-radius: 8px; border: 1px solid var(--agent-border, #cbd5e1); background: var(--agent-canvas, #f8fafc); color: inherit; }
  button.primary { height: 34px; padding: 0 14px; border-radius: 8px; border: none; background: var(--theme-primary, #4f46e5); color: #fff; font-weight: 600; cursor: pointer; }
  .list { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 8px; }
  .card { border: 1px solid var(--agent-border, #e2e8f0); border-radius: 10px; padding: 12px; background: var(--agent-canvas, #f8fafc); }
  .title { font-weight: 600; margin-bottom: 4px; }
  .meta { font-size: 11.5px; color: var(--agent-text-muted, #64748b); margin-bottom: 8px; }
</style>
</head>
<body>
<div class="wrap">
  <div class="bar">
    <input id="q" type="text" placeholder="Filter..." />
    <button id="go" class="primary" type="button">Fetch</button>
  </div>
  <div id="list" class="list"></div>
</div>
<script>
(function () {
  var qEl = document.getElementById('q');
  var listEl = document.getElementById('list');
  async function load(refresh) {
    var res = await window.airhelm.list({ query: qEl.value.trim(), refresh: Boolean(refresh) });
    var items = (res && res.items) || [];
    listEl.replaceChildren();
    if (items.length === 0) {
      var empty = document.createElement('div');
      empty.className = 'meta';
      empty.textContent = 'No items.';
      listEl.appendChild(empty);
      return;
    }
    items.forEach(function (it) {
      var card = document.createElement('div');
      card.className = 'card';

      var title = document.createElement('div');
      title.className = 'title';
      title.textContent = '#' + String(it.id || '') + ' ' + String(it.title || '');
      card.appendChild(title);

      if (it.summary) {
        var meta = document.createElement('div');
        meta.className = 'meta';
        meta.textContent = String(it.summary);
        card.appendChild(meta);
      }

      var btn = document.createElement('button');
      btn.className = 'primary';
      btn.type = 'button';
      btn.textContent = 'Send to Agent';
      btn.addEventListener('click', function () {
        window.airhelm.dispatch([it]);
      });
      card.appendChild(btn);
      listEl.appendChild(card);
    });
  }
  document.getElementById('go').addEventListener('click', function () { load(true); });
  window.airhelm.onRefresh(function () { load(true); });
  load(false);
})();
</script>
</body>
</html>
`, html.EscapeString(name))
		if err := os.WriteFile(filepath.Join(dir, "ui.html"), []byte(uiHTML), 0644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// GetDetail invokes the plugin's `detail` action for a single item.
func (m *Manager) GetDetail(ctx context.Context, pluginID, itemID string) (*proto.SourceItem, error) {
	mf, err := m.findManifest(pluginID)
	if err != nil {
		return nil, err
	}
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, fmt.Errorf("item id is required")
	}
	raw, err := m.runPlugin(ctx, mf, "detail", map[string]any{
		"action": "detail",
		"id":     itemID,
	}, "detail", itemID)
	if err != nil {
		return nil, err
	}
	var item proto.SourceItem
	if err := json.Unmarshal(raw, &item); err != nil {
		var wrapped struct {
			Item *proto.SourceItem `json:"item"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 == nil && wrapped.Item != nil {
			item = *wrapped.Item
		} else {
			return nil, fmt.Errorf("plugin %s detail returned invalid JSON: %w", mf.ID, err)
		}
	}
	if item.PluginID == "" {
		item.PluginID = mf.ID
	}
	if item.ID == "" {
		item.ID = itemID
	}
	return &item, nil
}
