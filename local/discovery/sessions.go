package discovery

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/claudeclient"
	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
)

// ScanNativeSessions 扫描开发者本地机器上的 Antigravity、Codex 与 CodeBuddy 会话
func ScanNativeSessions(limit int) []*model.Task {
	if limit <= 0 {
		limit = 100
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	// Antigravity 的 SQLite 历史索引只同步最近 7 天，其余平台继续保留 90 天发现窗口。
	cutoff7d := time.Now().Add(-7 * 24 * time.Hour)
	cutoff90d := time.Now().Add(-90 * 24 * time.Hour)
	var results []*model.Task

	// 1. 扫描 Antigravity 原生会话 (~/.gemini/antigravity/brain/*/)
	agyTasks := scanAntigravitySessions(home, cutoff7d)
	results = append(results, agyTasks...)

	// 2. 扫描 Codex 原生会话 (~/.codex/session_index.jsonl 与 state_5.sqlite)
	codexTasks := scanCodexSessions(home, cutoff90d)
	results = append(results, codexTasks...)

	// 3. 扫描 CodeBuddy 原生会话 (~/.codebuddy/projects/*/*.jsonl)
	cbTasks := scanCodeBuddySessions(home, cutoff90d)
	results = append(results, cbTasks...)

	// 4. 扫描 DeepSeek Harness 原生会话 (~/.dsh/storages/session_projcache/sessions/*.json)
	dsTasks := scanDeepSeekSessions(cutoff90d)
	results = append(results, dsTasks...)

	// 5. 扫描 Claude Code 原生会话 (~/.claude/projects/*/*.jsonl)
	claudeTasks := scanClaudeSessions(cutoff90d)
	results = append(results, claudeTasks...)

	// 按最后活跃时间倒序排列
	sort.Slice(results, func(i, j int) bool {
		return results[i].UpdatedAt.After(results[j].UpdatedAt)
	})

	if len(results) > limit {
		results = results[:limit]
	}

	return results
}

type sqliteAgySummary struct {
	ConversationID   string `json:"conversation_id"`
	Title            string `json:"title"`
	WorkspaceURIs    string `json:"workspace_uris"`
	LastModifiedTime string `json:"last_modified_time"`
}

// findAntigravityBrainDir 智能匹配 Antigravity 运行目录 (默认统一至官方 Desktop IDE 数据基座)
func findAntigravityBrainDir(home, convID string) string {
	if home == "" || convID == "" {
		return ""
	}
	ideDir := filepath.Join(home, ".gemini", "antigravity", "brain", convID)
	if _, err := os.Stat(ideDir); err == nil {
		return ideDir
	}
	// 仅作为对历史旧目录的只读兜底
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID)
	if _, err := os.Stat(cliDir); err == nil {
		return cliDir
	}
	return ideDir
}

// scanAntigravitySessions 扫描 Antigravity 会话。Hub 提供实时状态，SQLite 补齐最近历史。
func scanAntigravitySessions(home string, cutoff time.Time) []*model.Task {
	seen := make(map[string]*model.Task)

	// 1. 优先通过原生 Hub RPC 极速获取权威内存注册表中的所有 Cascade
	if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		summaries, err := hub.GetAllCascadeTrajectories(ctx)
		cancel()
		if err == nil && len(summaries) > 0 {
			for cascadeID, sum := range summaries {
				if cascadeID == "" {
					continue
				}
				taskID := fmt.Sprintf("agy:%s", cascadeID)
				if store.GetStore() != nil && store.GetStore().IsTaskDeleted(taskID) {
					continue
				}
				title := strings.TrimSpace(sum.Annotations.Title)
				if title == "" {
					title = strings.TrimSpace(sum.Summary)
				}
				if title == "" {
					title = fmt.Sprintf("Antigravity 会话 (%s)", cascadeID[:min(8, len(cascadeID))])
				}

				workspaceURIs := sum.TrajectoryMetadata.WorkspaceURIs
				repoName := ""
				repoPath := ""
				for _, ws := range sum.Workspaces {
					if ws.WorkspaceFolderAbsoluteURI != "" {
						rName, rPath := parseRepoFromWorkspaceURIs(fmt.Sprintf(`["%s"]`, ws.WorkspaceFolderAbsoluteURI))
						if rName != "" {
							repoName = rName
							repoPath = rPath
							break
						}
					}
				}
				if repoName == "" && len(workspaceURIs) > 0 {
					b, _ := json.Marshal(workspaceURIs)
					repoName, repoPath = parseRepoFromWorkspaceURIs(string(b))
				}
				if repoName == "" {
					repoName = extractRepoFromTitle(title)
					if repoName != "" {
						repoPath = filepath.Join(home, "www", "workspace", repoName)
					}
				}

				actualBrainDir := findAntigravityBrainDir(home, cascadeID)
				transcriptPath := filepath.Join(actualBrainDir, ".system_generated", "logs", "transcript.jsonl")
				var fileModTime time.Time
				if fi, fErr := os.Stat(transcriptPath); fErr == nil {
					fileModTime = fi.ModTime()
				}
				tTime := parseFlexibleTime(sum.LastModifiedTime, fileModTime)
				if !fileModTime.IsZero() && fileModTime.After(tTime) {
					tTime = fileModTime
				}
				if !cutoff.IsZero() && tTime.Before(cutoff) {
					continue
				}

				taskStatus := model.StatusFinished
				if sum.Status == "CASCADE_RUN_STATUS_RUNNING" {
					taskStatus = model.StatusRunning
				}

				t := &model.Task{
					ID:               fmt.Sprintf("agy:%s", cascadeID),
					NativeSessionID:  cascadeID,
					SourceType:       "native_session",
					SourceID:         cascadeID,
					RepoName:         repoName,
					RepoPath:         repoPath,
					Title:            title,
					Status:           taskStatus,
					IsExternalMirror: true,
					Engine:           "antigravity",
					Model:            "gemini-4-hydrogen",
					ReasoningEffort:  "high",
					CurrentStage:     "",
					ChatHistory:      nil,
					CreatedAt:        parseFlexibleTime(sum.CreatedTime, tTime),
					UpdatedAt:        tTime,
				}
				seen[cascadeID] = t
			}
		}
	}

	// 2. SQLite 不再只是 Hub 失败时的降级源。Hub 只维护少量活跃内存会话，
	// 必须始终合并最近历史，并保留重复会话的 Hub 实时状态。
	dbPath := filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain")
	mergeMissingAntigravitySessions(seen, scanAntigravityFromSQLite(dbPath, brainDir, cutoff))

	if len(seen) == 0 {
		return nil
	}

	results := make([]*model.Task, 0, len(seen))
	for _, t := range seen {
		results = append(results, t)
	}
	return results
}

func mergeMissingAntigravitySessions(seen map[string]*model.Task, tasks []*model.Task) {
	for _, task := range tasks {
		if task == nil || task.NativeSessionID == "" {
			continue
		}
		if existing, exists := seen[task.NativeSessionID]; !exists {
			seen[task.NativeSessionID] = task
		} else if existing != nil && existing.Status != model.StatusRunning && task.UpdatedAt.After(existing.UpdatedAt) {
			// When headless `agy` CLI continues a session already cached in the Desktop IDE Hub,
			// SQLite reflects the newer modification time while Hub memory retains the stale timestamp.
			existing.UpdatedAt = task.UpdatedAt
			if existing.RepoName == "" && task.RepoName != "" {
				existing.RepoName = task.RepoName
				existing.RepoPath = task.RepoPath
			}
		}
	}
}

func buildAntigravitySQLiteQuery(cutoff time.Time) string {
	where := "parent_conversation_id = ''"
	if !cutoff.IsZero() {
		cutoffText := cutoff.UTC().Format("2006-01-02 15:04:05.999999999-07:00")
		where += fmt.Sprintf(" AND last_modified_time >= '%s'", escapeSQL(cutoffText))
	}
	return fmt.Sprintf(
		"SELECT conversation_id, title, workspace_uris, last_modified_time FROM conversation_summaries WHERE %s ORDER BY last_modified_time DESC;",
		where,
	)
}

// scanAntigravityFromSQLite 从 Antigravity SQLite 提取会话与项目工作区关联
func scanAntigravityFromSQLite(dbPath, brainDir string, cutoff time.Time) []*model.Task {
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}

	query := buildAntigravitySQLiteQuery(cutoff)
	cmd := exec.Command("sqlite3", "-json", dbPath, query)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil || stdout.Len() == 0 {
		return nil
	}

	var rows []sqliteAgySummary
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		return nil
	}

	home, _ := os.UserHomeDir()
	var tasks []*model.Task
	for _, row := range rows {
		if row.ConversationID == "" {
			continue
		}
		taskID := fmt.Sprintf("agy:%s", row.ConversationID)
		if store.GetStore() != nil && store.GetStore().IsTaskDeleted(taskID) {
			continue
		}
		// 优先智能匹配真实的 brain 运行目录 (兼容 CLI 与 IDE 路径)
		actualBrainDir := findAntigravityBrainDir(home, row.ConversationID)
		transcriptPath := filepath.Join(actualBrainDir, ".system_generated", "logs", "transcript.jsonl")
		fi, err := os.Stat(transcriptPath)
		if err != nil {
			continue
		}
		// 标题优先取 SQLite 权威标题，若为空则从首行 prompt 兜底
		title := strings.TrimSpace(row.Title)
		if title == "" {
			title = extractFirstLineUserPrompt(transcriptPath)
		}
		if title == "" {
			title = fmt.Sprintf("Antigravity 会话 (%s)", row.ConversationID[:min(8, len(row.ConversationID))])
		}

		// 解析项目归属与绝对路径
		repoName, repoPath := parseRepoFromWorkspaceURIs(row.WorkspaceURIs)
		if repoName == "" {
			repoName = extractRepoFromTitle(title)
			if repoName != "" {
				repoPath = filepath.Join(home, "www", "workspace", repoName)
			}
		}

		// 解析最后修改时间
		tTime := parseFlexibleTime(row.LastModifiedTime, fi.ModTime())
		if !cutoff.IsZero() && tTime.Before(cutoff) {
			continue
		}

		taskStatus := model.StatusFinished
		stage := ""
		if time.Since(fi.ModTime()) < 2*time.Minute {
			if _, st, curStage, err := InspectNativeSession("antigravity", row.ConversationID); err == nil {
				taskStatus = st
				stage = curStage
			}
		}

		tasks = append(tasks, &model.Task{
			ID:               fmt.Sprintf("agy:%s", row.ConversationID),
			NativeSessionID:  row.ConversationID,
			SourceType:       "native_session",
			SourceID:         row.ConversationID,
			RepoName:         repoName,
			RepoPath:         repoPath,
			Title:            title,
			Status:           taskStatus,
			IsExternalMirror: true,
			Engine:           "antigravity",
			Model:            "gemini-4-hydrogen",
			ReasoningEffort:  "high",
			CurrentStage:     stage,
			ChatHistory:      nil,
			CreatedAt:        tTime,
			UpdatedAt:        tTime,
		})
	}
	return tasks
}

