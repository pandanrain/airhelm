package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/pandanrain/airhelm/local/daemon"
	"github.com/pandanrain/airhelm/local/orch"
)

func printOrchUsage() {
	fmt.Print(`🤝 airhelm orch - 本地多 Agent 互相调用编排命令

用法:
  airhelm orch spawn  --engine <claude|codex|deepseek|antigravity|codebuddy|外部引擎ID> (--prompt <text> | --prompt-file <path>) [选项]
  airhelm orch send   --to <childTaskId> (--prompt <text> | --prompt-file <path>) [选项]
  airhelm orch list   [--parent <taskId>]
  airhelm orch read   --id <childTaskId> [--limit 6] [--parent <taskId>]
  airhelm orch stop   --id <childTaskId> [--parent <taskId>]

常用选项:
  --parent <taskId>      显式指定主控任务 ID（托管会话自动读取 AIRHELM_TASK_ID，Codex 原生端自动读取 CODEX_THREAD_ID，Antigravity 原生端传 agy:<conversationId>）
  --model <model>        指定子 Agent 模型（可选）
  --effort <level>       指定推理强度 low|medium|high|xhigh（可选）
  --repo <name>          指定仓库名（默认继承主控仓库）
  --repo-path <path>     指定仓库绝对路径（可选）
  --env <test|prod>      指定作用域环境（默认继承主控，严禁从 test 提权到 prod）
  --label <tag>          子 Agent 角色标签，如 codex-review / test-verify
  --title <title>        子任务简短展示标题（默认自动加 [label] 前缀，便于列表与 Codex App 辨识）
  --max-rounds <n>       自动协作轮次上限（默认 6）
  --no-auto-return       关闭子任务完成后自动唤醒主控
  --request-id <id>      幂等请求 ID，防重试重复派发
`)
}

func resolvePromptInput(promptVal, promptFile string) (string, error) {
	if strings.TrimSpace(promptFile) != "" {
		data, err := os.ReadFile(strings.TrimSpace(promptFile))
		if err != nil {
			return "", fmt.Errorf("读取 --prompt-file 失败: %w", err)
		}
		if s := strings.TrimSpace(string(data)); s != "" {
			return s, nil
		}
		return "", fmt.Errorf("--prompt-file 文件内容为空")
	}
	if s := strings.TrimSpace(promptVal); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("必须提供 --prompt 或 --prompt-file")
}

func resolveCallerEnv(explicitParent string) (string, string) {
	parent := strings.TrimSpace(explicitParent)
	if parent == "" {
		parent = strings.TrimSpace(os.Getenv("AIRHELM_TASK_ID"))
	}
	codexThread := strings.TrimSpace(os.Getenv("CODEX_THREAD_ID"))
	return parent, codexThread
}

func printOrchJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func handleOrchCommand(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printOrchUsage()
		return nil
	}

	sub := args[0]
	rest := args[1:]

	ipc := daemon.NewIPCClient()
	if !ipc.IsDaemonRunning() {
		return fmt.Errorf("本地 airhelm 守护节点未运行，请先执行 `airhelm up -d`")
	}

	switch sub {
	case "spawn":
		fs := flag.NewFlagSet("orch spawn", flag.ContinueOnError)
		engine := fs.String("engine", "", "目标引擎 (claude|codex|deepseek|antigravity|codebuddy 或 ~/.airhelm/engines/ 插件 ID)")
		modelName := fs.String("model", "", "目标模型 (可选)")
		effort := fs.String("effort", "", "推理强度 (可选)")
		repo := fs.String("repo", "", "目标仓库名 (默认继承父任务)")
		repoPath := fs.String("repo-path", "", "目标仓库绝对路径 (可选)")
		env := fs.String("env", "", "环境作用域 test|prod (默认继承父任务)")
		label := fs.String("label", "", "协作角色标签 (如 codex-review)")
		title := fs.String("title", "", "子任务简短展示标题 (可选)")
		prompt := fs.String("prompt", "", "给子 Agent 的任务提示词")
		promptFile := fs.String("prompt-file", "", "从文件读取多行任务提示词")
		parent := fs.String("parent", "", "主控任务 ID (默认读取 AIRHELM_TASK_ID)")
		maxRounds := fs.Int("max-rounds", orch.DefaultMaxRounds, "自动协作轮次上限")
		noAutoReturn := fs.Bool("no-auto-return", false, "关闭子任务结束后自动唤醒主控")
		requestID := fs.String("request-id", "", "幂等请求 ID")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		promptText, err := resolvePromptInput(*prompt, *promptFile)
		if err != nil {
			return err
		}
		callerID, codexThread := resolveCallerEnv(*parent)
		autoRet := !*noAutoReturn
		res, err := ipc.OrchSpawn(orch.SpawnRequest{
			ParentTaskID:  callerID,
			CodexThreadID: codexThread,
			Engine:        *engine,
			Model:         *modelName,
			Effort:        *effort,
			Repo:          *repo,
			RepoPath:      *repoPath,
			Env:           *env,
			Label:         *label,
			Title:         *title,
			Prompt:        promptText,
			AutoReturn:    &autoRet,
			MaxRounds:     *maxRounds,
			RequestID:     *requestID,
		})
		if err != nil {
			return err
		}
		printOrchJSON(res)
		return nil

	case "send":
		fs := flag.NewFlagSet("orch send", flag.ContinueOnError)
		to := fs.String("to", "", "目标子任务 ID")
		prompt := fs.String("prompt", "", "发送给子 Agent 的新一轮消息")
		promptFile := fs.String("prompt-file", "", "从文件读取多行消息")
		parent := fs.String("parent", "", "主控任务 ID (默认读取 AIRHELM_TASK_ID)")
		requestID := fs.String("request-id", "", "幂等请求 ID")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		promptText, err := resolvePromptInput(*prompt, *promptFile)
		if err != nil {
			return err
		}
		callerID, codexThread := resolveCallerEnv(*parent)
		res, err := ipc.OrchSend(orch.SendRequest{
			CallerTaskID:  callerID,
			CodexThreadID: codexThread,
			TargetTaskID:  *to,
			Prompt:        promptText,
			RequestID:     *requestID,
		})
		if err != nil {
			return err
		}
		printOrchJSON(res)
		return nil

	case "list":
		fs := flag.NewFlagSet("orch list", flag.ContinueOnError)
		parent := fs.String("parent", "", "主控任务 ID (默认读取 AIRHELM_TASK_ID)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		callerID, codexThread := resolveCallerEnv(*parent)
		items, err := ipc.OrchList(callerID, codexThread)
		if err != nil {
			return err
		}
		if items == nil {
			items = []orch.TaskBrief{}
		}
		printOrchJSON(items)
		return nil

	case "read":
		fs := flag.NewFlagSet("orch read", flag.ContinueOnError)
		id := fs.String("id", "", "子任务 ID")
		limit := fs.Int("limit", 6, "返回最近消息条数")
		parent := fs.String("parent", "", "主控任务 ID (默认读取 AIRHELM_TASK_ID)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		callerID, codexThread := resolveCallerEnv(*parent)
		res, err := ipc.OrchRead(callerID, codexThread, *id, *limit)
		if err != nil {
			return err
		}
		printOrchJSON(res)
		return nil

	case "stop":
		fs := flag.NewFlagSet("orch stop", flag.ContinueOnError)
		id := fs.String("id", "", "子任务 ID")
		parent := fs.String("parent", "", "主控任务 ID (默认读取 AIRHELM_TASK_ID)")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		callerID, codexThread := resolveCallerEnv(*parent)
		if err := ipc.OrchStop(callerID, codexThread, *id); err != nil {
			return err
		}
		printOrchJSON(map[string]any{"ok": true, "stopped": *id})
		return nil

	default:
		printOrchUsage()
		return fmt.Errorf("未知的 orch 子命令: %s", sub)
	}
}
