package brokerclient

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/local/claudeclient"
	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/discovery"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/orch"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
)

const nativePageSize = 12

type codexHistory struct {
	older      []codexclient.NativeTurn
	latest     []codexclient.NativeTurn
	paged      bool
	cursor     string
	subscribed bool
}

type nativeAssetKey struct {
	taskID, path string
	modified     time.Time
}

type nativeAsset struct {
	attachment model.TaskAttachment
	retryAfter time.Time
}

type cachedNativeDiff struct {
	diff      string
	fetchedAt time.Time
}

func (c *BrokerClient) syncNativeAssets(task *model.Task) {
	serverURL, token := c.cfg.RemoteControl.ServerURL, c.GetToken()
	if serverURL == "" || token == "" {
		return
	}
	syncAttachments := func(attachments []model.TaskAttachment) []model.TaskAttachment {
		if len(attachments) == 0 {
			return attachments
		}
		out := append([]model.TaskAttachment(nil), attachments...)
		for i, att := range out {
			path := strings.TrimPrefix(att.Path, "file://")
			if !filepath.IsAbs(path) || att.Key != "" || model.IsProtectedUserPath(path) {
				continue
			}
			c.nativeMu.Lock()
			previouslyFailed := c.failedNativeAssetPaths[path]
			c.nativeMu.Unlock()
			if previouslyFailed {
				continue
			}
			fi, err := os.Stat(path)
			if err != nil || !fi.Mode().IsRegular() {
				c.nativeMu.Lock()
				if c.failedNativeAssetPaths == nil {
					c.failedNativeAssetPaths = make(map[string]bool)
				}
				c.failedNativeAssetPaths[path] = true
				c.nativeMu.Unlock()
				continue
			}
			key := nativeAssetKey{taskID: task.ID, path: path, modified: fi.ModTime()}
			c.nativeMu.Lock()
			cached, exists := c.nativeAssets[key]
			if cached.attachment.Key != "" {
				out[i] = cached.attachment
				c.nativeMu.Unlock()
				continue
			}
			if exists && (cached.retryAfter.IsZero() || time.Now().Before(cached.retryAfter)) {
				c.nativeMu.Unlock()
				continue
			}
			if c.nativeAssets == nil {
				c.nativeAssets = make(map[nativeAssetKey]nativeAsset)
			}
			c.nativeAssets[key] = nativeAsset{}
			c.nativeMu.Unlock()
			safego.Go(func() {
				discovery.SyncLocalAttachmentToCloud(serverURL, c.deviceID, token, key.taskID, &att)
				c.nativeMu.Lock()
				c.nativeAssets[key] = nativeAsset{attachment: att, retryAfter: time.Now().Add(30 * time.Second)}
				c.nativeMu.Unlock()
				if att.Key != "" {
					c.TriggerFastSync()
				}
			})
		}
		return out
	}
	task.ChatHistory = append([]model.ChatMessage(nil), task.ChatHistory...)
	for i := range task.ChatHistory {
		task.ChatHistory[i].Attachments = syncAttachments(task.ChatHistory[i].Attachments)
	}
	for i := range task.QueuedPrompts {
		task.QueuedPrompts[i].Attachments = syncAttachments(task.QueuedPrompts[i].Attachments)
	}
}

func (c *BrokerClient) interruptNativeTask(task *model.Task) {
	if task == nil || task.NativeSessionID == "" {
		return
	}
	sid := task.NativeSessionID
	eng := model.ResolveEngine(task.ID, task.Engine)
	host, jobs := c.nativeClients()
	safego.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		switch eng {
		case "antigravity":
			if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
				_ = hub.CancelCascade(ctx, sid)
			}
		case "codex":
			if host != nil {
				_ = host.Interrupt(ctx, sid, "")
			}
		case "codebuddy":
			if jobs != nil {
				if job, err := codeBuddyJob(c.nativeJobs(ctx, jobs), sid); err == nil && job.ID != "" && job.Alive {
					_ = jobs.Stop(ctx, job.ID)
				}
			}
		}
	})
}

func (c *BrokerClient) deleteNativeSession(taskID, engine, sid, cwd string) {
	if sid == "" {
		return
	}
	eng := model.ResolveEngine(taskID, engine)
	safego.Go(func() {
		switch eng {
		case "codex":
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = codexclient.DeleteThreadSafe(ctx, sid)
		case "codebuddy":
			_ = codebuddyclient.DeleteSession(sid)
		case "deepseek":
			_ = deepseekclient.DeleteSession(sid, cwd)
		case "antigravity":
			if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = hub.DeleteCascadeTrajectory(ctx, sid)
			}
		}
	})
}

func (c *BrokerClient) syncNativeTaskTitle(task *model.Task, cleanTitle string) {
	if task == nil || task.NativeSessionID == "" || strings.TrimSpace(cleanTitle) == "" {
		return
	}
	targetWorkspace := task.WorktreePath
	if targetWorkspace == "" {
		targetWorkspace = task.RepoPath
	}
	eng := model.ResolveEngine(task.ID, task.Engine)
	_ = discovery.RegisterNativeSession(eng, task.NativeSessionID, cleanTitle, targetWorkspace, time.Now())
}

func (c *BrokerClient) nativeClients() (*codexclient.Client, *codebuddyclient.JobsClient) {
	c.nativeMu.Lock()
	defer c.nativeMu.Unlock()
	return c.sharedCodex, c.codeBuddyJobs
}