// isWorktreeDir 判断指定目录是否为独立 Git Worktree (.git 为指向主仓库的文件)
func isWorktreeDir(dirPath string) bool {
	dirPath = strings.TrimSpace(dirPath)
	if dirPath == "" || model.IsProtectedUserPath(dirPath) {
		return false
	}
	gitPath := filepath.Join(dirPath, ".git")
	fi, err := os.Stat(gitPath)
	return err == nil && !fi.IsDir()
}

const staleTranscriptRunningWindow = 3 * time.Minute

func isTranscriptSnapshotFresh(cached *transcriptSnapshotEntry, fi os.FileInfo) bool {
	if cached == nil || fi == nil {
		return false
	}
	if !cached.modTime.Equal(fi.ModTime()) || cached.size != fi.Size() {
		return false
	}
	if cached.status == model.StatusRunning && time.Since(fi.ModTime()) >= staleTranscriptRunningWindow {
		return false
	}
	return true
}

type transcriptSnapshotEntry struct {
	modTime      time.Time
	size         int64
	chatHistory  []model.ChatMessage
	status       model.TaskStatus
	currentStage string
}

var (
	transcriptSnapshotMu sync.RWMutex
	transcriptSnapshots  = make(map[string]*transcriptSnapshotEntry)
)

// resolveRepoFromPath 智能提取任意工作目录或隔离 Worktree 对应的权威项目名与主干路径
func resolveRepoFromPath(dirPath string) (repoName, repoPath string) {
	dirPath = strings.TrimSpace(dirPath)
	if dirPath == "" {
		return "", ""
	}
	if strings.HasPrefix(dirPath, "file://") {
		if u, err := url.Parse(dirPath); err == nil {
			dirPath = u.Path
		} else {
			dirPath = strings.TrimPrefix(dirPath, "file://")
		}
	}
	dirPath = filepath.Clean(dirPath)
	if model.IsProtectedUserPath(dirPath) {
		return "", ""
	}

	// 1. 若为 Git Worktree (.git 为指向主仓库的文件)，读取其主仓库引用路径
	gitFilePath := filepath.Join(dirPath, ".git")
	if fi, err := os.Stat(gitFilePath); err == nil && !fi.IsDir() {
		if data, err := os.ReadFile(gitFilePath); err == nil {
			content := strings.TrimSpace(string(data))
			if strings.HasPrefix(content, "gitdir:") {
				gd := strings.TrimSpace(strings.TrimPrefix(content, "gitdir:"))
				if idx := strings.Index(gd, "/.git"); idx != -1 {
					parentPath := gd[:idx]
					return filepath.Base(parentPath), parentPath
				}
			}
		}
	}

	// 2. 若当前目录即为 Git 仓库根目录 (.git 目录存在)
	if fi, err := os.Stat(gitFilePath); err == nil && fi.IsDir() {
		return filepath.Base(dirPath), dirPath
	}

	// 3. 向上逐级回溯寻找真正的 Git 仓库根目录
	curr := dirPath
	for curr != "" && curr != "/" && curr != "." {
		// 严禁向上穿透至系统根目录、用户家目录或受 macOS TCC 隐私保护的特殊目录 (Documents, Desktop, Downloads, Library 等)
		if model.IsProtectedUserPath(curr) {
			break
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		pgit := filepath.Join(curr, ".git")
		if fi, err := os.Stat(pgit); err == nil {
			if fi.IsDir() {
				return filepath.Base(curr), curr
			}
			if data, err := os.ReadFile(pgit); err == nil {
				content := strings.TrimSpace(string(data))
				if strings.HasPrefix(content, "gitdir:") {
					gd := strings.TrimSpace(strings.TrimPrefix(content, "gitdir:"))
					if idx := strings.Index(gd, "/.git"); idx != -1 {
						parentPath := gd[:idx]
						return filepath.Base(parentPath), parentPath
					}
				}
			}
		}
		curr = parent
	}

	base := filepath.Base(dirPath)
	if base != "" && base != "." && base != "/" && base != "workspace" &&
		!strings.HasPrefix(base, ".worktrees") &&
		!strings.HasPrefix(base, "task-") &&
		!strings.HasPrefix(base, "worktree-") &&
		!strings.HasPrefix(base, "fix-") &&
		!strings.Contains(dirPath, "/.worktrees/") {
		return base, dirPath
	}

	return "", ""
}

// extractRepoFromTitle extracts an optional repository name from session title/text when explicitly configured.
func extractRepoFromTitle(_ string) string {
	return ""
}

// parseRepoFromWorkspaceURIs 从 workspace_uris 提取项目名与绝对路径
func parseRepoFromWorkspaceURIs(rawURIs string) (repoName, repoPath string) {
	if rawURIs == "" {
		return "", ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(rawURIs), &uris); err != nil || len(uris) == 0 {
		return "", ""
	}

	for _, raw := range uris {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		rn, rp := resolveRepoFromPath(raw)
		if rn != "" {
			return rn, rp
		}
	}
	return "", ""
}

func parseFlexibleTime(raw string, fallback time.Time) time.Time {
	if raw == "" {
		return fallback
	}
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05.999999+00:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, raw); err == nil && !t.IsZero() {
			return t
		}
	}
	return fallback
}

type codexSessionIndexItem struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
	UpdatedAt  string `json:"updated_at"`
}

type sqliteCodexThread struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	CWD         string `json:"cwd"`
	RolloutPath string `json:"rollout_path"`
	IsPinned    int    `json:"is_pinned"`
	UpdatedAt   int64  `json:"updated_at"`
}

type sqliteCodexCatalogThread struct {
	ThreadID        string  `json:"thread_id"`
	DisplayTitle    string  `json:"display_title"`
	CWD             string  `json:"cwd"`
	RolloutPath     string  `json:"rollout_path"`
	IsPinned        int     `json:"is_pinned"`
	SourceUpdatedAt float64 `json:"source_updated_at"`
}

var (
	codexRolloutCache     = make(map[string]string)
	codexRolloutMissCache = make(map[string]time.Time)
	codexRolloutMu        sync.RWMutex
)

// findCodexRolloutFile 匹配查找 Codex 会话的 rollout 记录文件 (带全局内存正/负缓存与 sqlite3 极速查询，避免重复 Glob 磁盘文件)
func findCodexRolloutFile(home, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	now := time.Now()
	codexRolloutMu.RLock()
	if cached, ok := codexRolloutCache[sessionID]; ok && cached != "" {
		codexRolloutMu.RUnlock()
		if _, err := os.Stat(cached); err == nil {
			return cached
		}
	} else if missAt, missed := codexRolloutMissCache[sessionID]; missed && now.Sub(missAt) < 30*time.Second {
		codexRolloutMu.RUnlock()
		return ""
	} else {
		codexRolloutMu.RUnlock()
	}

	// 1. 优先从 state_5.sqlite 中毫秒级按 ID 精准查询 rollout_path 绝对路径
	dbPath := filepath.Join(home, ".codex", "state_5.sqlite")
	if _, err := os.Stat(dbPath); err == nil {
		q := fmt.Sprintf("SELECT rollout_path FROM threads WHERE id = '%s' LIMIT 1;", escapeSQL(sessionID))
		cmd := exec.Command("sqlite3", dbPath, q)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err == nil {
			p := strings.TrimSpace(stdout.String())
			if p != "" {
				if _, sErr := os.Stat(p); sErr == nil {
					codexRolloutMu.Lock()
					if len(codexRolloutCache) > 500 {
						clear(codexRolloutCache)
					}
					codexRolloutCache[sessionID] = p
					delete(codexRolloutMissCache, sessionID)
					codexRolloutMu.Unlock()
					return p
				}
			}
		}
	}

	// 2. 降级兜底：Glob 模式匹配
	pattern := filepath.Join(home, ".codex", "sessions", "*", "*", "*", "*"+sessionID+"*.jsonl")
	matches, err := filepath.Glob(pattern)
	if err == nil && len(matches) > 0 {
		codexRolloutMu.Lock()
		if len(codexRolloutCache) > 500 {
			clear(codexRolloutCache)
		}
		codexRolloutCache[sessionID] = matches[0]
		delete(codexRolloutMissCache, sessionID)
		codexRolloutMu.Unlock()
		return matches[0]
	}
	codexRolloutMu.Lock()
	if len(codexRolloutMissCache) > 500 {
		clear(codexRolloutMissCache)
	}
	codexRolloutMissCache[sessionID] = now
	codexRolloutMu.Unlock()
	return ""
}

// extractCWDFromCodexRollout 从 Codex rollout 文件的首批元数据行中提取 cwd 工作区
func extractCWDFromCodexRollout(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 2<<20)

	lines := 0
	for scanner.Scan() && lines < 30 {
		lines++
		var item map[string]any
		if err := json.Unmarshal([]byte(scanner.Text()), &item); err == nil {
			if p, ok := item["payload"].(map[string]any); ok {
				if cwd, ok2 := p["cwd"].(string); ok2 && cwd != "" {
					return cwd
				}
			}
		}
	}
	return ""
}

