package config

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/engines"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/proto"
)

const engineModelCacheTTL = 15 * time.Minute

type cachedEngineModelEntry struct {
	models    []EngineModelOption
	source    string
	fetchedAt time.Time
}

var (
	engineModelCacheMu sync.RWMutex
	engineModelCache   = map[string]cachedEngineModelEntry{}

	validModelIDRe          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$`)
	antigravityEffortTailRe = regexp.MustCompile(`^(.*)-(low|medium|high|xhigh|max)$`)
	antigravityLabelEffRe   = regexp.MustCompile(`(?i)^(.*?)\s*\((low|medium|high|xhigh|max)\)\s*$`)
	codebuddyHelpModelsRe   = regexp.MustCompile(`Currently supported:\s*\(([^)]+)\)`)
)

var canonicalEffortOrder = []string{"low", "medium", "high", "xhigh", "max", "ultra"}

// ResetEngineModelCache clears the in-memory dynamic model cache (primarily for tests).
func ResetEngineModelCache() {
	engineModelCacheMu.Lock()
	defer engineModelCacheMu.Unlock()
	engineModelCache = map[string]cachedEngineModelEntry{}
}

// GetCachedEngineModels returns cached dynamic models for an engine and whether the cache entry is still fresh.
func GetCachedEngineModels(engine string) ([]EngineModelOption, string, bool) {
	norm := proto.NormalizeEngine(engine)
	engineModelCacheMu.RLock()
	entry, ok := engineModelCache[norm]
	engineModelCacheMu.RUnlock()
	if !ok || len(entry.models) == 0 {
		return nil, "", false
	}
	return cloneModelOptions(entry.models), entry.source, time.Since(entry.fetchedAt) < engineModelCacheTTL
}

// HasStaleDynamicModelCache reports whether any available engine lacks a fresh dynamic model list.
func HasStaleDynamicModelCache(engines []EngineInfo) bool {
	for _, eng := range engines {
		if !eng.Available {
			continue
		}
		_, _, fresh := GetCachedEngineModels(eng.Value)
		if !fresh {
			return true
		}
	}
	return false
}

func setCachedEngineModels(engine string, models []EngineModelOption, source string) {
	if len(models) == 0 {
		return
	}
	norm := proto.NormalizeEngine(engine)
	engineModelCacheMu.Lock()
	engineModelCache[norm] = cachedEngineModelEntry{
		models:    cloneModelOptions(models),
		source:    source,
		fetchedAt: time.Now(),
	}
	engineModelCacheMu.Unlock()
}

func cloneModelOptions(src []EngineModelOption) []EngineModelOption {
	if len(src) == 0 {
		return nil
	}
	out := make([]EngineModelOption, len(src))
	for i, m := range src {
		if len(m.Efforts) > 0 {
			m.Efforts = append([]string(nil), m.Efforts...)
		}
		out[i] = m
	}
	return out
}

func orderEfforts(efforts map[string]bool) []string {
	var ordered []string
	for _, level := range canonicalEffortOrder {
		if efforts[level] {
			ordered = append(ordered, level)
		}
	}
	// Preserve any unknown future effort tokens deterministically at the end.
	var extra []string
	for level := range efforts {
		found := false
		for _, known := range canonicalEffortOrder {
			if known == level {
				found = true
				break
			}
		}
		if !found && level != "" {
			extra = append(extra, level)
		}
	}
	sort.Strings(extra)
	return append(ordered, extra...)
}

func hasModelOption(models []EngineModelOption, engine, modelName string) bool {
	trimmed := strings.TrimSpace(modelName)
	if trimmed == "" {
		return false
	}
	base, _ := proto.NormalizeRuntime(engine, trimmed, "")
	for _, opt := range models {
		if strings.EqualFold(opt.Value, trimmed) || (base != "" && strings.EqualFold(opt.Value, base)) {
			return true
		}
	}
	return false
}

func applyDiscoveredModels(engine *EngineInfo, models []EngineModelOption, source string) {
	if engine == nil || len(models) == 0 {
		return
	}
	engine.Models = cloneModelOptions(models)
	engine.ModelsSource = source
	if !hasModelOption(engine.Models, engine.Value, engine.Model) {
		engine.Model = engine.Models[0].Value
	}
}

// applyLocalAndCachedModels attaches instant disk-cached or previously probed dynamic model catalogs
// without spawning subprocesses or performing network I/O.
func (c *AgentConfig) applyLocalAndCachedModels(engines []EngineInfo) {
	for i := range engines {
		eng := &engines[i]
		if !eng.Available {
			continue
		}
		if cached, source, fresh := GetCachedEngineModels(eng.Value); len(cached) > 0 && fresh {
			applyDiscoveredModels(eng, cached, source)
			continue
		}
		switch eng.Value {
		case "codex":
			if models, source := readCodexModelsCache(); len(models) > 0 {
				applyDiscoveredModels(eng, models, source)
			}
		case "codebuddy":
			if models, source := readCodeBuddyStorageModels(); len(models) > 0 {
				applyDiscoveredModels(eng, models, source)
			}
		}
		// If still using static fallback but we have an older cached live snapshot, prefer the live snapshot.
		if eng.ModelsSource == "" {
			if cached, source, _ := GetCachedEngineModels(eng.Value); len(cached) > 0 {
				applyDiscoveredModels(eng, cached, source)
			}
		}
	}
}

// ProbeEngineModels dynamically fetches real available models from local CLIs/services.
// When target is empty, all available engines are probed. When force is false, fresh cached results are reused.
func (c *AgentConfig) ProbeEngineModels(sharedCodex *codexclient.Client, target string, force bool) []EngineInfo {
	engines := c.DiscoverEngines()
	var wg sync.WaitGroup
	for i := range engines {
		eng := &engines[i]
		if !eng.Available || (target != "" && target != eng.Value) {
			continue
		}
		if !force {
			if cached, source, fresh := GetCachedEngineModels(eng.Value); len(cached) > 0 && fresh {
				applyDiscoveredModels(eng, cached, source)
				continue
			}
		}
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			models, source := c.probeSingleEngineModels(eng.Value, sharedCodex)
			if len(models) > 0 {
				setCachedEngineModels(eng.Value, models, source)
				applyDiscoveredModels(eng, models, source)
			}
		})
	}
	wg.Wait()
	return engines
}

func (c *AgentConfig) probeSingleEngineModels(engine string, sharedCodex *codexclient.Client) ([]EngineModelOption, string) {
	switch engine {
	case "antigravity":
		return probeAntigravityModels()
	case "codex":
		socket := ""
		if c != nil {
			socket = c.RemoteControl.CodexSocket
		}
		return probeCodexModels(sharedCodex, socket)
	case "codebuddy":
		return probeCodeBuddyModels()
	case "deepseek":
		return probeDeepSeekModels()
	default:
		ws := ""
		if c != nil {
			ws = c.WorkspaceRoot
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return engines.NewManager(ws).ProbeModels(ctx, engine)
	}
}

func probeAntigravityModels() ([]EngineModelOption, string) {
	path, err := LookAntigravityPath()
	if err != nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "models")
	cmd.Dir = model.SafeDaemonWorkDir()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, ""
	}
	models := parseAntigravityModels(string(out))
	if len(models) == 0 {
		return nil, ""
	}
	return models, "antigravity_cli"
}

func parseAntigravityModels(output string) []EngineModelOption {
	type rawEntry struct {
		id    string
		label string
	}
	var entries []rawEntry
	for _, rawLine := range strings.Split(output, "\n") {
		// Strip any carriage-return spinner prefix if present.
		if idx := strings.LastIndex(rawLine, "\r"); idx >= 0 {
			rawLine = rawLine[idx+1:]
		}
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		var id, label string
		if parts := strings.Split(line, "\t"); len(parts) == 2 {
			id = strings.TrimSpace(parts[0])
			label = strings.TrimSpace(parts[1])
		} else if !strings.Contains(line, "\t") {
			// Fallback for space-aligned tabular output (2+ spaces separating ID and display name).
			if sep := regexp.MustCompile(`\s{2,}`).Split(line, 2); len(sep) == 2 {
				id = strings.TrimSpace(sep[0])
				label = strings.TrimSpace(sep[1])
			}
		}
		if id == "" || label == "" || !validModelIDRe.MatchString(id) {
			continue
		}
		entries = append(entries, rawEntry{id: id, label: label})
	}
	if len(entries) == 0 {
		return nil
	}

	type groupedModel struct {
		baseID      string
		baseLabel   string
		firstRawID  string
		firstLabel  string
		firstEffort string
		efforts     map[string]bool
		standalone  bool
	}
	var order []string
	groups := make(map[string]*groupedModel)

	for _, e := range entries {
		lowerID := strings.ToLower(e.id)
		idMatch := antigravityEffortTailRe.FindStringSubmatch(lowerID)
		labelMatch := antigravityLabelEffRe.FindStringSubmatch(e.label)

		if len(idMatch) == 3 && len(labelMatch) == 3 && strings.EqualFold(idMatch[2], labelMatch[2]) && !strings.Contains(lowerID, "orchestrator") {
			effort := strings.ToLower(idMatch[2])
			baseID := e.id[:len(e.id)-len(effort)-1]
			baseLabel := strings.TrimSpace(labelMatch[1])
			key := "group:" + strings.ToLower(baseID)
			g, exists := groups[key]
			if !exists {
				g = &groupedModel{
					baseID:      baseID,
					baseLabel:   baseLabel,
					firstRawID:  e.id,
					firstLabel:  e.label,
					firstEffort: effort,
					efforts:     map[string]bool{},
				}
				groups[key] = g
				order = append(order, key)
			}
			g.efforts[effort] = true
			continue
		}

		key := "exact:" + lowerID
		if _, exists := groups[key]; !exists {
			groups[key] = &groupedModel{
				baseID:     e.id,
				baseLabel:  e.label,
				firstRawID: e.id,
				firstLabel: e.label,
				standalone: true,
			}
			order = append(order, key)
		}
	}

	result := make([]EngineModelOption, 0, len(order))
	for _, key := range order {
		g := groups[key]
		if g.standalone || len(g.efforts) <= 1 {
			result = append(result, EngineModelOption{
				Label:      g.firstLabel,
				Value:      g.firstRawID,
				EffortMode: "none",
			})
			continue
		}
		efforts := orderEfforts(g.efforts)
		defaultEffort := g.firstEffort
		if g.efforts["high"] {
			defaultEffort = "high"
		} else if defaultEffort == "" && len(efforts) > 0 {
			defaultEffort = efforts[0]
		}
		result = append(result, EngineModelOption{
			Label:         g.baseLabel,
			Value:         g.baseID,
			Efforts:       efforts,
			DefaultEffort: defaultEffort,
			EffortMode:    "suffix",
		})
	}
	return result
}

func probeCodexModels(client *codexclient.Client, socket string) ([]EngineModelOption, string) {
	// Avoid spawning ephemeral `codex app-server` subprocesses every TTL cycle when
	// no live Codex client/socket exists and `~/.codex/models_cache.json` already has models.
	if (client == nil || !client.IsAlive()) && socket == "" && !codexclient.HasAliveClient() {
		if cached, source := readCodexModelsCache(); len(cached) > 0 {
			return cached, source
		}
	}
	if models := fetchCodexModelsRPC(client, socket); len(models) > 0 {
		return models, "codex_app_server"
	}
	return readCodexModelsCache()
}

func fetchCodexModelsRPC(client *codexclient.Client, socket string) []EngineModelOption {
	owned := false
	if client == nil || !client.IsAlive() {
		if socket == "" {
			socket = codexclient.DetectSharedSocket()
		}
		var err error
		if socket != "" {
			client, err = codexclient.OpenShared(socket)
		} else {
			client, err = codexclient.NewClient()
		}
		if err != nil {
			return nil
		}
		owned = true
	}
	if owned {
		defer client.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var resp struct {
		Data []struct {
			ID                        string `json:"id"`
			Model                     string `json:"model"`
			DisplayName               string `json:"displayName"`
			Description               string `json:"description"`
			Hidden                    bool   `json:"hidden"`
			IsDefault                 bool   `json:"isDefault"`
			DefaultReasoningEffort    string `json:"defaultReasoningEffort"`
			SupportedReasoningEfforts []struct {
				ReasoningEffort string `json:"reasoningEffort"`
				Effort          string `json:"effort"`
			} `json:"supportedReasoningEfforts"`
		} `json:"data"`
	}
	if err := client.Call(ctx, "model/list", map[string]any{"includeHidden": false}, &resp); err != nil {
		return nil
	}

	var defaultOpts, otherOpts []EngineModelOption
	seen := map[string]bool{}
	for _, item := range resp.Data {
		if item.Hidden {
			continue
		}
		id := strings.TrimSpace(item.Model)
		if id == "" {
			id = strings.TrimSpace(item.ID)
		}
		if id == "" || seen[strings.ToLower(id)] {
			continue
		}
		seen[strings.ToLower(id)] = true

		label := strings.TrimSpace(item.DisplayName)
		if label == "" {
			label = id
		}
		effortSet := map[string]bool{}
		for _, e := range item.SupportedReasoningEfforts {
			lvl := strings.ToLower(strings.TrimSpace(e.ReasoningEffort))
			if lvl == "" {
				lvl = strings.ToLower(strings.TrimSpace(e.Effort))
			}
			if lvl != "" {
				effortSet[lvl] = true
			}
		}
		efforts := orderEfforts(effortSet)
		effortMode := "none"
		defaultEffort := ""
		if len(efforts) > 0 {
			effortMode = "flag"
			defaultEffort = strings.ToLower(strings.TrimSpace(item.DefaultReasoningEffort))
			if defaultEffort == "" || !effortSet[defaultEffort] {
				if effortSet["high"] {
					defaultEffort = "high"
				} else {
					defaultEffort = efforts[0]
				}
			}
		}
		opt := EngineModelOption{
			Label:         label,
			Value:         id,
			Desc:          strings.TrimSpace(item.Description),
			Efforts:       efforts,
			DefaultEffort: defaultEffort,
			EffortMode:    effortMode,
		}
		if item.IsDefault {
			defaultOpts = append(defaultOpts, opt)
		} else {
			otherOpts = append(otherOpts, opt)
		}
	}
	return append(defaultOpts, otherOpts...)
}

func codexHomeDir() string {
	if h := strings.TrimSpace(os.Getenv("CODEX_HOME")); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// readCodexConfigDefaultModel reads the top-level `model = "..."` setting from ~/.codex/config.toml.
func readCodexConfigDefaultModel() string {
	home := codexHomeDir()
	if home == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return ""
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			// Only inspect top-level keys before the first TOML section header.
			break
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if key != "model" {
			continue
		}
		val := strings.TrimSpace(line[idx+1:])
		if commentIdx := strings.IndexByte(val, '#'); commentIdx >= 0 {
			val = strings.TrimSpace(val[:commentIdx])
		}
		val = strings.Trim(val, `"'`)
		if val != "" && validModelIDRe.MatchString(val) {
			return val
		}
	}
	return ""
}