func (c *BrokerClient) startNativeHosts(stop <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	safego.Go(func() {
		<-stop
		cancel()
	})
	cfg := c.cfg.RemoteControl

	// 1. Codex 共享宿主 (支持配置指定与自动探查，指数退避重连)
	safego.Go(func() {
		backoff := 3 * time.Second
		for ctx.Err() == nil {
			sock := cfg.CodexSocket
			if sock == "" {
				sock = codexclient.DetectSharedSocket()
			}
			if sock != "" {
				host, err := codexclient.OpenShared(sock)
				if err == nil {
					backoff = 3 * time.Second
					c.nativeMu.Lock()
					c.sharedCodex = host
					c.codexHistory = make(map[string]*codexHistory)
					c.nativeMu.Unlock()
					c.TriggerFastSync()
					c.watchCodex(ctx, host)
					c.nativeMu.Lock()
					c.sharedCodex = nil
					c.codexHistory = nil
					c.nativeMu.Unlock()
					_ = host.Close()
					c.TriggerFastSync()
				}
			}
			if !waitNativeReconnect(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff = min(backoff*2, 30*time.Second)
			}
		}
	})

	// 2. CodeBuddy HTTP Jobs 宿主 (支持配置指定与自动探查，指数退避重连)
	safego.Go(func() {
		backoff := 3 * time.Second
		for ctx.Err() == nil {
			apiURL, tokenFile := cfg.CodeBuddyAPI, cfg.CodeBuddyTokenFile
			if apiURL == "" {
				apiURL, tokenFile = codebuddyclient.DetectJobsEndpoint()
			}
			if apiURL != "" {
				client, err := codebuddyclient.NewJobsClient(apiURL, tokenFile)
				if err == nil {
					backoff = 3 * time.Second
					c.nativeMu.Lock()
					c.codeBuddyJobs = client
					c.nativeMu.Unlock()
					c.TriggerFastSync()
					_ = client.Watch(ctx, func() {
						c.nativeMu.Lock()
						c.jobsFetchedAt = time.Time{}
						c.nativeMu.Unlock()
						c.TriggerFastSync()
					})
					c.nativeMu.Lock()
					c.codeBuddyJobs = nil
					c.nativeMu.Unlock()
					c.TriggerFastSync()
				}
			}
			if !waitNativeReconnect(ctx, backoff) {
				return
			}
			if backoff < 30*time.Second {
				backoff = min(backoff*2, 30*time.Second)
			}
		}
	})
}

func (c *BrokerClient) watchCodex(ctx context.Context, host *codexclient.Client) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-host.Done():
			return
		case <-host.Changes():
			c.TriggerFastSync()
		}
	}
}

