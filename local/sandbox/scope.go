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
	srcType := strings.ToLower(strings.TrimSpace(task.SourceType))

	if nativeContinuation {
		// 原生会话续聊：允许常规受控工具，但仍严格隔离 prod 权限和禁止无人值守自动合并 MR
		allowed = []string{"relay", "gitlab"}
		if srcType != "" && srcType != "chat" && !slices.Contains(allowed, srcType) {
			allowed = append(allowed, srcType)
		}
	} else {
		if srcType != "" && srcType != "chat" && !slices.Contains(allowed, srcType) {
			allowed = append(allowed, srcType)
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

	// 2. 插件/外部 Provider 凭据：仅注入当前任务作用域允许的 provider，且剥离明文密码/高敏 Secret
	for providerName, data := range all.Providers {
		if !slices.Contains(policy.AllowedMCPs, providerName) || len(data) == 0 {
			continue
		}
		copyObj := make(map[string]any, len(data))
		hasToken, _ := data["tenantAccessToken"].(string)
		if strings.TrimSpace(hasToken) == "" {
			hasToken, _ = data["accessToken"].(string)
		}
		for k, v := range data {
			if k == "password" || k == "passwordHash" {
				continue
			}
			if (k == "appSecret" || k == "clientSecret") && strings.TrimSpace(hasToken) != "" {
				continue
			}
			copyObj[k] = v
		}
		writeScopedJSON(filepath.Join(scopedDir, providerName+".json"), copyObj)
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
