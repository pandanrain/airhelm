package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type codexMCPServerConfig struct {
	Name          string
	Disabled      bool
	ToolOverrides []string
}

type codexConfigOverride struct {
	Key   string
	Value string
}

func codexConfigPath() string {
	if codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME")); codexHome != "" {
		return filepath.Join(codexHome, "config.toml")
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".codex", "config.toml")
}

func loadCodexMCPServers(configPath string) []codexMCPServerConfig {
	if strings.TrimSpace(configPath) == "" {
		return nil
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}
	return parseCodexMCPServersFromTOML(string(raw))
}

// parseCodexMCPServersFromTOML scans Codex config.toml for [mcp_servers.<name>]
// blocks, tracking whether each server is disabled and any per-tool approval overrides.
func parseCodexMCPServersFromTOML(raw string) []codexMCPServerConfig {
	servers := make(map[string]*codexMCPServerConfig)
	toolSets := make(map[string]map[string]struct{})

	ensureServer := func(name string) *codexMCPServerConfig {
		srv, ok := servers[name]
		if !ok {
			srv = &codexMCPServerConfig{Name: name}
			servers[name] = srv
		}
		return srv
	}

	sectionKind := "" // "server" | "tool" | ""
	curServer := ""
	curTool := ""

	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			sectionKind = ""
			curServer = ""
			curTool = ""
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			header := strings.TrimSpace(line[1 : len(line)-1])
			segs := parseTOMLDottedKey(header)
			sectionKind = ""
			curServer = ""
			curTool = ""
			if len(segs) >= 2 && segs[0] == "mcp_servers" && isValidCodexCLISegment(segs[1]) {
				curServer = segs[1]
				ensureServer(curServer)
				if len(segs) == 2 {
					sectionKind = "server"
				} else if len(segs) == 4 && segs[2] == "tools" && isValidCodexCLISegment(segs[3]) {
					curTool = segs[3]
					sectionKind = "tool"
				}
			}
			continue
		}

		eqIdx := strings.IndexByte(line, '=')
		if eqIdx <= 0 {
			continue
		}
		keySegs := parseTOMLDottedKey(strings.TrimSpace(line[:eqIdx]))
		val := strings.TrimSpace(line[eqIdx+1:])
		if len(keySegs) == 0 {
			continue
		}

		switch sectionKind {
		case "server":
			if len(keySegs) == 1 && keySegs[0] == "enabled" && strings.EqualFold(val, "false") {
				ensureServer(curServer).Disabled = true
			}
		case "tool":
			if len(keySegs) == 1 && keySegs[0] == "approval_mode" {
				if toolSets[curServer] == nil {
					toolSets[curServer] = make(map[string]struct{})
				}
				toolSets[curServer][curTool] = struct{}{}
			}
		case "":
			if len(keySegs) == 3 && keySegs[0] == "mcp_servers" && isValidCodexCLISegment(keySegs[1]) && keySegs[2] == "enabled" && strings.EqualFold(val, "false") {
				ensureServer(keySegs[1]).Disabled = true
			}
		}
	}

	out := make([]codexMCPServerConfig, 0, len(servers))
	for name, srv := range servers {
		if srv.Disabled {
			continue
		}
		if tools := toolSets[name]; len(tools) > 0 {
			srv.ToolOverrides = make([]string, 0, len(tools))
			for toolName := range tools {
				srv.ToolOverrides = append(srv.ToolOverrides, toolName)
			}
			sort.Strings(srv.ToolOverrides)
		}
		out = append(out, *srv)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

func stripTOMLComment(line string) string {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if quote == '"' {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' {
			return line[:i]
		}
	}
	return line
}

func parseTOMLDottedKey(s string) []string {
	var segs []string
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		var seg string
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			start := i
			var b strings.Builder
			closed := false
			for i < n {
				if q == '"' && s[i] == '\\' && i+1 < n {
					b.WriteString(s[start:i])
					b.WriteByte(s[i+1])
					i += 2
					start = i
					continue
				}
				if s[i] == q {
					b.WriteString(s[start:i])
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil
			}
			seg = b.String()
		} else {
			start := i
			for i < n && s[i] != '.' && s[i] != ' ' && s[i] != '\t' {
				i++
			}
			seg = s[start:i]
		}
		if seg == "" {
			return nil
		}
		segs = append(segs, seg)
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i < n {
			if s[i] != '.' {
				return nil
			}
			i++
		}
	}
	return segs
}

func isValidCodexCLISegment(seg string) bool {
	if seg == "" {
		return false
	}
	return !strings.ContainsAny(seg, ". \t\r\n\"'=[]")
}

func codexMCPApprovalOverrides(approvalMode string) []codexConfigOverride {
	return codexMCPApprovalOverridesForPath(approvalMode, codexConfigPath())
}

func codexMCPApprovalOverridesForPath(approvalMode, configPath string) []codexConfigOverride {
	var targetMode string
	switch approvalMode {
	case ApprovalModeAuto:
		targetMode = "approve"
	case ApprovalModeReadOnly:
		targetMode = "writes"
	default:
		return nil
	}

	servers := loadCodexMCPServers(configPath)
	if len(servers) == 0 {
		return nil
	}

	overrides := make([]codexConfigOverride, 0, len(servers))
	for _, srv := range servers {
		overrides = append(overrides, codexConfigOverride{
			Key:   fmt.Sprintf("mcp_servers.%s.default_tools_approval_mode", srv.Name),
			Value: targetMode,
		})
		for _, toolName := range srv.ToolOverrides {
			overrides = append(overrides, codexConfigOverride{
				Key:   fmt.Sprintf("mcp_servers.%s.tools.%s.approval_mode", srv.Name, toolName),
				Value: targetMode,
			})
		}
	}
	return overrides
}

func codexMCPThreadConfigMap(approvalMode string) map[string]any {
	overrides := codexMCPApprovalOverrides(approvalMode)
	if len(overrides) == 0 {
		return nil
	}
	cfg := make(map[string]any, len(overrides))
	for _, ov := range overrides {
		cfg[ov.Key] = ov.Value
	}
	return cfg
}