func waitNativeReconnect(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		delay = 3 * time.Second
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (c *BrokerClient) nativeJobs(ctx context.Context, api *codebuddyclient.JobsClient) []codebuddyclient.Job {
	c.nativeMu.Lock()
	fresh := time.Since(c.jobsFetchedAt) < 2*time.Second
	cached := c.jobs
	inFlight := c.jobsFetching
	if fresh || inFlight {
		c.nativeMu.Unlock()
		return cached
	}
	c.jobsFetching = true
	c.nativeMu.Unlock()

	jobs, err := api.List(ctx)

	c.nativeMu.Lock()
	c.jobsFetching = false
	if err == nil {
		c.jobs = jobs
		c.jobsFetchedAt = time.Now()
		cached = jobs
	} else if c.jobsFetchedAt.IsZero() {
		c.jobsFetchedAt = time.Now()
	}
	c.nativeMu.Unlock()
	return cached
}

func codeBuddyJob(jobs []codebuddyclient.Job, id string) (codebuddyclient.Job, error) {
	var match codebuddyclient.Job
	for _, job := range jobs {
		if job.SessionID != id || job.ID == "" {
			continue
		}
		if match.ID == "" {
			match = job
			continue
		}
		// 若存在同会话的多个后台任务，优先选择活跃 (Alive) 的任务
		if job.Alive && !match.Alive {
			match = job
			continue
		}
		if !job.Alive && match.Alive {
			continue
		}
		// 活跃状态相同时，选择更新或启动时间更新的任务
		if job.StartedAt > match.StartedAt || job.UpdatedAt > match.UpdatedAt {
			match = job
		}
	}
	return match, nil
}

func codeBuddyExecutionID(job codebuddyclient.Job) string {
	return fmt.Sprintf("%s:%d", job.ID, job.StartedAt)
}

func setNativeCapabilities(task *model.Task, caps model.NativeCapabilities) {
	task.NativeCapabilities = &caps
	task.NativeControlReason = caps.Reason
}

func (c *BrokerClient) refreshNativeProjection(task *model.Task, subscribed bool) {
	task.NativeControl = "readonly"
	task.QueuedPrompts = nil
	setNativeCapabilities(task, model.NativeCapabilities{Reason: "原生宿主尚未确认会话可操作"})
	if c == nil || c.cfg == nil {
		task.NativeControlReason = "Gov daemon 尚未完成原生宿主初始化"
		task.NativeCapabilities.Reason = task.NativeControlReason
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	host, jobs := c.nativeClients()
	switch model.NormalizeEngine(task.Engine) {
	case "codex":
		if host == nil {
			setNativeCapabilities(task, model.NativeCapabilities{Reason: "Codex 共享宿主未连接，请启动桌面端 App Server"})
			break
		}
		task.NativeControl = "codex"
		setNativeCapabilities(task, model.NativeCapabilities{
			Send: true, Queue: true, HostConnected: true,
			Reason: "已连接 Codex 宿主，发送时会自动加载会话",
		})
		if subscribed {
			c.refreshCodexProjection(ctx, host, task)
		}
	case "codebuddy":
		if jobs != nil {
			job, err := codeBuddyJob(c.nativeJobs(ctx, jobs), task.NativeSessionID)
			if err == nil && job.ID != "" {
				if job.ForegroundHeld {
					setNativeCapabilities(task, model.NativeCapabilities{
						HostConnected: true, SessionLoaded: true,
						Reason: "CodeBuddy 会话由前台持有，请在原生端或 Remote Control 操作",
					})
				} else {
					task.NativeControl = "codebuddy"
					caps := model.NativeCapabilities{
						Send: true, Queue: true, HostConnected: true, SessionLoaded: true,
						Reason: "已连接 CodeBuddy 后台任务",
					}
					switch job.Status {
					case "busy":
						task.Status = model.StatusRunning
						caps.Stop = true
						caps.Reason = "CodeBuddy 正在运行，后续消息将进入待办队列"
					case "waiting":
						// waiting 表示本轮已结束、等待下一条输入，不是用户暂停。
						task.Status = model.StatusFinished
						caps.Reason = "CodeBuddy 本轮已结束，等待新指令"
					case "idle", "stopped":
						task.Status = model.StatusFinished
						if job.State == "failed" {
							task.Status = model.StatusFailed
						}
					default:
						task.NativeControl = "readonly"
						caps.Send, caps.Queue = false, false
						caps.Reason = "CodeBuddy 返回了未知任务状态"
					}
					setNativeCapabilities(task, caps)
					if job.UpdatedAt > 0 && time.UnixMilli(job.UpdatedAt).After(task.UpdatedAt) {
						task.UpdatedAt = time.UnixMilli(job.UpdatedAt)
					}
					if job.Alive && (job.Status == "busy" || job.Status == "waiting") {
						task.NativeActiveTurnID = codeBuddyExecutionID(job)
					}
					task.CurrentStage = ""
				}
				break
			}
			if job.ID == "" {
				if subscribed {
					if ok, err := jobs.IsResumable(ctx, task.NativeSessionID, task.RepoPath); err == nil && ok {
						task.NativeControl, task.Status = "codebuddy", model.StatusFinished
						setNativeCapabilities(task, model.NativeCapabilities{
							Send: true, Queue: true, HostConnected: true,
							Reason: "CodeBuddy 会话可通过 HTTP API 恢复",
						})
						break
					}
				} else if task.RepoPath != "" {
					task.NativeControl = "codebuddy"
					if task.Status != model.StatusRunning {
						task.Status = model.StatusFinished
					}
					setNativeCapabilities(task, model.NativeCapabilities{
						Send: true, Queue: true, HostConnected: true,
						Reason: "已连接 CodeBuddy 引擎",
					})
					break
				}
			}
		}
		if executor.GetManager().IsRunning(task.ID) {
			task.Status = model.StatusRunning
			task.NativeControl = "codebuddy"
			task.CurrentStage = "Gov 正在使用原生 CLI 续聊"
			setNativeCapabilities(task, model.NativeCapabilities{
				Send: true, Queue: true, Stop: true, HostConnected: true, SessionLoaded: true,
				Reason: "Gov 正在使用 CodeBuddy CLI 续聊，后续消息将进入待办队列",
			})
			break
		}
		if !subscribed {
			if task.RepoPath != "" && !model.IsProtectedUserPath(task.RepoPath) {
				if task.Status != model.StatusRunning {
					task.Status = model.StatusFinished
				}
				task.NativeControl = "codebuddy"
				setNativeCapabilities(task, model.NativeCapabilities{
					Send: true, Queue: true, HostConnected: true,
					Reason: "可在 Gov 中续聊该会话",
				})
			}
			break
		}
		// 官方 CLI 兜底：若未开启 HTTP 服务或未命中后台任务，只要本地有 CLI 且工作区存在，即可通过官方 codebuddy -r 续聊
		if _, err := codebuddyclient.LookCodeBuddyPath(); err == nil && task.RepoPath != "" && !model.IsProtectedUserPath(task.RepoPath) {
			if fi, err := os.Stat(task.RepoPath); err == nil && fi.IsDir() {
				if task.Status != model.StatusRunning {
					task.Status = model.StatusFinished
				}
				task.NativeControl = "codebuddy"
				setNativeCapabilities(task, model.NativeCapabilities{
					Send: true, Queue: true, HostConnected: true, SessionLoaded: true,
					Reason: "CodeBuddy CLI 可续聊该会话",
				})
			}
		}
	case "antigravity", "deepseek", "claude":
		if executor.GetManager().IsRunning(task.ID) {
			task.Status = model.StatusRunning
			task.NativeControl = "idle"
			task.CurrentStage = "Gov 正在使用原生 CLI 续聊"
			setNativeCapabilities(task, model.NativeCapabilities{
				Send: true, Queue: true, Stop: true, HostConnected: true, SessionLoaded: true,
				Reason: "Gov 正在使用原生 CLI 续聊，后续消息将进入待办队列",
			})
			break
		}
		if !subscribed {
			// 未在前端打开的会话跳过 Hub RPC 与磁盘 transcript 探测，避免每次心跳遍历上百个会话拖慢同步
			if task.RepoPath != "" && !model.IsProtectedUserPath(task.RepoPath) {
				task.NativeControl = "idle"
				setNativeCapabilities(task, model.NativeCapabilities{
					Send: true, Queue: true, HostConnected: true,
					Reason: "可在当前原生会话中续聊",
				})
			}
			break
		}
		cwd, err := nativeIdleWorkspace(ctx, task)
		if err == nil {
			task.RepoPath = cwd
			if task.Status != model.StatusRunning {
				task.Status = model.StatusFinished
			}
			task.NativeControl = "idle"
			setNativeCapabilities(task, model.NativeCapabilities{
				Send: true, Queue: true, HostConnected: true, SessionLoaded: true,
				Reason: "原生会话已确认空闲，可在 Gov 中续聊",
			})
		} else {
			setNativeCapabilities(task, model.NativeCapabilities{Reason: err.Error()})
		}
	}
}

func (c *BrokerClient) refreshCodexProjection(ctx context.Context, host *codexclient.Client, task *model.Task) {
	id := task.NativeSessionID
	thread, err := host.ReadThread(ctx, id, false)
	if err != nil || thread.ID != id {
		setNativeCapabilities(task, model.NativeCapabilities{
			Send: true, Queue: true, HostConnected: true,
			Reason: "Codex 宿主已连接，会话将在发送时自动恢复",
		})
		return
	}

	c.nativeMu.Lock()
	state := c.codexHistory[id]
	if state == nil && c.sharedCodex == host {
		state = &codexHistory{}
		c.codexHistory[id] = state
	}
	attached := state != nil && state.subscribed
	c.nativeMu.Unlock()
	loaded := thread.Status == "active" || thread.Status == "idle"
	if !attached && state != nil {
		if err := host.Call(ctx, "thread/resume", map[string]any{"threadId": id, "excludeTurns": true}, nil); err == nil {
			c.nativeMu.Lock()
			state.subscribed = true
			c.nativeMu.Unlock()
			attached = true
			if !loaded {
				if t, err := host.ReadThread(ctx, id, false); err == nil && t.ID == id {
					thread = t
					loaded = thread.Status == "active" || thread.Status == "idle"
				}
			}
		}
	}

	turns, cursor, err := host.Turns(ctx, id, "", nativePageSize, "full")
	if err == nil {
		if len(turns) > 0 && turns[0].Status == "inProgress" && thread.Status == "active" {
			task.NativeActiveTurnID = turns[0].ID
		}
		c.nativeMu.Lock()
		if state != nil && state.paged {
			seen := make(map[string]bool, len(turns))
			for _, t := range turns {
				seen[t.ID] = true
			}
			for _, t := range state.older {
				if !seen[t.ID] {
					turns = append(turns, t)
				}
			}
			cursor = state.cursor
		} else if state != nil {
			state.latest = turns
			state.cursor = cursor
		}
		if state != nil && state.paged {
			state.older = turns
		}
		c.nativeMu.Unlock()
		task.ChatHistory = codexclient.ProjectTurns(turns, task.CreatedAt)
		task.UpdatedAt = thread.UpdatedAt
		task.NativeHistoryReady = true
		task.NativeHistoryCursor = cursor
	}
	if !loaded && !attached {
		setNativeCapabilities(task, model.NativeCapabilities{
			Send: true, Queue: true, HostConnected: true,
			Reason: "Codex 会话尚未加载，发送时会自动恢复",
		})
		return
	}
	if thread.Status == "active" {
		task.Status = model.StatusRunning
	} else {
		task.Status = model.StatusFinished
	}
	task.CurrentStage = ""
	for _, flag := range thread.ActiveFlags {
		if flag == "waitingOnApproval" || flag == "waitingOnUserInput" {
			task.CurrentStage = "等待在 Codex 原生端处理"
			break
		}
	}
	task.NativeControl = "codex"
	queue, err := host.Queue(ctx, id)
	if err == nil {
		// Codex 的原生 queue/add 不会保证在宿主回到 idle 后自动启动。
		// 由 Gov 在确认空闲时推进队首，避免发布完成后一直停在 Queued。
		if thread.Status == "idle" && len(queue) > 0 && c.shouldStartNativeQueue(task.ID) {
			if startErr := host.QueueAction(ctx, "thread/queue/start", id, queue[0].ID); startErr == nil {
				task.Status = model.StatusRunning
				task.CurrentStage = "正在自动推进下一条排队指令"
				queue = queue[1:]
			} else {
				c.allowNativeQueueRetry(task.ID)
			}
		}
		for _, item := range queue {
			prompt, attachments := codexclient.DisplayInput(item.Input)
			task.QueuedPrompts = append(task.QueuedPrompts, model.QueuedPromptItem{ID: item.ID, Prompt: prompt, Attachments: attachments, Engine: task.Engine})
		}
		if len(queue) == 0 {
			c.unwatchCodexQueue(task.ID)
		}
	}
	setNativeCapabilities(task, model.NativeCapabilities{
		Send: true, Queue: true, CancelQueue: len(task.QueuedPrompts) > 0,
		StartQueue: len(task.QueuedPrompts) > 0, Steer: task.NativeActiveTurnID != "",
		Stop: task.NativeActiveTurnID != "", HostConnected: true, SessionLoaded: loaded || attached,
		Reason: task.CurrentStage,
	})
}

func (c *BrokerClient) watchCodexQueue(taskID string) {
	c.codexQueueMu.Lock()
	c.codexQueueWatch[taskID] = true
	c.codexQueueMu.Unlock()
}

func (c *BrokerClient) unwatchCodexQueue(taskID string) {
	c.codexQueueMu.Lock()
	delete(c.codexQueueWatch, taskID)
	c.codexQueueMu.Unlock()
}

func (c *BrokerClient) isCodexQueueWatched(taskID string) bool {
	c.codexQueueMu.RLock()
	watched := c.codexQueueWatch[taskID]
	c.codexQueueMu.RUnlock()
	return watched
}

func (c *BrokerClient) shouldStartNativeQueue(taskID string) bool {
	c.queueStartMu.Lock()
	defer c.queueStartMu.Unlock()
	if last := c.queueStartAt[taskID]; !last.IsZero() && time.Since(last) < 5*time.Second {
		return false
	}
	c.queueStartAt[taskID] = time.Now()
	return true
}

func (c *BrokerClient) allowNativeQueueRetry(taskID string) {
	c.queueStartMu.Lock()
	delete(c.queueStartAt, taskID)
	c.queueStartMu.Unlock()
}

func (c *BrokerClient) scheduleNativeQueueAdvance(taskID string) {
	c.queueAdvanceMu.Lock()
	if c.queueAdvancing[taskID] {
		c.queueAdvanceMu.Unlock()
		return
	}
	c.queueAdvancing[taskID] = true
	c.queueAdvanceMu.Unlock()
	safego.Go(func() {
		defer func() {
			c.queueAdvanceMu.Lock()
			delete(c.queueAdvancing, taskID)
			c.queueAdvanceMu.Unlock()
		}()
		c.handleExecutionFinished(taskID, false)
	})
}

func nativeIdleWorkspace(ctx context.Context, task *model.Task) (string, error) {
	cwd := task.RepoPath
	switch model.NormalizeEngine(task.Engine) {
	case "deepseek":
		detail, err := deepseekclient.ReadSessionDetail(task.NativeSessionID)
		if err == nil && detail.Cwd != "" {
			cwd = detail.Cwd
		}
		if cwd == "" {
			return "", fmt.Errorf("DeepSeek 会话工作目录未知")
		}
		if deepseekclient.IsSessionLocked(task.NativeSessionID, cwd) {
			return "", fmt.Errorf("DeepSeek 会话可能由原生宿主持有，请在原生端操作")
		}
	case "claude":
		if _, err := claudeclient.LookClaudePath(); err != nil {
			return "", err
		}
		if cwd == "" {
			return "", fmt.Errorf("Claude Code 会话工作目录未知")
		}
	case "antigravity":
		// 1. 若 Hub 在线，核实 Hub 中该会话是否处于运行态并获取工作区
		if hub, err := hubclient.GetActiveClient(); err == nil {
			hubCtx, hubCancel := context.WithTimeout(ctx, 800*time.Millisecond)
			summaries, sErr := hub.GetAllCascadeTrajectories(hubCtx)
			sum, ok := summaries[task.NativeSessionID]
			if !ok && (sErr != nil || cwd == "") {
				_ = hub.GetCascadeTrajectory(hubCtx, task.NativeSessionID)
				if fresh, fErr := hub.GetAllCascadeTrajectories(hubCtx); fErr == nil {
					sum, ok = fresh[task.NativeSessionID]
				}
			}
			hubCancel()
			if ok {
				if sum.Status == "CASCADE_RUN_STATUS_RUNNING" {
					return "", fmt.Errorf("Antigravity 会话正在原生端运行，请在原生应用中操作")
				}
				paths := make(map[string]bool)
				uris := append([]string(nil), sum.TrajectoryMetadata.WorkspaceURIs...)
				for _, workspace := range sum.Workspaces {
					uris = append(uris, workspace.WorkspaceFolderAbsoluteURI)
				}
				for _, raw := range uris {
					u, err := url.Parse(raw)
					if err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost") && filepath.IsAbs(u.Path) {
						paths[filepath.Clean(u.Path)] = true
					}
				}
				cleanCwd := filepath.Clean(cwd)
				if len(paths) > 0 && !paths[cleanCwd] {
					for path := range paths {
						cwd = path
						break
					}
				}
			}
		}
		// 2. 检查本地 transcript 日志推断是否正在运行 (若同一心跳内已检查过历史且非运行中则跳过重复解析)
		if task.NativeHistoryReady {
			if task.Status == model.StatusRunning {
				return "", fmt.Errorf("Antigravity 会话正在运行，请在原生应用中操作")
			}
		} else if _, st, _, err := discovery.InspectNativeSession("antigravity", task.NativeSessionID); err == nil {
			if st == model.StatusRunning {
				return "", fmt.Errorf("Antigravity 会话正在运行，请在原生应用中操作")
			}
		}
	default:
		return "", fmt.Errorf("该引擎没有空闲续聊入口")
	}
	if !filepath.IsAbs(cwd) || model.IsProtectedUserPath(cwd) {
		return "", fmt.Errorf("原生会话工作目录不可用")
	}
	fi, err := os.Stat(cwd)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("原生会话工作目录不可用")
	}
	return cwd, nil
}