// ResolveCodexModel replaces legacy/stale fallback defaults (e.g. gpt-6.2-astra)
// with the user's ~/.codex/config.toml model or the first live discovered Codex model.
func ResolveCodexModel(configured string) string {
	trimmed := strings.TrimSpace(configured)
	norm := strings.ToLower(trimmed)
	isStaleDefault := norm == "" || norm == "default" || norm == "gpt-6.2-astra" || norm == "6.2 astra high"

	live, _, _ := GetCachedEngineModels("codex")
	if len(live) == 0 {
		live, _ = readCodexModelsCache()
	}
	if len(live) > 0 {
		for _, m := range live {
			if strings.EqualFold(trimmed, strings.TrimSpace(m.Value)) {
				return m.Value
			}
		}
		if isStaleDefault {
			if cfgModel := readCodexConfigDefaultModel(); cfgModel != "" {
				for _, m := range live {
					if strings.EqualFold(cfgModel, strings.TrimSpace(m.Value)) {
						return m.Value
					}
				}
			}
			return live[0].Value
		}
		return trimmed
	}
	if isStaleDefault {
		if cfgModel := readCodexConfigDefaultModel(); cfgModel != "" {
			return cfgModel
		}
	}
	return trimmed
}

func readCodexModelsCache() ([]EngineModelOption, string) {
	home := codexHomeDir()
	if home == "" {
		return nil, ""
	}
	data, err := os.ReadFile(filepath.Join(home, "models_cache.json"))
	if err != nil {
		return nil, ""
	}
	models := parseCodexModelsCache(data)
	if len(models) == 0 {
		return nil, ""
	}
	return models, "codex_cache"
}

