package ingress

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

type IngressManager struct {
	cfg *config.AgentConfig
}

func NewIngressManager(cfg *config.AgentConfig) *IngressManager {
	return &IngressManager{
		cfg: cfg,
	}
}

// CreateCustomTask 根据自然语言问题描述直接创建自定义排障任务并拉起 AI 排查 (纯中转，不做业务猜词，附件提前就绪)
func (m *IngressManager) CreateCustomTask(description, repoName, engine string, interactive bool, customID string, attachments ...any) (*model.Task, error) {
	desc := strings.TrimSpace(description)
	if desc == "" {
		return nil, fmt.Errorf("问题描述不能为空")
	}

	// 生成高强唯一自定义任务编号 (例如 TASK-1117-141500-a1b2c3d4)
	taskID := model.GenerateTaskID()
	if strings.TrimSpace(customID) != "" {
		taskID = strings.TrimSpace(customID)
	}

	var repoPath, baseBranch, branchName string

	// 1. 明确仓库配置：
	// 若未指定仓库，优先看输入是否包含明确仓库关键词；若指定或匹配到仓库，初始化分支信息
	if repoName == "" || repoName == "未指定仓库" || repoName == "none" {
		matchedRepo := ""
		for kw, r := range m.cfg.KeywordRepoMap {
			if strings.Contains(desc, kw) {
				matchedRepo = r
				break
			}
		}
		if matchedRepo != "" {
			repoName = matchedRepo
		} else {
			repoName = ""
		}
	}

	// 2. 解析附件材料实体与扩展参数 (model, env, effort, repo_path, orch 元数据)
	var taskAttachments []model.TaskAttachment
	var customModel, customEnv, customEffort, customRepoPath, customTitle, customApprovalMode string
	var parentTaskID, orchLabel, senderEngine string
	var orchDepth, orchMaxRounds int
	var orchAutoReturn bool
	var roomID, roomAgentID, roomReplyMsgID, roomMentionName string
	if len(attachments) > 0 && attachments[0] != nil {
		taskAttachments = worktree.ParseTaskAttachments(attachments[0])
	}
	if len(attachments) > 1 {
		for _, ex := range attachments[1:] {
			if m, ok := ex.(map[string]any); ok {
				if v, ok2 := m["model"].(string); ok2 && v != "" {
					customModel = v
				}
				if v, ok2 := m["env"].(string); ok2 && v != "" {
					customEnv = v
				}
				if v, ok2 := m["approval_mode"].(string); ok2 && v != "" {
					customApprovalMode = executor.NormalizeApprovalMode(v)
				}
				if v, ok2 := m["effort"].(string); ok2 && v != "" {
					customEffort = v
				}
				if v, ok2 := m["repo_path"].(string); ok2 && v != "" {
					customRepoPath = v
				}
				if v, ok2 := m["title"].(string); ok2 && strings.TrimSpace(v) != "" {
					customTitle = strings.TrimSpace(v)
				}
				if v, ok2 := m["parent_task_id"].(string); ok2 && v != "" {
					parentTaskID = v
				}
				if v, ok2 := m["orch_label"].(string); ok2 && v != "" {
					orchLabel = v
				}
				if v, ok2 := m["sender_engine"].(string); ok2 && v != "" {
					senderEngine = v
				}
				if v, ok2 := m["orch_depth"].(int); ok2 && v > 0 {
					orchDepth = v
				}
				if v, ok2 := m["orch_max_rounds"].(int); ok2 && v > 0 {
					orchMaxRounds = v
				}
				if v, ok2 := m["orch_auto_return"].(bool); ok2 {
					orchAutoReturn = v
				}
				if v, ok2 := m["room_id"].(string); ok2 && v != "" {
					roomID = v
				}
				if v, ok2 := m["room_agent_id"].(string); ok2 && v != "" {
					roomAgentID = v
				}
				if v, ok2 := m["room_reply_message_id"].(string); ok2 && v != "" {
					roomReplyMsgID = v
				}
				if v, ok2 := m["room_mention_name"].(string); ok2 && v != "" {
					roomMentionName = v
				}
			}
		}
	}

	if repoName != "" {
		repoCfg, err := m.resolveCustomTaskRepo(repoName, customRepoPath, parentTaskID)
		if err != nil {
			return nil, err
		}
		repoPath = repoCfg.Path
		baseBranch = repoCfg.BaseBranch
		branchName = fmt.Sprintf("task/%s", strings.ToLower(taskID))
	} else if customRepoPath != "" {
		cleanCustomPath := filepath.Clean(strings.TrimSpace(customRepoPath))
		if filepath.IsAbs(cleanCustomPath) && !model.IsProtectedUserPath(cleanCustomPath) && m.isAllowedCustomRepoPath(cleanCustomPath, parentTaskID) {
			if fi, statErr := os.Stat(cleanCustomPath); statErr == nil && fi.IsDir() {
				repoPath = cleanCustomPath
				repoName = filepath.Base(cleanCustomPath)
				baseBranch = worktree.ResolveRepoBaseBranch(repoName, cleanCustomPath, "")
				branchName = fmt.Sprintf("task/%s", strings.ToLower(taskID))
			}
		}
	}

	if engine == "" {
		engine = m.cfg.DefaultEngine
	}
	if engine == "" {
		engine = "gemini"
	}

	// 检查存储中是否已有同名任务，杜绝覆盖
	if existing, _ := store.GetStore().GetTask(taskID); existing != nil {
		return nil, fmt.Errorf("任务 ID %s 已存在，已拒绝创建避免覆盖历史任务", taskID)
	}

	// 提取标题 (优先显式定制标题，其次智能识别非模板实质内容)
	title := customTitle
	if title == "" {
		title = model.ExtractSmartTitle(desc)
	}

	logs := []string{
		fmt.Sprintf("📋 会话已发起: %s", title),
		fmt.Sprintf("🧠 引擎驱动就绪: %s", engine),
	}

	initialMsg := model.ChatMessage{
		Role:        "user",
		Content:     desc,
		CreatedAt:   time.Now(),
		Attachments: taskAttachments,
	}
	orchRound := 0
	if parentTaskID != "" {
		orchRound = 1
		initialMsg.MessageKind = "orch_directive"
		initialMsg.SenderTaskID = parentTaskID
		initialMsg.SenderEngine = senderEngine
		initialMsg.SenderLabel = "主控指令"
	}

	task := &model.Task{
		ID:                 taskID,
		SourceType:         "custom",
		SourceID:           taskID,
		Title:              title,
		Severity:           "一般",
		Priority:           "P2",
		Status:             model.StatusRunning,
		Engine:             engine,
		Model:              customModel,
		ReasoningEffort:    customEffort,
		Env:                customEnv,
		ApprovalMode:       customApprovalMode,
		RepoName:           repoName,
		RepoPath:           repoPath,
		BaseBranch:         baseBranch,
		BranchName:         branchName,
		WorktreePath:       "",
		CurrentVersion:     1,
		RawContent:         desc,
		CurrentPrompt:      desc,
		Attachments:        taskAttachments,
		ChatHistory:        []model.ChatMessage{initialMsg},
		CurrentStage:       fmt.Sprintf("🚀 会话已发起，正在拉起模型 %s 进行分析...", engine),
		LogSummary:         logs,
		CreatedAt:          time.Now(),
		UpdatedAt:          time.Now(),
		LastUsedAt:         time.Now(),
		ParentTaskID:       parentTaskID,
		OrchDepth:          orchDepth,
		OrchLabel:          orchLabel,
		OrchAutoReturn:     orchAutoReturn,
		OrchRound:          orchRound,
		OrchMaxRounds:      orchMaxRounds,
		RoomID:             roomID,
		RoomAgentID:        roomAgentID,
		RoomReplyMessageID: roomReplyMsgID,
		RoomMentionName:    roomMentionName,
	}

	// 3. 持久化存储
	if err := store.GetStore().SaveTask(task); err != nil {
		return nil, fmt.Errorf("保存任务状态失败: %v", err)
	}

	// 4. 启动/调度模型执行 (内部先拿执行槽，拿到槽后再检查磁盘配额并创建 Worktree；槽满则排队)
	if err := executor.GetManager().StartExecution(task, interactive); err != nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusFailed
			t.ErrorMessage = err.Error()
		})
		return task, fmt.Errorf("启动模型执行失败: %v", err)
	}

	if updated, _ := store.GetStore().GetTask(task.ID); updated != nil {
		return updated, nil
	}
	return task, nil
}

