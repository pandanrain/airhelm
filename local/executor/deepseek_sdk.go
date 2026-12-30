package executor

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pandanrain/airhelm/local/config"
	"github.com/pandanrain/airhelm/local/daemonipc"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/discovery"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/sandbox"
	"github.com/pandanrain/airhelm/local/store"
)

func prepareChildCommandEnvAndDir(baseEnv []string, task *model.Task, nativeContinuation bool, extraCleanup func()) (env []string, dir string, cleanup func()) {
	policy := sandbox.ResolvePolicy(task, nativeContinuation)
	scopedCredsDir, scopedCleanup, _ := sandbox.PrepareScopedCredsDir(task.ID, policy)
	cleanup = func() {
		if scopedCleanup != nil {
			scopedCleanup()
		}
		if extraCleanup != nil {
			extraCleanup()
		}
	}
	env = sandbox.BuildChildEnv(baseEnv, scopedCredsDir, policy)
	if task.Env != "" || task.Model != "" || task.ReasoningEffort != "" {
		env = append(env,
			"AIRHELM_TASK_ENV="+task.Env,
			"AIRHELM_MODEL="+task.Model,
			"AIRHELM_REASONING_EFFORT="+task.ReasoningEffort,
		)
	}
	env = append(env,
		"AIRHELM_TASK_ID="+task.ID,
		"AIRHELM_TOOL_APPROVAL_TASK_ID="+task.ID,
		"AIRHELM_ORCH_DEPTH="+strconv.Itoa(task.OrchDepth),
		"AIRHELM_SOCKET="+daemonipc.GetSocketPath(),
	)

	dir = strings.TrimSpace(task.WorktreePath)
	if !isExistingDir(dir) {
		dir = strings.TrimSpace(task.RepoPath)
	}
	if !isExistingDir(dir) {
		dir = paths.TaskSessionDir(task.ID)
		_ = os.MkdirAll(dir, 0755)
	}
	return env, dir, cleanup
}

func isGenericExitStatusError(err error) bool {
	if err == nil {
		return false
	}
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && strings.HasPrefix(strings.TrimSpace(err.Error()), "exit status ")
}