func (c *BrokerClient) loadOlderCodex(ctx context.Context, host *codexclient.Client, id, cursor string) error {
	c.nativeMu.Lock()
	state := c.codexHistory[id]
	valid := state != nil && cursor != "" && state.cursor == cursor
	c.nativeMu.Unlock()
	if !valid {
		return fmt.Errorf("历史列表已更新，请重新加载")
	}

	turns, next, err := host.Turns(ctx, id, cursor, nativePageSize, "full")
	if err != nil {
		return err
	}
	if next == cursor {
		return fmt.Errorf("Codex 返回重复的历史游标")
	}
	c.nativeMu.Lock()
	defer c.nativeMu.Unlock()
	if c.codexHistory[id] != state || state.cursor != cursor {
		return fmt.Errorf("Codex 历史连接已更新，请重试")
	}
	if !state.paged {
		state.older = append([]codexclient.NativeTurn(nil), state.latest...)
		state.latest = nil
		state.paged = true
	}
	state.older = append(state.older, turns...)
	state.cursor = next
	return nil
}

func (c *BrokerClient) queueNativePrompt(act *model.ActionCommand, task *model.Task, prompt, modelVal, env, effort string, attachments []model.TaskAttachment) error {
	queueID, _ := act.Payload["queueId"].(string)
	if queueID == "" {
		queueID = fmt.Sprintf("q-%d", time.Now().UnixNano())
	}
	item := model.QueuedPromptItem{
		ID: queueID, Prompt: prompt, Engine: task.Engine, Model: modelVal,
		Env: env, Effort: effort, Attachments: attachments, CreatedAt: time.Now(),
	}
	if _, err := store.GetStore().GetTask(task.ID); err != nil {
		seed := *task
		seed.ChatHistory = nil
		seed.QueuedPrompts = nil
		seed.Attachments = nil
		if err := store.GetStore().SaveTask(&seed); err != nil {
			return err
		}
	}
	err := store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		for _, existing := range t.QueuedPrompts {
			if existing.ID == item.ID {
				return
			}
		}
		t.QueuedPrompts = append(t.QueuedPrompts, item)
		if env != "" {
			t.Env = env
		}
		if modelVal != "" {
			t.Model = modelVal
		}
		if effort != "" {
			t.ReasoningEffort = effort
		}
		t.CurrentStage = fmt.Sprintf("⏳ 指令已入队 (排队待办 %d 条)，将在本轮结束后自动推进", len(t.QueuedPrompts))
	})
	if err == nil {
		c.TriggerImmediateSync()
	}
	return err
}