func (m *IngressManager) resolveCustomTaskRepo(repoName, customRepoPath, parentTaskID string) (*config.RepoConfig, error) {
	if repoCfg, err := m.cfg.GetOrDiscoverRepo(repoName); err == nil {
		return repoCfg, nil
	} else {
		cleanCustomPath := filepath.Clean(strings.TrimSpace(customRepoPath))
		if cleanCustomPath != "" && filepath.IsAbs(cleanCustomPath) && !model.IsProtectedUserPath(cleanCustomPath) && m.isAllowedCustomRepoPath(cleanCustomPath, parentTaskID) {
			if fi, statErr := os.Stat(cleanCustomPath); statErr == nil && fi.IsDir() {
				return &config.RepoConfig{
					Path:       cleanCustomPath,
					BaseBranch: worktree.ResolveRepoBaseBranch(repoName, cleanCustomPath, ""),
				}, nil
			}
		}
		return nil, err
	}
}

// CorrectAndResumeTask 对任务追加纠正指令，必要时关联代码仓库，并拉起/重启模型执行 (支持指定或重设驱动引擎及附件)
func (m *IngressManager) CorrectAndResumeTask(taskID string, prompt string, repoName string, extra ...any) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}

	// 1. 若当前活跃运行，先平滑暂停底层模型进程
	if executor.GetManager().IsRunning(task.ID) {
		_ = executor.GetManager().PauseExecution(task.ID)
		task, _ = store.GetStore().GetTask(taskID)
	}

	// 2. 检查待指派任务是否提供了目标仓库；支持未选仓库会话在后续对话中按需延迟绑定
	if task.Status == model.StatusUnassigned && repoName == "" {
		return task, fmt.Errorf("任务尚未关联代码仓库，请指定 --repo=<仓库名>")
	}

	if repoName != "" && (task.RepoName == "" || task.RepoName != repoName || task.WorktreePath == "" || task.RepoPath == "") {
		repoCfg, ok := m.cfg.Repos[repoName]
		if !ok || repoCfg.Path == "" {
			if resolvedCfg, rErr := m.resolveCustomTaskRepo(repoName, "", ""); rErr == nil && resolvedCfg != nil {
				repoCfg = *resolvedCfg
				ok = true
			}
		}
		if !ok {
			return task, fmt.Errorf("未在 ~/.airhelm/config.yaml 中找到仓库 %s 的配置", repoName)
		}

		isRepoSwitch := task.RepoName != "" && task.RepoName != repoName
		branchName := fmt.Sprintf("task/%s", strings.ToLower(task.ID))
		workspacePath := repoCfg.Path

		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			if isRepoSwitch {
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("🔄 目标仓库纠正: %s -> %s (工作区: %s)", t.RepoName, repoName, workspacePath))
				t.DiffSummary = ""
				t.MRURL = ""
				t.MRIID = 0
			} else {
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("📁 会话关联代码仓库: %s (主目录已就绪)", repoName))
			}
			t.RepoName = repoName
			t.RepoPath = repoCfg.Path
			t.BaseBranch = repoCfg.BaseBranch
			t.BranchName = branchName
			t.WorktreePath = workspacePath
		})

		// 生成新工作区初始任务材料
		taskMdPath := filepath.Join(workspacePath, ".agent_task.md")
		if _, statErr := os.Stat(taskMdPath); os.IsNotExist(statErr) {
			content := task.RawContent
			if content == "" {
				content = strings.Join(task.LogSummary, "\n")
			}
			if isRepoSwitch {
				content = fmt.Sprintf("【仓库纠偏说明】该任务此前关联于 %s，现经人工纠正重新分配至本代码仓库 (%s)。\n\n%s", task.RepoName, repoName, content)
			}
			mdContent := fmt.Sprintf("# 任务: %s\n\n## 需求与问题说明\n%s\n", task.Title, content)
			_ = os.WriteFile(taskMdPath, []byte(mdContent), 0644)
			worktree.ExcludeAgentMaterials(workspacePath)
		}

		// 刷新 task
		task, _ = store.GetStore().GetTask(taskID)
	}

	// 2.2 确保工作区物理路径直接对齐主目录
	if task.RepoName != "" && (task.WorktreePath == "" || task.RepoPath == "") {
		if repoCfg, ok := m.cfg.Repos[task.RepoName]; ok && repoCfg.Path != "" {
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.WorktreePath = repoCfg.Path
				t.RepoPath = repoCfg.Path
				t.LastUsedAt = time.Now()
			})
			task, _ = store.GetStore().GetTask(taskID)
		}
	}

	// 3. 向工作区 .agent_task.md 追加纠正指引
	nextVersion := task.CurrentVersion + 1
	if prompt != "" && task.WorktreePath != "" {
		_ = context.AppendCorrectionToTaskPromptFile(task.WorktreePath, prompt, nextVersion)
		worktree.ExcludeAgentMaterials(task.WorktreePath)
	}

	// 4. 更新任务状态与可选引擎、模型及附件
	var rawAttachments any
	var targetEngine string
	var targetModel string
	var targetEffort string
	var hasEffort bool
	var targetApprovalMode string
	var messageKind, senderTaskID, senderEngine, senderLabel string
	var roomID, roomAgentID, roomReplyMsgID, roomMentionName string
	for _, ex := range extra {
		if ex == nil {
			continue
		}
		if m, ok := ex.(map[string]any); ok {
			if e, ok := m["engine"].(string); ok && e != "" {
				targetEngine = e
			}
			if mdl, ok := m["model"].(string); ok && mdl != "" {
				targetModel = mdl
			}
			if eff, ok := m["effort"].(string); ok {
				targetEffort = strings.ToLower(strings.TrimSpace(eff))
				hasEffort = true
			}
			if am, ok := m["approval_mode"].(string); ok && am != "" {
				targetApprovalMode = executor.NormalizeApprovalMode(am)
			}
			if atts, ok := m["attachments"]; ok && atts != nil {
				rawAttachments = atts
			}
			if v, ok := m["message_kind"].(string); ok && v != "" {
				messageKind = v
			}
			if v, ok := m["sender_task_id"].(string); ok && v != "" {
				senderTaskID = v
			}
			if v, ok := m["sender_engine"].(string); ok && v != "" {
				senderEngine = v
			}
			if v, ok := m["sender_label"].(string); ok && v != "" {
				senderLabel = v
			}
			if v, ok := m["room_id"].(string); ok && v != "" {
				roomID = v
			}
			if v, ok := m["room_agent_id"].(string); ok && v != "" {
				roomAgentID = v
			}
			if v, ok := m["room_reply_message_id"].(string); ok && v != "" {
				roomReplyMsgID = v
			}
			if v, ok := m["room_mention_name"].(string); ok && v != "" {
				roomMentionName = v
			}
		} else if s, ok := ex.(string); ok && s != "" {
			if targetEngine == "" {
				targetEngine = s
			} else if targetModel == "" {
				targetModel = s
			}
		} else {
			rawAttachments = ex
		}
	}
	taskAttachments := worktree.ParseTaskAttachments(rawAttachments)

	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.CurrentVersion = nextVersion
		t.Status = model.StatusRunning
		if t.IsArchived {
			t.IsArchived = false
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("📦 [%s] 收到新交互指引，会话已自动移出归档并恢复至活跃列表", time.Now().Format("15:04:05")))
		}
		t.ActionPending = ""
		t.ErrorMessage = ""
		t.CurrentPrompt = prompt
		if len(taskAttachments) > 0 {
			t.Attachments = append(t.Attachments, taskAttachments...)
		}
		if targetEngine != "" {
			t.Engine = targetEngine
		} else if t.Engine == "" || t.Engine == "gemini" {
			// 若当前引擎为空或已废弃的个人版 gemini，自动升级为当前配置的默认可用引擎
			if m.cfg.DefaultEngine != "" {
				t.Engine = m.cfg.DefaultEngine
			}
		}
		if targetModel != "" {
			t.Model = targetModel
		}
		if hasEffort {
			t.ReasoningEffort = targetEffort
		}
		if targetApprovalMode != "" {
			t.ApprovalMode = targetApprovalMode
		}
		if roomID != "" {
			t.RoomID = roomID
		}
		if roomAgentID != "" {
			t.RoomAgentID = roomAgentID
		}
		if roomReplyMsgID != "" {
			t.RoomReplyMessageID = roomReplyMsgID
		}
		if roomMentionName != "" {
			t.RoomMentionName = roomMentionName
		}
		if messageKind == "orch_report" {
			fromName := senderEngine
			if senderLabel != "" && !strings.EqualFold(senderLabel, senderEngine) {
				fromName = senderEngine + "/" + senderLabel
			}
			if fromName == "" {
				fromName = "子 Agent"
			}
			t.CurrentStage = fmt.Sprintf("🤝 已收到来自 %s 的协作回报，正在继续推进 (引擎: %s)", fromName, t.Engine)
		} else {
			t.CurrentStage = fmt.Sprintf("💡 已接收人工纠正指引 (v%d)，正在按新要求执行推进 (引擎: %s)", t.CurrentVersion, t.Engine)
		}
		if prompt != "" {
			t.ChatHistory = append(t.ChatHistory, model.ChatMessage{
				Role:         "user",
				Content:      prompt,
				CreatedAt:    time.Now(),
				Attachments:  taskAttachments,
				MessageKind:  messageKind,
				SenderTaskID: senderTaskID,
				SenderEngine: senderEngine,
				SenderLabel:  senderLabel,
			})
			if messageKind == "orch_report" {
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("🤝 收到协作回报 (%s): %s", senderTaskID, model.ExtractSmartTitle(prompt)))
			} else {
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("💡 人工纠正 (v%d): %s", t.CurrentVersion, prompt))
			}
		}
	})

	updatedTask, _ := store.GetStore().GetTask(task.ID)

	// 5. 重新启动模型执行
	if err := executor.GetManager().StartExecution(updatedTask, false); err != nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusFailed
			t.ErrorMessage = err.Error()
			t.CurrentStage = "❌ 纠正后启动模型引擎失败: " + err.Error()
		})
		return updatedTask, err
	}

	return updatedTask, nil
}

