package plugins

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
	ID               string                    `yaml:"id"`
	Name             string                    `yaml:"name"`
	Description      string                    `yaml:"description,omitempty"`
	Icon             string                    `yaml:"icon,omitempty"`
	Command          []string                  `yaml:"command"`
	HasDetail        bool                      `yaml:"has_detail,omitempty"`
	SupportsQuery    bool                      `yaml:"supports_query,omitempty"`
	QueryLabel       string                    `yaml:"query_label,omitempty"`
	QueryPlaceholder string                    `yaml:"query_placeholder,omitempty"`
	Fields           []proto.SourcePluginField `yaml:"fields,omitempty"`
	PromptTemplate   string                    `yaml:"prompt_template,omitempty"`
	TimeoutSec       int                       `yaml:"timeout_sec,omitempty"`

	Dir string `yaml:"-"`
}

func (m Manifest) Descriptor() proto.SourcePluginDescriptor {
	return proto.SourcePluginDescriptor{
		ID:               m.ID,
		Name:             m.Name,
		Description:      m.Description,
		Icon:             m.Icon,
		HasDetail:        m.HasDetail,
		SupportsQuery:    m.SupportsQuery,
		QueryLabel:       m.QueryLabel,
		QueryPlaceholder: m.QueryPlaceholder,
		Fields:           append([]proto.SourcePluginField(nil), m.Fields...),
		PromptTemplate:   m.PromptTemplate,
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
	if pMap, ok := reqPayload["params"].(map[string]any); ok && len(pMap) > 0 {
		if encoded, mErr := json.Marshal(pMap); mErr == nil {
			env = append(env, "AIRHELM_PLUGIN_PARAMS="+string(encoded))
		}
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

// ListItemsWithParams invokes the plugin's `list` action with optional query string and structured JSON params.
func (m *Manager) ListItemsWithParams(ctx context.Context, pluginID, query string, params map[string]any, limit int) ([]proto.SourceItem, error) {
	mf, err := m.findManifest(pluginID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	payload := map[string]any{
		"action": "list",
		"query":  query,
		"limit":  limit,
	}
	if len(params) > 0 {
		payload["params"] = params
	}
	raw, err := m.runPlugin(ctx, mf, "list", payload, "list")
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []proto.SourceItem{}, nil
	}

	var items []proto.SourceItem
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, fmt.Errorf("plugin %s returned invalid JSON array: %w", mf.ID, err)
		}
	} else {
		var wrapped struct {
			Items []proto.SourceItem `json:"items"`
		}
		if err := json.Unmarshal(raw, &wrapped); err != nil {
			return nil, fmt.Errorf("plugin %s returned invalid JSON object: %w", mf.ID, err)
		}
		items = wrapped.Items
	}
	for i := range items {
		if items[i].PluginID == "" {
			items[i].PluginID = mf.ID
		}
	}
	return items, nil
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
