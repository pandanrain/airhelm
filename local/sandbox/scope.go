package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/model"
)

// Policy 描述单次无头模型执行的最小权限作用域
type Policy struct {
	TaskID        string
	TaskEnv       string
	AllowProdRead bool
	AllowedMCPs   []string
	BlockedTools  []string
}

var sensitiveEnvPrefixes = []string{
	"AIRHELM_TOKEN=",
	"AIRHELM_PROD_DATA_TOKEN=",
	"AIRHELM_CREDS_DIR=",
	"ZENTAO_PASSWORD_HASH=",
	"ZENTAO_SID=",
	"FEISHU_APP_SECRET=",
	"FEISHU_TOKEN=",
	"GITLAB_TOKEN=",
	"GLAB_TOKEN=",
	"GH_TOKEN=",
	"GITHUB_TOKEN=",
}

// ResolvePolicy 根据任务来源、目标仓库和目标环境推导最小授权作用域
func ResolvePolicy(task *model.Task, nativeContinuation bool) Policy {
	if task == nil {
		return Policy{
			TaskEnv:      "test",
			AllowedMCPs:  []string{"relay"},
			BlockedTools: []string{"merge_merge_request"},
		}
	}

	envName := strings.ToLower(strings.TrimSpace(task.Env))
	if envName == "" {
		envName = "test"
	}
	allowProd := envName == "prod"

	allowed := []string{"relay"}
	hasRepo := strings.TrimSpace(task.RepoPath) != "" || strings.TrimSpace(task.RepoName) != ""
	combinedText := strings.ToLower(task.Title + "\n" + task.RawContent + "\n" + task.CurrentPrompt)

	if nativeContinuation {
		// 原生会话续聊：允许常用工具，但仍严格隔离 prod 权限和禁止无人值守自动合并 MR
		allowed = []string{"relay", "zentao", "feishu", "gitlab"}
	} else {
		if task.SourceType == "zentao" || task.BugID > 0 || strings.Contains(combinedText, "zentao") || strings.Contains(combinedText, "禅道") || strings.Contains(combinedText, "bug") {
			allowed = append(allowed, "zentao")
		}
		if task.SourceType == "feishu" || strings.Contains(combinedText, "feishu") || strings.Contains(combinedText, "飞书") || strings.Contains(combinedText, "docx") || strings.Contains(combinedText, "wiki") {
			allowed = append(allowed, "feishu")
		}
		if hasRepo {
			allowed = append(allowed, "gitlab")
		}
	}

	blocked := []string{"merge_merge_request"}
	if allowProd {
		// 单接口调试严格限定于 test 环境
		blocked = append(blocked, "send_protocol_request")
	}

	return Policy{
		TaskID:        task.ID,
		TaskEnv:       envName,
		AllowProdRead: allowProd,
		AllowedMCPs:   allowed,
		BlockedTools:  blocked,
	}
}

// PrepareScopedCredsDir 为当前任务生成按作用域裁剪后的临时凭据目录 (~/.airhelm/run/sessions/<taskID>/creds)
func PrepareScopedCredsDir(home, taskID string, policy Policy) (string, func(), error) {
	scopedDir := filepath.Join(paths.TaskSessionDir(home, taskID), "creds")
	_ = os.RemoveAll(scopedDir)
	if err := os.MkdirAll(scopedDir, 0700); err != nil {
		return "", func() {}, err
	}

	all := creds.LoadAll(home)

	// 1. Relay 凭据：非 prod 作用域剥离生产特权令牌
	if slices.Contains(policy.AllowedMCPs, "relay") && len(all.Relay) > 0 {
		relayCopy := make(map[string]any, len(all.Relay))
		for k, v := range all.Relay {
			if k == "prodDataToken" && !policy.AllowProdRead {
				continue
			}
			relayCopy[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, "relay.json"), relayCopy)
	}

	// 2. ZenTao 凭据：仅当任务允许 zentao 时注入，且不透传明文/哈希密码（保留会话 SID 即可）
	if slices.Contains(policy.AllowedMCPs, "zentao") && len(all.Zentao) > 0 {
		ztCopy := make(map[string]any, len(all.Zentao))
		for k, v := range all.Zentao {
			if k == "password" || k == "passwordHash" {
				continue
			}
			ztCopy[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, "zentao.json"), ztCopy)
	}

	// 3. Feishu 凭据：仅当任务允许 feishu 时注入，优先只给活跃 tenantAccessToken，避免暴露 appSecret
	if slices.Contains(policy.AllowedMCPs, "feishu") && len(all.Feishu) > 0 {
		fsCopy := make(map[string]any, len(all.Feishu))
		hasToken, _ := all.Feishu["tenantAccessToken"].(string)
		for k, v := range all.Feishu {
			if k == "appSecret" && strings.TrimSpace(hasToken) != "" {
				continue
			}
			fsCopy[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, "feishu.json"), fsCopy)
	}

	cleanup := func() {
		_ = os.RemoveAll(scopedDir)
	}
	return scopedDir, cleanup, nil
}

func writeScopedJSON(path string, obj map[string]any) {
	raw, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0600)
}

// BuildChildEnv 剔除宿主敏感凭据环境变量，并注入受控的任务作用域策略变量
func BuildChildEnv(baseEnv []string, scopedCredsDir string, policy Policy) []string {
	out := make([]string, 0, len(baseEnv)+8)
	for _, entry := range baseEnv {
		skip := false
		for _, prefix := range sensitiveEnvPrefixes {
			if strings.HasPrefix(entry, prefix) {
				skip = true
				break
			}
		}
		if strings.HasPrefix(entry, "AIRHELM_SANDBOX_SCOPED=") ||
			strings.HasPrefix(entry, "AIRHELM_TASK_ID=") ||
			strings.HasPrefix(entry, "AIRHELM_TASK_ENV=") ||
			strings.HasPrefix(entry, "AIRHELM_ALLOW_PROD_READ=") ||
			strings.HasPrefix(entry, "AIRHELM_ALLOWED_MCPS=") ||
			strings.HasPrefix(entry, "AIRHELM_BLOCKED_MCP_TOOLS=") {
			skip = true
		}
		if !skip {
			out = append(out, entry)
		}
	}

	allowProdStr := "0"
	if policy.AllowProdRead {
		allowProdStr = "1"
	}

	out = append(out,
		"AIRHELM_SANDBOX_SCOPED=1",
		"AIRHELM_TASK_ID="+policy.TaskID,
		"AIRHELM_TASK_ENV="+policy.TaskEnv,
		"AIRHELM_ALLOW_PROD_READ="+allowProdStr,
		"AIRHELM_ALLOWED_MCPS="+strings.Join(policy.AllowedMCPs, ","),
		"AIRHELM_BLOCKED_MCP_TOOLS="+strings.Join(policy.BlockedTools, ","),
	)
	if scopedCredsDir != "" {
		out = append(out, "AIRHELM_CREDS_DIR="+scopedCredsDir)
	}
	return out
}