// ApproveAndResumeTask approves a pending Approval Gate request (either a live runtime tool
// callback or a pre-turn gate) and resumes execution.
func (m *IngressManager) ApproveAndResumeTask(taskID, approvalID string, readOnly bool, rememberRule ...*model.ApprovalRule) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}
	if !readOnly && len(rememberRule) > 0 && rememberRule[0] != nil {
		rule := *rememberRule[0]
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			for _, existing := range t.ApprovalRules {
				if existing.Kind == rule.Kind && existing.Pattern == rule.Pattern {
					return
				}
			}
			t.ApprovalRules = append(t.ApprovalRules, rule)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛡️ [%s] 已记住本会话审批规则: %s", time.Now().Format("15:04:05"), rule.Label))
		})
	}
	if executor.GetManager().HasPendingToolApproval(task.ID) {
		decision := executor.DecisionAllow
		if readOnly {
			decision = executor.DecisionDenyReadOnly
		}
		if handled, rErr := executor.GetManager().ResolveToolApproval(task.ID, approvalID, decision); handled {
			if rErr != nil {
				return task, rErr
			}
			updated, _ := store.GetStore().GetTask(task.ID)
			return updated, nil
		}
	}
	if task.PendingApproval != nil && approvalID != "" && task.PendingApproval.ID != approvalID {
		return task, fmt.Errorf("审批请求已过期，请刷新后确认最新操作")
	}
	if executor.GetManager().IsRunning(task.ID) {
		return task, fmt.Errorf("任务 %s 当前已在执行中", task.ID)
	}

	var updated *model.Task
	err = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.PendingApproval = nil
		t.ActionPending = ""
		if readOnly {
			t.ApprovalMode = executor.ApprovalModeReadOnly
			t.Status = model.StatusRunning
			t.CurrentStage = "🔍 已批准以只读分析模式运行..."
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("🔍 [%s] 人工选择只读分析模式执行", time.Now().Format("15:04:05")))
		} else {
			ver := t.CurrentVersion
			if ver <= 0 {
				ver = 1
			}
			t.ApprovedVersion = ver
			t.Status = model.StatusRunning
			t.CurrentStage = "✅ 人工审批通过，正在启动执行..."
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("✅ [%s] 审批通过 (v%d)，开始执行", time.Now().Format("15:04:05"), ver))
		}
		updated = t
	})
	if err != nil {
		return nil, err
	}
	if updated == nil {
		updated, _ = store.GetStore().GetTask(task.ID)
	}
	if err := executor.GetManager().StartExecution(updated, false); err != nil {
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.Status = model.StatusFailed
			t.ErrorMessage = err.Error()
			t.CurrentStage = "❌ 审批通过后启动执行失败: " + err.Error()
		})
		return updated, err
	}
	return updated, nil
}