func (c *BrokerClient) cancelNativeQueuedPrompt(taskID, queueID string) error {
	if queueID == "" {
		return fmt.Errorf("缺少排队指令 ID")
	}
	if _, err := store.GetStore().GetTask(taskID); err != nil {
		return nil
	}
	err := store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		remaining := t.QueuedPrompts[:0]
		for _, item := range t.QueuedPrompts {
			if item.ID != queueID {
				remaining = append(remaining, item)
			}
		}
		t.QueuedPrompts = remaining
		t.CurrentStage = fmt.Sprintf("排队待办已更新，剩余 %d 条", len(remaining))
	})
	if err == nil {
		c.TriggerImmediateSync()
	}
	return err
}

func materializeNativeAttachments(task *model.Task, attachments []model.TaskAttachment) []model.TaskAttachment {
	if task == nil || task.RepoPath == "" || len(attachments) == 0 {
		return attachments
	}
	worktree.SaveAttachmentsToWorktree(task.RepoPath, attachments)
	prepared := append([]model.TaskAttachment(nil), attachments...)
	seenNames := make(map[string]int)
	for i := range prepared {
		safeName := filepath.Base(prepared[i].Name)
		if safeName == "" || safeName == "." || safeName == "/" {
			safeName = fmt.Sprintf("attachment_%d.png", i+1)
		}
		ext := filepath.Ext(safeName)
		base := strings.TrimSuffix(safeName, ext)
		seenNames[safeName]++
		if count := seenNames[safeName]; count > 1 {
			safeName = fmt.Sprintf("%s_%d%s", base, count, ext)
		}
		candidate := filepath.Join(task.RepoPath, ".agent_task_assets", safeName)
		if fi, err := os.Stat(candidate); err == nil && fi.Mode().IsRegular() {
			prepared[i].Path = candidate
		}
	}
	return prepared
}

func buildNativePrompt(prompt string, attachments []model.TaskAttachment) string {
	lines := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		if attachment.Path != "" {
			lines = append(lines, fmt.Sprintf("[附件文件: %s, 本地路径: %s]", attachment.Name, attachment.Path))
		}
	}
	if len(lines) == 0 {
		return prompt
	}
	return prompt + "\n\n" + strings.Join(lines, "\n")
}

func persistNativeRuntime(task *model.Task) error {
	if task == nil {
		return fmt.Errorf("原生会话不存在")
	}
	existing, existingErr := store.GetStore().GetTask(task.ID)
	if existingErr == nil && existing != nil && existing.BaseCommitSHA != "" {
		task.BaseCommitSHA = existing.BaseCommitSHA
	}
	if task.BaseCommitSHA == "" {
		targetDir := task.WorktreePath
		if targetDir == "" {
			targetDir = task.RepoPath
		}
		if sha, err := worktree.CurrentCommit(targetDir); err == nil {
			task.BaseCommitSHA = sha
		}
	}
	if existingErr != nil {
		seed := *task
		seed.ChatHistory = nil
		seed.QueuedPrompts = nil
		if err := store.GetStore().SaveTask(&seed); err != nil {
			return err
		}
	}
	return store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.CurrentPrompt = task.CurrentPrompt
		t.Attachments = append([]model.TaskAttachment(nil), task.Attachments...)
		t.Env = task.Env
		t.Model = task.Model
		t.ReasoningEffort = task.ReasoningEffort
		t.LastUsedAt = time.Now()
		t.UpdatedAt = time.Now()
		if t.BaseCommitSHA == "" {
			t.BaseCommitSHA = task.BaseCommitSHA
		}
	})
}

