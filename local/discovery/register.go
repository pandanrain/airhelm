package discovery

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/model"
)

// RegisterNativeSession dispatches reverse session registration and title sync
// to the native host/cache corresponding to the canonicalized engine.
func RegisterNativeSession(engine, sessionID, title, workspacePath string, t time.Time) error {
	if sessionID == "" {
		return nil
	}
	switch model.NormalizeEngine(engine) {
	case "codex":
		return RegisterCodexSession(sessionID, title, workspacePath, t)
	case "antigravity":
		return RegisterAntigravitySession(sessionID, title, workspacePath, t)
	case "codebuddy":
		return codebuddyclient.UpdateSessionTitle(sessionID, title)
	case "deepseek":
		return deepseekclient.UpdateSessionTitle(sessionID, title)
	default:
		return nil
	}
}

// RegisterCodexSession 将新会话反向注册到 Codex (ChatGPT.app 代码模式) 侧边栏与原生 app-server
func RegisterCodexSession(sessionID, title, workspacePath string, t time.Time) error {
	if sessionID == "" {
		return nil
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = fmt.Sprintf("Codex 会话 (%s)", sessionID[:min(8, len(sessionID))])
	}

	// 1. 原生 app-server 进程协议唤醒与标题广播 (官方标准通道)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if cErr := codexclient.SetThreadNameSafe(ctx, sessionID, title); cErr == nil {
		log.Printf("✨ [Codex AppServer] 会话标题已原生同步至 OpenAI 官方底座: %s (%s)", title, sessionID)
	}

	return PersistCodexCatalog(sessionID, title, workspacePath, t)
}

// PersistCodexCatalog synchronizes the local Codex SQLite catalog and thread
// tables without making a duplicate app-server SetThreadName RPC call.
func PersistCodexCatalog(sessionID, title, workspacePath string, t time.Time) error {
	if sessionID == "" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	title = strings.TrimSpace(title)
	if title == "" {
		title = fmt.Sprintf("Codex 会话 (%s)", sessionID[:min(8, len(sessionID))])
	}
	if t.IsZero() {
		t = time.Now()
	}

	// 2. 官方本地 SQLite catalog 目录表同步写入 (确保本地宿主目录与离线侧边栏均包含该会话与标题)
	codexDBPath := filepath.Join(home, ".codex", "sqlite", "codex.db")
	if _, err := os.Stat(codexDBPath); err == nil {
		nowSec := float64(t.Unix())
		cwdVal := workspacePath
		if cwdVal == "" {
			cwdVal = home
		}
		qCatalog := fmt.Sprintf(
			`INSERT INTO local_thread_catalog (host_id, thread_id, display_title, source_created_at, source_updated_at, cwd, source_kind, model_provider, git_branch, observation_sequence, missing_candidate, thread_source, source_recency_at)
VALUES ('local', '%s', '%s', %f, %f, '%s', 'cli', 'openai', 'main', 1, 0, 'user', %f)
ON CONFLICT(host_id, thread_id) DO UPDATE SET
  display_title = CASE WHEN excluded.display_title != '' THEN excluded.display_title ELSE local_thread_catalog.display_title END,
  source_updated_at = excluded.source_updated_at,
  source_recency_at = excluded.source_recency_at;`,
			escapeSQL(sessionID),
			escapeSQL(title),
			nowSec,
			nowSec,
			escapeSQL(cwdVal),
			nowSec,
		)
		_ = exec.Command("sqlite3", codexDBPath, qCatalog).Run()
	}

	// 3. 同步更新 state_5.sqlite 标题与交互会话属性 (将非交互的 exec 提升为 cli，保留已有 vscode 等原生来源)
	state5Path := filepath.Join(home, ".codex", "state_5.sqlite")
	if _, err := os.Stat(state5Path); err == nil {
		qThreads := fmt.Sprintf(
			`UPDATE threads SET title = '%s', source = CASE WHEN source = 'exec' THEN 'cli' ELSE source END, thread_source = COALESCE(NULLIF(thread_source, ''), 'user'), preview = CASE WHEN preview = '' THEN '%s' ELSE preview END WHERE id = '%s';`,
			escapeSQL(title),
			escapeSQL(title),
			escapeSQL(sessionID),
		)
		_ = exec.Command("sqlite3", state5Path, qThreads).Run()
	}

	return nil
}

// ResolveAntigravityProjectIDBySessionID 根据会话 ID 权威反查其归属的 Antigravity Project ID
func ResolveAntigravityProjectIDBySessionID(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dbPath := filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	query := fmt.Sprintf(
		`SELECT project_id FROM conversation_summaries WHERE conversation_id = '%s' AND project_id != '' AND project_id != 'default-cli-project' LIMIT 1;`,
		escapeSQL(sessionID),
	)
	cmd := exec.Command("sqlite3", dbPath, query)
	if out, err := cmd.Output(); err == nil {
		pid := strings.TrimSpace(string(out))
		if pid != "" {
			return pid
		}
	}
	return ""
}