// ClearApprovalRules removes a specific rule (when ruleID != "") or all remembered approval rules for a task.
func (m *IngressManager) ClearApprovalRules(taskID, ruleID string) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}
	var updated *model.Task
	err = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		if strings.TrimSpace(ruleID) == "" {
			t.ApprovalRules = nil
			t.CurrentStage = "🛡️ 已清空本会话审批记忆规则"
		} else {
			var kept []model.ApprovalRule
			for _, r := range t.ApprovalRules {
				if r.ID != ruleID {
					kept = append(kept, r)
				}
			}
			t.ApprovalRules = kept
			t.CurrentStage = "🛡️ 已移除指定审批记忆规则"
		}
		updated = t
	})
	return updated, err
}

// RejectApprovalGate rejects a pending Approval Gate request (runtime tool callback or pre-turn gate).
func (m *IngressManager) RejectApprovalGate(taskID, approvalID string) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}
	if executor.GetManager().HasPendingToolApproval(task.ID) {
		if handled, rErr := executor.GetManager().ResolveToolApproval(task.ID, approvalID, executor.DecisionDeny); handled {
			if rErr != nil {
				return task, rErr
			}
			updated, _ := store.GetStore().GetTask(task.ID)
			return updated, nil
		}
	}
	if task.PendingApproval != nil && approvalID != "" && task.PendingApproval.ID != approvalID {
		return task, fmt.Errorf("审批请求已过期，请刷新后确认最新操作")
	}

	var updated *model.Task
	err = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.PendingApproval = nil
		t.ActionPending = ""
		t.Status = model.StatusPaused
		t.CurrentStage = "🛑 已拒绝写入操作，任务已暂停"
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("🛑 [%s] 人工拒绝执行写入操作", time.Now().Format("15:04:05")))
		updated = t
	})
	return updated, err
}