// scanCodexSessions 扫描 Codex 会话 (优先通过官方 app-server 原生 JSON-RPC 获取，降级离线 SQLite 目录库)
func scanCodexSessions(home string, cutoff time.Time) []*model.Task {
	// 1. 优先通过官方 codex app-server 极速获取权威内存注册表中的所有 Thread
	if client, err := codexclient.GetActiveClient(); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		threads, lErr := client.ListThreads(ctx, &codexclient.ThreadListParams{
			Limit:       200,
			SourceKinds: []string{"cli", "vscode", "exec", "appServer"},
		})
		cancel()
		if lErr == nil && len(threads) > 0 {
			var tasks []*model.Task
			cutoff90d := time.Now().Add(-90 * 24 * time.Hour)
			for _, th := range threads {
				if th.ID == "" {
					continue
				}
				if store.GetStore() != nil && store.GetStore().IsTaskDeleted("codex:"+th.ID) {
					continue
				}
				tTime := th.UpdatedAt
				if tTime.IsZero() {
					tTime = th.CreatedAt
				}
				if tTime.IsZero() {
					tTime = time.Now()
				}
				if tTime.Before(cutoff90d) {
					continue
				}

				rolloutPath := th.Path
				if rolloutPath == "" {
					rolloutPath = findCodexRolloutFile(home, th.ID)
				}
				if rolloutPath != "" {
					codexRolloutMu.Lock()
					codexRolloutCache[th.ID] = rolloutPath
					codexRolloutMu.Unlock()
				}

				title := strings.TrimSpace(th.Name)
				if title == "" {
					title = strings.TrimSpace(th.Preview)
				}
				if title == "" {
					title = fmt.Sprintf("Codex 会话 (%s)", th.ID[:min(8, len(th.ID))])
				}

				var repoName, repoPath string
				if th.Cwd != "" {
					repoName, repoPath = resolveRepoFromPath(th.Cwd)
				}
				if repoName == "" && rolloutPath != "" {
					if cwd := extractCWDFromCodexRollout(rolloutPath); cwd != "" {
						repoName, repoPath = resolveRepoFromPath(cwd)
					}
				}
				if repoName == "" {
					repoName = extractRepoFromTitle(title)
					if repoName != "" {
						repoPath = filepath.Join(home, "www", "workspace", repoName)
					}
				}

				codexStatus := model.StatusFinished
				codexStage := ""
				if rolloutPath != "" {
					if rfi, err := os.Stat(rolloutPath); err == nil {
						if time.Since(rfi.ModTime()) < 2*time.Minute {
							_, st, stage := inspectCodexSession(rolloutPath)
							codexStatus = st
							codexStage = stage
						}
					}
				}

				modelName := th.Model
				if modelName == "" {
					modelName = "gpt-6.2-astra"
				}

				tasks = append(tasks, &model.Task{
					ID:              fmt.Sprintf("codex:%s", th.ID),
					NativeSessionID: th.ID,
					SourceType:      "native_session",
					SourceID:        th.ID,
					RepoName:        repoName,
					RepoPath:        repoPath,
					WorktreePath: func() string {
						if isWorktreeDir(th.Cwd) {
							return th.Cwd
						}
						return ""
					}(),
					Title:            title,
					Status:           codexStatus,
					IsExternalMirror: true,
					Engine:           "codex",
					Model:            modelName,
					CurrentStage:     codexStage,
					ChatHistory:      nil,
					CreatedAt:        tTime,
					UpdatedAt:        tTime,
				})
			}
			if len(tasks) > 0 {
				return tasks
			}
		}
	}

	// 2. 离线降级方案：从官方本地 catalog 目录数据库 (~/.codex/sqlite/codex.db) 联合 state_5.sqlite 提取 App 权威展示标题、项目路径与 rollout 文件
	catalogDB := filepath.Join(home, ".codex", "sqlite", "codex.db")
	state5DB := filepath.Join(home, ".codex", "state_5.sqlite")
	if _, err := os.Stat(catalogDB); err == nil {
		var query string
		if _, sErr := os.Stat(state5DB); sErr == nil {
			query = fmt.Sprintf(`ATTACH DATABASE '%s' AS s5;
SELECT c.thread_id, c.display_title, c.cwd, COALESCE(s.rollout_path, '') as rollout_path, COALESCE(s.is_pinned, 0) as is_pinned, c.source_updated_at 
FROM local_thread_catalog c 
LEFT JOIN s5.threads s ON c.thread_id = s.id 
WHERE c.missing_candidate = 0 
ORDER BY c.source_updated_at DESC 
LIMIT 200;`, escapeSQL(state5DB))
		} else {
			query = `SELECT thread_id, display_title, cwd, '' as rollout_path, 0 as is_pinned, source_updated_at 
FROM local_thread_catalog 
WHERE missing_candidate = 0 
ORDER BY source_updated_at DESC 
LIMIT 200;`
		}

		cmd := exec.Command("sqlite3", "-json", catalogDB, query)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err == nil && stdout.Len() > 0 {
			var rows []sqliteCodexCatalogThread
			if err := json.Unmarshal(stdout.Bytes(), &rows); err == nil && len(rows) > 0 {
				var tasks []*model.Task
				for _, r := range rows {
					if r.ThreadID == "" {
						continue
					}
					tTime := time.Unix(int64(r.SourceUpdatedAt), 0)
					if tTime.IsZero() {
						tTime = time.Now()
					}
					// 放宽至 90 天，保证 App 截屏中的完整项目会话历史正常呈现
					cutoff90d := time.Now().Add(-90 * 24 * time.Hour)
					if tTime.Before(cutoff90d) {
						continue
					}

					rolloutPath := r.RolloutPath
					if rolloutPath == "" {
						rolloutPath = findCodexRolloutFile(home, r.ThreadID)
					}
					if rolloutPath != "" {
						codexRolloutMu.Lock()
						codexRolloutCache[r.ThreadID] = rolloutPath
						codexRolloutMu.Unlock()
					}

					title := strings.TrimSpace(r.DisplayTitle)
					if title == "" {
						title = fmt.Sprintf("Codex 会话 (%s)", r.ThreadID[:min(8, len(r.ThreadID))])
					}

					var repoName, repoPath string
					if r.CWD != "" {
						repoName, repoPath = resolveRepoFromPath(r.CWD)
					}
					if repoName == "" && rolloutPath != "" {
						if cwd := extractCWDFromCodexRollout(rolloutPath); cwd != "" {
							repoName, repoPath = resolveRepoFromPath(cwd)
						}
					}
					if repoName == "" {
						repoName = extractRepoFromTitle(title)
						if repoName != "" {
							repoPath = filepath.Join(home, "www", "workspace", repoName)
						}
					}

					codexStatus := model.StatusFinished
					codexStage := ""
					if rolloutPath != "" {
						if rfi, err := os.Stat(rolloutPath); err == nil {
							if time.Since(rfi.ModTime()) < 2*time.Minute {
								_, st, stage := inspectCodexSession(rolloutPath)
								codexStatus = st
								codexStage = stage
							}
						}
					}

					tasks = append(tasks, &model.Task{
						ID:              fmt.Sprintf("codex:%s", r.ThreadID),
						NativeSessionID: r.ThreadID,
						SourceType:      "native_session",
						SourceID:        r.ThreadID,
						RepoName:        repoName,
						RepoPath:        repoPath,
						WorktreePath: func() string {
							if isWorktreeDir(r.CWD) {
								return r.CWD
							}
							return ""
						}(),
						Title:            title,
						Status:           codexStatus,
						IsExternalMirror: true,
						IsPinned:         r.IsPinned == 1,
						Engine:           "codex",
						Model:            "gpt-6.2-astra",
						CurrentStage:     codexStage,
						ChatHistory:      nil,
						CreatedAt:        tTime,
						UpdatedAt:        tTime,
					})
				}
				if len(tasks) > 0 {
					return tasks
				}
			}
		}
	}

	// 2. 次级尝试：从官方 SQLite state_5.sqlite 提取
	dbPath := filepath.Join(home, ".codex", "state_5.sqlite")
	if _, err := os.Stat(dbPath); err == nil {
		query := "SELECT id, name, title, cwd, rollout_path, is_pinned, updated_at FROM threads WHERE archived = 0 ORDER BY updated_at DESC LIMIT 200;"
		cmd := exec.Command("sqlite3", "-json", dbPath, query)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		if err := cmd.Run(); err == nil && stdout.Len() > 0 {
			var rows []sqliteCodexThread
			if err := json.Unmarshal(stdout.Bytes(), &rows); err == nil && len(rows) > 0 {
				var tasks []*model.Task
				for _, r := range rows {
					if r.ID == "" {
						continue
					}
					tTime := time.Unix(r.UpdatedAt, 0)
					if tTime.IsZero() {
						tTime = time.Now()
					}
					//放宽至 90 天，保证截图中的完整会话历史正常呈现
					cutoff90d := time.Now().Add(-90 * 24 * time.Hour)
					if tTime.Before(cutoff90d) {
						continue
					}

					// 缓存权威 rollout_path
					if r.RolloutPath != "" {
						codexRolloutMu.Lock()
						codexRolloutCache[r.ID] = r.RolloutPath
						codexRolloutMu.Unlock()
					}

					name := strings.TrimSpace(r.Name)
					rawTitle := strings.TrimSpace(r.Title)
					title := name
					if title == "" {
						title = rawTitle
					}
					if title == "" {
						title = fmt.Sprintf("Codex 会话 (%s)", r.ID[:8])
					}

					var repoName, repoPath string
					if r.CWD != "" {
						repoName, repoPath = resolveRepoFromPath(r.CWD)
					}
					if repoName == "" && r.RolloutPath != "" {
						if cwd := extractCWDFromCodexRollout(r.RolloutPath); cwd != "" {
							repoName, repoPath = resolveRepoFromPath(cwd)
						}
					}
					if repoName == "" {
						repoName = extractRepoFromTitle(title)
						if repoName != "" {
							repoPath = filepath.Join(home, "www", "workspace", repoName)
						}
					}

					codexStatus := model.StatusFinished
					codexStage := ""
					if r.RolloutPath != "" {
						if rfi, err := os.Stat(r.RolloutPath); err == nil {
							if time.Since(rfi.ModTime()) < 2*time.Minute {
								_, st, stage := inspectCodexSession(r.RolloutPath)
								codexStatus = st
								codexStage = stage
							}
						}
					}

					tasks = append(tasks, &model.Task{
						ID:              fmt.Sprintf("codex:%s", r.ID),
						NativeSessionID: r.ID,
						SourceType:      "native_session",
						SourceID:        r.ID,
						RepoName:        repoName,
						RepoPath:        repoPath,
						WorktreePath: func() string {
							if isWorktreeDir(r.CWD) {
								return r.CWD
							}
							return ""
						}(),
						Title:            title,
						Status:           codexStatus,
						IsExternalMirror: true,
						IsPinned:         r.IsPinned == 1,
						Engine:           "codex",
						Model:            "gpt-6.2-astra",
						CurrentStage:     codexStage,
						ChatHistory:      nil,
						CreatedAt:        tTime,
						UpdatedAt:        tTime,
					})
				}
				if len(tasks) > 0 {
					return tasks
				}
			}
		}
	}

	// 2. 降级兼容：从 session_index.jsonl 文件读取
	indexFile := filepath.Join(home, ".codex", "session_index.jsonl")
	f, err := os.Open(indexFile)
	if err != nil {
		return nil
	}
	defer f.Close()

	var items []codexSessionIndexItem
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item codexSessionIndexItem
		if err := json.Unmarshal([]byte(line), &item); err == nil && item.ID != "" {
			items = append(items, item)
		}
	}

	// 截取最近 100 条活跃会话，避免全量历史遍历带来磁盘开销
	if len(items) > 100 {
		items = items[len(items)-100:]
	}

	var tasks []*model.Task
	for _, item := range items {
		tTime, _ := time.Parse(time.RFC3339Nano, item.UpdatedAt)
		if tTime.IsZero() {
			tTime = time.Now()
		}
		if !cutoff.IsZero() && tTime.Before(cutoff) {
			continue
		}
		title := item.ThreadName
		if title == "" {
			title = fmt.Sprintf("Codex 会话 (%s)", item.ID[:8])
		}

		var repoName, repoPath string
		rolloutFile := findCodexRolloutFile(home, item.ID)
		if rolloutFile != "" {
			if cwd := extractCWDFromCodexRollout(rolloutFile); cwd != "" {
				repoName, repoPath = resolveRepoFromPath(cwd)
			}
		}
		if repoName == "" {
			repoName = extractRepoFromTitle(item.ThreadName)
			if repoName != "" {
				repoPath = filepath.Join(home, "www", "workspace", repoName)
			}
		}

		codexStatus := model.StatusFinished
		codexStage := ""
		if rolloutFile != "" {
			if rfi, err := os.Stat(rolloutFile); err == nil {
				if time.Since(rfi.ModTime()) < 2*time.Minute {
					_, st, stage := inspectCodexSession(rolloutFile)
					codexStatus = st
					codexStage = stage
				}
			}
		}

		tasks = append(tasks, &model.Task{
			ID:               fmt.Sprintf("codex:%s", item.ID),
			NativeSessionID:  item.ID,
			SourceType:       "native_session",
			SourceID:         item.ID,
			RepoName:         repoName,
			RepoPath:         repoPath,
			Title:            title,
			Status:           codexStatus,
			IsExternalMirror: true,
			Engine:           "codex",
			Model:            "gpt-6.2-astra",
			CurrentStage:     codexStage,
			ChatHistory:      nil,
			CreatedAt:        tTime,
			UpdatedAt:        tTime,
		})
	}
	return tasks
}

