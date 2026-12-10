package claudeclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

// SessionSummary describes a local Claude Code CLI session discovered under ~/.claude/projects.
type SessionSummary struct {
	ID        string    `json:"id"`
	FilePath  string    `json:"filePath"`
	Title     string    `json:"title"`
	Cwd       string    `json:"cwd"`
	Model     string    `json:"model"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// LookClaudePath locates the claude CLI binary from CLAUDE_BIN, PATH, or common install locations.
func LookClaudePath() (string, error) {
	if explicit := strings.TrimSpace(os.Getenv("CLAUDE_BIN")); explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/claude",
		"/usr/local/bin/claude",
		"/usr/bin/claude",
	}
	if home != "" {
		candidates = append([]string{
			filepath.Join(home, ".claude", "local", "claude"),
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, ".npm-global", "bin", "claude"),
		}, candidates...)
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未探查到 claude 可执行文件 (请确认 Claude Code CLI 已安装并加入 PATH)")
}

// GetVersion returns the installed Claude Code CLI version string if available.
func GetVersion() string {
	bin, err := LookClaudePath()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// GetClaudeHome returns the Claude Code data directory (~/.claude or $CLAUDE_HOME).
func GetClaudeHome() string {
	if h := strings.TrimSpace(os.Getenv("CLAUDE_HOME")); h != "" {
		return filepath.Clean(h)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// BuildHeadlessArgs constructs official headless CLI flags for Claude Code.
func BuildHeadlessArgs(prompt, modelName, resumeSessionID string, readOnly bool) []string {
	args := []string{"-p", prompt, "--output-format", "stream-json", "--verbose"}
	if strings.TrimSpace(modelName) != "" {
		args = append(args, "--model", strings.TrimSpace(modelName))
	}
	if strings.TrimSpace(resumeSessionID) != "" {
		args = append(args, "--resume", strings.TrimSpace(resumeSessionID))
	}
	if readOnly {
		args = append(args, "--permission-mode", "plan")
	} else {
		args = append(args, "--permission-mode", "bypassPermissions")
	}
	return args
}

// FindSessionFile locates the JSONL transcript file for a Claude Code session ID.
func FindSessionFile(sessionID string) string {
	if strings.TrimSpace(sessionID) == "" {
		return ""
	}
	home := GetClaudeHome()
	if home == "" {
		return ""
	}
	projectsDir := filepath.Join(home, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return ""
	}
	for _, pe := range entries {
		if !pe.IsDir() {
			continue
		}
		candidate := filepath.Join(projectsDir, pe.Name(), sessionID+".jsonl")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// ScanSessions discovers recent Claude Code sessions under ~/.claude/projects/*/*.jsonl.
func ScanSessions(cutoff time.Time) ([]SessionSummary, error) {
	home := GetClaudeHome()
	if home == "" {
		return nil, nil
	}
	projectsDir := filepath.Join(home, "projects")
	projectDirs, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var sessions []SessionSummary
	for _, pe := range projectDirs {
		if !pe.IsDir() || strings.HasPrefix(pe.Name(), ".") {
			continue
		}
		projPath := filepath.Join(projectsDir, pe.Name())
		files, err := os.ReadDir(projPath)
		if err != nil {
			continue
		}
		for _, fe := range files {
			if fe.IsDir() || !strings.HasSuffix(fe.Name(), ".jsonl") || strings.HasPrefix(fe.Name(), "agent-") {
				continue
			}
			info, err := fe.Info()
			if err != nil || info.ModTime().Before(cutoff) {
				continue
			}
			fp := filepath.Join(projPath, fe.Name())
			summary := inspectSessionSummary(fp, strings.TrimSuffix(fe.Name(), ".jsonl"), info.ModTime())
			if summary.ID == "" || summary.Title == "" {
				continue
			}
			sessions = append(sessions, summary)
		}
	}

	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})
	return sessions, nil
}

func inspectSessionSummary(filePath, fallbackID string, modTime time.Time) SessionSummary {
	f, err := os.Open(filePath)
	if err != nil {
		return SessionSummary{}
	}
	defer f.Close()

	summary := SessionSummary{
		ID:        fallbackID,
		FilePath:  filePath,
		CreatedAt: modTime,
		UpdatedAt: modTime,
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 32*1024), 4*1024*1024)
	linesScanned := 0
	for scanner.Scan() && linesScanned < 120 {
		linesScanned++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if sid, _ := ev["sessionId"].(string); sid != "" {
			summary.ID = sid
		}
		if cwd, _ := ev["cwd"].(string); cwd != "" && summary.Cwd == "" {
			summary.Cwd = cwd
		}
		if tsStr, _ := ev["timestamp"].(string); tsStr != "" {
			if ts, err := time.Parse(time.RFC3339Nano, tsStr); err == nil {
				if linesScanned == 1 || ts.Before(summary.CreatedAt) {
					summary.CreatedAt = ts
				}
				if ts.After(summary.UpdatedAt) {
					summary.UpdatedAt = ts
				}
			}
		}
		typ, _ := ev["type"].(string)
		if msg, _ := ev["message"].(map[string]any); msg != nil {
			if summary.Model == "" {
				if m, _ := msg["model"].(string); m != "" {
					summary.Model = m
				}
			}
			if typ == "user" && summary.Title == "" && ev["isMeta"] != true {
				txt := extractMessageText(msg["content"])
				if txt != "" {
					summary.Title = model.ExtractSmartTitle(txt)
				}
			}
		}
	}
	return summary
}

// ParseSessionTranscript reads a Claude Code JSONL transcript into ChatMessage turns.
func ParseSessionTranscript(filePath string) ([]model.ChatMessage, model.TaskStatus, string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, model.StatusFinished, "", err
	}
	defer f.Close()

	var history []model.ChatMessage
	partIdx := 0
	toolByCallID := make(map[string]*model.ChatPart)

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev["isMeta"] == true {
			continue
		}
		typ, _ := ev["type"].(string)
		if typ != "user" && typ != "assistant" {
			continue
		}
		msgObj, _ := ev["message"].(map[string]any)
		if msgObj == nil {
			continue
		}

		ts := time.Now()
		if tsStr, _ := ev["timestamp"].(string); tsStr != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, tsStr); err == nil {
				ts = parsed
			}
		}

		if typ == "user" {
			// Skip pure tool_result user echoes, attaching outputs to prior assistant tool calls.
			if blocks, ok := msgObj["content"].([]any); ok {
				var userTexts []string
				for _, b := range blocks {
					bm, _ := b.(map[string]any)
					if bm == nil {
						continue
					}
					switch bType, _ := bm["type"].(string); bType {
					case "text":
						if t, _ := bm["text"].(string); strings.TrimSpace(t) != "" {
							userTexts = append(userTexts, t)
						}
					case "tool_result":
						callID, _ := bm["tool_use_id"].(string)
						if p, exists := toolByCallID[callID]; exists {
							p.Output = formatContentValue(bm["content"])
							if bm["is_error"] == true {
								p.Status = "failed"
							} else {
								p.Status = "completed"
							}
							p.EndedAt = &ts
						}
					}
				}
				if len(userTexts) > 0 {
					history = append(history, model.ChatMessage{
						ID:        fmt.Sprintf("claude-u-%d", len(history)+1),
						Role:      "user",
						Content:   strings.Join(userTexts, "\n"),
						CreatedAt: ts,
						Status:    "completed",
					})
				}
				continue
			}

			if txt := extractMessageText(msgObj["content"]); strings.TrimSpace(txt) != "" {
				history = append(history, model.ChatMessage{
					ID:        fmt.Sprintf("claude-u-%d", len(history)+1),
					Role:      "user",
					Content:   txt,
					CreatedAt: ts,
					Status:    "completed",
				})
			}
			continue
		}

		// Assistant turn: coalesce consecutive assistant JSONL entries into one assistant message if separated only by tool calls.
		var asst *model.ChatMessage
		if len(history) > 0 && history[len(history)-1].Role == "assistant" {
			asst = &history[len(history)-1]
		} else {
			history = append(history, model.ChatMessage{
				ID:        fmt.Sprintf("claude-a-%d", len(history)+1),
				Role:      "assistant",
				CreatedAt: ts,
				Status:    "completed",
			})
			asst = &history[len(history)-1]
		}

		if blocks, ok := msgObj["content"].([]any); ok {
			for _, b := range blocks {
				bm, _ := b.(map[string]any)
				if bm == nil {
					continue
				}
				partIdx++
				switch bType, _ := bm["type"].(string); bType {
				case "text":
					if t, _ := bm["text"].(string); strings.TrimSpace(t) != "" {
						asst.Parts = append(asst.Parts, model.ChatPart{
							ID:        fmt.Sprintf("claude-p-%d", partIdx),
							Kind:      "text",
							Text:      t,
							StartedAt: ts,
						})
					}
				case "thinking":
					if thk, _ := bm["thinking"].(string); strings.TrimSpace(thk) != "" {
						asst.Parts = append(asst.Parts, model.ChatPart{
							ID:        fmt.Sprintf("claude-p-%d", partIdx),
							Kind:      "log",
							Text:      "💭 " + thk,
							StartedAt: ts,
						})
					}
				case "tool_use":
					callID, _ := bm["id"].(string)
					name, _ := bm["name"].(string)
					inputRaw, _ := json.Marshal(bm["input"])
					asst.Parts = append(asst.Parts, model.ChatPart{
						ID:         fmt.Sprintf("claude-p-%d", partIdx),
						ToolCallID: callID,
						Kind:       "tool",
						Name:       name,
						Input:      string(inputRaw),
						Status:     "running",
						StartedAt:  ts,
					})
					if callID != "" {
						toolByCallID[callID] = &asst.Parts[len(asst.Parts)-1]
					}
				}
			}
		} else if txt := extractMessageText(msgObj["content"]); txt != "" {
			partIdx++
			asst.Parts = append(asst.Parts, model.ChatPart{
				ID:        fmt.Sprintf("claude-p-%d", partIdx),
				Kind:      "text",
				Text:      txt,
				StartedAt: ts,
			})
		}

		var textParts []string
		for _, p := range asst.Parts {
			if p.Kind == "text" && strings.TrimSpace(p.Text) != "" {
				textParts = append(textParts, p.Text)
			}
		}
		asst.Content = strings.Join(textParts, "\n\n")
		asst.EndedAt = &ts
	}
	if err := scanner.Err(); err != nil {
		return nil, model.StatusFinished, "", err
	}

	return history, model.StatusFinished, "已完成", nil
}

func extractMessageText(content any) string {
	switch v := content.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var out []string
		for _, item := range v {
			m, _ := item.(map[string]any)
			if m == nil {
				continue
			}
			if typ, _ := m["type"].(string); typ == "text" {
				if txt, _ := m["text"].(string); strings.TrimSpace(txt) != "" {
					out = append(out, strings.TrimSpace(txt))
				}
			}
		}
		return strings.Join(out, "\n")
	}
	return ""
}

func formatContentValue(v any) string {
	if s := extractMessageText(v); s != "" {
		return s
	}
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v)
	return string(b)
}
