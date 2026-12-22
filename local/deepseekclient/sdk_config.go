package deepseekclient

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SDKLaunchConfig holds the normalized provider/model/effort route passed to
// `dsh --profile sdk-preset` during its JSON-RPC `initialize` handshake.
type SDKLaunchConfig struct {
	Provider        string
	Model           string
	ReasoningEffort string
}

// DesktopProfileConfig summarizes relevant settings from the user's
// `~/.dsh/profiles/desktop/cordis.patch.yml`.
type DesktopProfileConfig struct {
	DefaultProvider        string
	DefaultModel           string
	DefaultReasoningEffort string
	mcpNodes               []*yaml.Node
}

// MapModelID translates Airhelm display/config aliases into canonical DeepSeek
// Harness wire model identifiers.
func MapModelID(model string) string {
	trimmed := strings.TrimSpace(model)
	switch strings.ToLower(trimmed) {
	case "deepseek-v4.1-flash":
		return "deepseek-flash"
	default:
		return trimmed
	}
}

// HasAccountCredential reports whether a signed-in DeepSeek account grant
// exists in the active `$DSH_HOME/.credentials.yaml`.
func HasAccountCredential() bool {
	return HasAccountCredentialIn(GetDSHHome())
}

// HasAccountCredentialIn checks `$dshHome/.credentials.yaml` for a DeepSeek
// account grant.
func HasAccountCredentialIn(dshHome string) bool {
	if dshHome == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dshHome, ".credentials.yaml"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "deepseek-account-platform/default")
}

// HasStoredOfficialAPIKeyIn checks `$dshHome/.credentials.yaml` for a saved
// `DEEPSEEK_API_KEY` credential record.
func HasStoredOfficialAPIKeyIn(dshHome string) bool {
	if dshHome == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dshHome, ".credentials.yaml"))
	if err != nil {
		return false
	}
	var doc struct {
		Records map[string]any `yaml:"records"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return strings.Contains(string(data), "DEEPSEEK_API_KEY")
	}
	for k := range doc.Records {
		if k == "DEEPSEEK_API_KEY" || strings.HasSuffix(k, "/DEEPSEEK_API_KEY") {
			return true
		}
	}
	return false
}

// ReadSessionSelection returns the recorded provider, model, reasoning effort,
// and agent preset stored in a DeepSeek Harness session projection cache.
func ReadSessionSelection(sessionID string) (provider, model, reasoningEffort, agentPreset string) {
	projPath := ProjectionPath(sessionID)
	if projPath == "" {
		return "", "", "", ""
	}
	data, err := os.ReadFile(projPath)
	if err != nil {
		return "", "", "", ""
	}
	var doc struct {
		Record struct {
			Rows struct {
				AgentPreset struct {
					Val *string `json:"val"`
				} `json:"agentPreset"`
				ModelSelection struct {
					Val struct {
						LastUsed *struct {
							Provider        string `json:"provider"`
							Model           string `json:"model"`
							ReasoningEffort string `json:"reasoningEffort"`
						} `json:"lastUsed"`
					} `json:"val"`
				} `json:"modelSelection"`
			} `json:"rows"`
		} `json:"record"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", "", ""
	}
	if doc.Record.Rows.AgentPreset.Val != nil {
		agentPreset = strings.TrimSpace(*doc.Record.Rows.AgentPreset.Val)
	}
	if lu := doc.Record.Rows.ModelSelection.Val.LastUsed; lu != nil {
		provider = strings.TrimSpace(lu.Provider)
		model = strings.TrimSpace(lu.Model)
		reasoningEffort = strings.TrimSpace(lu.ReasoningEffort)
	}
	return provider, model, reasoningEffort, agentPreset
}

// LoadDesktopProfileConfig reads the user's desktop profile patch file to
// recover their default model route and any configured MCP server entries.
func LoadDesktopProfileConfig(dshHome string) DesktopProfileConfig {
	var cfg DesktopProfileConfig
	if dshHome == "" {
		return cfg
	}
	entries := readCordisPatchSequence(filepath.Join(dshHome, "profiles", "desktop", "cordis.patch.yml"))
	if len(entries) == 0 {
		return cfg
	}

	existingSDK := make(map[string]bool)
	for _, n := range readCordisPatchSequence(filepath.Join(dshHome, "profiles", "sdk-preset", "cordis.patch.yml")) {
		if id := mappingScalar(n, "id"); id != "" {
			existingSDK[id] = true
		}
		if seq := mappingChild(n, "insert"); seq != nil && seq.Kind == yaml.SequenceNode {
			for _, sub := range seq.Content {
				if id := mappingScalar(sub, "id"); id != "" {
					existingSDK[id] = true
				}
			}
		}
	}

	for _, entry := range entries {
		if entry == nil || entry.Kind != yaml.MappingNode {
			continue
		}
		id := mappingScalar(entry, "id")
		name := mappingScalar(entry, "name")
		disabled := strings.EqualFold(mappingScalar(entry, "disabled"), "true")

		if id == "agent-default-model" && !disabled {
			if cfgNode := mappingChild(entry, "config"); cfgNode != nil {
				cfg.DefaultProvider = mappingScalar(cfgNode, "provider")
				cfg.DefaultModel = mappingScalar(cfgNode, "model")
				cfg.DefaultReasoningEffort = mappingScalar(cfgNode, "reasoningEffort")
			}
			continue
		}

		if !disabled && id != "" && !existingSDK[id] &&
			(strings.HasPrefix(id, "mcp-client-") || name == "@deepseek-ai/dsh-mcp-client") {
			cfg.mcpNodes = append(cfg.mcpNodes, entry)
		}
	}
	return cfg
}

