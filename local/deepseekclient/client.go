package deepseekclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// DSHTurn 表示 DeepSeek Harness 会话中的一轮对话
type DSHTurn struct {
	Turn     int    `json:"turn"`
	Prompt   string `json:"prompt"`
	Response string `json:"response"`
}

// DSHSessionSummary 表示 DeepSeek Harness 的会话概要
type DSHSessionSummary struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Cwd        string    `json:"cwd"`
	Model      string    `json:"model"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	TurnsCount int       `json:"turnsCount"`
	IsLocked   bool      `json:"isLocked"`
	Turns      []DSHTurn `json:"turns,omitempty"`
}

// LookDshPath 探查本地系统中的 dsh (DeepSeek Harness CLI) 可执行文件路径
func LookDshPath() (string, error) {
	if p, err := exec.LookPath("dsh"); err == nil {
		return p, nil
	}
	commonPaths := []string{
		"/usr/local/bin/dsh",
		"/opt/homebrew/bin/dsh",
		"/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh",
	}
	for _, p := range commonPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未探查到 dsh (DeepSeek Harness CLI) 可执行文件")
}

// IsAppInstalled 检查 DeepSeek Harness Desktop App 是否已安装
func IsAppInstalled() bool {
	appPath := "/Applications/DeepSeek Harness.app"
	_, err := os.Stat(appPath)
	return err == nil
}

// GetDSHHome 获取 DeepSeek Harness 数据根目录 (~/.dsh)
func GetDSHHome() string {
	if h := os.Getenv("DSH_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".dsh")
}

// GetAccountInfo 读取本地 DeepSeek Harness 凭据信息
func GetAccountInfo() string {
	dshHome := GetDSHHome()
	if dshHome == "" {
		return "未安装"
	}
	credFile := filepath.Join(dshHome, ".credentials.yaml")
	data, err := os.ReadFile(credFile)
	if err != nil {
		if IsAppInstalled() {
			return "DeepSeek Harness"
		}
		return "未登录"
	}
	content := string(data)
	if strings.Contains(content, "deepseek-account-platform/default") {
		return "DeepSeek 官方账号"
	}
	if strings.Contains(content, "client-connection/browser-session") {
		return "DeepSeek 客户端授权"
	}
	return "DeepSeek 账号"
}

// SanitizePathToDSHDir 将物理工作区路径转换为 DeepSeek Harness 目录命名规范
// 例: /Users/dev/workspace/project -> --Users-dev-workspace-project--
func SanitizePathToDSHDir(absPath string) string {
	clean := filepath.Clean(absPath)
	replaced := strings.ReplaceAll(clean, "/", "-")
	return fmt.Sprintf("-%s-", replaced)
}

// projectionFileFormat 对应 session_projcache/sessions/<id>.json 结构
type projectionFileFormat struct {
	Version int `json:"version"`
	Record  struct {
		Identity struct {
			FormatVersion int    `json:"formatVersion"`
			CreatedAt     int64  `json:"createdAt"`
			Cwd           string `json:"cwd"`
		} `json:"identity"`
		Rows struct {
			Title struct {
				Val *string `json:"val"`
			} `json:"title"`
			SessionListMetadata struct {
				Val struct {
					Blank        bool   `json:"blank"`
					LastPromptAt *int64 `json:"lastPromptAt"`
				} `json:"val"`
			} `json:"sessionListMetadata"`
			TimeContext struct {
				Val struct {
					LastMessageTime *int64 `json:"lastMessageTime"`
				} `json:"val"`
			} `json:"timeContext"`
			ModelSelection struct {
				Val struct {
					LastUsed *struct {
						Provider string `json:"provider"`
						Model    string `json:"model"`
					} `json:"lastUsed"`
				} `json:"val"`
			} `json:"modelSelection"`
			TurnOutline struct {
				Val struct {
					Turns []struct {
						Turn     int    `json:"turn"`
						Prompt   string `json:"prompt"`
						Response string `json:"response"`
					} `json:"turns"`
				} `json:"val"`
			} `json:"turnOutline"`
		} `json:"rows"`
	} `json:"record"`
}

// ScanSessions 扫描本地 DeepSeek Harness 的全部有效会话
func ScanSessions(cutoff time.Time) ([]*DSHSessionSummary, error) {
	dshHome := GetDSHHome()
	if dshHome == "" {
		return nil, fmt.Errorf("无法获取 dshHome")
	}

	sessionsCacheDir := filepath.Join(dshHome, "storages", "session_projcache", "sessions")
	entries, err := os.ReadDir(sessionsCacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var results []*DSHSessionSummary

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		sessionID := strings.TrimSuffix(entry.Name(), ".json")
		filePath := filepath.Join(sessionsCacheDir, entry.Name())

		data, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}

		var proj projectionFileFormat
		if err := json.Unmarshal(data, &proj); err != nil {
			continue
		}

		rows := proj.Record.Rows
		turnsRaw := rows.TurnOutline.Val.Turns

		// 过滤尚未产生任何实质交互的空白草稿会话
		if rows.SessionListMetadata.Val.Blank && len(turnsRaw) == 0 {
			continue
		}

		createdAt := time.UnixMilli(proj.Record.Identity.CreatedAt)
		updatedAt := createdAt
		if rows.TimeContext.Val.LastMessageTime != nil && *rows.TimeContext.Val.LastMessageTime > 0 {
			updatedAt = time.UnixMilli(*rows.TimeContext.Val.LastMessageTime)
		} else if rows.SessionListMetadata.Val.LastPromptAt != nil && *rows.SessionListMetadata.Val.LastPromptAt > 0 {
			updatedAt = time.UnixMilli(*rows.SessionListMetadata.Val.LastPromptAt)
		}

		if !cutoff.IsZero() && updatedAt.Before(cutoff) {
			continue
		}

		title := ""
		if rows.Title.Val != nil && strings.TrimSpace(*rows.Title.Val) != "" {
			title = strings.TrimSpace(*rows.Title.Val)
		} else if len(turnsRaw) > 0 && strings.TrimSpace(turnsRaw[0].Prompt) != "" {
			firstPrompt := strings.TrimSpace(turnsRaw[0].Prompt)
			firstPrompt = strings.ReplaceAll(firstPrompt, "\n", " ")
			if len([]rune(firstPrompt)) > 30 {
				title = string([]rune(firstPrompt)[:30]) + "..."
			} else {
				title = firstPrompt
			}
		} else {
			shortID := sessionID
			if len(shortID) > 16 {
				shortID = shortID[len(shortID)-8:]
			}
			title = fmt.Sprintf("DeepSeek 会话 (%s)", shortID)
		}

		modelName := "deepseek-v4.1-flash"
		if rows.ModelSelection.Val.LastUsed != nil && rows.ModelSelection.Val.LastUsed.Model != "" {
			m := rows.ModelSelection.Val.LastUsed.Model
			if m == "deepseek-flash" {
				modelName = "deepseek-v4.1-flash"
			} else {
				modelName = m
			}
		}

		cwd := proj.Record.Identity.Cwd
		isLocked := IsSessionLocked(sessionID, cwd)

		var turns []DSHTurn
		for _, t := range turnsRaw {
			turns = append(turns, DSHTurn{
				Turn:     t.Turn,
				Prompt:   t.Prompt,
				Response: t.Response,
			})
		}

		results = append(results, &DSHSessionSummary{
			ID:         sessionID,
			Title:      title,
			Cwd:        cwd,
			Model:      modelName,
			CreatedAt:  createdAt,
			UpdatedAt:  updatedAt,
			TurnsCount: len(turns),
			IsLocked:   isLocked,
			Turns:      turns,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].UpdatedAt.After(results[j].UpdatedAt)
	})

	return results, nil
}

// ReadSessionDetail 读取单个 DeepSeek Harness 会话的投影详情与对话历史
func ProjectionPath(sessionID string) string {
	if sessionID == "" || sessionID == "." || sessionID == ".." || filepath.Base(sessionID) != sessionID {
		return ""
	}
	if home := GetDSHHome(); home != "" {
		return filepath.Join(home, "storages", "session_projcache", "sessions", sessionID+".json")
	}
	return ""
}

func SessionLockPath(sessionID, cwd string) string {
	if !filepath.IsAbs(cwd) || ProjectionPath(sessionID) == "" {
		return ""
	}
	return filepath.Join(GetDSHHome(), "sessions", SanitizePathToDSHDir(cwd), sessionID, "session.lock")
}

func isLockFileHeld(lockPath string) bool {
	if lockPath == "" {
		return false
	}
	f, err := os.OpenFile(lockPath, os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	defer f.Close()

	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false
	}
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}

// IsSessionLocked checks whether the native DeepSeek Harness or another process
// currently holds an advisory flock on session.lock (not merely whether the
// lock file lingers on disk).
func IsSessionLocked(sessionID, cwd string) bool {
	return isLockFileHeld(SessionLockPath(sessionID, cwd))
}

// UpdateSessionTitle updates the cached projection title for an existing DeepSeek
// Harness session without disturbing any other projection fields.
func UpdateSessionTitle(sessionID, title string) error {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return nil
	}
	projPath := ProjectionPath(sessionID)
	if projPath == "" {
		return nil
	}
	data, err := os.ReadFile(projPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	record, ok := doc["record"].(map[string]any)
	if !ok {
		return nil
	}
	rows, ok := record["rows"].(map[string]any)
	if !ok {
		rows = map[string]any{}
		record["rows"] = rows
	}
	titleRow, ok := rows["title"].(map[string]any)
	if !ok {
		titleRow = map[string]any{}
		rows["title"] = titleRow
	}
	if cur, _ := titleRow["val"].(string); strings.TrimSpace(cur) == cleanTitle {
		return nil
	}
	titleRow["val"] = cleanTitle

	encoded, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(projPath), ".proj-title-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, projPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// DeleteSession removes the DeepSeek Harness projection cache and local session
// directory when the session is not actively locked by the native host.
func DeleteSession(sessionID, cwd string) error {
	projPath := ProjectionPath(sessionID)
	if projPath == "" {
		return fmt.Errorf("DeepSeek 会话 ID 无效")
	}
	if cwd == "" {
		if detail, err := ReadSessionDetail(sessionID); err == nil {
			cwd = detail.Cwd
		}
	}
	if cwd != "" && IsSessionLocked(sessionID, cwd) {
		return fmt.Errorf("DeepSeek 会话 %s 正在原生端运行，无法删除", sessionID)
	}
	if err := os.Remove(projPath); err != nil && !os.IsNotExist(err) {
		return err
	}

	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, "/\\\x00") {
		return fmt.Errorf("invalid sessionID: %q", sessionID)
	}
	home := GetDSHHome()
	if home == "" {
		return nil
	}
	sessionsRoot := filepath.Join(home, "sessions")
	if filepath.IsAbs(cwd) {
		sessDir := filepath.Join(sessionsRoot, SanitizePathToDSHDir(cwd), sessionID)
		if err := os.RemoveAll(sessDir); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	entries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sessDir := filepath.Join(sessionsRoot, entry.Name(), sessionID)
		if _, err := os.Stat(sessDir); err != nil {
			continue
		}
		// Avoid deleting a session directory whose lock is actively held.
		if isLockFileHeld(filepath.Join(sessDir, "session.lock")) {
			return fmt.Errorf("DeepSeek 会话 %s 正在原生端运行，无法删除", sessionID)
		}
		if err := os.RemoveAll(sessDir); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func ReadSessionDetail(sessionID string) (*DSHSessionSummary, error) {
	filePath := ProjectionPath(sessionID)
	if filePath == "" {
		return nil, fmt.Errorf("DeepSeek 会话投影路径无效")
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	var proj projectionFileFormat
	if err := json.Unmarshal(data, &proj); err != nil {
		return nil, err
	}

	rows := proj.Record.Rows
	turnsRaw := rows.TurnOutline.Val.Turns

	createdAt := time.UnixMilli(proj.Record.Identity.CreatedAt)
	updatedAt := createdAt
	if rows.TimeContext.Val.LastMessageTime != nil && *rows.TimeContext.Val.LastMessageTime > 0 {
		updatedAt = time.UnixMilli(*rows.TimeContext.Val.LastMessageTime)
	}

	title := ""
	if rows.Title.Val != nil && strings.TrimSpace(*rows.Title.Val) != "" {
		title = strings.TrimSpace(*rows.Title.Val)
	} else if len(turnsRaw) > 0 {
		title = strings.TrimSpace(turnsRaw[0].Prompt)
	} else {
		title = fmt.Sprintf("DeepSeek 会话 (%s)", sessionID)
	}

	modelName := "deepseek-v4.1-flash"
	if rows.ModelSelection.Val.LastUsed != nil && rows.ModelSelection.Val.LastUsed.Model != "" {
		modelName = rows.ModelSelection.Val.LastUsed.Model
	}

	var turns []DSHTurn
	for _, t := range turnsRaw {
		turns = append(turns, DSHTurn{
			Turn:     t.Turn,
			Prompt:   t.Prompt,
			Response: t.Response,
		})
	}

	cwd := proj.Record.Identity.Cwd
	isLocked := IsSessionLocked(sessionID, cwd)

	return &DSHSessionSummary{
		ID:         sessionID,
		Title:      title,
		Cwd:        cwd,
		Model:      modelName,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
		TurnsCount: len(turns),
		IsLocked:   isLocked,
		Turns:      turns,
	}, nil
}