func parseCodexModelsCache(data []byte) []EngineModelOption {
	var cache struct {
		Models []struct {
			Slug                    string `json:"slug"`
			ID                      string `json:"id"`
			DisplayName             string `json:"display_name"`
			Description             string `json:"description"`
			Visibility              string `json:"visibility"`
			DefaultReasoningLevel   string `json:"default_reasoning_level"`
			SupportedReasoningLevel []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}
	var res []EngineModelOption
	seen := map[string]bool{}
	for _, m := range cache.Models {
		if strings.EqualFold(strings.TrimSpace(m.Visibility), "hide") {
			continue
		}
		id := strings.TrimSpace(m.Slug)
		if id == "" {
			id = strings.TrimSpace(m.ID)
		}
		if id == "" || seen[strings.ToLower(id)] {
			continue
		}
		seen[strings.ToLower(id)] = true
		label := strings.TrimSpace(m.DisplayName)
		if label == "" {
			label = id
		}
		effortSet := map[string]bool{}
		for _, lvl := range m.SupportedReasoningLevel {
			if e := strings.ToLower(strings.TrimSpace(lvl.Effort)); e != "" {
				effortSet[e] = true
			}
		}
		efforts := orderEfforts(effortSet)
		effortMode := "none"
		defaultEffort := ""
		if len(efforts) > 0 {
			effortMode = "flag"
			defaultEffort = strings.ToLower(strings.TrimSpace(m.DefaultReasoningLevel))
			if defaultEffort == "" || !effortSet[defaultEffort] {
				if effortSet["high"] {
					defaultEffort = "high"
				} else {
					defaultEffort = efforts[0]
				}
			}
		}
		res = append(res, EngineModelOption{
			Label:         label,
			Value:         id,
			Desc:          strings.TrimSpace(m.Description),
			Efforts:       efforts,
			DefaultEffort: defaultEffort,
			EffortMode:    effortMode,
		})
	}
	return res
}

func probeCodeBuddyModels() ([]EngineModelOption, string) {
	if models, source := readCodeBuddyStorageModels(); len(models) > 0 {
		return models, source
	}
	cbBin, err := codebuddyclient.LookCodeBuddyPath()
	if err != nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cbBin, "--help")
	cmd.Dir = model.SafeDaemonWorkDir()
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return nil, ""
	}
	models := parseCodeBuddyHelpModels(string(out))
	if len(models) == 0 {
		return nil, ""
	}
	return models, "codebuddy_cli"
}