// BuildSDKPatchFile materializes desktop MCP server entries into a temporary
// Cordis `--patch` file for `dsh --profile sdk-preset`. If there are no custom
// MCP entries to inject, it returns ("", nil, nil).
func BuildSDKPatchFile(dshHome string) (string, func(), error) {
	cfg := LoadDesktopProfileConfig(dshHome)
	if len(cfg.mcpNodes) == 0 {
		return "", nil, nil
	}

	insertSeq := &yaml.Node{
		Kind:    yaml.SequenceNode,
		Tag:     "!!seq",
		Content: cfg.mcpNodes,
	}
	rootMap := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "insert"},
			insertSeq,
		},
	}
	docSeq := &yaml.Node{
		Kind:    yaml.SequenceNode,
		Tag:     "!!seq",
		Content: []*yaml.Node{rootMap},
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(docSeq); err != nil {
		return "", nil, err
	}
	_ = enc.Close()

	tmp, err := os.CreateTemp("", "airhelm-dsh-patch-*.yml")
	if err != nil {
		return "", nil, err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, err
	}
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	return tmpPath, cleanup, nil
}

// ResolveSDKLaunchConfig chooses the DeepSeek provider route, canonical model
// ID, and reasoning effort for `dsh --profile sdk-preset`.
func ResolveSDKLaunchConfig(dshHome, taskModel, taskEffort, nativeSessionID string, hasAPIKeyEnv bool) SDKLaunchConfig {
	desktopCfg := LoadDesktopProfileConfig(dshHome)
	hasAccount := HasAccountCredentialIn(dshHome)
	hasStoredKey := HasStoredOfficialAPIKeyIn(dshHome)

	var sessProvider, sessModel string
	if nativeSessionID != "" {
		sessProvider, sessModel, _, _ = ReadSessionSelection(nativeSessionID)
	}

	providerUsable := func(p string) bool {
		switch p {
		case "deepseek-account":
			return hasAccount
		case "deepseek-official":
			return hasAPIKeyEnv || hasStoredKey
		default:
			return p != ""
		}
	}

	provider := ""
	switch {
	case hasAPIKeyEnv:
		provider = "deepseek-official"
	case sessProvider != "" && providerUsable(sessProvider):
		provider = sessProvider
	case desktopCfg.DefaultProvider != "" && providerUsable(desktopCfg.DefaultProvider):
		provider = desktopCfg.DefaultProvider
	case hasAccount:
		provider = "deepseek-account"
	default:
		provider = "deepseek-official"
	}

	modelID := strings.TrimSpace(taskModel)
	if modelID == "" {
		modelID = sessModel
	}
	if modelID == "" {
		modelID = desktopCfg.DefaultModel
	}
	if modelID == "" {
		modelID = "deepseek-flash"
	}
	modelID = MapModelID(modelID)

	effort := strings.TrimSpace(taskEffort)
	if effort == "" && nativeSessionID == "" && desktopCfg.DefaultReasoningEffort != "" {
		// Only inherit the desktop profile's effort when using the default/matching
		// model so explicit overrides (e.g., deepseek-chat) aren't rejected.
		if strings.TrimSpace(taskModel) == "" || modelID == MapModelID(desktopCfg.DefaultModel) {
			effort = desktopCfg.DefaultReasoningEffort
		}
	}

	return SDKLaunchConfig{
		Provider:        provider,
		Model:           modelID,
		ReasoningEffort: effort,
	}
}

func readCordisPatchSequence(path string) []*yaml.Node {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root == nil || root.Kind != yaml.SequenceNode {
		return nil
	}
	return root.Content
}

func mappingChild(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mappingScalar(m *yaml.Node, key string) string {
	child := mappingChild(m, key)
	if child == nil || child.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(child.Value)
}