// scanCodeBuddySessions 扫描 CodeBuddy 原生会话
func scanCodeBuddySessions(home string, cutoff time.Time) []*model.Task {
	cbSessions, err := codebuddyclient.ScanSessions(cutoff)
	if err != nil || len(cbSessions) == 0 {
		return nil
	}

	var tasks []*model.Task
	for _, s := range cbSessions {
		if s.ID == "" {
			continue
		}
		taskID := "codebuddy:" + s.ID
		if store.GetStore() != nil && store.GetStore().IsTaskDeleted(taskID) {
			continue
		}

		repoName, repoPath := resolveRepoFromPath(s.Cwd)
		if repoName == "" {
			repoName = extractRepoFromTitle(s.Title)
		}

		status := model.StatusFinished
		stage := ""
		if s.IsActive {
			status = model.StatusRunning
			stage = "🤖 CodeBuddy 正在执行..."
		}

		tasks = append(tasks, &model.Task{
			ID:              taskID,
			NativeSessionID: s.ID,
			SourceType:      "native_session",
			SourceID:        s.ID,
			RepoName:        repoName,
			RepoPath:        repoPath,
			WorktreePath: func() string {
				if isWorktreeDir(s.Cwd) {
					return s.Cwd
				}
				return ""
			}(),
			Title:            s.Title,
			Status:           status,
			IsExternalMirror: true,
			Engine:           "codebuddy",
			Model:            s.Model,
			CurrentStage:     stage,
			CreatedAt:        s.CreatedAt,
			UpdatedAt:        s.UpdatedAt,
		})
	}
	return tasks
}

// scanClaudeSessions scans Claude Code sessions under ~/.claude/projects/*/*.jsonl.
func scanClaudeSessions(cutoff time.Time) []*model.Task {
	claudeSessions, err := claudeclient.ScanSessions(cutoff)
	if err != nil || len(claudeSessions) == 0 {
		return nil
	}

	var tasks []*model.Task
	for _, s := range claudeSessions {
		if s.ID == "" {
			continue
		}
		taskID := "claude:" + s.ID
		if store.GetStore() != nil && store.GetStore().IsTaskDeleted(taskID) {
			continue
		}

		repoName, repoPath := resolveRepoFromPath(s.Cwd)
		if repoName == "" {
			repoName = extractRepoFromTitle(s.Title)
		}

		tasks = append(tasks, &model.Task{
			ID:              taskID,
			NativeSessionID: s.ID,
			SourceType:      "native_session",
			SourceID:        s.ID,
			RepoName:        repoName,
			RepoPath:        repoPath,
			WorktreePath: func() string {
				if isWorktreeDir(s.Cwd) {
					return s.Cwd
				}
				return ""
			}(),
			Title:            s.Title,
			Status:           model.StatusFinished,
			IsExternalMirror: true,
			Engine:           "claude",
			Model:            s.Model,
			CreatedAt:        s.CreatedAt,
			UpdatedAt:        s.UpdatedAt,
		})
	}
	return tasks
}

// scanDeepSeekSessions 扫描本地 DeepSeek Harness 原生会话 (~/.dsh/storages/session_projcache/sessions/*.json)
func scanDeepSeekSessions(cutoff time.Time) []*model.Task {
	dshSessions, err := deepseekclient.ScanSessions(cutoff)
	if err != nil || len(dshSessions) == 0 {
		return nil
	}

	var tasks []*model.Task
	for _, s := range dshSessions {
		if s.ID == "" {
			continue
		}
		taskID := "deepseek:" + s.ID
		if store.GetStore() != nil && store.GetStore().IsTaskDeleted(taskID) {
			continue
		}

		repoName, repoPath := resolveRepoFromPath(s.Cwd)
		if repoName == "" {
			repoName = extractRepoFromTitle(s.Title)
		}

		status := model.StatusFinished
		stage := ""
		if s.IsLocked {
			status = model.StatusRunning
			stage = "🤖 DeepSeek Harness 正在执行..."
		}

		tasks = append(tasks, &model.Task{
			ID:              taskID,
			NativeSessionID: s.ID,
			SourceType:      "native_session",
			SourceID:        s.ID,
			RepoName:        repoName,
			RepoPath:        repoPath,
			WorktreePath: func() string {
				if isWorktreeDir(s.Cwd) {
					return s.Cwd
				}
				return ""
			}(),
			Title:            s.Title,
			Status:           status,
			IsExternalMirror: true,
			Engine:           "deepseek",
			Model:            s.Model,
			CurrentStage:     stage,
			ChatHistory:      nil,
			CreatedAt:        s.CreatedAt,
			UpdatedAt:        s.UpdatedAt,
		})
	}
	return tasks
}

// extractFirstLineUserPrompt 读取 JSONL 首条用户输入并格式化为标题
func extractFirstLineUserPrompt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 2<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			continue
		}
		// Antigravity 格式: type=USER_INPUT, content=...
		if typ, ok := m["type"].(string); ok && typ == "USER_INPUT" {
			if content, ok2 := m["content"].(string); ok2 && content != "" {
				return model.ExtractSmartTitle(cleanPromptTags(content))
			}
		}
		// 通用 role=user / content=...
		if role, ok := m["role"].(string); ok && role == "user" {
			if meta, okMeta := m["metadata"].(map[string]any); okMeta {
				if clientAuth, okCA := meta["client_authored"].(bool); okCA && !clientAuth {
					continue
				}
			}
			if content, ok2 := m["content"].(string); ok2 && content != "" {
				if strings.Contains(content, "<environment_context>") ||
					strings.Contains(content, "<user_instructions>") ||
					strings.Contains(content, "<permissions_instructions>") ||
					strings.Contains(content, "<tools>") ||
					strings.HasPrefix(content, "# AGENTS.md instructions") {
					continue
				}
				return model.ExtractSmartTitle(cleanPromptTags(content))
			}
		}
		// CodeBuddy 格式: content 数组中提取 input_text
		if role, ok := m["role"].(string); ok && role == "user" {
			if meta, okMeta := m["metadata"].(map[string]any); okMeta {
				if clientAuth, okCA := meta["client_authored"].(bool); okCA && !clientAuth {
					continue
				}
			}
			if arr, ok2 := m["content"].([]any); ok2 && len(arr) > 0 {
				for _, it := range arr {
					if itemMap, ok3 := it.(map[string]any); ok3 {
						if txt, ok4 := itemMap["text"].(string); ok4 && txt != "" {
							if strings.Contains(txt, "<environment_context>") ||
								strings.Contains(txt, "<user_instructions>") ||
								strings.Contains(txt, "<permissions_instructions>") ||
								strings.Contains(txt, "<tools>") ||
								strings.HasPrefix(txt, "# AGENTS.md instructions") {
								continue
							}
							return model.ExtractSmartTitle(cleanPromptTags(txt))
						}
					}
				}
			}
		}
		// CodeBuddy 格式: display=... 或 message=...
		if display, ok := m["display"].(string); ok && display != "" {
			return model.ExtractSmartTitle(cleanPromptTags(display))
		}
	}
	return ""
}