// EnqueuePrompt 将新指令推入任务待办队列 (队列优先 · 绝不打断当前正在运行的进程)
func (m *IngressManager) EnqueuePrompt(taskID string, item model.QueuedPromptItem) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}
	if item.ID == "" {
		item.ID = fmt.Sprintf("q-%d", time.Now().UnixNano())
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}

	var updated *model.Task
	err = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		for _, q := range t.QueuedPrompts {
			if (item.ID != "" && q.ID == item.ID) || (strings.TrimSpace(item.Prompt) != "" && strings.TrimSpace(q.Prompt) == strings.TrimSpace(item.Prompt)) {
				updated = t
				return
			}
		}
		t.QueuedPrompts = append(t.QueuedPrompts, item)
		t.CurrentStage = fmt.Sprintf("⏳ 指令已入队 (待办 %d 条)，将在本轮结束后自动推进", len(t.QueuedPrompts))
		updated = t
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// CancelQueuedPrompt 撤回已排队的指定指令
func (m *IngressManager) CancelQueuedPrompt(taskID string, promptID string) (*model.Task, error) {
	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return nil, fmt.Errorf("任务 %s 不存在", taskID)
	}

	var updated *model.Task
	err = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		var remaining []model.QueuedPromptItem
		for _, q := range t.QueuedPrompts {
			if q.ID != promptID {
				remaining = append(remaining, q)
			}
		}
		t.QueuedPrompts = remaining
		if len(t.QueuedPrompts) == 0 && t.Status == model.StatusRunning {
			t.CurrentStage = "⚡ 正在排查推进中..."
		}
		updated = t
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (m *IngressManager) isAllowedCustomRepoPath(cleanPath, parentTaskID string) bool {
	if cleanPath == "" || cleanPath == "/" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		resolved = cleanPath
	}
	if resolved == "/" || resolved == "/etc" || strings.HasPrefix(resolved, "/etc/") || resolved == "/root" || strings.HasPrefix(resolved, "/root/") {
		return false
	}
	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		if resolvedHome, rErr := filepath.EvalSymlinks(home); rErr == nil {
			home = resolvedHome
		}
		for _, blocked := range []string{".ssh", ".aws", ".gnupg", ".airhelm", ".kube"} {
			bPath := filepath.Join(home, blocked)
			if resolved == bPath || strings.HasPrefix(resolved, bPath+string(filepath.Separator)) {
				return false
			}
		}
	}
	// Allow orch child tasks inheriting their existing local parent task's RepoPath (e.g. native sessions outside workspace_root).
	if parentTaskID != "" {
		if parent, pErr := store.GetStore().GetTask(parentTaskID); pErr == nil && parent != nil && parent.RepoPath != "" {
			pp := filepath.Clean(parent.RepoPath)
			if rpp, rErr := filepath.EvalSymlinks(pp); rErr == nil {
				pp = rpp
			}
			if resolved == pp {
				return true
			}
		}
	}
	if m == nil || m.cfg == nil {
		return false
	}
	for _, repo := range m.cfg.Repos {
		if repo.Path == "" {
			continue
		}
		rp := filepath.Clean(repo.Path)
		if rrp, rErr := filepath.EvalSymlinks(rp); rErr == nil {
			rp = rrp
		}
		if resolved == rp || strings.HasPrefix(resolved, rp+string(filepath.Separator)) {
			return true
		}
	}
	if root := strings.TrimSpace(m.cfg.WorkspaceRoot); root != "" {
		absRoot, err := filepath.Abs(root)
		if err == nil {
			if rRoot, rErr := filepath.EvalSymlinks(absRoot); rErr == nil {
				absRoot = rRoot
			}
			rel, relErr := filepath.Rel(absRoot, resolved)
			if relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				return true
			}
		}
	}
	return false
}