func envLookup(env []string, key string) string {
	prefix := key + "="
	for i := len(env) - 1; i >= 0; i-- {
		if strings.HasPrefix(env[i], prefix) {
			return strings.TrimSpace(strings.TrimPrefix(env[i], prefix))
		}
	}
	return ""
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	for i := range env {
		if strings.HasPrefix(env[i], prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func deepSeekPermissionPreset(approvalMode string) string {
	switch approvalMode {
	case ApprovalModeReadOnly:
		return "read-only"
	case ApprovalModeAuto:
		return "danger-full-access"
	default:
		return "workspace-write"
	}
}

func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type dshToolCallSnapshot struct {
	Name    string
	RawArgs string
	Command string
}

type dshRPCResponse struct {
	Result json.RawMessage
	Err    error
}

type dshRPCConn struct {
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[string]chan dshRPCResponse
	nextID    atomic.Int64
	closedCh  chan struct{}
	closeOnce sync.Once
}

func newDSHRPCConn(stdin io.WriteCloser) *dshRPCConn {
	return &dshRPCConn{
		stdin:    stdin,
		pending:  make(map[string]chan dshRPCResponse),
		closedCh: make(chan struct{}),
	}
}

func (c *dshRPCConn) Close() {
	c.closeOnce.Do(func() {
		close(c.closedCh)
		c.writeMu.Lock()
		if c.stdin != nil {
			_ = c.stdin.Close()
			c.stdin = nil
		}
		c.writeMu.Unlock()
		c.pendingMu.Lock()
		for id, ch := range c.pending {
			delete(c.pending, id)
			ch <- dshRPCResponse{Err: errors.New("DeepSeek JSON-RPC transport closed")}
			close(ch)
		}
		c.pendingMu.Unlock()
	})
}

func (c *dshRPCConn) writeJSON(payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdin == nil {
		return errors.New("stdin closed")
	}
	_, err = c.stdin.Write(append(raw, '\n'))
	return err
}

func (c *dshRPCConn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := fmt.Sprintf("airhelm-%d", c.nextID.Add(1))
	ch := make(chan dshRPCResponse, 1)

	c.pendingMu.Lock()
	select {
	case <-c.closedCh:
		c.pendingMu.Unlock()
		return nil, errors.New("DeepSeek JSON-RPC transport closed")
	default:
	}
	c.pending[id] = ch
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	if err := c.writeJSON(req); err != nil {
		return nil, err
	}

	select {
	case resp := <-ch:
		return resp.Result, resp.Err
	case <-c.closedCh:
		return nil, errors.New("DeepSeek JSON-RPC transport closed")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *dshRPCConn) ReplyResult(rawID json.RawMessage, result any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
		"result":  result,
	})
}

func (c *dshRPCConn) ReplyError(rawID json.RawMessage, code int, message string) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      rawID,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}

func (c *dshRPCConn) deliverResponse(idKey string, result json.RawMessage, rpcErr *struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) {
	c.pendingMu.Lock()
	ch, ok := c.pending[idKey]
	if ok {
		delete(c.pending, idKey)
	}
	c.pendingMu.Unlock()
	if !ok {
		return
	}
	var err error
	if rpcErr != nil {
		err = fmt.Errorf("dsh: %s", strings.TrimSpace(rpcErr.Message))
	}
	ch <- dshRPCResponse{Result: result, Err: err}
	close(ch)
}

func (m *ExecutorManager) executeDeepSeekSDK(
	task *model.Task,
	cfg *config.AgentConfig,
	workspacePath, promptMsg, approvalMode string,
	nativeContinuation bool,
) error {
	dshPath, err := deepseekclient.LookDshPath()
	if err != nil {
		return fmt.Errorf("未探查到 dsh 可执行文件 (请检查 DeepSeek Harness 是否已安装): %w", err)
	}
	if task.NativeSessionID != "" && deepseekclient.IsSessionLocked(task.NativeSessionID, workspacePath) {
		return fmt.Errorf("DeepSeek 会话 %s 正在原生端运行，请在原生端操作", task.NativeSessionID)
	}

	env, workDir, combinedCleanup := prepareChildCommandEnvAndDir(os.Environ(), task, nativeContinuation, nil)
	dshHome := envLookup(env, "DSH_HOME")
	if dshHome == "" {
		dshHome = deepseekclient.GetDSHHome()
	}

	patchPath, patchCleanup, _ := deepseekclient.BuildSDKPatchFile(dshHome)
	if patchCleanup != nil {
		prevCleanup := combinedCleanup
		combinedCleanup = func() {
			patchCleanup()
			if prevCleanup != nil {
				prevCleanup()
			}
		}
	}

	permMode := deepSeekPermissionPreset(approvalMode)
	env = setEnvVar(env, "DSH_PERMISSION_MODE", permMode)

	requestedModel := strings.TrimSpace(task.Model)
	if requestedModel == "" && !nativeContinuation && cfg != nil {
		requestedModel = cfg.GetEngineModel("deepseek")
	}
	hasAPIKeyEnv := envLookup(env, "DEEPSEEK_API_KEY") != ""
	launchCfg := deepseekclient.ResolveSDKLaunchConfig(dshHome, requestedModel, task.ReasoningEffort, task.NativeSessionID, hasAPIKeyEnv)

	args := []string{"--profile", "sdk-preset"}
	if patchPath != "" {
		args = append(args, "--patch", patchPath)
	}
	cmd := exec.Command(dshPath, args...)
	cmd.Env = env
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	log.Printf("🤖 使用 DeepSeek Harness SDK (路径: %s, provider: %s, model: %s, mode: %s) 启动会话 %s (原生镜像: %v, 底座会话: %s)",
		dshPath, launchCfg.Provider, launchCfg.Model, permMode, task.ID, task.IsExternalMirror, task.NativeSessionID)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		combinedCleanup()
		return fmt.Errorf("创建 DeepSeek stdin 管道失败: %v", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		combinedCleanup()
		return fmt.Errorf("创建 DeepSeek stdout 管道失败: %v", err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdinPipe.Close()
		combinedCleanup()
		return fmt.Errorf("创建 DeepSeek stderr 管道失败: %v", err)
	}

	if err := cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		combinedCleanup()
		return fmt.Errorf("启动模型进程 (deepseek) 失败 (dir=%s): %v", cmd.Dir, err)
	}

	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		pgid = cmd.Process.Pid
	}

	executionID := fmt.Sprintf("%s-%d", task.ID, time.Now().UnixNano())
	doneCh := make(chan error, 1)
	trackedWorkspace := ""
	if (task.RepoName != "" && task.RepoName != "none" && task.RepoName != "未指定仓库") || task.RepoPath != "" {
		trackedWorkspace = workspacePath
	}
	idleTimeout := m.idleTimeoutOverride
	if idleTimeout <= 0 && cfg != nil && cfg.HeadlessTimeoutSec > 0 {
		idleTimeout = time.Duration(cfg.HeadlessTimeoutSec) * time.Second
	}
	maxDuration := m.maxDurationOverride
	if maxDuration <= 0 && cfg != nil && cfg.MaxExecutionSec > 0 {
		maxDuration = time.Duration(cfg.MaxExecutionSec) * time.Second
	}

	instance := &ProcessInstance{
		TaskID:        task.ID,
		ExecutionID:   executionID,
		Engine:        "deepseek",
		WorkspacePath: trackedWorkspace,
		ReadOnly:      approvalMode == ApprovalModeReadOnly,
		Cmd:           cmd,
		Dir:           cmd.Dir,
		PGID:          pgid,
		StartTime:     time.Now(),
		CancelCh:      make(chan struct{}),
		DoneCh:        doneCh,
		Cleanup:       combinedCleanup,
	}

	m.mu.Lock()
	if _, exists := m.processes[task.ID]; exists {
		m.mu.Unlock()
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		_ = cmd.Wait()
		combinedCleanup()
		return fmt.Errorf("任务 %s 当前已在运行中", task.ID)
	}
	m.processes[task.ID] = instance
	m.mu.Unlock()

	if nativeContinuation {
		if t, _ := store.GetStore().GetTask(task.ID); t == nil {
			_ = store.GetStore().SaveTask(task)
		}
	}

	transcript := newStreamTranscriptWithEngine(executionID, "deepseek", instance.StartTime)
	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		if task.NativeSessionID != "" && t.NativeSessionID == "" {
			t.NativeSessionID = task.NativeSessionID
		}
		t.ChatHistory = append(t.ChatHistory, transcript.snapshot())
		t.Status = model.StatusRunning
		t.PendingApproval = nil
		t.ActionPending = ""
		t.CurrentExecutionID = executionID
		t.CurrentStage = "🚀 DeepSeek Harness (sdk-preset) 已启动，正在处理..."
		t.LogSummary = append(t.LogSummary, fmt.Sprintf("🚀 [%s] 模型引擎 deepseek (PID: %d, route: %s/%s) 已就绪并开始运行", time.Now().Format("15:04:05"), cmd.Process.Pid, launchCfg.Provider, launchCfg.Model))
	})
	notifyStreamPublished()

	safego.Go(func() {
		waitErr := m.driveDeepSeekSDKSession(task, instance, cmd, stdinPipe, stdoutPipe, stderrPipe, launchCfg, permMode, promptMsg, idleTimeout, maxDuration, transcript)
		m.finalizeExecution(task, instance, cmd.Dir, transcript.snapshot(), waitErr)
	})

	return nil
}