func readCodeBuddyStorageModels() ([]EngineModelOption, string) {
	cbHome := codebuddyclient.GetCodeBuddyHome()
	if cbHome == "" {
		return nil, ""
	}
	storageDir := filepath.Join(cbHome, "local_storage")
	entries, err := os.ReadDir(storageDir)
	if err != nil {
		return nil, ""
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".info") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() == 0 || info.Size() > 2<<20 {
			continue
		}
		data, err := os.ReadFile(filepath.Join(storageDir, entry.Name()))
		if err != nil {
			continue
		}
		if models := parseCodeBuddyStorageJSON(data); len(models) > 0 {
			return models, "codebuddy_storage"
		}
	}
	return nil, ""
}

func parseCodeBuddyStorageJSON(data []byte) []EngineModelOption {
	type cbModelMeta struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
	}
	type cbDataPayload struct {
		Agents []struct {
			Description string   `json:"description"`
			Models      []string `json:"models"`
		} `json:"agents"`
		Models []cbModelMeta `json:"models"`
	}
	type cbRecord struct {
		Data cbDataPayload `json:"data"`
	}

	var payload cbDataPayload
	var records []cbRecord
	if err := json.Unmarshal(data, &records); err == nil && len(records) > 0 {
		for _, rec := range records {
			if len(rec.Data.Models) > 0 || len(rec.Data.Agents) > 0 {
				payload = rec.Data
				break
			}
		}
	} else {
		var single cbRecord
		if err := json.Unmarshal(data, &single); err == nil {
			payload = single.Data
		}
	}

	if len(payload.Models) == 0 && len(payload.Agents) == 0 {
		return nil
	}

	metaByID := make(map[string]cbModelMeta, len(payload.Models))
	for _, m := range payload.Models {
		if id := strings.TrimSpace(m.ID); id != "" {
			metaByID[id] = m
		}
	}

	var orderedIDs []string
	for _, ag := range payload.Agents {
		if strings.EqualFold(strings.TrimSpace(ag.Description), "cli agent") && len(ag.Models) > 0 {
			orderedIDs = ag.Models
			break
		}
	}
	if len(orderedIDs) == 0 {
		for _, ag := range payload.Agents {
			if len(ag.Models) > 0 {
				orderedIDs = ag.Models
				break
			}
		}
	}
	if len(orderedIDs) == 0 {
		for _, m := range payload.Models {
			if id := strings.TrimSpace(m.ID); id != "" {
				orderedIDs = append(orderedIDs, id)
			}
		}
	}

	// Detect duplicate display names so distinct IDs (e.g. hy4flash vs hy4flash-free) remain clear.
	nameCounts := map[string]int{}
	resolvedLabel := func(id string) string {
		if m, ok := metaByID[id]; ok {
			if dn := strings.TrimSpace(m.DisplayName); dn != "" {
				return dn
			}
			if n := strings.TrimSpace(m.Name); n != "" {
				return n
			}
		}
		return id
	}
	seenID := map[string]bool{}
	var uniqueIDs []string
	for _, raw := range orderedIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seenID[id] {
			continue
		}
		seenID[id] = true
		uniqueIDs = append(uniqueIDs, id)
		nameCounts[strings.ToLower(resolvedLabel(id))]++
	}

	res := make([]EngineModelOption, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		label := resolvedLabel(id)
		if nameCounts[strings.ToLower(label)] > 1 {
			if strings.HasSuffix(strings.ToLower(id), "-free") {
				label += " (Free)"
			} else {
				label = label + " (" + id + ")"
			}
		}
		res = append(res, EngineModelOption{
			Label:      label,
			Value:      id,
			Desc:       strings.TrimSpace(metaByID[id].Description),
			EffortMode: "none",
		})
	}
	return res
}