func prepareNativeRuntime(task *model.Task, prompt, env, modelName, effort string, attachments []model.TaskAttachment) error {
	if task == nil {
		return nil
	}
	modelName, effort = model.NormalizeRuntime(task.Engine, modelName, effort)
	task.CurrentPrompt = prompt
	task.Attachments = append([]model.TaskAttachment(nil), attachments...)
	if env != "" {
		task.Env = env
	}
	if modelName != "" {
		task.Model = modelName
	}
	if effort != "" {
		task.ReasoningEffort = effort
	}
	return persistNativeRuntime(task)
}

func (c *BrokerClient) executeNativeAction(act *model.ActionCommand) error {
	engine, id, _ := strings.Cut(act.TaskID, ":")
	native := model.NormalizeEngine(engine)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	prompt, _ := act.Payload["prompt"].(string)
	modelVal, _ := act.Payload["model"].(string)
	envVal, _ := act.Payload["env"].(string)
	effortVal, _ := act.Payload["effort"].(string)
	modelVal, effortVal = model.NormalizeRuntime(native, modelVal, effortVal)
	attachments := worktree.ParseTaskAttachments(act.Payload["attachments"])
	isPrompt := model.IsNativePromptAction(act.Action)
	if !act.CreatedAt.IsZero() && time.Since(act.CreatedAt) > 90*time.Second {
		return fmt.Errorf("原生指令已过期，请核对当前会话状态")
	}
	if isPrompt && strings.TrimSpace(prompt) == "" && len(attachments) == 0 {
		return fmt.Errorf("请输入要发送的文字或上传附件")
	}
	if isPrompt && strings.TrimSpace(prompt) == "" {
		prompt = "请结合上传的图片进行分析与处理"
	}
	resumeTask := c.nativeTaskForResume(act.TaskID)
	attachments = materializeNativeAttachments(resumeTask, attachments)

	host, api := c.nativeClients()
	if (act.Action == "cancel_queue" || act.Action == "cancel_queued_prompt") && native != "codex" {
		queueID, _ := act.Payload["promptId"].(string)
		return c.cancelNativeQueuedPrompt(act.TaskID, queueID)
	}
	if (act.Action == "pause" || act.Action == "stop") && native != "codex" && executor.GetManager().IsRunning(act.TaskID) {
		return executor.GetManager().PauseExecution(act.TaskID)
	}
	switch native {
	case "codex":
		if host == nil {
			return fmt.Errorf("Gov 未连接已配置的 Codex 共享宿主")
		}
		if act.Action == "history_page" {
			cursor, _ := act.Payload["cursor"].(string)
			return c.loadOlderCodex(ctx, host, id, cursor)
		}
		expected, _ := act.Payload["expectedTurnId"].(string)
		switch {
		case isPrompt:
			if act.Action == "steer" && expected == "" {
				return fmt.Errorf("缺少要插话的 Codex 轮次")
			}
			if act.Action != "steer" {
				expected = ""
			}
			if err := prepareNativeRuntime(resumeTask, prompt, envVal, modelVal, effortVal, attachments); err != nil {
				return err
			}
			err := host.SubmitWithOptions(ctx, id, act.ID, prompt, expected, codexclient.SubmitOptions{
				Attachments: attachments, Model: modelVal, Effort: effortVal, Env: envVal,
			})
			if err == nil {
				c.trackRunningNative(act.TaskID)
				if expected == "" {
					c.watchCodexQueue(act.TaskID)
				}
				c.TriggerImmediateSync()
			}
			return err
		case act.Action == "pause" || act.Action == "stop":
			return host.Interrupt(ctx, id, expected)
		case act.Action == "start_queue" || act.Action == "cancel_queue" || act.Action == "cancel_queued_prompt":
			method := "thread/queue/delete"
			if act.Action == "start_queue" {
				method = "thread/queue/start"
			}
			queuedID, _ := act.Payload["promptId"].(string)
			return host.QueueAction(ctx, method, id, queuedID)
		}
	case "codebuddy":
		task := resumeTask
		if task == nil {
			return fmt.Errorf("未找到 CodeBuddy 会话")
		}
		if api != nil {
			jobs, err := api.List(ctx)
			if err == nil {
				job, err := codeBuddyJob(jobs, id)
				if err == nil && job.ID != "" {
					if job.ForegroundHeld {
						return fmt.Errorf("CodeBuddy 会话由前台持有，请使用原生端或 Remote Control")
					}
					if act.Action == "stop" || act.Action == "pause" {
						expected, _ := act.Payload["expectedTurnId"].(string)
						if !job.Alive || expected != codeBuddyExecutionID(job) {
							return fmt.Errorf("CodeBuddy 后台任务已切换或停止")
						}
						return api.Stop(ctx, job.ID)
					}
					if isPrompt && act.Action != "steer" {
						if job.Status == "busy" {
							return c.queueNativePrompt(act, task, prompt, modelVal, envVal, effortVal, attachments)
						}
						if !job.Alive {
							if job.Status != "stopped" && job.Status != "idle" {
								return fmt.Errorf("CodeBuddy 未确认后台任务可恢复")
							}
							job, err = api.Respawn(ctx, job)
							if err != nil {
								return err
							}
						}
						if !job.Alive || (job.Status != "idle" && job.Status != "waiting") {
							return fmt.Errorf("CodeBuddy 后台任务当前未准备好接收消息")
						}
						if err := prepareNativeRuntime(task, prompt, envVal, modelVal, effortVal, attachments); err != nil {
							return err
						}
						if err := api.Reply(ctx, job.ID, buildNativePrompt(prompt, attachments)); err != nil {
							return err
						}
						c.trackRunningNative(act.TaskID)
						c.TriggerImmediateSync()
						return nil
					}
				}
			}
		}
		// 官方 CLI 续聊兜底：若 HTTP API 未开启或该会话未在后台任务中，通过官方 CLI 续聊 (codebuddy -r <id> -p ...)
		if isPrompt && act.Action != "steer" {
			if executor.GetManager().IsRunning(act.TaskID) {
				return c.queueNativePrompt(act, task, prompt, modelVal, envVal, effortVal, attachments)
			}
			if task.RepoPath == "" {
				return fmt.Errorf("CodeBuddy 会话工作目录未知")
			}
			fi, err := os.Stat(task.RepoPath)
			if err != nil || !fi.IsDir() {
				return fmt.Errorf("CodeBuddy 会话工作目录不可用: %s", task.RepoPath)
			}
			if err := prepareNativeRuntime(task, prompt, envVal, modelVal, effortVal, attachments); err != nil {
				return err
			}
			return executor.GetManager().StartNativeContinuation(task)
		}
	case "antigravity", "deepseek", "claude":
		if isPrompt && act.Action != "steer" {
			task := resumeTask
			if task == nil {
				return fmt.Errorf("未找到原生会话")
			}
			if executor.GetManager().IsRunning(act.TaskID) {
				return c.queueNativePrompt(act, task, prompt, modelVal, envVal, effortVal, attachments)
			}
			cwd, err := nativeIdleWorkspace(ctx, task)
			if err != nil {
				return err
			}
			task.RepoPath = cwd
			if err := prepareNativeRuntime(task, prompt, envVal, modelVal, effortVal, attachments); err != nil {
				return err
			}
			return executor.GetManager().StartNativeContinuation(task)
		}
	}
	return fmt.Errorf("该原生会话需要在原生端操作")
}

