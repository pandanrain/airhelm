package executor

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

// ReconcileOrphanTasks 在守护进程启动时自愈对齐脱管的孤儿活跃任务
// 处理由于守护进程重启更新或意外退出导致的任务脱管与前端状态假死问题
func (m *ExecutorManager) ReconcileOrphanTasks() {
	tasks, err := store.GetStore().ListTasks()
	if err != nil {
		return
	}

	for _, task := range tasks {
		// 跳过原生镜像任务 (Antigravity/Codex/DeepSeek/CodeBuddy)，其生命周期由原生引擎自身独立管辖，严禁脱管自愈误拦截与误修改
		if task.IsExternalMirror || model.IsNativeTaskID(task.ID) {
			continue
		}

		// 仅对齐处于 RUNNING 或 QUEUED 真正活跃执行态的脱管任务 (TESTING/PAUSED/FINISHED 等稳态绝不误触发)
		if task.Status != model.StatusRunning && task.Status != model.StatusQueued {
			continue
		}

		// 检查本地进程表中是否有活跃实例
		m.mu.Lock()
		_, isRunning := m.processes[task.ID]
		m.mu.Unlock()
		if isRunning {
			continue
		}

		now := time.Now()

		// 针对 QUEUED 状态的任务：内存执行队列随进程退出已消失，自愈转为安全的暂停态，杜绝永久处于排队中
		if task.Status == model.StatusQueued {
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.Status = model.StatusPaused
				t.CurrentStage = "⏸️ 守护进程曾重启，排队现场已转为暂停态，可随时恢复执行"
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 自愈对齐：检测到守护进程重启，排队任务已转为暂停态", now.Format("15:04:05")))
				if len(t.ChatHistory) > 0 {
					lastIdx := len(t.ChatHistory) - 1
					if t.ChatHistory[lastIdx].Role == "assistant" && (t.ChatHistory[lastIdx].Status == "running" || t.ChatHistory[lastIdx].Status == "queued" || t.ChatHistory[lastIdx].Status == "") {
						t.ChatHistory[lastIdx].EndedAt = &now
						t.ChatHistory[lastIdx].Status = "stopped"
						if t.ChatHistory[lastIdx].Content == "" {
							t.ChatHistory[lastIdx].Content = "⏸️ 守护进程重启，排队中的任务已转为暂停态。您可以点击「继续」或发送新指令恢复执行。"
						}
					}
				}
			})
			continue
		}

		worktreeDir := task.WorktreePath

		if worktreeDir == "" {
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.Status = model.StatusPaused
				t.CurrentStage = "⏸️ 守护进程曾重启，现场已安全置为暂停态，可随时恢复"
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 检测到守护进程重启，脱管任务已安全置为暂停态", now.Format("15:04:05")))
			})
			continue
		}

		if fi, err := os.Stat(worktreeDir); err != nil || !fi.IsDir() {
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.Status = model.StatusPaused
				t.CurrentStage = "⏸️ 守护进程曾重启，工作区目录不存在，已置为暂停态"
			})
			continue
		}

		baseSHA := task.BaseCommitSHA
		diff, _ := worktree.GetDiff(worktreeDir, baseSHA)

		// 检查 HEAD 是否产生新提交
		headSHA := ""
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		revCmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
		revCmd.Dir = worktreeDir
		if out, err := revCmd.Output(); err == nil {
			headSHA = strings.TrimSpace(string(out))
		}
		cancel()

		commitMsg := ""
		if headSHA != "" && headSHA != baseSHA {
			logCtx, logCancel := context.WithTimeout(context.Background(), 5*time.Second)
			logCmd := exec.CommandContext(logCtx, "git", "log", "-1", "--pretty=format:%s")
			logCmd.Dir = worktreeDir
			if out, err := logCmd.Output(); err == nil {
				commitMsg = strings.TrimSpace(string(out))
			}
			logCancel()
		}

		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.DiffSummary = diff

			// 修复最后一条还在 running 状态的 assistant 消息
			if len(t.ChatHistory) > 0 {
				lastIdx := len(t.ChatHistory) - 1
				if t.ChatHistory[lastIdx].Role == "assistant" && (t.ChatHistory[lastIdx].Status == "running" || t.ChatHistory[lastIdx].Status == "") {
					t.ChatHistory[lastIdx].EndedAt = &now
					t.ChatHistory[lastIdx].DiffSummary = diff
					if headSHA != "" && headSHA != baseSHA {
						t.ChatHistory[lastIdx].Status = "completed"
						if t.ChatHistory[lastIdx].Content == "" {
							shortSHA := headSHA
							if len(shortSHA) > 7 {
								shortSHA = shortSHA[:7]
							}
							t.ChatHistory[lastIdx].Content = fmt.Sprintf("✅ **代码排查与修复已成功提交至本地分支**\n\n- **提交记录**: `%s` (%s)\n- **变更内容**: 工作区现场已就绪\n\n您可以查阅上方代码变更，或点击「一键提测」/「提交 MR」完成验证与合并。", shortSHA, commitMsg)
						}
					} else {
						t.ChatHistory[lastIdx].Status = "stopped"
						if t.ChatHistory[lastIdx].Content == "" {
							t.ChatHistory[lastIdx].Content = "⏸️ 守护进程因重启更新平滑退出，工作区现场已完整保留。您可以随时补充指令或点击继续推进。"
						}
					}
				}
			}

			if headSHA != "" && headSHA != baseSHA {
				// 后台已完成提交
				t.Status = model.StatusTesting
				t.CurrentStage = fmt.Sprintf("✅ 代码修复已提交本地分支 (%s)，等待测试验收或提交 MR", commitMsg)
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("✅ [%s] 自愈对齐：检测到后台已成功提交代码 [%s]，已自动同步最新现场", now.Format("15:04:05"), commitMsg))
				log.Printf("🩺 [OrphanReconcile] 孤儿任务 %s 在脱管期间已完成提交 (%s)，状态已对齐为 TESTING", task.ID, commitMsg)
			} else if diff != "" {
				t.Status = model.StatusPaused
				t.CurrentStage = "⏸️ 守护进程曾重启，工作区代码改动已安全落盘保留 (可随时继续)"
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 自愈对齐：检测到守护进程重启，工作区改动现场已完整保留", now.Format("15:04:05")))
				log.Printf("🩺 [OrphanReconcile] 孤儿任务 %s 现场保留未提交 diff，状态已安全置为 PAUSED", task.ID)
			} else {
				t.Status = model.StatusPaused
				t.CurrentStage = "⏸️ 守护进程曾重启，排障现场已就绪，可随时点击继续"
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("⏸️ [%s] 自愈对齐：检测到守护进程重启，任务已恢复至暂停待续态", now.Format("15:04:05")))
				log.Printf("🩺 [OrphanReconcile] 孤儿任务 %s 无代码改动，状态已安全置为 PAUSED", task.ID)
			}
		})
	}

	// 2. 对已完成 GitLab MR 合并但尚未执行首次合并归档的任务对齐归档
	for _, task := range tasks {
		// 仅当 MR 首次合并且此前从未以此 MR 归档过时，才触发自动归档；
		// 若此前已处理过该 MR 的首次合并归档 (ArchivedMRIID == MRIID)，但用户后续追加指令恢复了会话 (IsArchived == false)，
		// 必须严格保留用户的恢复决定，严禁旧 MR 再次触发归档！
		if (task.MRMerged || task.MRStatus == "merged") && task.MRIID > 0 && task.ArchivedMRIID != task.MRIID && !task.IsArchived {
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.IsArchived = true
				t.ArchivedMRIID = t.MRIID
				t.LogSummary = append(t.LogSummary, fmt.Sprintf("📦 [%s] 自愈对齐：检测到关联 MR !%d 已合入主干，会话已自动完成首次归档", time.Now().Format("15:04:05"), t.MRIID))
				log.Printf("📦 [OrphanReconcile] 任务 %s (MR !%d) 已合并，完成首次合并归档", task.ID, task.MRIID)
			})
		}
	}
}