// ResolveAntigravityProjectID 查询或推导指定工作区对应的 Antigravity Project ID
func ResolveAntigravityProjectID(workspacePath string) string {
	if workspacePath == "" {
		return ""
	}

	// 1. 优先通过 Hub 原生 Connect-RPC 官方接口高速精准解析
	if hub, err := hubclient.GetActiveClient(); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if pid, rErr := hub.ResolveProjectID(ctx, workspacePath); rErr == nil && pid != "" {
			return pid
		}
	}

	// 2. 离线降级方案：从本地官方 SQLite 缓存中匹配
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dbPath := filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	cleanPath := filepath.Clean(workspacePath)
	repoName := filepath.Base(cleanPath)

	query := fmt.Sprintf(
		`SELECT project_id FROM conversation_summaries WHERE workspace_uris LIKE '%%%s%%' AND project_id != '' AND project_id != 'default-cli-project' ORDER BY last_modified_time DESC LIMIT 1;`,
		escapeSQL(cleanPath),
	)
	cmd := exec.Command("sqlite3", dbPath, query)
	if out, err := cmd.Output(); err == nil {
		pid := strings.TrimSpace(string(out))
		if pid != "" {
			return pid
		}
	}

	if repoName != "" && repoName != "/" && repoName != "." {
		queryRepo := fmt.Sprintf(
			`SELECT project_id FROM conversation_summaries WHERE workspace_uris LIKE '%%%s%%' AND project_id != '' AND project_id != 'default-cli-project' ORDER BY last_modified_time DESC LIMIT 1;`,
			escapeSQL(repoName),
		)
		cmdRepo := exec.Command("sqlite3", dbPath, queryRepo)
		if outRepo, errRepo := cmdRepo.Output(); errRepo == nil {
			pid := strings.TrimSpace(string(outRepo))
			if pid != "" {
				return pid
			}
		}
	}

	return ""
}

// RegisterAntigravitySession 将新会话反向注册到 Antigravity IDE / App 侧边栏与原生 Hub
func RegisterAntigravitySession(convID, title, workspacePath string, t time.Time) error {
	if convID == "" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	title = strings.TrimSpace(title)
	if title == "" {
		title = fmt.Sprintf("Antigravity 会话 (%s)", convID[:min(8, len(convID))])
	}
	if t.IsZero() {
		t = time.Now()
	}

	// 1. 原生 Hub 进程协议唤醒与标题广播 (官方标准通道)
	if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = hub.GetCascadeTrajectory(ctx, convID) // 唤醒 Hub 将其载入内存与注册表
		if uErr := hub.UpdateConversationAnnotations(ctx, convID, title); uErr == nil {
			log.Printf("✨ [Hub协议] 已通过原生 Hub RPC 广播更新会话标题: %s -> %s", convID, title)
		}
		cancel()
	}

	workspaceURIs := "[]"
	if workspacePath != "" {
		workspacePath = filepath.Clean(workspacePath)
		// 严格遵循 Antigravity 官方三斜杠规范: file:///Users/...
		workspaceURIs = fmt.Sprintf(`["file://%s"]`, workspacePath)
	}

	timeStr := t.UTC().Format("2006-01-02 15:04:05.999999+00:00")
	projectID := ResolveAntigravityProjectIDBySessionID(convID)
	if projectID == "" {
		projectID = ResolveAntigravityProjectID(workspacePath)
	}

	if convID == "" || convID == "." || convID == ".." || strings.ContainsAny(convID, "/\\\x00") {
		return fmt.Errorf("invalid convID: %q", convID)
	}
	// 初始化官方 brain 目录骨架结构
	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain", convID)
	_ = os.MkdirAll(filepath.Join(brainDir, ".system_generated", "logs"), 0755)
	_ = os.MkdirAll(filepath.Join(brainDir, ".system_generated", "messages", "undelivered"), 0755)

	// 2. 官方 annotations 目录持久化兜底 (确保在 Hub 未启动或重载时 title 绝不丢失)
	annotationsDir := filepath.Join(home, ".gemini", "antigravity", "annotations")
	if _, aErr := os.Stat(annotationsDir); aErr == nil {
		pbtxtPath := filepath.Join(annotationsDir, convID+".pbtxt")
		escapedTitle := strings.ReplaceAll(title, `"`, `\"`)
		_ = os.WriteFile(pbtxtPath, []byte(fmt.Sprintf("title: \"%s\"\n", escapedTitle)), 0644)
	}

	// 3. 官方 SQLite 底座同步更新 (作为 Hub 离线状态下的持久化兜底，确保 title 与 project_id 绝不为空)
	dbPath := filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
	if _, err := os.Stat(filepath.Dir(dbPath)); err == nil {
		query := fmt.Sprintf(
			`INSERT INTO conversation_summaries (conversation_id, title, workspace_uris, project_id, status, last_modified_time, last_user_input_time, parent_conversation_id)
VALUES ('%s', '%s', '%s', '%s', 'CASCADE_RUN_STATUS_IDLE', '%s', '%s', '')
ON CONFLICT(conversation_id) DO UPDATE SET
  title = CASE WHEN '%s' != '' THEN '%s' WHEN excluded.title != '' THEN excluded.title ELSE conversation_summaries.title END,
  project_id = CASE WHEN excluded.project_id != '' THEN excluded.project_id ELSE conversation_summaries.project_id END,
  status = 'CASCADE_RUN_STATUS_IDLE',
  last_modified_time = excluded.last_modified_time,
  last_user_input_time = excluded.last_user_input_time;`,
			escapeSQL(convID),
			escapeSQL(title),
			escapeSQL(workspaceURIs),
			escapeSQL(projectID),
			escapeSQL(timeStr),
			escapeSQL(timeStr),
			escapeSQL(title),
			escapeSQL(title),
		)
		_ = exec.Command("sqlite3", dbPath, query).Run()
	}

	log.Printf("✨ [反向同步] 已将新会话注册至 Antigravity 侧边栏: %s (ProjectID: %s, 工作区: %s)", title, projectID, workspacePath)
	return nil
}

func escapeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