func parseCodeBuddyHelpModels(helpText string) []EngineModelOption {
	m := codebuddyHelpModelsRe.FindStringSubmatch(helpText)
	if len(m) < 2 {
		return nil
	}
	parts := strings.Split(m[1], ",")
	var res []EngineModelOption
	seen := map[string]bool{}
	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" || !validModelIDRe.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		res = append(res, EngineModelOption{
			Label:      id,
			Value:      id,
			EffortMode: "none",
		})
	}
	return res
}

func probeDeepSeekModels() ([]EngineModelOption, string) {
	dshPath, err := deepseekclient.LookDshPath()
	if err != nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, dshPath, "--profile", "headless", "--dump-config")
	cmd.Dir = model.SafeDaemonWorkDir()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return nil, ""
	}
	models := parseDeepSeekDumpConfigModels(string(out))
	if len(models) == 0 {
		return nil, ""
	}
	return models, "deepseek_config"
}

func parseDeepSeekDumpConfigModels(configYAML string) []EngineModelOption {
	lines := strings.Split(configYAML, "\n")
	inDefaultModelBlock := false
	var modelID, provider string
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "- id:") {
			if inDefaultModelBlock && modelID != "" {
				break
			}
			inDefaultModelBlock = strings.Contains(trimmed, "agent-default-model")
			continue
		}
		if !inDefaultModelBlock {
			continue
		}
		if strings.HasPrefix(trimmed, "model:") {
			modelID = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "model:")), `"'`)
		} else if strings.HasPrefix(trimmed, "provider:") {
			provider = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "provider:")), `"'`)
		}
	}
	if modelID == "" {
		return nil
	}
	desc := "DeepSeek Harness 当前配置模型"
	if provider != "" {
		desc = "DeepSeek Harness 当前配置模型 (" + provider + ")"
	}
	return []EngineModelOption{
		{
			Label:      formatDeepSeekModelLabel(modelID),
			Value:      modelID,
			Desc:       desc,
			EffortMode: "none",
		},
	}
}

func formatDeepSeekModelLabel(id string) string {
	parts := strings.Split(strings.TrimSpace(id), "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		lower := strings.ToLower(p)
		switch lower {
		case "deepseek":
			parts[i] = "DeepSeek"
		case "flash":
			parts[i] = "Flash"
		case "pro":
			parts[i] = "Pro"
		case "chat":
			parts[i] = "Chat"
		case "reasoner":
			parts[i] = "Reasoner"
		default:
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