func (c *BrokerClient) nativeTaskForResume(id string) *model.Task {
	engine, session, _ := strings.Cut(id, ":")
	if c != nil {
		c.nativeScanMu.Lock()
		for _, ref := range c.cachedNativeSessions {
			if ref != nil && ref.ID == id {
				task := *ref
				task.ChatHistory = nil
				task.QueuedPrompts = nil
				task.Attachments = nil
				c.nativeScanMu.Unlock()
				return &task
			}
		}
		c.nativeScanMu.Unlock()
	}
	if t, err := store.GetStore().GetTask(id); err == nil && t != nil {
		task := *t
		task.ChatHistory = nil
		task.QueuedPrompts = nil
		task.Attachments = nil
		return &task
	}
	if model.NormalizeEngine(engine) == "deepseek" && discovery.FindNativeSessionPath(engine, session) != "" {
		return &model.Task{ID: id, Engine: "deepseek", NativeSessionID: session, IsExternalMirror: true}
	}
	if model.NormalizeEngine(engine) == "antigravity" && session != "" {
		if path := discovery.FindNativeSessionPath("antigravity", session); path != "" {
			return &model.Task{ID: id, Engine: "antigravity", NativeSessionID: session, IsExternalMirror: true}
		}
	}
	if model.NormalizeEngine(engine) == "claude" && session != "" {
		if path := discovery.FindNativeSessionPath("claude", session); path != "" {
			return &model.Task{ID: id, Engine: "claude", NativeSessionID: session, IsExternalMirror: true}
		}
	}
	return nil
}

// ResolveNativeTask resolves metadata for a native mirror session (codex:/agy:/deepseek:/codebuddy:).
func (c *BrokerClient) ResolveNativeTask(taskID string) (*model.Task, error) {
	if t := c.nativeTaskForResume(taskID); t != nil {
		return t, nil
	}
	// Freshly started IDE conversations may not yet be in the 10-minute cache; rescan once.
	discovered := discovery.ScanNativeSessions(50)
	if c != nil {
		c.nativeScanMu.Lock()
		c.cachedNativeSessions = discovered
		c.lastNativeScanTime = time.Now()
		c.nativeScanMu.Unlock()
	}
	if t := c.nativeTaskForResume(taskID); t != nil {
		return t, nil
	}
	return nil, fmt.Errorf("未找到原生会话 %s", taskID)
}

// WakeNativeSession delivers an orchestration report back into a native mirror session.
func (c *BrokerClient) WakeNativeSession(parentTaskID, prompt string, meta orch.MessageMeta) error {
	if c == nil {
		return fmt.Errorf("broker client 未就绪")
	}
	// Ensure cache knows about recently created native sessions before waking.
	_, _ = c.ResolveNativeTask(parentTaskID)

	const maxAttempts = 6
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		act := &model.ActionCommand{
			ID:        fmt.Sprintf("orch-native-wake-%d", time.Now().UnixNano()),
			TaskID:    parentTaskID,
			Action:    "prompt",
			CreatedAt: time.Now(),
			Payload: map[string]any{
				"prompt":       prompt,
				"messageKind":  meta.MessageKind,
				"senderTaskId": meta.SenderTaskID,
				"senderEngine": meta.SenderEngine,
				"senderLabel":  meta.SenderLabel,
			},
		}
		err := c.executeNativeAction(act)
		if err == nil {
			c.TriggerFastSync()
			return nil
		}
		lastErr = err
		errLower := strings.ToLower(err.Error())
		transient := strings.Contains(errLower, "运行") ||
			strings.Contains(errLower, "忙碌") ||
			strings.Contains(errLower, "空闲") ||
			strings.Contains(errLower, "busy") ||
			strings.Contains(errLower, "active") ||
			strings.Contains(errLower, "lock")
		if !transient || attempt == maxAttempts-1 {
			break
		}
		time.Sleep(2500 * time.Millisecond)
	}
	return lastErr
}

func (c *BrokerClient) copyNativeMetadata(snapshot, local *model.Task) {
	c.projectNativeMetadataWithOptions(snapshot, local, true, true)
}

func (c *BrokerClient) projectNativeMetadata(snapshot, local *model.Task, subscribed bool) {
	c.projectNativeMetadataWithOptions(snapshot, local, subscribed, false)
}