func (m *ExecutorManager) driveDeepSeekSDKSession(
	task *model.Task,
	instance *ProcessInstance,
	cmd *exec.Cmd,
	stdinPipe io.WriteCloser,
	stdoutPipe io.ReadCloser,
	stderrPipe io.ReadCloser,
	launchCfg deepseekclient.SDKLaunchConfig,
	permMode, promptMsg string,
	idleTimeout, maxDuration time.Duration,
	transcript *streamTranscript,
) error {
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()

	go func() {
		select {
		case <-instance.CancelCh:
			runCancel()
		case <-runCtx.Done():
		}
	}()

	rpc := newDSHRPCConn(stdinPipe)
	defer rpc.Close()

	// Collect meaningful stderr lines separately from JSON-RPC stdout frames.
	var stderrMu sync.Mutex
	var stderrLines []string
	stderrDone := make(chan struct{})
	safego.Go(func() {
		defer close(stderrDone)
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 16*1024), 512*1024)
		for scanner.Scan() {
			ln := strings.TrimSpace(scanner.Text())
			if ln == "" || isIgnorableRuntimeLogLine(ln) {
				continue
			}
			stderrMu.Lock()
			if len(stderrLines) >= 24 {
				stderrLines = stderrLines[1:]
			}
			stderrLines = append(stderrLines, ln)
			stderrMu.Unlock()
		}
	})

	var targetMu sync.RWMutex
	targetSessionID := task.NativeSessionID
	getTargetSID := func() string {
		targetMu.RLock()
		defer targetMu.RUnlock()
		return targetSessionID
	}
	setTargetSID := func(sid string) {
		targetMu.Lock()
		targetSessionID = sid
		targetMu.Unlock()
	}

	var toolCallsMu sync.Mutex
	toolCalls := make(map[string]dshToolCallSnapshot)
	var transcriptMu sync.Mutex
	var activeApprovals atomic.Int32
	activityCh := make(chan struct{}, 1)
	signalActivity := func() {
		select {
		case activityCh <- struct{}{}:
		default:
		}
	}

	type cmdCompletion struct {
		FinishReason  string
		FinalResponse string
	}
	var cmdCompleteMu sync.Mutex
	cmdWaiters := make(map[string]chan cmdCompletion)
	completedCmds := make(map[string]cmdCompletion)
	registerCmdWaiter := func(cmdID string) chan cmdCompletion {
		ch := make(chan cmdCompletion, 1)
		cmdCompleteMu.Lock()
		if comp, ok := completedCmds[cmdID]; ok {
			delete(completedCmds, cmdID)
			cmdCompleteMu.Unlock()
			ch <- comp
			close(ch)
			return ch
		}
		cmdWaiters[cmdID] = ch
		cmdCompleteMu.Unlock()
		return ch
	}

	var approvalsWG sync.WaitGroup
	var dirty atomic.Bool
	stdoutDone := make(chan error, 1)

	// Periodically flush UI updates while transcript is dirty.
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	pumpStop := make(chan struct{})
	defer close(pumpStop)
	safego.Go(func() {
		for {
			select {
			case <-pumpStop:
				return
			case <-ticker.C:
				if dirty.Swap(false) {
					transcriptMu.Lock()
					snap := transcript.snapshot()
					transcriptMu.Unlock()
					m.publishExecutionProgress(task.ID, instance.ExecutionID, snap)
				}
			}
		}
	})

	safego.Go(func() {
		scanner := bufio.NewScanner(stdoutPipe)
		scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var frame struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(line), &frame); err != nil {
				continue
			}

			// Response to client->server request
			if len(frame.ID) > 0 && frame.Method == "" {
				var idStr string
				if json.Unmarshal(frame.ID, &idStr) != nil {
					idStr = strings.TrimSpace(string(frame.ID))
				}
				rpc.deliverResponse(idStr, frame.Result, frame.Error)
				continue
			}

			// Server->client request
			if len(frame.ID) > 0 && frame.Method != "" {
				rawID := append(json.RawMessage(nil), frame.ID...)
				method := frame.Method
				paramsRaw := append(json.RawMessage(nil), frame.Params...)
				approvalsWG.Add(1)
				safego.Go(func() {
					defer approvalsWG.Done()
					switch method {
					case "approval/request":
						activeApprovals.Add(1)
						defer activeApprovals.Add(-1)
						var reqParams struct {
							SessionID string `json:"sessionId"`
							ToolName  string `json:"toolName"`
							CallID    string `json:"callId"`
							Reason    string `json:"reason"`
						}
						_ = json.Unmarshal(paramsRaw, &reqParams)
						toolCallsMu.Lock()
						snap := toolCalls[reqParams.CallID]
						toolCallsMu.Unlock()
						tName := strings.TrimSpace(reqParams.ToolName)
						if tName == "" {
							tName = snap.Name
						}
						decision, _, decErr := m.RequestToolApproval(runCtx, ToolApprovalInput{
							TaskID:   task.ID,
							Engine:   "deepseek",
							ToolName: tName,
							Command:  snap.Command,
							Summary:  strings.TrimSpace(reqParams.Reason),
							RawInput: snap.RawArgs,
						})
						outcome := "rejected"
						if runCtx.Err() != nil {
							outcome = "cancelled"
						} else if decErr == nil && decision == DecisionAllow {
							outcome = "allowed-once"
						}
						_ = rpc.ReplyResult(rawID, map[string]string{"outcome": outcome})
						signalActivity()
					case "user-question/ask":
						transcriptMu.Lock()
						transcript.log("ℹ️ DeepSeek 发起交互式提问，当前远程模式已自动取消该提问", time.Now())
						transcriptMu.Unlock()
						dirty.Store(true)
						_ = rpc.ReplyResult(rawID, map[string]any{"cancelled": true})
					default:
						_ = rpc.ReplyError(rawID, -32601, "unsupported server request: "+method)
					}
				})
				continue
			}

			// Notification
			switch frame.Method {
			case "session.event":
				var notif struct {
					SessionID string         `json:"sessionId"`
					Event     map[string]any `json:"event"`
				}
				if json.Unmarshal(frame.Params, &notif) != nil {
					continue
				}
				if expected := getTargetSID(); expected != "" && notif.SessionID != expected {
					continue
				}
				signalActivity()
				transcriptMu.Lock()
				callID, toolName, rawArgs := transcript.consumeDeepSeekSDKEvent(notif.Event, time.Now())
				transcriptMu.Unlock()
				if callID != "" {
					toolCallsMu.Lock()
					toolCalls[callID] = dshToolCallSnapshot{
						Name:    toolName,
						RawArgs: rawArgs,
						Command: extractCommandFromRawArgs(rawArgs),
					}
					toolCallsMu.Unlock()
				}
				dirty.Store(true)

			case "session.query.completed":
				var notif struct {
					SessionID     string `json:"sessionId"`
					CommandID     string `json:"commandId"`
					FinishReason  string `json:"finishReason"`
					FinalResponse string `json:"finalResponse"`
				}
				if json.Unmarshal(frame.Params, &notif) == nil && notif.CommandID != "" {
					comp := cmdCompletion{
						FinishReason:  notif.FinishReason,
						FinalResponse: notif.FinalResponse,
					}
					cmdCompleteMu.Lock()
					ch, ok := cmdWaiters[notif.CommandID]
					if ok {
						delete(cmdWaiters, notif.CommandID)
					} else {
						completedCmds[notif.CommandID] = comp
					}
					cmdCompleteMu.Unlock()
					if ok {
						ch <- comp
						close(ch)
					}
					signalActivity()
				}

			case "session.status":
				signalActivity()
			}
		}
		cmdCompleteMu.Lock()
		for id, ch := range cmdWaiters {
			delete(cmdWaiters, id)
			close(ch)
		}
		cmdCompleteMu.Unlock()
		rpc.Close()
		stdoutDone <- scanner.Err()
	})

	initCtx, initCancel := context.WithTimeout(runCtx, 25*time.Second)
	initParams := map[string]any{
		"cwd":              cmd.Dir,
		"provider":         launchCfg.Provider,
		"model":            launchCfg.Model,
		"approvalRequests": true,
	}
	if launchCfg.ReasoningEffort != "" {
		initParams["reasoningEffort"] = launchCfg.ReasoningEffort
	}
	_, initErr := rpc.Call(initCtx, "initialize", initParams)
	initCancel()
	if initErr != nil && launchCfg.ReasoningEffort != "" && strings.Contains(initErr.Error(), "UNSUPPORTED_REASONING_EFFORT") {
		delete(initParams, "reasoningEffort")
		retryCtx, retryCancel := context.WithTimeout(runCtx, 25*time.Second)
		_, initErr = rpc.Call(retryCtx, "initialize", initParams)
		retryCancel()
	}

	var runErr error
	if initErr != nil {
		runErr = initErr
	} else {
		sessionID := task.NativeSessionID
		isResume := sessionID != ""
		if !isResume {
			sessionID = "session-" + newUUIDv4()
			setTargetSID(sessionID)
		}

		if isResume {
			resCtx, resCancel := context.WithTimeout(runCtx, 20*time.Second)
			_, resErr := rpc.Call(resCtx, "session/resume", map[string]any{
				"sessionId":      sessionID,
				"permissionMode": permMode,
			})
			resCancel()
			if resErr != nil {
				runErr = resErr
			}
		}

		if runErr == nil {
			qCtx, qCancel := context.WithTimeout(runCtx, 20*time.Second)
			qRaw, qErr := rpc.Call(qCtx, "session/query", map[string]any{
				"sessionId": sessionID,
				"contentBlocks": []map[string]any{
					{"type": "text", "text": promptMsg},
				},
			})
			qCancel()
			if qErr != nil {
				runErr = qErr
			} else {
				syncDeepSeekSessionID(task, sessionID)

				var qResp struct {
					Kind      string `json:"kind"`
					Execution *struct {
						CommandID string `json:"commandId"`
						Result    *struct {
							Kind string `json:"kind"`
							Text string `json:"text"`
						} `json:"result"`
					} `json:"execution"`
				}
				_ = json.Unmarshal(qRaw, &qResp)

				var cmdCh chan cmdCompletion
				if qResp.Kind == "command" && qResp.Execution != nil && qResp.Execution.CommandID != "" {
					cmdCh = registerCmdWaiter(qResp.Execution.CommandID)
				}

				waitErrCh := make(chan error, 1)
				safego.Go(func() {
					_, wErr := rpc.Call(runCtx, "session/wait", map[string]any{
						"sessionId": sessionID,
					})
					waitErrCh <- wErr
				})

				var idleTimer *time.Timer
				var idleC <-chan time.Time
				if idleTimeout > 0 {
					idleTimer = time.NewTimer(idleTimeout)
					defer idleTimer.Stop()
					idleC = idleTimer.C
				}
				resetIdle := func() {
					if idleTimer == nil {
						return
					}
					if !idleTimer.Stop() {
						select {
						case <-idleTimer.C:
						default:
						}
					}
					idleTimer.Reset(idleTimeout)
				}

				var maxTimer *time.Timer
				var maxC <-chan time.Time
				if maxDuration > 0 {
					maxTimer = time.NewTimer(maxDuration)
					defer maxTimer.Stop()
					maxC = maxTimer.C
				}
				deferMax := func() {
					if maxTimer == nil {
						return
					}
					grace := time.Second
					if maxDuration < grace {
						grace = maxDuration
					}
					if !maxTimer.Stop() {
						select {
						case <-maxTimer.C:
						default:
						}
					}
					maxTimer.Reset(grace)
				}

				waitDone := false
				cmdDone := cmdCh == nil
				for !waitDone || !cmdDone {
					select {
					case wErr := <-waitErrCh:
						waitDone = true
						if wErr != nil {
							runErr = wErr
							cmdDone = true
						}
					case comp, ok := <-cmdCh:
						cmdDone = true
						if ok {
							if comp.FinishReason == "error" && comp.FinalResponse != "" {
								runErr = errors.New(comp.FinalResponse)
							} else if comp.FinalResponse != "" {
								transcriptMu.Lock()
								transcript.result(comp.FinalResponse, time.Now())
								transcriptMu.Unlock()
								dirty.Store(true)
							}
						}
					case <-activityCh:
						resetIdle()
					case <-idleC:
						if activeApprovals.Load() > 0 {
							resetIdle()
							continue
						}
						runErr = fmt.Errorf("%w (%s 无新输出，已自动终止子进程)", ErrIdleTimeout, idleTimeout.Round(time.Second))
						waitDone = true
						cmdDone = true
					case <-maxC:
						if activeApprovals.Load() > 0 {
							deferMax()
							continue
						}
						runErr = fmt.Errorf("%w (已达单轮总时长上限 %s，已自动终止子进程)", ErrMaxDuration, maxDuration.Round(time.Second))
						waitDone = true
						cmdDone = true
					case <-instance.CancelCh:
						waitDone = true
						cmdDone = true
					}
				}
			}
		}
	}

	// Best-effort graceful RPC shutdown before terminating process if needed.
	if instance.StopRequested.Load() {
		_ = rpc.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      "airhelm-shutdown",
			"method":  "shutdown",
			"params":  map[string]any{},
		})
	} else if initErr == nil && runErr == nil {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = rpc.Call(shutCtx, "shutdown", map[string]any{})
		shutCancel()
	}
	rpc.Close()

	// Always bound cmd.Wait() so a hung child after shutdown cannot leak the execution slot.
	waitProcDone := make(chan error, 1)
	safego.Go(func() {
		waitProcDone <- cmd.Wait()
	})
	var procErr error
	select {
	case procErr = <-waitProcDone:
	case <-time.After(1500 * time.Millisecond):
		_ = syscall.Kill(-instance.PGID, syscall.SIGTERM)
		select {
		case procErr = <-waitProcDone:
		case <-time.After(1500 * time.Millisecond):
			_ = syscall.Kill(-instance.PGID, syscall.SIGKILL)
			procErr = <-waitProcDone
		}
	}
	if runErr == nil && procErr != nil {
		runErr = procErr
	}

	select {
	case <-stdoutDone:
	case <-time.After(500 * time.Millisecond):
	}
	select {
	case <-stderrDone:
	case <-time.After(500 * time.Millisecond):
	}
	approvalsWG.Wait()

	if dirty.Swap(false) {
		transcriptMu.Lock()
		snap := transcript.snapshot()
		transcriptMu.Unlock()
		m.publishExecutionProgress(task.ID, instance.ExecutionID, snap)
	}

	transcriptMu.Lock()
	transcriptErr := transcript.err
	transcriptMu.Unlock()

	if transcriptErr != "" && (runErr == nil || isGenericExitStatusError(runErr)) {
		runErr = fmt.Errorf("%s", transcriptErr)
	}
	if runErr != nil && (isGenericExitStatusError(runErr) || strings.Contains(runErr.Error(), "JSON-RPC transport closed")) {
		stderrMu.Lock()
		linesCopy := append([]string(nil), stderrLines...)
		stderrMu.Unlock()
		if len(linesCopy) > 0 {
			runErr = fmt.Errorf("%s", strings.Join(linesCopy, "\n"))
		}
	}
	if runErr == nil && getTargetSID() != "" {
		workPath := task.RepoPath
		if workPath == "" {
			workPath = task.WorktreePath
		}
		_ = discovery.RegisterNativeSession("deepseek", getTargetSID(), task.Title, workPath, time.Now())
	}
	return runErr
}

func syncDeepSeekSessionID(task *model.Task, sid string) {
	if sid == "" || sid == task.NativeSessionID {
		return
	}
	task.NativeSessionID = sid
	log.Printf("🔗 捕捉到模型底层会话 (deepseek: %s)，正在反向同步至原生宿主元数据...", sid)
	_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
		t.NativeSessionID = sid
	})
	workPath := task.RepoPath
	if workPath == "" {
		workPath = task.WorktreePath
	}
	_ = discovery.RegisterNativeSession("deepseek", sid, task.Title, workPath, time.Now())
}

func extractCommandFromRawArgs(raw string) string {
	if raw == "" {
		return ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		return ""
	}
	for _, k := range []string{"command", "cmd", "script", "input"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