func cleanPromptTags(s string) string {
	if idx := strings.Index(s, "<USER_REQUEST>"); idx != -1 {
		rest := s[idx+len("<USER_REQUEST>"):]
		if end := strings.Index(rest, "</USER_REQUEST>"); end != -1 {
			s = rest[:end]
		} else {
			s = rest
		}
	}
	if idx := strings.Index(s, "<environment_context>"); idx != -1 {
		if end := strings.Index(s, "</environment_context>"); end != -1 {
			s = s[:idx] + s[end+len("</environment_context>"):]
		} else {
			s = s[:idx]
		}
	}
	// 清理内部注入的工作区落盘 [附件材料] 与 [附件文件: ...] 路径说明
	s = model.StripPromptAttachmentNotes(s)
	// 清理 CodeBuddy 任务模板提示词
	if strings.Contains(s, "【用户最新指令】") {
		parts := strings.Split(s, "【用户最新指令】")
		if len(parts) > 1 {
			s = parts[1]
		}
	}
	if strings.Contains(s, "【用户初始诉求与核心约束") {
		parts := strings.Split(s, "【用户初始诉求与核心约束 (全程严格遵守)】")
		if len(parts) > 1 {
			s = strings.Split(parts[1], "【")[0]
		}
	}
	return strings.TrimSpace(s)
}

func displayValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func bounded(s string) string {
	r := []rune(s)
	if len(r) > 500 {
		return string(r[:200]) + "\n…(输出较长，已省略中间日志)…\n" + string(r[len(r)-300:])
	}
	return s
}

// FindNativeSessionPath 返回指定原生引擎会话的主日志文件路径 (用于精确定向文件变更监听)
func FindNativeSessionPath(engine, nativeSessionID string) string {
	if !validNativeSessionID(nativeSessionID) {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	switch strings.ToLower(engine) {
	case "antigravity", "agy":
		actualBrainDir := findAntigravityBrainDir(home, nativeSessionID)
		return filepath.Join(actualBrainDir, ".system_generated", "logs", "transcript.jsonl")
	case "codex":
		return findCodexRolloutFile(home, nativeSessionID)
	case "claude", "cc":
		return claudeclient.FindSessionFile(nativeSessionID)
	case "deepseek", "ds":
		return deepseekclient.ProjectionPath(nativeSessionID)
	case "codebuddy", "cb":
		if p := codebuddyclient.FindSessionFile(nativeSessionID); p != "" {
			return p
		}
		pattern := filepath.Join(home, ".codebuddy", "projects", "*", "*"+nativeSessionID+"*.jsonl")
		if matches, err := filepath.Glob(pattern); err == nil && len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

func validNativeSessionID(id string) bool {
	return id != "" && id != "." && id != ".." && filepath.Base(id) == id && !strings.ContainsAny(id, "*?[]")
}

var fetchAntigravityHubTrajectory = func(cascadeID string) (*hubclient.CascadeTrajectoryResponse, error) {
	hub, err := hubclient.GetActiveClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return hub.GetCascadeTrajectoryData(ctx, cascadeID)
}

func formatAntigravityToolCall(toolName string, argsMap map[string]any) (string, string) {
	inputDesc := ""
	toolTitle := toolName
	if summary, ok := argsMap["toolSummary"].(string); ok && summary != "" {
		toolTitle = summary
		inputDesc = summary
	} else if cmd, ok := argsMap["CommandLine"].(string); ok && cmd != "" {
		inputDesc = cmd
	} else if p, ok := argsMap["Path"].(string); ok && p != "" {
		inputDesc = p
	} else if q, ok := argsMap["query"].(string); ok && q != "" {
		inputDesc = q
	} else if b, err := json.Marshal(argsMap); err == nil && len(b) > 2 {
		inputDesc = string(b)
	}
	maxRunes := 300
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "update_steps":
		maxRunes = 4096
	case "update_focus":
		maxRunes = 1024
	}
	if len([]rune(inputDesc)) > maxRunes {
		r := []rune(inputDesc)
		inputDesc = string(r[:maxRunes]) + "..."
	}
	return toolTitle, inputDesc
}

func ensureAntigravityAssistantMessage(chatHistory []model.ChatMessage, cTime time.Time) ([]model.ChatMessage, *model.ChatMessage) {
	if len(chatHistory) == 0 || chatHistory[len(chatHistory)-1].Role != "assistant" {
		chatHistory = append(chatHistory, model.ChatMessage{
			ID:        fmt.Sprintf("msg-assistant-%d", len(chatHistory)),
			Role:      "assistant",
			Content:   "",
			Parts:     []model.ChatPart{},
			CreatedAt: cTime,
			Status:    "running",
		})
	}
	return chatHistory, &chatHistory[len(chatHistory)-1]
}

func appendAntigravityPlannerToolCall(chatHistory []model.ChatMessage, curr *model.ChatMessage, toolName string, argsMap map[string]any, cTime time.Time) string {
	toolTitle, inputDesc := formatAntigravityToolCall(toolName, argsMap)
	partID := fmt.Sprintf("tool-%d-%d", len(chatHistory), len(curr.Parts))
	curr.Parts = append(curr.Parts, model.ChatPart{
		ID:         partID,
		ToolCallID: partID,
		Kind:       "tool",
		Name:       toolTitle,
		Input:      inputDesc,
		Status:     "running",
		StartedAt:  cTime,
	})
	return toolTitle
}

func capAntigravityAssistantParts(curr *model.ChatMessage) {
	// 限制单个 assistant 轮次中的 parts 数量不超过 30 个 (保留前 5 个和最近 25 个)
	if len(curr.Parts) > 30 {
		curr.Parts = append(curr.Parts[:5], curr.Parts[len(curr.Parts)-25:]...)
	}
}

func completeAntigravityRunningTool(chatHistory []model.ChatMessage, output string, cTime time.Time) bool {
	if len(chatHistory) == 0 || chatHistory[len(chatHistory)-1].Role != "assistant" {
		return false
	}
	curr := &chatHistory[len(chatHistory)-1]
	for i := len(curr.Parts) - 1; i >= 0; i-- {
		if curr.Parts[i].Kind == "tool" && curr.Parts[i].Status == "running" {
			if output != "" {
				curr.Parts[i].Output = bounded(output)
			}
			curr.Parts[i].Status = "completed"
			endTime := cTime
			curr.Parts[i].EndedAt = &endTime
			return true
		}
	}
	return false
}

func finalizeAntigravityHistory(chatHistory []model.ChatMessage, isRunning bool, lastStepType, lastToolSummary string, hasRunningTool bool) ([]model.ChatMessage, model.TaskStatus, string) {
	var cleaned []model.ChatMessage
	for _, msg := range chatHistory {
		if msg.Role == "assistant" && msg.Content == "" && len(msg.Parts) == 0 {
			continue
		}
		cleaned = append(cleaned, msg)
	}
	// 历史消息体积守护：单任务最多保留最近 40 轮核心对话 (首屏秒开，杜绝大 JSON 拖垮移动端)
	if len(cleaned) > 40 {
		cleaned = cleaned[len(cleaned)-40:]
	}

	status := model.StatusFinished
	currentStage := ""
	if len(cleaned) > 0 {
		if isRunning {
			status = model.StatusRunning
			cleaned[len(cleaned)-1].Status = "running"
			if hasRunningTool && lastToolSummary != "" {
				currentStage = fmt.Sprintf("正在执行: %s", lastToolSummary)
			} else if lastStepType == "USER_INPUT" {
				currentStage = "正在准备执行上下文..."
			} else {
				currentStage = "Thinking..."
			}
		} else {
			for i := range cleaned {
				cleaned[i].Status = "completed"
				for j := range cleaned[i].Parts {
					cleaned[i].Parts[j].Status = "completed"
				}
			}
		}
	} else if isRunning {
		status = model.StatusRunning
		currentStage = "Thinking..."
	}
	return cleaned, status, currentStage
}

func parseAntigravityHubTrajectory(home string, resp *hubclient.CascadeTrajectoryResponse) ([]model.ChatMessage, model.TaskStatus, string) {
	var chatHistory []model.ChatMessage
	var lastToolSummary string
	var lastStepType string
	var hasRunningTool bool

	for _, step := range resp.Trajectory.Steps {
		cTime, _ := time.Parse(time.RFC3339Nano, step.Metadata.CreatedAt)
		if cTime.IsZero() {
			cTime = time.Now()
		}

		switch step.Type {
		case "CORTEX_STEP_TYPE_USER_INPUT":
			lastStepType = "USER_INPUT"
			if step.UserInput == nil {
				continue
			}
			var texts []string
			for _, it := range step.UserInput.Items {
				if it.Text != "" {
					texts = append(texts, it.Text)
				}
			}
			content := strings.Join(texts, "\n")
			var atts []model.TaskAttachment
			for _, m := range step.UserInput.Media {
				if m.URI != "" {
					atts = append(atts, model.TaskAttachment{
						Name: filepath.Base(m.URI),
						Type: m.MimeType,
						Path: m.URI,
						URL:  m.URI,
					})
				}
			}
			if len(atts) == 0 {
				if extracted := extractAttachmentsFromPromptText(home, content); len(extracted) > 0 {
					atts = append(atts, extracted...)
				}
			}
			userText := cleanPromptTags(content)
			if userText == "" && len(atts) == 0 {
				continue
			}
			msg := model.ChatMessage{
				ID:          fmt.Sprintf("msg-user-%d", len(chatHistory)),
				Role:        "user",
				Content:     userText,
				Attachments: atts,
				CreatedAt:   cTime,
				Status:      "completed",
			}
			model.EnrichOrchMessage(&msg)
			chatHistory = append(chatHistory, msg)
			hasRunningTool = false

		case "CORTEX_STEP_TYPE_PLANNER_RESPONSE":
			lastStepType = "PLANNER_RESPONSE"
			if step.PlannerResponse == nil {
				continue
			}
			var curr *model.ChatMessage
			chatHistory, curr = ensureAntigravityAssistantMessage(chatHistory, cTime)

			for _, tc := range step.PlannerResponse.ToolCalls {
				var argsMap map[string]any
				if tc.ArgumentsJSON != "" {
					_ = json.Unmarshal([]byte(tc.ArgumentsJSON), &argsMap)
				}
				lastToolSummary = appendAntigravityPlannerToolCall(chatHistory, curr, tc.Name, argsMap, cTime)
				hasRunningTool = true
			}
			capAntigravityAssistantParts(curr)

			plannerText := strings.TrimSpace(step.PlannerResponse.ModifiedResponse)
			if plannerText == "" {
				plannerText = strings.TrimSpace(step.PlannerResponse.Response)
			}
			if plannerText != "" {
				curr.Content = plannerText
				curr.Parts = append(curr.Parts, model.ChatPart{
					ID:        fmt.Sprintf("part-text-%d-%d", len(chatHistory), len(curr.Parts)),
					Kind:      "text",
					Text:      plannerText,
					Status:    "completed",
					StartedAt: cTime,
				})
				hasRunningTool = false
			}

		case "CORTEX_STEP_TYPE_GENERIC":
			lastStepType = "GENERIC"
			if step.Status == "CORTEX_STEP_STATUS_DONE" || step.Status == "CORTEX_STEP_STATUS_ERROR" || step.Status == "CORTEX_STEP_STATUS_CANCELLED" {
				out := ""
				if step.Generic != nil {
					out = step.Generic.Result.Result
				}
				if completeAntigravityRunningTool(chatHistory, out, cTime) {
					hasRunningTool = false
				}
			} else if step.Status == "CORTEX_STEP_STATUS_RUNNING" || step.Status == "CORTEX_STEP_STATUS_PENDING" {
				hasRunningTool = true
			}

		case "CORTEX_STEP_TYPE_ERROR_MESSAGE":
			lastStepType = "ERROR_MESSAGE"
			for completeAntigravityRunningTool(chatHistory, "", cTime) {
			}
			hasRunningTool = false

		case "CORTEX_STEP_TYPE_CHECKPOINT", "CORTEX_STEP_TYPE_SYSTEM_MESSAGE":
			// 系统检查点与注入提示不推进用户/工具交互末态

		default:
			lastStepType = step.Type
			if step.Status == "CORTEX_STEP_STATUS_DONE" || step.Status == "CORTEX_STEP_STATUS_ERROR" || step.Status == "CORTEX_STEP_STATUS_CANCELLED" {
				if completeAntigravityRunningTool(chatHistory, "", cTime) {
					hasRunningTool = false
				}
			} else if step.Status == "CORTEX_STEP_STATUS_RUNNING" || step.Status == "CORTEX_STEP_STATUS_PENDING" {
				hasRunningTool = true
			}
		}
	}

	isHubRunning := resp.Status == "CASCADE_RUN_STATUS_RUNNING"
	if !isHubRunning {
		hasRunningTool = false
	}
	return finalizeAntigravityHistory(chatHistory, isHubRunning, lastStepType, lastToolSummary, hasRunningTool)
}

func latestAntigravityHubStepTime(resp *hubclient.CascadeTrajectoryResponse) time.Time {
	var latest time.Time
	if resp == nil {
		return latest
	}
	for _, step := range resp.Trajectory.Steps {
		if step.Metadata.CreatedAt == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, step.Metadata.CreatedAt); err == nil && t.After(latest) {
			latest = t
		}
	}
	return latest
}

// antigravityTranscriptHasNewerPlanner returns true when transcript.jsonl contains a
// PLANNER_RESPONSE step strictly newer than hubLatest (by >2s), indicating a headless
// CLI continuation wrote turns that the Desktop IDE Hub's in-memory cache hasn't loaded.
func antigravityTranscriptHasNewerPlanner(transcriptPath string, hubLatest time.Time) bool {
	f, err := os.Open(transcriptPath)
	if err != nil {
		return false
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 32<<20)
	var latestPlanner time.Time
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, `"PLANNER_RESPONSE"`) {
			continue
		}
		var item struct {
			Type      string `json:"type"`
			CreatedAt string `json:"created_at"`
		}
		if json.Unmarshal([]byte(line), &item) != nil || item.Type != "PLANNER_RESPONSE" || item.CreatedAt == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, item.CreatedAt); err == nil && t.After(latestPlanner) {
			latestPlanner = t
		}
	}
	if latestPlanner.IsZero() {
		return false
	}
	if hubLatest.IsZero() {
		return true
	}
	return latestPlanner.After(hubLatest.Add(2 * time.Second))
}

