package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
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

// Manager discovers and executes local Source Plugins under ~/.airhelm/plugins/.
type Manager struct {
	home          string
	workspaceRoot string
}

func NewManager(home, workspaceRoot string) *Manager {
	return &Manager{home: home, workspaceRoot: workspaceRoot}
}

// DiscoverManifests loads all valid plugin manifests from ~/.airhelm/plugins/*/plugin.yaml.
func (m *Manager) DiscoverManifests() []Manifest {
	root := paths.PluginsDir(m.home)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	var manifests []Manifest
	seen := make(map[string]bool)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pluginDir := filepath.Join(root, entry.Name())
		manifestPath := filepath.Join(pluginDir, "plugin.yaml")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			continue
		}
		var mf Manifest
		if err := yaml.Unmarshal(raw, &mf); err != nil {
			continue
		}
		mf.ID = strings.ToLower(strings.TrimSpace(mf.ID))
		if mf.ID == "" {
			mf.ID = strings.ToLower(strings.TrimSpace(entry.Name()))
		}
		if !validPluginIDRe.MatchString(mf.ID) || seen[mf.ID] || len(mf.Command) == 0 {
			continue
		}
		if strings.TrimSpace(mf.Name) == "" {
			mf.Name = mf.ID
		}
		mf.Dir = pluginDir
		seen[mf.ID] = true
		manifests = append(manifests, mf)
	}

	sort.Slice(manifests, func(i, j int) bool {
		return manifests[i].ID < manifests[j].ID
	})
	return manifests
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
	return Manifest{}, fmt.Errorf("source plugin %q not installed in %s", id, paths.PluginsDir(m.home))
}

func (m *Manager) resolveCommand(mf Manifest, extraArgs ...string) (string, []string, error) {
	if len(mf.Command) == 0 || strings.TrimSpace(mf.Command[0]) == "" {
		return "", nil, fmt.Errorf("plugin %q has empty command", mf.ID)
	}
	exe := strings.TrimSpace(mf.Command[0])
	if strings.HasPrefix(exe, "./") || strings.HasPrefix(exe, "../") {
		resolved := filepath.Clean(filepath.Join(mf.Dir, exe))
		rel, err := filepath.Rel(mf.Dir, resolved)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", nil, fmt.Errorf("plugin %q executable escapes plugin directory", mf.ID)
		}
		exe = resolved
	}
	args := make([]string, 0, len(mf.Command)-1+len(extraArgs))
	args = append(args, mf.Command[1:]...)
	args = append(args, extraArgs...)
	return exe, args, nil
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

	cmd := exec.CommandContext(runCtx, exe, args...)
	cmd.Dir = mf.Dir

	stdinBytes, _ := json.Marshal(reqPayload)
	cmd.Stdin = bytes.NewReader(stdinBytes)

	env := append([]string{}, os.Environ()...)
	env = append(env,
		"AIRHELM_PLUGIN_ID="+mf.ID,
		"AIRHELM_PLUGIN_ACTION="+action,
		"AIRHELM_PLUGIN_DIR="+mf.Dir,
		"AIRHELM_DIR="+paths.RootDir(m.home),
		"AIRHELM_CREDS_DIR="+paths.CredsDir(m.home),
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

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return nil, fmt.Errorf("plugin %s %s failed: %s", mf.ID, action, errMsg)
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