func (c *BrokerClient) projectNativeMetadataWithOptions(snapshot, local *model.Task, subscribed, forceDiff bool) {
	if local == nil {
		return
	}
	snapshot.IsPinned, snapshot.IsArchived = local.IsPinned, local.IsArchived
	snapshot.LastAction = local.LastAction
	if local.BaseCommitSHA != "" {
		snapshot.BaseCommitSHA = local.BaseCommitSHA
		targetDir := snapshot.WorktreePath
		if targetDir == "" {
			targetDir = snapshot.RepoPath
		}
		if targetDir == "" {
			targetDir = local.RepoPath
		}
		if forceDiff {
			if diff, err := worktree.GetDiff(targetDir, local.BaseCommitSHA); err == nil {
				snapshot.DiffSummary = diff
			} else {
				snapshot.DiffSummary = local.DiffSummary
			}
		} else if subscribed && targetDir != "" {
			c.nativeDiffMu.Lock()
			cached, ok := c.nativeDiffCache[local.ID]
			inFlight := c.nativeDiffInFlight[local.ID]
			needsRefresh := (!ok || time.Since(cached.fetchedAt) >= 5*time.Second) && !inFlight
			if needsRefresh {
				if c.nativeDiffInFlight == nil {
					c.nativeDiffInFlight = make(map[string]bool)
				}
				c.nativeDiffInFlight[local.ID] = true
			}
			c.nativeDiffMu.Unlock()
			if ok {
				snapshot.DiffSummary = cached.diff
			} else {
				snapshot.DiffSummary = local.DiffSummary
			}
			if needsRefresh {
				taskID := local.ID
				baseSHA := local.BaseCommitSHA
				dir := targetDir
				prevDiff := snapshot.DiffSummary
				safego.Go(func() {
					diff, err := worktree.GetDiff(dir, baseSHA)
					c.nativeDiffMu.Lock()
					delete(c.nativeDiffInFlight, taskID)
					if err == nil {
						if c.nativeDiffCache == nil {
							c.nativeDiffCache = make(map[string]cachedNativeDiff)
						}
						if len(c.nativeDiffCache) > 200 {
							clear(c.nativeDiffCache)
						}
						c.nativeDiffCache[taskID] = cachedNativeDiff{diff: diff, fetchedAt: time.Now()}
					}
					c.nativeDiffMu.Unlock()
					if err == nil && diff != prevDiff {
						c.TriggerFastSync()
					}
				})
			}
		} else {
			c.nativeDiffMu.Lock()
			cached, ok := c.nativeDiffCache[local.ID]
			c.nativeDiffMu.Unlock()
			if ok {
				snapshot.DiffSummary = cached.diff
			} else {
				snapshot.DiffSummary = local.DiffSummary
			}
		}
	} else if local.DiffSummary != "" {
		snapshot.DiffSummary = local.DiffSummary
	}
	if len(local.QueuedPrompts) > 0 {
		snapshot.QueuedPrompts = slices.Clone(local.QueuedPrompts)
	}
	if snapshot.NativeCapabilities != nil {
		caps := *snapshot.NativeCapabilities
		caps.CancelQueue = len(snapshot.QueuedPrompts) > 0
		if snapshot.NativeControl == "codex" {
			caps.StartQueue = len(snapshot.QueuedPrompts) > 0
		}
		snapshot.NativeCapabilities = &caps
		snapshot.NativeControlReason = caps.Reason
	}
	if local.UpdatedAt.After(snapshot.UpdatedAt) {
		snapshot.UpdatedAt = local.UpdatedAt
	}
	if subscribed && len(local.ChatHistory) > 0 && snapshot.NativeHistoryCursor == "" {
		if len(snapshot.ChatHistory) == 0 {
			snapshot.ChatHistory = slices.Clone(local.ChatHistory)
			snapshot.NativeHistoryReady = true
		} else {
			lastSnapTime := snapshot.ChatHistory[len(snapshot.ChatHistory)-1].CreatedAt
			for _, msg := range local.ChatHistory {
				if !lastSnapTime.IsZero() && msg.CreatedAt.After(lastSnapTime.Add(2*time.Second)) {
					snapshot.ChatHistory = append(snapshot.ChatHistory, msg)
				}
			}
		}
	}
	if local.Status == model.StatusRunning || executor.GetManager().IsRunning(local.ID) {
		snapshot.Status = model.StatusRunning
		if local.CurrentStage != "" {
			snapshot.CurrentStage = local.CurrentStage
		}
	}
	if (snapshot.Engine == "antigravity" || snapshot.Engine == "deepseek" || snapshot.Engine == "claude") &&
		snapshot.Status == model.StatusFinished && local.Status == model.StatusFailed && local.UpdatedAt.After(snapshot.UpdatedAt) {
		snapshot.ErrorMessage = local.ErrorMessage
	}
	if local.Title != "" && local.SourceType == "native_alias" {
		snapshot.Title = local.Title
	}
	if local.Env != "" {
		snapshot.Env = local.Env
	}
	if local.Model != "" {
		snapshot.Model = local.Model
	}
	if local.ReasoningEffort != "" {
		snapshot.ReasoningEffort = local.ReasoningEffort
	}
	nativeIdleForQueue := snapshot.Status == model.StatusFinished
	if len(local.QueuedPrompts) > 0 && local.Status != model.StatusPaused && local.Status != model.StatusFailed {
		snapshot.Status = model.StatusRunning
		if snapshot.CurrentStage == "" {
			snapshot.CurrentStage = fmt.Sprintf("⏳ 排队待办 %d 条，准备继续推进...", len(local.QueuedPrompts))
		}
	}
	if len(local.QueuedPrompts) > 0 && nativeIdleForQueue &&
		snapshot.NativeCapabilities != nil && snapshot.NativeCapabilities.Send {
		c.scheduleNativeQueueAdvance(local.ID)
	}
}

func (c *BrokerClient) updateNativeMetadata(act *model.ActionCommand) error {
	engine, id, _ := strings.Cut(act.TaskID, ":")
	task, err := store.GetStore().GetTask(act.TaskID)
	if err != nil || task == nil {
		task = &model.Task{ID: act.TaskID, NativeSessionID: id, IsExternalMirror: true, Engine: model.NormalizeEngine(engine)}
	}
	switch act.Action {
	case "pin", "unpin":
		task.IsPinned = act.Action == "pin"
	case "archive", "unarchive":
		task.IsArchived = act.Action == "archive"
	case "rename":
		title, _ := act.Payload["title"].(string)
		if strings.TrimSpace(title) == "" {
			return fmt.Errorf("请输入会话标题")
		}
		task.Title, task.SourceType = strings.TrimSpace(title), "native_alias"
	case "switch_env", "update_env":
		if envVal, ok := act.Payload["env"].(string); ok && (envVal == "test" || envVal == "prod") {
			task.Env = envVal
		}
	case "update_runtime":
		if modelVal, ok := act.Payload["model"].(string); ok && strings.TrimSpace(modelVal) != "" {
			task.Model = strings.TrimSpace(modelVal)
		}
		if effort, ok := act.Payload["effort"].(string); ok && (effort == "low" || effort == "medium" || effort == "high" || effort == "xhigh" || effort == "max" || effort == "ultra") {
			task.ReasoningEffort = effort
		}
		task.Model, task.ReasoningEffort = model.NormalizeRuntime(task.Engine, task.Model, task.ReasoningEffort)
	default:
		return fmt.Errorf("不支持的原生会话操作")
	}
	if err := store.GetStore().SaveTask(task); err != nil {
		return err
	}
	if act.Action == "rename" {
		c.syncNativeTaskTitle(task, task.Title)
	}
	return nil
}