// InspectNativeSession 深度解析原生会话状态与执行快照 (支持毫秒级尾部流式增量解析、工具调用与思考阶段识别)
func InspectNativeSession(engine, nativeSessionID string) ([]model.ChatMessage, model.TaskStatus, string, error) {
	status := model.StatusFinished
	currentStage := ""

	if !validNativeSessionID(nativeSessionID) {
		return nil, status, currentStage, fmt.Errorf("原生会话 ID 无效")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, status, currentStage, err
	}

	var chatHistory []model.ChatMessage
	var targetFilePath string
	var targetFileInfo os.FileInfo

	switch strings.ToLower(engine) {
	case "antigravity", "agy":
		actualBrainDir := findAntigravityBrainDir(home, nativeSessionID)
		targetFilePath = filepath.Join(actualBrainDir, ".system_generated", "logs", "transcript.jsonl")
		fi, statErr := os.Stat(targetFilePath)

		// 优先读取 Hub 内存中的权威实时轨迹：IDE 撤回/撤销消息后 transcript.jsonl 不会回滚，Hub 会立即同步。
		// 但若无头 `agy` CLI 刚续聊过，transcript.jsonl 中会出现比 Hub 内存更新的 PLANNER_RESPONSE，此时改读磁盘轨迹。
		if resp, hErr := fetchAntigravityHubTrajectory(nativeSessionID); hErr == nil && resp != nil && (resp.Trajectory.CascadeID != "" || len(resp.Trajectory.Steps) > 0) {
			hubLatest := latestAntigravityHubStepTime(resp)
			useTranscript := statErr == nil && resp.Status != "CASCADE_RUN_STATUS_RUNNING" &&
				antigravityTranscriptHasNewerPlanner(targetFilePath, hubLatest)
			if !useTranscript {
				chatHistory, status, currentStage = parseAntigravityHubTrajectory(home, resp)
				break
			}
		}

		if statErr != nil {
			return nil, status, currentStage, statErr
		}
		targetFileInfo = fi
		transcriptSnapshotMu.RLock()
		if cached, ok := transcriptSnapshots[targetFilePath]; ok && isTranscriptSnapshotFresh(cached, fi) {
			transcriptSnapshotMu.RUnlock()
			return cached.chatHistory, cached.status, cached.currentStage, nil
		}
		transcriptSnapshotMu.RUnlock()
		isRecent := time.Since(fi.ModTime()) < staleTranscriptRunningWindow

		f, openErr := os.Open(targetFilePath)
		if openErr != nil {
			return nil, status, currentStage, openErr
		}
		defer f.Close()

		scanner := bufio.NewScanner(f)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 32<<20)

		var lastToolSummary string
		var lastStepType string
		var hasRunningTool bool

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var item map[string]any
			if err := json.Unmarshal([]byte(line), &item); err != nil {
				continue
			}
			tType, _ := item["type"].(string)
			content, _ := item["content"].(string)
			createdAtStr, _ := item["created_at"].(string)
			cTime, _ := time.Parse(time.RFC3339Nano, createdAtStr)
			if cTime.IsZero() {
				cTime = time.Now()
			}
			lastStepType = tType

			if tType == "USER_INPUT" {
				var atts []model.TaskAttachment
				if mediaArr, ok := item["media"].([]any); ok {
					for _, m := range mediaArr {
						if mMap, ok2 := m.(map[string]any); ok2 {
							uri, _ := mMap["uri"].(string)
							mType, _ := mMap["mime_type"].(string)
							if uri != "" {
								atts = append(atts, model.TaskAttachment{
									Name: filepath.Base(uri),
									Type: mType,
									Path: uri,
									URL:  uri,
								})
							}
						}
					}
				}
				if len(atts) == 0 {
					if extracted := extractAttachmentsFromPromptText(home, content); len(extracted) > 0 {
						atts = append(atts, extracted...)
					}
				}
				userText := cleanPromptTags(content)
				if userText == "" && len(atts) == 0 {
					continue
				}
				msg := model.ChatMessage{
					ID:          fmt.Sprintf("msg-user-%d", len(chatHistory)),
					Role:        "user",
					Content:     userText,
					Attachments: atts,
					CreatedAt:   cTime,
					Status:      "completed",
				}
				model.EnrichOrchMessage(&msg)
				chatHistory = append(chatHistory, msg)
				hasRunningTool = false
			} else if tType == "PLANNER_RESPONSE" {
				// 轮次聚合：若当前没有 assistant 轮次或上一条是 user，创建新的 assistant 消息
				var curr *model.ChatMessage
				chatHistory, curr = ensureAntigravityAssistantMessage(chatHistory, cTime)

				// 注意：前端 ChatMessageItem 只渲染 tool、log、text，绝不渲染 thinking
				// 严禁在此将数兆未渲染的 thinking 打入 parts，彻底为 JSON 减负

				// 累积工具调用 (Tool Calls)
				if toolCalls, ok := item["tool_calls"].([]any); ok && len(toolCalls) > 0 {
					for _, tc := range toolCalls {
						tcMap, _ := tc.(map[string]any)
						toolName, _ := tcMap["name"].(string)
						argsMap, _ := tcMap["args"].(map[string]any)
						lastToolSummary = appendAntigravityPlannerToolCall(chatHistory, curr, toolName, argsMap, cTime)
						hasRunningTool = true
					}
				}

				capAntigravityAssistantParts(curr)

				// 累积最终回复内容 (若存在 content 说明模型生成了最终回复文本)
				if content != "" {
					curr.Content = content
					curr.Parts = append(curr.Parts, model.ChatPart{
						ID:        fmt.Sprintf("part-text-%d-%d", len(chatHistory), len(curr.Parts)),
						Kind:      "text",
						Text:      content,
						Status:    "completed",
						StartedAt: cTime,
					})
					hasRunningTool = false
				}
			} else if tType == "GENERIC" {
				// 工具执行回执内容，回填给上一条 running 的 tool part
				if completeAntigravityRunningTool(chatHistory, content, cTime) {
					hasRunningTool = false
				}
			}
		}

		// 智能研判当前会话是否处于实时活跃处理态
		isActive := false
		if len(chatHistory) > 0 {
			lastMsg := &chatHistory[len(chatHistory)-1]
			isActive = isRecent && (lastStepType == "USER_INPUT" || hasRunningTool || (lastMsg.Role == "assistant" && lastMsg.Content == ""))
		}
		chatHistory, status, currentStage = finalizeAntigravityHistory(chatHistory, isActive, lastStepType, lastToolSummary, hasRunningTool)

	case "codex":
		if rolloutFile := findCodexRolloutFile(home, nativeSessionID); rolloutFile != "" {
			chatHistory, status, currentStage = inspectCodexSession(rolloutFile)
		}
		if len(chatHistory) == 0 {
			chatHistory = append(chatHistory, model.ChatMessage{
				Role:      "assistant",
				Content:   fmt.Sprintf("这是本地 Codex 原生会话 (%s)。可通过下方输入框直接发送指令续接运行。", nativeSessionID),
				CreatedAt: time.Now(),
				Status:    "completed",
			})
		}

	case "codebuddy", "cb":
		targetFilePath = codebuddyclient.FindSessionFile(nativeSessionID)
		if targetFilePath == "" {
			return nil, status, currentStage, os.ErrNotExist
		}
		fi, statErr := os.Stat(targetFilePath)
		if statErr != nil {
			return nil, status, currentStage, statErr
		}
		targetFileInfo = fi
		transcriptSnapshotMu.RLock()
		if cached, ok := transcriptSnapshots[targetFilePath]; ok && isTranscriptSnapshotFresh(cached, fi) {
			transcriptSnapshotMu.RUnlock()
			return cached.chatHistory, cached.status, cached.currentStage, nil
		}
		transcriptSnapshotMu.RUnlock()
		var parseErr error
		chatHistory, status, currentStage, parseErr = codebuddyclient.ParseSessionTranscript(targetFilePath)
		if parseErr != nil {
			return nil, status, currentStage, parseErr
		}

	case "claude", "cc":
		targetFilePath = claudeclient.FindSessionFile(nativeSessionID)
		if targetFilePath == "" {
			return nil, status, currentStage, os.ErrNotExist
		}
		fi, statErr := os.Stat(targetFilePath)
		if statErr != nil {
			return nil, status, currentStage, statErr
		}
		targetFileInfo = fi
		transcriptSnapshotMu.RLock()
		if cached, ok := transcriptSnapshots[targetFilePath]; ok && isTranscriptSnapshotFresh(cached, fi) {
			transcriptSnapshotMu.RUnlock()
			return cached.chatHistory, cached.status, cached.currentStage, nil
		}
		transcriptSnapshotMu.RUnlock()
		var parseErr error
		chatHistory, status, currentStage, parseErr = claudeclient.ParseSessionTranscript(targetFilePath)
		if parseErr != nil {
			return nil, status, currentStage, parseErr
		}

	case "deepseek", "ds":
		detail, err := deepseekclient.ReadSessionDetail(nativeSessionID)
		if err != nil {
			return nil, status, currentStage, err
		}
		for _, turn := range detail.Turns {
			if turn.Prompt != "" {
				atts := extractAttachmentsFromPromptText(home, turn.Prompt)
				cleanedPrompt := cleanPromptTags(turn.Prompt)
				if cleanedPrompt != "" || len(atts) > 0 {
					msg := model.ChatMessage{
						ID:          fmt.Sprintf("ds:%d:user", turn.Turn),
						Role:        "user",
						Content:     cleanedPrompt,
						Attachments: atts,
						CreatedAt:   detail.CreatedAt,
						Status:      "completed",
					}
					model.EnrichOrchMessage(&msg)
					chatHistory = append(chatHistory, msg)
				}
			}
			if turn.Response != "" {
				chatHistory = append(chatHistory, model.ChatMessage{
					ID: fmt.Sprintf("ds:%d:assistant", turn.Turn), Role: "assistant",
					Content: turn.Response, CreatedAt: detail.UpdatedAt, Status: "completed",
				})
			}
		}
		if detail.IsLocked {
			status, currentStage = model.StatusRunning, "DeepSeek Harness 正在执行"
		}

	default:
		chatHistory = append(chatHistory, model.ChatMessage{
			Role:      "assistant",
			Content:   fmt.Sprintf("这是本地 %s 原生会话 (%s)。可在下方输入框发送指令继续运行。", engine, nativeSessionID),
			CreatedAt: time.Now(),
			Status:    "completed",
		})
	}

	// 后端传输瘦身：对非最后一轮的 Parts 清空伴随 Output，为 SSE 传输大幅减负 (90%+)
	if len(chatHistory) > 1 {
		for i := 0; i < len(chatHistory)-1; i++ {
			for j := range chatHistory[i].Parts {
				chatHistory[i].Parts[j].Output = ""
			}
		}
	}

	if targetFilePath != "" && targetFileInfo != nil {
		transcriptSnapshotMu.Lock()
		if len(transcriptSnapshots) > 200 {
			clear(transcriptSnapshots)
		}
		transcriptSnapshots[targetFilePath] = &transcriptSnapshotEntry{
			modTime:      targetFileInfo.ModTime(),
			size:         targetFileInfo.Size(),
			chatHistory:  chatHistory,
			status:       status,
			currentStage: currentStage,
		}
		transcriptSnapshotMu.Unlock()
	}

	return chatHistory, status, currentStage, nil
}

// inspectCodexSession 深度解析 Codex rollout jsonl
func inspectCodexSession(path string) ([]model.ChatMessage, model.TaskStatus, string) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, model.StatusFinished, ""
	}
	transcriptSnapshotMu.RLock()
	if cached, ok := transcriptSnapshots[path]; ok && isTranscriptSnapshotFresh(cached, fi) {
		transcriptSnapshotMu.RUnlock()
		return cached.chatHistory, cached.status, cached.currentStage
	}
	transcriptSnapshotMu.RUnlock()
	isRecent := time.Since(fi.ModTime()) < staleTranscriptRunningWindow

	f, err := os.Open(path)
	if err != nil {
		return nil, model.StatusFinished, ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 32<<20)

	home, _ := os.UserHomeDir()
	var history []model.ChatMessage
	var lastToolName string
	var hasRunningTool bool
	var lastRole string

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item map[string]any
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			continue
		}

		if item["type"] != "response_item" {
			continue
		}

		p, ok := item["payload"].(map[string]any)
		if !ok {
			continue
		}

		pType, _ := p["type"].(string)

		cTime := time.Now()
		if ts, ok := item["timestamp"].(string); ok {
			if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
				cTime = t
			}
		}

		if pType == "custom_tool_call" || pType == "function_call" {
			toolName, _ := p["name"].(string)
			callID, _ := p["call_id"].(string)
			if callID == "" {
				callID, _ = p["id"].(string)
			}
			inputStr := displayValue(p["input"])
			if inputStr == "" {
				inputStr = displayValue(p["arguments"])
			}

			if len(history) == 0 || history[len(history)-1].Role != "assistant" {
				history = append(history, model.ChatMessage{
					ID:        fmt.Sprintf("msg-assistant-%d", len(history)),
					Role:      "assistant",
					Content:   "",
					Parts:     []model.ChatPart{},
					CreatedAt: cTime,
					Status:    "running",
				})
			}
			curr := &history[len(history)-1]
			lastToolName = toolName
			hasRunningTool = true
			partID := fmt.Sprintf("tool-%d-%s", len(history), callID)
			curr.Parts = append(curr.Parts, model.ChatPart{
				ID:         partID,
				ToolCallID: callID,
				Kind:       "tool",
				Name:       toolName,
				Input:      inputDescSanitized(inputStr),
				Status:     "running",
				StartedAt:  cTime,
			})
			if len(curr.Parts) > 30 {
				curr.Parts = append(curr.Parts[:5], curr.Parts[len(curr.Parts)-25:]...)
			}
		} else if pType == "custom_tool_call_output" || pType == "function_call_output" {
			callID, _ := p["call_id"].(string)
			outputStr := displayValue(p["output"])
			if len(history) > 0 && history[len(history)-1].Role == "assistant" {
				curr := &history[len(history)-1]
				for i := len(curr.Parts) - 1; i >= 0; i-- {
					if curr.Parts[i].Kind == "tool" && (curr.Parts[i].ToolCallID == callID || curr.Parts[i].Status == "running") {
						curr.Parts[i].Output = bounded(outputStr)
						curr.Parts[i].Status = "completed"
						now := cTime
						curr.Parts[i].EndedAt = &now
						hasRunningTool = false
						break
					}
				}
			}
		} else if pType == "reasoning" {
			thoughtText := displayValue(p["text"])
			if thoughtText == "" {
				thoughtText = displayValue(p["content"])
			}
			thoughtText = strings.TrimSpace(thoughtText)
			if thoughtText != "" {
				if len(history) == 0 || history[len(history)-1].Role != "assistant" {
					history = append(history, model.ChatMessage{
						ID:        fmt.Sprintf("msg-assistant-%d", len(history)),
						Role:      "assistant",
						Content:   "",
						Parts:     []model.ChatPart{},
						CreatedAt: cTime,
						Status:    "running",
					})
				}
				curr := &history[len(history)-1]
				curr.Parts = append(curr.Parts, model.ChatPart{
					ID:        fmt.Sprintf("thought-%d-%d", len(history), len(curr.Parts)),
					Kind:      "thought",
					Text:      bounded(thoughtText),
					Status:    "completed",
					StartedAt: cTime,
				})
			}
		} else if pType == "message" {
			role, _ := p["role"].(string)
			if role != "user" && role != "assistant" {
				continue
			}
			lastRole = role

			var textContent string
			if rawContent, exists := p["content"]; exists {
				if arr, ok2 := rawContent.([]any); ok2 {
					for _, sub := range arr {
						if subMap, ok3 := sub.(map[string]any); ok3 {
							if txt, ok4 := subMap["text"].(string); ok4 {
								textContent += txt
							}
						}
					}
				} else if str, ok2 := rawContent.(string); ok2 {
					textContent = str
				}
			}

			textContent = strings.TrimSpace(textContent)
			if textContent == "" {
				continue
			}

			if strings.Contains(textContent, "<user_instructions>") ||
				strings.Contains(textContent, "<permissions_instructions>") ||
				strings.Contains(textContent, "<tools>") ||
				strings.Contains(textContent, "<environment_context>") ||
				strings.HasPrefix(textContent, "# AGENTS.md instructions") {
				continue
			}

			if role == "user" {
				atts := extractAttachmentsFromPromptText(home, textContent)
				cleanedText := cleanPromptTags(textContent)
				if cleanedText == "" && len(atts) == 0 {
					continue
				}
				msg := model.ChatMessage{
					ID:          fmt.Sprintf("msg-user-%d", len(history)),
					Role:        "user",
					Content:     cleanedText,
					Attachments: atts,
					CreatedAt:   cTime,
					Status:      "completed",
				}
				model.EnrichOrchMessage(&msg)
				history = append(history, msg)
				hasRunningTool = false
			} else if role == "assistant" {
				if len(history) > 0 && history[len(history)-1].Role == "assistant" {
					last := &history[len(history)-1]
					last.Content = strings.TrimSpace(last.Content + "\n\n" + textContent)
					last.Parts = append(last.Parts, model.ChatPart{
						ID:        fmt.Sprintf("part-text-%d-%d", len(history), len(last.Parts)),
						Kind:      "text",
						Text:      textContent,
						Status:    "completed",
						StartedAt: cTime,
					})
				} else {
					history = append(history, model.ChatMessage{
						ID:        fmt.Sprintf("msg-assistant-%d", len(history)),
						Role:      "assistant",
						Content:   textContent,
						Parts:     []model.ChatPart{{Kind: "text", Text: textContent, Status: "completed"}},
						CreatedAt: cTime,
						Status:    "completed",
					})
				}
				hasRunningTool = false
			}
		}
	}

	st := model.StatusFinished
	stage := ""

	if len(history) > 0 && isRecent {
		last := &history[len(history)-1]
		if lastRole == "user" || hasRunningTool || (last.Role == "assistant" && last.Content == "") {
			st = model.StatusRunning
			last.Status = "running"
			if hasRunningTool && lastToolName != "" {
				stage = fmt.Sprintf("正在执行: %s", lastToolName)
			} else if lastRole == "user" {
				stage = "正在准备执行上下文..."
			} else {
				stage = "Thinking..."
			}
		}
	}

	if st == model.StatusFinished {
		for i := range history {
			history[i].Status = "completed"
			for j := range history[i].Parts {
				history[i].Parts[j].Status = "completed"
			}
		}
	}

	transcriptSnapshotMu.Lock()
	if len(transcriptSnapshots) > 200 {
		clear(transcriptSnapshots)
	}
	transcriptSnapshots[path] = &transcriptSnapshotEntry{
		modTime:      fi.ModTime(),
		size:         fi.Size(),
		chatHistory:  history,
		status:       st,
		currentStage: stage,
	}
	transcriptSnapshotMu.Unlock()

	return history, st, stage
}

func inputDescSanitized(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 1000 {
		return s[:1000] + "..."
	}
	return s
}

type uploadedAssetEntry struct {
	Key        string
	PreviewURL string
}

var (
	uploadedAssetsMu       sync.RWMutex
	uploadedAssetsCache    = make(map[string]uploadedAssetEntry)
	failedAttachmentSyncMu sync.RWMutex
	failedAttachmentSync   = make(map[string]bool)
)

// extractAttachmentsFromPromptText 兜底从用户指令文本提取 [附件文件: ...] 或 [附件材料] 中的图片物理路径
func extractAttachmentsFromPromptText(home, userText string) []model.TaskAttachment {
	return model.ExtractPromptAttachments(home, userText)
}

// SyncLocalAttachmentToCloud 将本地原生会话中的图片物料原子上传至服务端存储，换取全局可访问的预览 URL
func SyncLocalAttachmentToCloud(serverURL, deviceID, token, taskID string, att *model.TaskAttachment) {
	if att == nil || serverURL == "" || token == "" {
		return
	}
	// 已经具备云端预览查看 URL
	if att.Key != "" && strings.HasPrefix(att.URL, "/api/agent/assets/view") {
		return
	}

	cleanPath := strings.TrimPrefix(att.Path, "file://")
	if cleanPath == "" && att.URL != "" && strings.HasPrefix(att.URL, "/") {
		cleanPath = att.URL
	}
	if cleanPath == "" || model.IsProtectedUserPath(cleanPath) {
		return
	}

	// 快速内存拦截：杜绝因无权访问的外部文件 (如 Downloads/Desktop) 在后台心跳中高频重试触发系统授权弹窗
	failedAttachmentSyncMu.RLock()
	if failedAttachmentSync[cleanPath] {
		failedAttachmentSyncMu.RUnlock()
		return
	}
	failedAttachmentSyncMu.RUnlock()

	fi, err := os.Stat(cleanPath)
	if err != nil || fi.IsDir() || fi.Size() == 0 || fi.Size() > 25<<20 {
		failedAttachmentSyncMu.Lock()
		failedAttachmentSync[cleanPath] = true
		failedAttachmentSyncMu.Unlock()
		return
	}

	cacheKey := fmt.Sprintf("%s:%d", cleanPath, fi.ModTime().UnixNano())
	uploadedAssetsMu.RLock()
	cached, ok := uploadedAssetsCache[cacheKey]
	uploadedAssetsMu.RUnlock()
	if ok {
		att.Path = cleanPath
		att.Key = cached.Key
		att.URL = cached.PreviewURL
		att.PreviewURL = cached.PreviewURL
		return
	}

	fileBytes, err := os.ReadFile(cleanPath)
	if err != nil {
		failedAttachmentSyncMu.Lock()
		failedAttachmentSync[cleanPath] = true
		failedAttachmentSyncMu.Unlock()
		return
	}

	mimeType := att.Type
	if mimeType == "" {
		mimeType = "image/png"
	}

	client := &http.Client{Timeout: 15 * time.Second}
	baseURL := strings.TrimRight(serverURL, "/")

	// 1. 尝试请求服务端获取预签名直传凭据
	presignReqBody, _ := json.Marshal(map[string]any{
		"taskId": taskID,
		"name":   filepath.Base(cleanPath),
		"type":   mimeType,
		"size":   fi.Size(),
	})

	presignURL := fmt.Sprintf("%s/api/agent/assets/presign", baseURL)
	req, err := http.NewRequest(http.MethodPost, presignURL, bytes.NewReader(presignReqBody))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if deviceID != "" {
		req.Header.Set("X-Agent-Device-ID", deviceID)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var presignResp struct {
				Code int `json:"code"`
				Data struct {
					UploadURL  string `json:"uploadUrl"`
					Key        string `json:"key"`
					PreviewURL string `json:"previewUrl"`
				} `json:"data"`
			}
			if json.NewDecoder(resp.Body).Decode(&presignResp) == nil && presignResp.Data.UploadURL != "" {
				putReq, putErr := http.NewRequest(http.MethodPut, presignResp.Data.UploadURL, bytes.NewReader(fileBytes))
				if putErr == nil {
					putReq.Header.Set("Content-Type", mimeType)
					if putResp, pErr := client.Do(putReq); pErr == nil {
						putResp.Body.Close()
						if putResp.StatusCode >= 200 && putResp.StatusCode < 300 {
							att.Path = cleanPath
							att.Key = presignResp.Data.Key
							att.URL = presignResp.Data.PreviewURL
							att.PreviewURL = presignResp.Data.PreviewURL
							uploadedAssetsMu.Lock()
							uploadedAssetsCache[cacheKey] = uploadedAssetEntry{Key: att.Key, PreviewURL: att.PreviewURL}
							uploadedAssetsMu.Unlock()
							return
						}
					}
				}
			}
		}
	}

	// 2. 兜底走服务端 Multipart 直传接口 (/api/agent/assets/upload)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("taskId", taskID)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filepath.Base(cleanPath)))
	h.Set("Content-Type", mimeType)
	part, err := mw.CreatePart(h)
	if err != nil {
		return
	}
	if _, err := part.Write(fileBytes); err != nil {
		return
	}
	_ = mw.Close()

	upReq, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/agent/assets/upload", baseURL), &body)
	if err != nil {
		return
	}
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	if deviceID != "" {
		upReq.Header.Set("X-Agent-Device-ID", deviceID)
	}
	upReq.Header.Set("Authorization", "Bearer "+token)

	upResp, err := client.Do(upReq)
	if err != nil {
		return
	}
	defer upResp.Body.Close()
	if upResp.StatusCode != http.StatusOK {
		return
	}
	var upOut struct {
		Data struct {
			Key        string `json:"key"`
			URL        string `json:"url"`
			PreviewURL string `json:"previewUrl"`
		} `json:"data"`
	}
	if err := json.NewDecoder(upResp.Body).Decode(&upOut); err != nil || upOut.Data.Key == "" {
		return
	}
	viewURL := upOut.Data.PreviewURL
	if viewURL == "" {
		viewURL = upOut.Data.URL
	}
	att.Path = cleanPath
	att.Key = upOut.Data.Key
	att.URL = viewURL
	att.PreviewURL = viewURL

	uploadedAssetsMu.Lock()
	uploadedAssetsCache[cacheKey] = uploadedAssetEntry{
		Key:        att.Key,
		PreviewURL: att.PreviewURL,
	}
	uploadedAssetsMu.Unlock()
}
