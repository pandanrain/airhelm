package brokerclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/local/codebuddyclient"
	"github.com/pandanrain/airhelm/local/codexclient"
	"github.com/pandanrain/airhelm/local/config"
	agentctx "github.com/pandanrain/airhelm/local/context"
	"github.com/pandanrain/airhelm/local/creds"
	"github.com/pandanrain/airhelm/local/deepseekclient"
	"github.com/pandanrain/airhelm/local/discovery"
	"github.com/pandanrain/airhelm/local/doctor"
	"github.com/pandanrain/airhelm/local/executor"
	"github.com/pandanrain/airhelm/local/hubclient"
	"github.com/pandanrain/airhelm/local/ingress"
	"github.com/pandanrain/airhelm/local/model"
	"github.com/pandanrain/airhelm/local/orch"
	"github.com/pandanrain/airhelm/local/paths"
	"github.com/pandanrain/airhelm/local/plugins"
	"github.com/pandanrain/airhelm/local/safego"
	"github.com/pandanrain/airhelm/local/store"
	"github.com/pandanrain/airhelm/local/worktree"
	"github.com/pandanrain/airhelm/proto"
)

func (c *BrokerClient) getCachedNativeSessions(activeSubscribed map[string]bool) []*model.Task {
	var discovered []*model.Task
	if c != nil {
		c.nativeScanMu.Lock()
		needsScan := c.lastNativeScanTime.IsZero() || time.Since(c.lastNativeScanTime) >= 10*time.Minute
		if needsScan && !c.nativeScanDone {
			c.cachedNativeSessions = discovery.ScanNativeSessions(100)
			c.lastNativeScanTime = time.Now()
			c.nativeScanDone = true
		} else if needsScan && !c.nativeScanInFlight {
			c.nativeScanInFlight = true
			safego.Go(func() {
				scanned := discovery.ScanNativeSessions(100)
				c.nativeScanMu.Lock()
				c.cachedNativeSessions = scanned
				c.lastNativeScanTime = time.Now()
				c.nativeScanDone = true
				c.nativeScanInFlight = false
				c.nativeScanMu.Unlock()
				c.TriggerFastSync()
			})
		}
		discovered = append([]*model.Task(nil), c.cachedNativeSessions...)
		c.nativeScanMu.Unlock()
	} else {
		discovered = discovery.ScanNativeSessions(100)
	}

	seen := make(map[string]bool, len(discovered))
	snapshots := make([]*model.Task, 0, len(discovered))
	for _, task := range discovered {
		if task == nil || store.GetStore().IsTaskDeleted(task.ID) || store.GetStore().IsTaskDeleted(task.NativeSessionID) {
			continue
		}
		projection := *task
		projection.ChatHistory = nil
		snapshots = append(snapshots, &projection)
		seen[task.ID] = true
	}
	if c != nil {
		_, api := c.nativeClients()
		if api != nil {
			func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				for _, job := range c.nativeJobs(ctx, api) {
					id := "codebuddy:" + job.SessionID
					if job.SessionID == "" || seen[id] || store.GetStore().IsTaskDeleted(id) {
						continue
					}
					title := job.Name
					if title == "" {
						title = "CodeBuddy 后台会话"
					}
					snapshots = append(snapshots, &model.Task{
						ID: id, NativeSessionID: job.SessionID, SourceType: "native_session", SourceID: job.SessionID,
						Engine: "codebuddy", Title: title, RepoPath: job.Cwd, IsExternalMirror: true,
						CreatedAt: time.UnixMilli(job.StartedAt), UpdatedAt: time.UnixMilli(job.UpdatedAt), Status: model.StatusFinished,
					})
					seen[id] = true
				}
			}()
		}
	}
	for id := range activeSubscribed {
		if seen[id] || !model.IsNativeTaskID(id) || store.GetStore().IsTaskDeleted(id) || store.GetStore().IsTaskDeleted(model.StripEnginePrefix(id)) {
			continue
		}
		engine, session, _ := strings.Cut(id, ":")
		if fi, err := os.Stat(discovery.FindNativeSessionPath(engine, session)); err == nil {
			snapshots = append(snapshots, &model.Task{
				ID: id, NativeSessionID: session, SourceType: "native_session", SourceID: session,
				IsExternalMirror: true, Engine: model.NormalizeEngine(engine), Status: model.StatusFinished,
				CreatedAt: fi.ModTime(), UpdatedAt: fi.ModTime(),
			})
		}
	}
	for _, task := range snapshots {
		subscribed := activeSubscribed[task.ID]
		trackedRunning := c.isTrackedRunningNative(task.ID) || task.Status == model.StatusRunning
		if subscribed {
			if history, status, stage, err := discovery.InspectNativeSession(task.Engine, task.NativeSessionID); err == nil {
				task.ChatHistory, task.Status, task.CurrentStage = history, status, stage
				task.NativeHistoryReady = true
			}
		} else if trackedRunning {
			if _, status, stage, err := discovery.InspectNativeSession(task.Engine, task.NativeSessionID); err == nil {
				task.Status, task.CurrentStage = status, stage
				if c != nil && status != model.StatusRunning {
					c.updateCachedNativeStatus(task.ID, status, stage)
				}
			}
		}
		c.refreshNativeProjection(task, subscribed || c.isCodexQueueWatched(task.ID))
		if subscribed && c != nil && c.cfg != nil {
			c.syncNativeAssets(task)
		}
	}
	return snapshots
}

type HeartbeatRequest = proto.HeartbeatRequest
type HeartbeatResponse = proto.HeartbeatResponse

type BrokerClient struct {
	nativeMu      sync.Mutex
	sharedCodex   *codexclient.Client
	codeBuddyJobs *codebuddyclient.JobsClient
	codexHistory  map[string]*codexHistory
	jobs          []codebuddyclient.Job
	jobsFetchedAt time.Time
	jobsFetching  bool

	nativeAssets           map[nativeAssetKey]nativeAsset
	failedNativeAssetPaths map[string]bool
	nativeDiffMu           sync.Mutex
	nativeDiffCache        map[string]cachedNativeDiff
	nativeDiffInFlight     map[string]bool

	cfg          *config.AgentConfig
	ingressMgr   *ingress.IngressManager
	token        string
	tokenMu      sync.RWMutex
	enrollToken  string
	enrollMu     sync.RWMutex
	deviceID     string
	httpClient   *http.Client
	updateClient *http.Client
	agentRuntime *proto.AgentRuntimeInfo
	updateAgent  func(proto.AgentUpdateOrder) error
	ackMu        sync.Mutex
	ackQueue     []model.ActionACK

	// 动作去重与在途追踪
	inFlightMu    sync.Mutex
	inFlightActs  map[string]bool
	completedACKs map[string]model.ActionACK

	// 单会话严格 FIFO 顺序处理队列与安全关闭防并发崩溃
	taskQueuesMu   sync.Mutex
	taskQueues     map[string]*taskActionQueue
	deletedTaskIDs map[string]bool

	// 模型流式输出与状态变动节流触发通道
	notifySyncCh chan struct{}
	urgentSyncCh chan struct{}
	heartbeatMu  sync.Mutex

	// 本地数据源插件 (~/.airhelm/plugins) 轻量级缓存与实时响应
	sourcesMu            sync.Mutex
	lastPluginsScan      time.Time
	cachedSourcePlugins  []model.SourcePluginDescriptor
	cachedSourceItems    map[string][]model.SourceItem
	pendingSourceResults []model.SourceQueryResult

	// 本地健康体检 (airhelm doctor) 缓存
	doctorMu        sync.RWMutex
	lastDoctorCheck time.Time
	cachedDoctor    *doctor.DoctorReport
	doctorInFlight  bool

	// 低频静态元信息增量同步控制
	metaMu         sync.Mutex
	lastMetaDigest string
	lastMetaSentAt time.Time
	forceMetaSync  bool

	// 驱动引擎与模型缓存 (避免心跳高频探测)
	enginesMu         sync.Mutex
	engineRefreshMu   sync.Mutex
	cachedEngines     []config.EngineInfo
	lastEngineScan    time.Time
	engineModelWarmup bool

	// 原生会话自动出队防重：投影轮询可能高频命中同一个空闲快照。
	queueAdvanceMu sync.Mutex
	queueAdvancing map[string]bool
	queueStartMu   sync.Mutex

	// 多 Agent 协作编排管理器（由守护进程启动时注入）
	orchMu          sync.RWMutex
	orchMgr         *orch.Manager
	queueStartAt    map[string]time.Time
	codexQueueMu    sync.RWMutex
	codexQueueWatch map[string]bool

	// 原生会话扫描缓存 (按实例隔离，避免多实例/单元测试串扰)
	nativeScanMu         sync.Mutex
	cachedNativeSessions []*model.Task
	lastNativeScanTime   time.Time
	nativeScanDone       bool
	nativeScanInFlight   bool

	// 当前由 Web/移动端在控制台打开并活跃订阅的任务 (按需定向流式)
	activeSubscribedTasks   map[string]bool
	activeSubscribedTasksMu sync.RWMutex
	trackedRunningNative    map[string]bool
	hasRunningNativeTask    bool
	hasRunningManagedTask   bool

	// 外部任务事件通知（Webhook / 飞书 / Slack / Discord）状态变更去重
	notifyMu       sync.Mutex
	notifySeeded   bool
	lastTaskStatus map[string]model.TaskStatus

	// 群聊回调状态去重 (replyMessageID -> last status)
	roomReportedMu sync.Mutex
	roomReported   map[string]string
}

func (c *BrokerClient) GetActiveSubscribedTaskIDs() []string {
	c.activeSubscribedTasksMu.RLock()
	defer c.activeSubscribedTasksMu.RUnlock()
	res := make([]string, 0, len(c.activeSubscribedTasks))
	for id, active := range c.activeSubscribedTasks {
		if active {
			res = append(res, id)
		}
	}
	return res
}

func (c *BrokerClient) GetActiveSubscribedTaskMap() map[string]bool {
	c.activeSubscribedTasksMu.RLock()
	defer c.activeSubscribedTasksMu.RUnlock()
	res := make(map[string]bool, len(c.activeSubscribedTasks))
	for id, active := range c.activeSubscribedTasks {
		if active {
			res[id] = true
		}
	}
	return res
}

func (c *BrokerClient) SetActiveSubscribedTasks(taskIDs []string) bool {
	c.activeSubscribedTasksMu.Lock()
	defer c.activeSubscribedTasksMu.Unlock()

	newMap := make(map[string]bool, len(taskIDs))
	for _, id := range taskIDs {
		if id != "" {
			newMap[id] = true
		}
	}

	// 检查是否有新订阅的任务加入 (例如用户刚在前端打开了某会话)
	hasNew := false
	for id := range newMap {
		if !c.activeSubscribedTasks[id] {
			hasNew = true
			break
		}
	}
	c.activeSubscribedTasks = newMap
	return hasNew
}

func (c *BrokerClient) isTrackedRunningNative(taskID string) bool {
	if c == nil || taskID == "" {
		return false
	}
	c.activeSubscribedTasksMu.RLock()
	defer c.activeSubscribedTasksMu.RUnlock()
	return c.trackedRunningNative[taskID]
}

func (c *BrokerClient) trackRunningNative(taskID string) {
	if c == nil || taskID == "" || !model.IsNativeTaskID(taskID) {
		return
	}
	c.activeSubscribedTasksMu.Lock()
	if c.trackedRunningNative == nil {
		c.trackedRunningNative = make(map[string]bool)
	}
	c.trackedRunningNative[taskID] = true
	c.activeSubscribedTasksMu.Unlock()
}

func (c *BrokerClient) GetTrackedRunningNativeIDs() []string {
	if c == nil {
		return nil
	}
	c.activeSubscribedTasksMu.RLock()
	defer c.activeSubscribedTasksMu.RUnlock()
	if len(c.trackedRunningNative) == 0 {
		return nil
	}
	res := make([]string, 0, len(c.trackedRunningNative))
	for id, active := range c.trackedRunningNative {
		if active {
			res = append(res, id)
		}
	}
	return res
}

func (c *BrokerClient) syncTrackedRunningNative(tasks []*model.Task) {
	if c == nil {
		return
	}
	next := make(map[string]bool)
	for _, t := range tasks {
		if t != nil && t.ID != "" && (t.IsExternalMirror || model.IsNativeTaskID(t.ID)) && t.Status == model.StatusRunning {
			next[t.ID] = true
		}
	}
	c.activeSubscribedTasksMu.Lock()
	c.trackedRunningNative = next
	c.activeSubscribedTasksMu.Unlock()
}

func (c *BrokerClient) updateCachedNativeStatus(taskID string, status model.TaskStatus, stage string) {
	if c == nil || taskID == "" {
		return
	}
	c.nativeScanMu.Lock()
	defer c.nativeScanMu.Unlock()
	for _, ns := range c.cachedNativeSessions {
		if ns != nil && ns.ID == taskID {
			ns.Status = status
			ns.CurrentStage = stage
			break
		}
	}
}

func (c *BrokerClient) GetOrRefreshDoctor(force bool) *doctor.DoctorReport {
	c.doctorMu.RLock()
	rep := c.cachedDoctor
	last := c.lastDoctorCheck
	inFlight := c.doctorInFlight
	c.doctorMu.RUnlock()

	if !force && (rep != nil || !last.IsZero()) && time.Since(last) < 45*time.Second {
		return rep
	}

	if force {
		newRep := doctor.RunDoctor(proto.Version)
		c.doctorMu.Lock()
		c.cachedDoctor = newRep
		c.lastDoctorCheck = time.Now()
		c.doctorInFlight = false
		c.doctorMu.Unlock()
		return newRep
	}

	if !inFlight {
		c.doctorMu.Lock()
		if !c.doctorInFlight && (c.cachedDoctor == nil || time.Since(c.lastDoctorCheck) >= 45*time.Second) {
			wasEmpty := c.cachedDoctor == nil
			c.doctorInFlight = true
			safego.Go(func() {
				newRep := doctor.RunDoctor(proto.Version)
				c.doctorMu.Lock()
				c.cachedDoctor = newRep
				c.lastDoctorCheck = time.Now()
				c.doctorInFlight = false
				c.doctorMu.Unlock()
				if wasEmpty {
					c.metaMu.Lock()
					c.forceMetaSync = true
					c.metaMu.Unlock()
					c.TriggerFastSync()
				}
			})
		}
		c.doctorMu.Unlock()
	}
	return rep
}

// GetEngines returns a snapshot for the heartbeat without blocking on provider calls.
// When dynamic model catalogs are missing or stale, it triggers a deduplicated background warmup.
func (c *BrokerClient) GetEngines() []config.EngineInfo {
	c.enginesMu.Lock()
	if time.Since(c.lastEngineScan) >= 2*time.Minute || len(c.cachedEngines) == 0 {
		engines := c.cfg.DiscoverEngines()
		c.retainEngineQuotas(engines, "")
		c.cachedEngines = engines
		c.lastEngineScan = time.Now()
	}
	snapshot := append([]config.EngineInfo(nil), c.cachedEngines...)
	needWarmup := !c.engineModelWarmup && config.HasStaleDynamicModelCache(snapshot)
	if needWarmup {
		c.engineModelWarmup = true
	}
	c.enginesMu.Unlock()

	if needWarmup {
		safego.Go(func() {
			defer func() {
				c.enginesMu.Lock()
				c.engineModelWarmup = false
				c.enginesMu.Unlock()
			}()
			codex, _ := c.nativeClients()
			probed := c.cfg.ProbeEngineModels(codex, "", false)
			c.enginesMu.Lock()
			c.retainEngineQuotas(probed, "")
			c.cachedEngines = probed
			c.lastEngineScan = time.Now()
			c.enginesMu.Unlock()
			c.TriggerFastSync()
		})
	}
	return snapshot
}

// retainEngineQuotas runs under enginesMu. A probe supplies the refreshed engine's new snapshot.
func (c *BrokerClient) retainEngineQuotas(engines []config.EngineInfo, refreshedEngine string) {
	for i := range engines {
		engine := &engines[i]
		if engine.Value == refreshedEngine {
			continue
		}
		for _, previous := range c.cachedEngines {
			if previous.Value == engine.Value && previous.Account == engine.Account &&
				previous.Available == engine.Available {
				if previous.CheckedAt != "" {
					engine.Balance = previous.Balance
					engine.BalanceType = previous.BalanceType
					engine.QuotaDetails = previous.QuotaDetails
					engine.CheckedAt = previous.CheckedAt
					engine.BalanceSource = previous.BalanceSource
				}
				if engine.ModelsSource == "" && previous.ModelsSource != "" && len(previous.Models) > 0 {
					engine.Models = append([]config.EngineModelOption(nil), previous.Models...)
					engine.ModelsSource = previous.ModelsSource
					if engine.Model == "" {
						engine.Model = previous.Model
					}
				}
				break
			}
		}
	}
}

func (c *BrokerClient) refreshEngineQuotas(engine string) {
	c.engineRefreshMu.Lock()
	defer c.engineRefreshMu.Unlock()

	codex, _ := c.nativeClients()
	engines := c.cfg.ProbeEngineQuotas(codex, engine)
	c.enginesMu.Lock()
	if engine != "" {
		c.retainEngineQuotas(engines, engine)
	}
	c.cachedEngines = engines
	c.lastEngineScan = time.Now()
	c.enginesMu.Unlock()
}

func (c *BrokerClient) removeCachedNativeSession(taskID, nativeSessionID string) {
	if c == nil {
		return
	}
	c.nativeScanMu.Lock()
	defer c.nativeScanMu.Unlock()
	if len(c.cachedNativeSessions) == 0 {
		return
	}
	bare := model.StripEnginePrefix(taskID)
	filtered := make([]*model.Task, 0, len(c.cachedNativeSessions))
	for _, ns := range c.cachedNativeSessions {
		if ns == nil {
			continue
		}
		if ns.ID == taskID || (bare != "" && (ns.ID == bare || model.StripEnginePrefix(ns.ID) == bare)) {
			continue
		}
		if nativeSessionID != "" && (ns.NativeSessionID == nativeSessionID || ns.ID == nativeSessionID) {
			continue
		}
		filtered = append(filtered, ns)
	}
	c.cachedNativeSessions = filtered
}

func (c *BrokerClient) invalidateNativeScanCache() {
	if c == nil {
		return
	}
	c.nativeScanMu.Lock()
	c.lastNativeScanTime = time.Time{}
	c.nativeScanMu.Unlock()
}

type taskActionQueue struct {
	ch        chan *model.ActionCommand
	done      chan struct{}
	closeOnce sync.Once
}

func (q *taskActionQueue) close() {
	if q != nil {
		q.closeOnce.Do(func() { close(q.done) })
	}
}

func (c *BrokerClient) enqueueTaskAction(taskID string, act *model.ActionCommand) bool {
	c.taskQueuesMu.Lock()
	if c.deletedTaskIDs != nil && (c.deletedTaskIDs[taskID] || c.deletedTaskIDs[model.StripEnginePrefix(taskID)]) {
		c.taskQueuesMu.Unlock()
		return false
	}
	if store.GetStore().IsTaskDeleted(taskID) || store.GetStore().IsTaskDeleted(model.StripEnginePrefix(taskID)) {
		c.taskQueuesMu.Unlock()
		return false
	}
	if c.taskQueues == nil {
		c.taskQueues = make(map[string]*taskActionQueue)
	}
	q, ok := c.taskQueues[taskID]
	if !ok {
		q = &taskActionQueue{
			ch:   make(chan *model.ActionCommand, 200),
			done: make(chan struct{}),
		}
		c.taskQueues[taskID] = q
		go c.runTaskQueueWorker(taskID, q)
	}
	select {
	case q.ch <- act:
		c.taskQueuesMu.Unlock()
		return true
	case <-q.done:
		c.taskQueuesMu.Unlock()
		return false
	default:
		c.taskQueuesMu.Unlock()
		select {
		case q.ch <- act:
			return true
		case <-q.done:
			return false
		}
	}
}

func (c *BrokerClient) closeTaskQueue(taskID string) {
	c.taskQueuesMu.Lock()
	defer c.taskQueuesMu.Unlock()
	if c.deletedTaskIDs == nil {
		c.deletedTaskIDs = make(map[string]bool)
	}
	c.deletedTaskIDs[taskID] = true
	if bare := model.StripEnginePrefix(taskID); bare != "" {
		c.deletedTaskIDs[bare] = true
	}
	if q, ok := c.taskQueues[taskID]; ok {
		delete(c.taskQueues, taskID)
		q.close()
		// 消费排队中的残留指令并回执，避免指令悬空（不关闭 q.ch，彻底杜绝并发 send on closed channel）
		drained := false
		for !drained {
			select {
			case act := <-q.ch:
				if act != nil {
					c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", "任务已被删除")
					c.inFlightMu.Lock()
					delete(c.inFlightActs, act.ID)
					c.inFlightMu.Unlock()
				}
			default:
				drained = true
			}
		}
	}
}

func (c *BrokerClient) runTaskQueueWorker(taskID string, q *taskActionQueue) {
	idleTimer := time.NewTimer(2 * time.Minute)
	defer idleTimer.Stop()
	for {
		select {
		case <-q.done:
			return
		case act := <-q.ch:
			select {
			case <-q.done:
				return
			default:
			}
			c.executeActionSerialized(act)
			if !idleTimer.Stop() {
				select {
				case <-idleTimer.C:
				default:
				}
			}
			idleTimer.Reset(2 * time.Minute)
		case <-idleTimer.C:
			c.taskQueuesMu.Lock()
			if cur, ok := c.taskQueues[taskID]; ok && cur == q && len(q.ch) == 0 {
				delete(c.taskQueues, taskID)
				q.close()
				c.taskQueuesMu.Unlock()
				return
			}
			c.taskQueuesMu.Unlock()
			idleTimer.Reset(2 * time.Minute)
		}
	}
}

// TriggerFastSync 触发一次带节流的快速增量心跳同步 (用于模型流式输出更新)
func (c *BrokerClient) TriggerFastSync() {
	if c == nil || c.notifySyncCh == nil {
		return
	}
	select {
	case c.notifySyncCh <- struct{}{}:
	default:
	}
}

// TriggerImmediateSync 触发无流式节流延迟的即时心跳同步 (用于服务端指令唤醒与操作 ACK 回传)
func (c *BrokerClient) TriggerImmediateSync() {
	if c == nil || c.urgentSyncCh == nil {
		return
	}
	select {
	case c.urgentSyncCh <- struct{}{}:
	default:
	}
}

func getStableDeviceID() string {
	idFile := paths.DeviceIDPath()
	if data, err := os.ReadFile(idFile); err == nil && len(bytes.TrimSpace(data)) > 0 {
		return string(bytes.TrimSpace(data))
	}
	hostname, _ := os.Hostname()
	newID := fmt.Sprintf("%s-%d", hostname, time.Now().UnixNano()%1000000)
	_ = os.MkdirAll(filepath.Dir(idFile), 0755)
	_ = os.WriteFile(idFile, []byte(newID), 0644)
	return newID
}

func NewBrokerClient(cfg *config.AgentConfig) *BrokerClient {
	hostname, _ := os.Hostname()
	serverURL := ""
	if cfg != nil {
		serverURL = cfg.RemoteControl.ServerURL
	}
	dc, _ := creds.EnsureDeviceCreds(serverURL, hostname)
	devID := ""
	token := ""
	if dc != nil {
		devID = dc.DeviceID
		token = dc.DeviceSecret
	}
	if devID == "" {
		devID = getStableDeviceID()
	}
	var relayTLS *tls.Config
	if cfg != nil {
		var tlsErr error
		relayTLS, tlsErr = cfg.RemoteControl.BuildTLSConfig()
		if tlsErr != nil {
			log.Printf("[BrokerClient] ⚠️ 加载 tls_ca_file 失败，将使用系统证书池: %v", tlsErr)
		}
	} else {
		relayTLS = &tls.Config{}
	}
	if relayTLS != nil && relayTLS.InsecureSkipVerify {
		log.Printf("[BrokerClient] ⚠️ WARNING: remote_control.insecure_skip_verify is enabled; TLS certificate verification is disabled for %s", serverURL)
	}
	client := &BrokerClient{
		cfg:         cfg,
		ingressMgr:  ingress.NewIngressManager(cfg),
		token:       token,
		enrollToken: strings.TrimSpace(os.Getenv("AIRHELM_ENROLL_TOKEN")),
		deviceID:    devID,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				ForceAttemptHTTP2: false,
				TLSNextProto:      make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
				TLSClientConfig:   relayTLS,
				MaxIdleConns:      10,
				IdleConnTimeout:   30 * time.Second,
				DisableKeepAlives: false,
			},
		},
		ackQueue:       make([]model.ActionACK, 0),
		inFlightActs:   make(map[string]bool),
		completedACKs:  make(map[string]model.ActionACK),
		taskQueues:     make(map[string]*taskActionQueue),
		deletedTaskIDs: make(map[string]bool),
		notifySyncCh:   make(chan struct{}, 1),
		urgentSyncCh:   make(chan struct{}, 1),

		queueAdvancing:        make(map[string]bool),
		queueStartAt:          make(map[string]time.Time),
		codexQueueWatch:       make(map[string]bool),
		activeSubscribedTasks: make(map[string]bool),
		trackedRunningNative:  make(map[string]bool),
	}

	// 挂载执行器流式输出发布钩子，实现模型打字输出时毫秒级快速同步
	executor.SetOnStreamPublished(client.TriggerFastSync)

	// 挂载执行器关键状态跃迁无节流即时同步钩子 (完成/失败/待审批立即上报触发推送)
	executor.SetOnUrgentSync(client.TriggerImmediateSync)

	// 挂载执行器单轮结束钩子，实现任务【队列优先】的自动平滑流转
	executor.SetOnExecutionFinished(client.handleExecutionFinished)

	// 启动预热历史独立持久化的 Action ACK 日志与历史任务快照 (彻底杜绝 daemon 重启后服务端重发导致的重复执行)
	client.completedACKs = store.GetActionJournal().ListCompletedACKs()
	client.ackQueue = store.GetActionJournal().GetPendingACKs()

	tasks, _ := store.GetStore().ListTasks()
	for _, t := range tasks {
		if t != nil && t.LastAction != nil && t.LastAction.ID != "" {
			if _, exists := client.completedACKs[t.LastAction.ID]; !exists {
				status := "ACKED"
				if t.LastAction.Status == "failed" {
					status = "FAILED"
				}
				ack := model.ActionACK{
					ID:        t.LastAction.ID,
					TaskID:    t.ID,
					Action:    t.LastAction.Action,
					Status:    status,
					Error:     t.LastAction.ErrorMessage,
					Timestamp: t.LastAction.CompletedAt.Unix(),
				}
				client.completedACKs[t.LastAction.ID] = ack
				if time.Since(t.LastAction.CompletedAt) < 2*time.Hour {
					client.ackQueue = append(client.ackQueue, ack)
				}
				_ = store.GetActionJournal().RecordActionACK(ack)
			}
		}
	}

	return client
}

func (c *BrokerClient) ReloadToken() string {
	newToken := loadAuthToken()
	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()
	if newToken != "" && newToken != c.token {
		c.token = newToken
		log.Printf("🔑 BrokerClient 凭据已热更新")
	}
	return c.token
}

func (c *BrokerClient) GetToken() string {
	c.tokenMu.RLock()
	defer c.tokenMu.RUnlock()
	return c.token
}

func (c *BrokerClient) GetEnrollToken() string {
	if c == nil {
		return ""
	}
	c.enrollMu.RLock()
	defer c.enrollMu.RUnlock()
	return c.enrollToken
}

func (c *BrokerClient) ClearEnrollToken() {
	if c == nil {
		return
	}
	c.enrollMu.Lock()
	c.enrollToken = ""
	c.enrollMu.Unlock()
}

func loadAuthToken() string {
	if dc, err := creds.EnsureDeviceCreds("", ""); err == nil && dc != nil && dc.DeviceSecret != "" {
		return dc.DeviceSecret
	}
	return ""
}

func (c *BrokerClient) deleteRemoteTaskAssets(taskID string) {
	if c == nil || strings.TrimSpace(taskID) == "" || c.cfg == nil || c.cfg.RemoteControl.ServerURL == "" {
		return
	}
	serverURL := strings.TrimRight(c.cfg.RemoteControl.ServerURL, "/")
	token := c.GetToken()
	deviceID := c.deviceID
	safego.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		delURL := fmt.Sprintf("%s/api/agent/assets/delete?taskId=%s", serverURL, url.QueryEscape(taskID))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, delURL, nil)
		if err != nil {
			return
		}
		if deviceID != "" {
			req.Header.Set("X-Agent-Device-ID", deviceID)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := c.httpClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
	})
}

func (c *BrokerClient) recordACK(id, taskID, action, status, errMsg string) {
	ack := model.ActionACK{
		ID:        id,
		TaskID:    taskID,
		Action:    action,
		Status:    status,
		Error:     errMsg,
		Timestamp: time.Now().Unix(),
	}

	c.ackMu.Lock()
	c.ackQueue = append(c.ackQueue, ack)
	c.ackMu.Unlock()

	c.inFlightMu.Lock()
	c.completedACKs[id] = ack
	// 保留最近 500 个已完成 ACK 快照，避免内存无限膨胀
	if len(c.completedACKs) > 500 {
		for k := range c.completedACKs {
			if k == id {
				continue
			}
			delete(c.completedACKs, k)
			if len(c.completedACKs) <= 400 {
				break
			}
		}
	}
	c.inFlightMu.Unlock()

	// 独立持久化日志落盘，杜绝重启后去重与待回执记录丢失
	_ = store.GetActionJournal().RecordActionACK(ack)

	// 同步写回本地 Task 模型中的 LastAction，供详情接口展示错误
	if taskID != "" {
		_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
			t.LastAction = &model.ActionSummary{
				ID:           id,
				Action:       action,
				Status:       strings.ToLower(status),
				ErrorMessage: errMsg,
				CompletedAt:  time.Now(),
			}
		})
	}
}

func (c *BrokerClient) requeueCompletedACK(ack model.ActionACK) {
	c.ackMu.Lock()
	defer c.ackMu.Unlock()
	for _, a := range c.ackQueue {
		if a.ID == ack.ID {
			return
		}
	}
	c.ackQueue = append(c.ackQueue, ack)
}

// SendHeartbeatOnce 执行一次心跳并同步任务状态与回执
func (c *BrokerClient) SendHeartbeatOnce() ([]*model.ActionCommand, error) {
	c.heartbeatMu.Lock()
	defer c.heartbeatMu.Unlock()

	tasks, err := store.GetStore().ListTasks()
	if err != nil {
		return nil, err
	}

	c.ackMu.Lock()
	pendingACKs := c.ackQueue
	c.ackQueue = nil
	c.ackMu.Unlock()

	hostname, _ := os.Hostname()
	activeMap := c.GetActiveSubscribedTaskMap()
	sanitizedTasks := make([]*model.Task, len(tasks))
	hasRunningManaged := false
	for i, t := range tasks {
		if t == nil {
			continue
		}
		tCopy := *t

		// 仅在详情页被打开、任务正在运行中或刚更新 15s 内时上报完整会话历史与 Diff，
		// 空闲/历史任务仅同步列表所需的轻量元数据，避免每 3 秒重复上传数十 MB 数据。
		tCopy.SyncLastMessageMeta()
		isRunning := tCopy.Status == model.StatusRunning || executor.GetManager().IsRunning(tCopy.ID)
		if isRunning {
			hasRunningManaged = true
		}
		includeDetail := activeMap[tCopy.ID] || isRunning || (!tCopy.UpdatedAt.IsZero() && time.Since(tCopy.UpdatedAt) < 15*time.Second)

		// 附件心跳精简防御：剔除大于 2KB 的冗余 Base64，避免单张大图心跳请求膨胀阻断同步 (本地已落盘存储，服务端留存预览)
		tCopy.Attachments = stripOversizedAttachmentPreviews(tCopy.Attachments)
		if len(tCopy.CurrentStage) > 500 {
			tCopy.CurrentStage = tCopy.CurrentStage[:500] + "..."
		}
		if len(tCopy.ErrorMessage) > 1000 {
			tCopy.ErrorMessage = tCopy.ErrorMessage[:1000] + "..."
		}
		if includeDetail {
			tCopy.DetailOmitted = false
			if len(tCopy.ChatHistory) > 0 {
				chats := make([]model.ChatMessage, len(tCopy.ChatHistory))
				for j, m := range tCopy.ChatHistory {
					mCopy := m
					mCopy.Attachments = stripOversizedAttachmentPreviews(mCopy.Attachments)
					mCopy.DiffSummary = truncateDiffSummary(mCopy.DiffSummary, 60000)
					chats[j] = mCopy
				}
				tCopy.ChatHistory = chats
			}
			tCopy.DiffSummary = truncateDiffSummary(tCopy.DiffSummary, 60000)
			if len(tCopy.LogSummary) > 60 {
				tCopy.LogSummary = tCopy.LogSummary[len(tCopy.LogSummary)-60:]
			}
		} else {
			tCopy.DetailOmitted = true
			tCopy.ChatHistory = nil
			tCopy.DiffSummary = ""
			tCopy.LogSummary = nil
		}
		if tCopy.LastAction != nil && len(tCopy.LastAction.ErrorMessage) > 1000 {
			laCopy := *tCopy.LastAction
			laCopy.ErrorMessage = laCopy.ErrorMessage[:1000] + "..."
			tCopy.LastAction = &laCopy
		}
		sanitizedTasks[i] = &tCopy
	}

	// Airhelm-managed executions and imported sessions have separate owners for
	// history and queue state. Match aliases without merging their transcripts.
	for _, native := range c.getCachedNativeSessions(activeMap) {
		matched := false
		for i, task := range sanitizedTasks {
			if task == nil {
				continue
			}
			if task.ID == native.ID {
				c.projectNativeMetadata(native, task, activeMap[native.ID])
				sanitizedTasks[i] = native
				matched = true
				break
			}
			if model.NormalizeEngine(task.Engine) == model.NormalizeEngine(native.Engine) && task.NativeSessionID == native.NativeSessionID &&
				!task.IsExternalMirror {
				matched = true
				break
			}
		}
		if !matched {
			sanitizedTasks = append(sanitizedTasks, native)
		}
	}

	c.hasRunningManagedTask = hasRunningManaged

	hasRunningNative := false
	for _, t := range sanitizedTasks {
		if t != nil && activeMap[t.ID] && t.Status == model.StatusRunning {
			hasRunningNative = true
			break
		}
	}
	c.hasRunningNativeTask = hasRunningNative
	c.syncTrackedRunningNative(sanitizedTasks)
	c.checkAndDispatchNotifications(sanitizedTasks, hostname)
	c.syncRoomTaskStatuses(tasks)

	// 定期 (每 30 秒) 扫描 ~/.airhelm/plugins 下的本地数据源插件描述
	c.sourcesMu.Lock()
	if time.Since(c.lastPluginsScan) > 30*time.Second || c.lastPluginsScan.IsZero() {
		c.lastPluginsScan = time.Now()
		c.cachedSourcePlugins = plugins.NewManager(c.cfg.WorkspaceRoot).DiscoverDescriptors()
	}
	sourcePluginsSnapshot := append([]model.SourcePluginDescriptor(nil), c.cachedSourcePlugins...)
	var sourceItemsSnapshot map[string][]model.SourceItem
	if len(c.cachedSourceItems) > 0 {
		sourceItemsSnapshot = make(map[string][]model.SourceItem, len(c.cachedSourceItems))
		for k, v := range c.cachedSourceItems {
			sourceItemsSnapshot[k] = append([]model.SourceItem(nil), v...)
		}
	}
	sourceResultsSnapshot := append([]model.SourceQueryResult(nil), c.pendingSourceResults...)
	c.pendingSourceResults = nil
	c.sourcesMu.Unlock()

	availRepos := c.cfg.DiscoverAllRepos()
	repoDetails := c.cfg.DiscoverRepoSummaries()
	engines := c.GetEngines()
	doctorRep := c.GetOrRefreshDoctor(false)

	metaBytes, _ := json.Marshal(struct {
		AvailableRepos []string                       `json:"availableRepos,omitempty"`
		RepoDetails    []config.RepoSummary           `json:"repoDetails,omitempty"`
		SourcePlugins  []model.SourcePluginDescriptor `json:"sourcePlugins,omitempty"`
		Engines        []config.EngineInfo            `json:"engines,omitempty"`
		DoctorReport   *doctor.DoctorReport           `json:"doctorReport,omitempty"`
	}{
		AvailableRepos: availRepos,
		RepoDetails:    repoDetails,
		SourcePlugins:  sourcePluginsSnapshot,
		Engines:        engines,
		DoctorReport:   doctorRep,
	})
	metaSum := sha256.Sum256(metaBytes)
	metaDigest := hex.EncodeToString(metaSum[:])

	c.metaMu.Lock()
	sendMeta := c.lastMetaSentAt.IsZero() || c.forceMetaSync || metaDigest != c.lastMetaDigest || time.Since(c.lastMetaSentAt) >= 5*time.Minute
	c.metaMu.Unlock()

	reqBody := HeartbeatRequest{
		DeviceID:         c.deviceID,
		Hostname:         hostname,
		Timestamp:        time.Now().Unix(),
		Tasks:            sanitizedTasks,
		CompletedActions: pendingACKs,
		SourceResults:    sourceResultsSnapshot,
	}
	if sendMeta {
		reqBody.AvailableRepos = availRepos
		reqBody.RepoDetails = repoDetails
		reqBody.SourcePlugins = sourcePluginsSnapshot
		reqBody.SourceItems = sourceItemsSnapshot
		reqBody.Engines = engines
		reqBody.DoctorReport = doctorRep
	}

	resp, verified, err := c.postHeartbeat(reqBody)
	if err != nil {
		c.restoreACKs(pendingACKs)
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		c.restoreACKs(pendingACKs)
		return nil, err
	}

	// 遭遇 401/403 认证失效时主动触发凭据热重载
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		c.restoreACKs(pendingACKs)
		c.ReloadToken()
		return nil, fmt.Errorf("heartbeat HTTP %d: %s (已触发本地凭据热更新)", resp.StatusCode, string(respBytes))
	}

	if resp.StatusCode != http.StatusOK {
		c.restoreACKs(pendingACKs)
		return nil, fmt.Errorf("heartbeat HTTP %d: %s", resp.StatusCode, string(respBytes))
	}
	c.ClearEnrollToken()

	if sendMeta {
		c.metaMu.Lock()
		c.lastMetaDigest = metaDigest
		c.lastMetaSentAt = time.Now()
		c.forceMetaSync = false
		c.metaMu.Unlock()
	}

	// 心跳已成功被服务端接收，标记待同步的 ACK 为已确认
	for _, ack := range pendingACKs {
		_ = store.GetActionJournal().MarkACKConfirmed(ack.ID)
	}

	var hbResp HeartbeatResponse
	if err := json.Unmarshal(respBytes, &hbResp); err != nil {
		return nil, err
	}
	if hbResp.NeedMetaSync {
		c.metaMu.Lock()
		c.forceMetaSync = true
		c.metaMu.Unlock()
		c.TriggerFastSync()
	}
	if verified && hbResp.AgentUpdate != nil {
		c.dispatchAgentUpdate(*hbResp.AgentUpdate)
	}

	// 记录服务端当前活跃订阅的任务列表 (若用户刚在控制台打开了新会话，立即触发心跳同步；仅当本地缓存中缺失该会话时才重扫目录)
	if c.SetActiveSubscribedTasks(hbResp.ActiveSubscribedTasks) {
		c.nativeScanMu.Lock()
		cachedIDs := make(map[string]bool, len(c.cachedNativeSessions))
		for _, ns := range c.cachedNativeSessions {
			if ns != nil && ns.ID != "" {
				cachedIDs[ns.ID] = true
			}
		}
		missing := false
		for _, id := range hbResp.ActiveSubscribedTasks {
			if model.IsNativeTaskID(id) && !cachedIDs[id] {
				missing = true
				break
			}
		}
		if missing {
			c.lastNativeScanTime = time.Time{}
		}
		c.nativeScanMu.Unlock()
		c.TriggerImmediateSync()
	}

	return hbResp.Actions, nil
}

func stripOversizedAttachmentPreviews(atts []model.TaskAttachment) []model.TaskAttachment {
	if len(atts) == 0 {
		return atts
	}
	out := make([]model.TaskAttachment, len(atts))
	for i, a := range atts {
		if len(a.PreviewURL) > 2048 {
			a.PreviewURL = ""
		}
		out[i] = a
	}
	return out
}

func truncateDiffSummary(diff string, maxBytes int) string {
	if len(diff) <= maxBytes {
		return diff
	}
	cut := maxBytes
	for cut > 0 && (diff[cut]&0xc0) == 0x80 {
		cut--
	}
	return diff[:cut] + "\n... (Diff 已截断)"
}

func (c *BrokerClient) restoreACKs(acks []model.ActionACK) {
	if len(acks) == 0 {
		return
	}
	c.ackMu.Lock()
	defer c.ackMu.Unlock()
	c.ackQueue = append(acks, c.ackQueue...)
}

func (c *BrokerClient) getTaskLock(taskID string) *sync.Mutex {
	return agentctx.GetCoordinator().GetTaskMutex(taskID)
}

// ApplyActions 异步并发调度控制指令，内置去重与任务级串行化
func (c *BrokerClient) ApplyActions(actions []*model.ActionCommand) {
	for _, act := range actions {
		if agentctx.GetCoordinator().IsShuttingDown() {
			return // 未确认的指令由中继保留，重启后重新投递。
		}
		if act == nil || act.ID == "" {
			continue
		}

		c.inFlightMu.Lock()
		// 1. 若该动作已在执行中，跳过避免重复并发执行
		if c.inFlightActs[act.ID] {
			c.inFlightMu.Unlock()
			continue
		}
		// 2. 若该动作已完成但服务端重发未确认，立即重送 ACK
		if completed, ok := c.completedACKs[act.ID]; ok {
			c.inFlightMu.Unlock()
			c.requeueCompletedACK(completed)
			continue
		}
		c.inFlightActs[act.ID] = true
		c.inFlightMu.Unlock()

		// 抢先急停通道：暂停/停止/删除指令属于最高优先级急停指令，绝不等待正在运行的耗时锁！
		if act.Action == "delete" || (!model.IsNativeTaskID(act.TaskID) && (act.Action == "pause" || act.Action == "stop")) {
			agentctx.GetCoordinator().CancelTaskOps(act.TaskID)
			_ = executor.GetManager().PauseExecution(act.TaskID)
			c.cancelOrchChildren(act.TaskID)
		}

		if act.TaskID != "" && act.Action != "claim" && !(act.Action == "room_prompt" && store.GetStore().IsTaskDeleted(act.TaskID)) {
			// 单会话严格 FIFO 队列顺序调度执行，杜绝并发竞争乱序与向已关闭 channel 发送崩溃
			if !c.enqueueTaskAction(act.TaskID, act) {
				log.Printf("⚠️ 任务 %s 已处于删除或终止状态，跳过指令派发: %s", act.TaskID, act.Action)
				if act.Action == "delete" {
					c.recordACK(act.ID, act.TaskID, act.Action, "ACKED", "")
					c.removeCachedNativeSession(act.TaskID, "")
					_ = store.GetStore().MarkTaskDeleted(act.TaskID)
					if bare := model.StripEnginePrefix(act.TaskID); bare != "" {
						_ = store.GetStore().MarkTaskDeleted(bare)
					}
				} else {
					c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", "任务已被删除或终止")
				}
				c.inFlightMu.Lock()
				delete(c.inFlightActs, act.ID)
				c.inFlightMu.Unlock()
			}
		} else {
			go c.executeActionSerialized(act)
		}
	}
}

// SetOrchManager injects the daemon orchestration manager for auto-return wake-ups and cascade stop.
func (c *BrokerClient) SetOrchManager(mgr *orch.Manager) {
	if c == nil {
		return
	}
	c.orchMu.Lock()
	c.orchMgr = mgr
	c.orchMu.Unlock()
}

func (c *BrokerClient) getOrchManager() *orch.Manager {
	if c == nil {
		return nil
	}
	c.orchMu.RLock()
	defer c.orchMu.RUnlock()
	return c.orchMgr
}

func (c *BrokerClient) cancelOrchChildren(parentTaskID string) {
	if mgr := c.getOrchManager(); mgr != nil {
		mgr.CancelChildren(parentTaskID)
	}
}

// handleExecutionFinished 处理单轮执行完毕后的自动出队流转 (队列优先) 及多 Agent 协作自动回传唤醒
func (c *BrokerClient) handleExecutionFinished(taskID string, stopped bool) {
	c.TriggerImmediateSync()
	if finishedTask, gErr := store.GetStore().GetTask(taskID); gErr == nil && finishedTask != nil {
		c.notifyRoomTaskFinished(finishedTask, stopped)
	}
	if stopped {
		if mgr := c.getOrchManager(); mgr != nil {
			mgr.HandleTaskExecutionFinished(taskID, true)
		}
		return // 用户显式停止时，保留待办队列不自动消耗，等待用户进一步决策
	}
	if model.IsNativeTaskID(taskID) {
		c.invalidateNativeScanCache()
	}

	task, err := store.GetStore().GetTask(taskID)
	if err != nil || task == nil {
		return
	}
	if len(task.QueuedPrompts) == 0 {
		if mgr := c.getOrchManager(); mgr != nil {
			safego.Go(func() {
				mgr.HandleTaskExecutionFinished(taskID, false)
			})
		}
		return
	}

	// 取出第一条排队指令
	nextItem := task.QueuedPrompts[0]
	log.Printf("🤖 [Queue] 准备自动出队推进任务 %s: %s (引擎: %s, 模型: %s)", taskID, nextItem.Prompt, nextItem.Engine, nextItem.Model)

	if task.IsExternalMirror || model.IsNativeTaskID(taskID) {
		safego.Go(func() {
			act := &model.ActionCommand{
				ID:        fmt.Sprintf("act-autoq-%d", time.Now().UnixNano()),
				TaskID:    taskID,
				Action:    "prompt",
				CreatedAt: time.Now(),
				Payload: map[string]any{
					"prompt":      nextItem.Prompt,
					"model":       nextItem.Model,
					"env":         nextItem.Env,
					"effort":      nextItem.Effort,
					"attachments": nextItem.Attachments,
				},
			}
			err := c.executeNativeAction(act)
			if err != nil {
				log.Printf("⚠️ [Queue] 原生任务自动出队执行 %s 失败，已保留排队待办: %v", taskID, err)
				_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
					t.CurrentStage = fmt.Sprintf("⚠️ 自动出队执行失败: %v (排队待办已保留)", err)
				})
				c.TriggerFastSync()
				return
			}

			// 出队成功，安全移出已执行的排队指令
			_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
				if len(t.QueuedPrompts) > 0 && t.QueuedPrompts[0].ID == nextItem.ID {
					t.QueuedPrompts = t.QueuedPrompts[1:]
				} else {
					var remaining []model.QueuedPromptItem
					for _, q := range t.QueuedPrompts {
						if q.ID != nextItem.ID {
							remaining = append(remaining, q)
						}
					}
					t.QueuedPrompts = remaining
				}
				t.CurrentStage = fmt.Sprintf("🤖 自动出队推进新指令 (剩余待办: %d条): %s", len(t.QueuedPrompts), nextItem.Prompt)
			})
			c.TriggerFastSync()
		})
		return
	}

	// 启动新轮次执行 (透传 Model、Engine 及编排来源元数据，启动成功后再安全移出队列，严禁启动前提前删除导致丢指令)
	extraMap := map[string]any{
		"attachments": nextItem.Attachments,
	}
	if nextItem.Engine != "" {
		extraMap["engine"] = nextItem.Engine
	}
	if nextItem.Model != "" {
		extraMap["model"] = nextItem.Model
	}
	if nextItem.MessageKind != "" {
		extraMap["message_kind"] = nextItem.MessageKind
	}
	if nextItem.SenderTaskID != "" {
		extraMap["sender_task_id"] = nextItem.SenderTaskID
	}
	if nextItem.SenderEngine != "" {
		extraMap["sender_engine"] = nextItem.SenderEngine
	}
	if nextItem.SenderLabel != "" {
		extraMap["sender_label"] = nextItem.SenderLabel
	}
	if nextItem.RoomReplyMessageID != "" {
		extraMap["room_reply_message_id"] = nextItem.RoomReplyMessageID
	}
	if nextItem.ApprovalMode != "" {
		extraMap["approval_mode"] = nextItem.ApprovalMode
	}

	_, err = c.ingressMgr.CorrectAndResumeTask(taskID, nextItem.Prompt, nextItem.Repo, extraMap)
	if err != nil {
		log.Printf("⚠️ [Queue] 自动出队执行任务 %s 失败，已保留排队待办供重试: %v", taskID, err)
		_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
			t.CurrentStage = fmt.Sprintf("⚠️ 自动出队执行失败: %v (排队待办已保留)", err)
		})
		c.TriggerFastSync()
		return
	}

	// 启动执行成功，安全移出已执行的排队指令
	_ = store.GetStore().UpdateTask(taskID, func(t *model.Task) {
		if len(t.QueuedPrompts) > 0 && t.QueuedPrompts[0].ID == nextItem.ID {
			t.QueuedPrompts = t.QueuedPrompts[1:]
		} else {
			var remaining []model.QueuedPromptItem
			for _, q := range t.QueuedPrompts {
				if q.ID != nextItem.ID {
					remaining = append(remaining, q)
				}
			}
			t.QueuedPrompts = remaining
		}
		t.CurrentStage = fmt.Sprintf("🤖 自动出队推进新指令 (剩余待办: %d条): %s", len(t.QueuedPrompts), nextItem.Prompt)
	})

	c.TriggerFastSync()
}

func (c *BrokerClient) executeActionSerialized(act *model.ActionCommand) {
	if act.Action != "claim" && act.Action != "refresh_diff" && act.TaskID != "" {
		// 同一任务的控制变更串行化排队执行，杜绝并发竞争 (跨本地 IPC 与远程 Broker 统一互斥)
		unlock := agentctx.GetCoordinator().LockTask(act.TaskID)
		defer unlock()
	}

	defer func() {
		c.inFlightMu.Lock()
		delete(c.inFlightActs, act.ID)
		c.inFlightMu.Unlock()
	}()

	// 指令也可能在任务锁上等待期间遇到停机。
	if agentctx.GetCoordinator().IsShuttingDown() {
		return
	}
	c.executeActionAsync(act)
}

func (c *BrokerClient) executeActionAsync(act *model.ActionCommand) {
	log.Printf("📥 收到远程控制指令: ID=%s, Task=%s, Action=%s", act.ID, act.TaskID, act.Action)

	if act.Action == "refresh_doctor" {
		_ = c.GetOrRefreshDoctor(true)
		c.recordACK(act.ID, "", act.Action, "ACKED", "")
		c.TriggerFastSync()
		return
	}

	if act.Action == "refresh_engines" {
		engine, _ := act.Payload["engine"].(string)
		c.refreshEngineQuotas(engine)
		c.recordACK(act.ID, "", act.Action, "ACKED", "")
		c.TriggerFastSync()
		return
	}

	if act.Action == "refresh_sessions" {
		c.nativeScanMu.Lock()
		c.lastNativeScanTime = time.Time{}
		c.nativeScanMu.Unlock()
		c.TriggerFastSync()
		c.recordACK(act.ID, "", act.Action, "ACKED", "")
		return
	}

	if act.Action == "init_project" {
		projName, _ := act.Payload["name"].(string)
		projPath, _ := act.Payload["path"].(string)
		if _, err := c.cfg.InitWorkspaceProject(projName, projPath); err != nil {
			c.recordACK(act.ID, "", act.Action, "FAILED", err.Error())
		} else {
			c.recordACK(act.ID, "", act.Action, "ACKED", "")
			c.TriggerFastSync()
		}
		return
	}

	if act.Action == "list_dirs" {
		reqPath, _ := act.Payload["path"].(string)
		showHidden, _ := act.Payload["showHidden"].(bool)
		res, err := c.listLocalDirs(reqPath, showHidden)
		if err != nil {
			c.recordEphemeralACK(act.ID, act.Action, "FAILED", err.Error(), nil)
		} else {
			raw, _ := json.Marshal(res)
			c.recordEphemeralACK(act.ID, act.Action, "ACKED", "", raw)
		}
		c.TriggerImmediateSync()
		return
	}

	if act.Action == "get_config" {
		snap := c.getDeviceConfigSnapshot()
		raw, _ := json.Marshal(snap)
		c.recordEphemeralACK(act.ID, act.Action, "ACKED", "", raw)
		c.TriggerImmediateSync()
		return
	}

	if act.Action == "update_config" {
		snap, err := c.updateDeviceConfig(act.Payload)
		if err != nil {
			c.recordEphemeralACK(act.ID, act.Action, "FAILED", err.Error(), nil)
		} else {
			raw, _ := json.Marshal(snap)
			c.recordEphemeralACK(act.ID, act.Action, "ACKED", "", raw)
		}
		c.TriggerImmediateSync()
		return
	}

	if act.Action == "list_worktrees" {
		snap := c.listLocalWorktrees()
		raw, _ := json.Marshal(snap)
		c.recordEphemeralACK(act.ID, act.Action, "ACKED", "", raw)
		c.TriggerImmediateSync()
		return
	}

	if act.Action == "prune_worktrees" {
		res := c.pruneLocalWorktrees(act.Payload)
		raw, _ := json.Marshal(res)
		c.recordEphemeralACK(act.ID, act.Action, "ACKED", "", raw)
		c.TriggerImmediateSync()
		return
	}

	if act.Action == "refresh_source" || act.Action == "fetch_source_detail" || act.Action == "fetch_source_ui" {
		reqID, _ := act.Payload["requestId"].(string)
		pluginID, _ := act.Payload["pluginId"].(string)
		query, _ := act.Payload["query"].(string)
		var rawParams json.RawMessage
		if rawVal, ok := act.Payload["params"]; ok && rawVal != nil {
			switch v := rawVal.(type) {
			case json.RawMessage:
				rawParams = v
			case string:
				rawParams = json.RawMessage(v)
			default:
				if encoded, err := json.Marshal(v); err == nil {
					rawParams = encoded
				}
			}
		}
		itemID, _ := act.Payload["id"].(string)
		limit := 20
		if f, ok := act.Payload["limit"].(float64); ok && int(f) > 0 {
			limit = int(f)
		}
		actionType := act.Action
		safego.Go(func() {
			mgr := plugins.NewManager(c.cfg.WorkspaceRoot)
			res := model.SourceQueryResult{
				RequestID: reqID,
				PluginID:  pluginID,
			}
			switch actionType {
			case "fetch_source_detail":
				item, err := mgr.GetDetail(context.Background(), pluginID, itemID)
				if err != nil {
					res.Error = err.Error()
				} else {
					res.Item = item
				}
			case "fetch_source_ui":
				html, hash, err := mgr.GetUI(pluginID)
				if err != nil {
					res.Error = err.Error()
				} else {
					res.HTML = html
					res.Hash = hash
				}
			default:
				items, meta, err := mgr.ListWithMeta(context.Background(), pluginID, query, rawParams, limit)
				if err != nil {
					res.Error = err.Error()
				} else {
					res.Items = items
					res.Meta = meta
					c.sourcesMu.Lock()
					if c.cachedSourceItems == nil {
						c.cachedSourceItems = make(map[string][]model.SourceItem)
					}
					c.cachedSourceItems[pluginID] = items
					c.sourcesMu.Unlock()
				}
			}
			c.sourcesMu.Lock()
			c.pendingSourceResults = append(c.pendingSourceResults, res)
			c.sourcesMu.Unlock()
			c.TriggerFastSync()
		})
		c.recordACK(act.ID, "", act.Action, "ACKED", "")
		return
	}

	if act.Action == "room_prompt" {
		c.handleRoomPromptAction(act)
		return
	}

	if act.Action == "claim" {
		rawInput, _ := act.Payload["input"].(string)
		engine, _ := act.Payload["agent"].(string)
		modelName, _ := act.Payload["model"].(string)
		repo, _ := act.Payload["repo"].(string)
		if engine == "" {
			engine = c.cfg.DefaultEngine
		}
		if engine == "" {
			engine = "codebuddy"
		}

		// 纯中转原则：绝不做任何 bug 单推断或拦截处理，所有输入与附件 100% 原文转发给模型
		customID, _ := act.Payload["task_id"].(string)
		envName, _ := act.Payload["env"].(string)
		repoPath, _ := act.Payload["repo_path"].(string)
		approvalMode, _ := act.Payload["approval_mode"].(string)
		extraParams := map[string]any{
			"model":         modelName,
			"env":           envName,
			"repo_path":     repoPath,
			"approval_mode": approvalMode,
		}
		task, err := c.ingressMgr.CreateCustomTask(rawInput, repo, engine, false, customID, act.Payload["attachments"], extraParams)
		if err != nil {
			c.recordACK(act.ID, customID, act.Action, "FAILED", err.Error())
		} else {
			if modelName != "" || envName != "" {
				if _, err := store.GetStore().GetTask(task.ID); err != nil {
					_ = store.GetStore().SaveTask(task)
				}
				_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
					if modelName != "" {
						t.Model = modelName
					}
					if envName != "" {
						t.Env = envName
					}
				})
			}
			c.recordACK(act.ID, task.ID, act.Action, "ACKED", "")
			// 立即触发快速心跳同步，将新任务通知服务端
			c.TriggerFastSync()
		}
		return
	}

	if act.Action == "delete" {
		// 取消当前任务正在运行的操作与模型进程
		agentctx.GetCoordinator().CancelTaskOps(act.TaskID)
		_ = executor.GetManager().PauseExecution(act.TaskID)

		task, _ := store.GetStore().GetTask(act.TaskID)

		// 记录本地持久化墓碑
		_ = store.GetStore().MarkTaskDeleted(act.TaskID)
		if bare := model.StripEnginePrefix(act.TaskID); bare != "" {
			_ = store.GetStore().MarkTaskDeleted(bare)
		}
		if task != nil && task.NativeSessionID != "" {
			_ = store.GetStore().MarkTaskDeleted(task.NativeSessionID)
		}
		c.removeCachedNativeSession(act.TaskID, "")
		if task != nil {
			c.removeCachedNativeSession(act.TaskID, task.NativeSessionID)
		}

		// 安全清理并关闭任务队列
		c.closeTaskQueue(act.TaskID)

		// 清理隔离工作区 (若存在)
		if task != nil && !model.IsNativeTaskID(act.TaskID) && !task.IsExternalMirror && task.WorktreePath != "" {
			repoPath := ""
			if repoCfg, ok := c.cfg.Repos[task.RepoName]; ok {
				repoPath = repoCfg.Path
			}
			if repoPath == "" {
				repoPath = filepath.Dir(filepath.Dir(task.WorktreePath))
			}
			_ = worktree.RemoveWorktree(repoPath, task.WorktreePath)
		}

		// 通知服务端按需清理附件存储 (若已移除则服务端自动处理)
		c.deleteRemoteTaskAssets(act.TaskID)

		// 从 Antigravity / Codex / CodeBuddy / DeepSeek 原生底座同步注销删除
		if task != nil && !model.IsNativeTaskID(act.TaskID) && !task.IsExternalMirror && task.NativeSessionID != "" {
			c.deleteNativeSession(task.ID, task.Engine, task.NativeSessionID, task.RepoPath)
		}

		// 从本地 Store 彻底移除
		_ = store.GetStore().DeleteTask(act.TaskID)
		if bare := model.StripEnginePrefix(act.TaskID); bare != "" {
			_ = store.GetStore().DeleteTask(bare)
		}
		log.Printf("🗑️ 已成功删除本地任务 %s 并清理现场", act.TaskID)
		c.recordACK(act.ID, act.TaskID, act.Action, "ACKED", "")
		c.TriggerImmediateSync()
		return
	}

	if model.IsNativeTaskID(act.TaskID) {
		if completed, ok := store.GetActionJournal().FindACK(act.ID); ok {
			c.requeueCompletedACK(completed)
			c.TriggerImmediateSync()
			return
		}
		var err error
		switch act.Action {
		case "pin", "unpin", "archive", "unarchive", "rename", "switch_env", "update_env", "update_runtime":
			err = c.updateNativeMetadata(act)
		case "history_page":
			err = c.executeNativeAction(act)
		default:
			// A crash after the native write can leave its outcome ambiguous.
			// Record the command before sending it so startup never replays it.
			err = store.GetActionJournal().RecordActionACK(model.ActionACK{
				ID: act.ID, TaskID: act.TaskID, Action: act.Action, Status: "UNKNOWN",
				Error: "本地 Airhelm 在确认结果前重启，请核对原生会话",
			})
			if err == nil {
				err = c.executeNativeAction(act)
			} else {
				err = fmt.Errorf("无法保存原生操作记录: %w", err)
			}
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, codexclient.ErrConnectionLost) {
			c.recordACK(act.ID, act.TaskID, act.Action, "UNKNOWN", "引擎连接在确认前中断，请核对原生会话")
		} else if err != nil {
			c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", err.Error())
		} else {
			c.invalidateNativeScanCache()
			c.recordACK(act.ID, act.TaskID, act.Action, "ACKED", "")
		}
		c.TriggerImmediateSync()
		return
	}

	task, err := store.GetStore().GetTask(act.TaskID)
	if err != nil || task == nil {
		c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", "任务不存在")
		return
	}

	if task.IsExternalMirror {
		c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", "该旧版镜像记录没有可用的原生会话标识")
		return
	}

	var actionErr error

	switch act.Action {
	case "pause", "stop":
		agentctx.GetCoordinator().CancelTaskOps(task.ID)
		c.cancelOrchChildren(task.ID)
		actionErr = executor.GetManager().PauseExecution(task.ID)
		c.interruptNativeTask(task)
		if actionErr == nil {
			log.Printf("⏸️ 已对任务 %s 执行平滑中止", task.ID)
		}

	case "correct", "prompt", "chat":
		prompt, _ := act.Payload["prompt"].(string)
		repo, _ := act.Payload["repo"].(string)
		engine, _ := act.Payload["agent"].(string)
		modelName, _ := act.Payload["model"].(string)
		approvalMode, _ := act.Payload["approvalMode"].(string)
		rawAtts := act.Payload["attachments"]
		isUrgent, _ := act.Payload["urgent"].(bool)
		isSteer, _ := act.Payload["steer"].(bool)
		urgent := isUrgent || isSteer

		isTaskBusy := executor.GetManager().IsRunning(task.ID) || task.Status == model.StatusRunning || len(task.QueuedPrompts) > 0
		// 队列优先：若任务底层正在活跃执行，且用户未选择【显式紧急插话】，自动加入待办队列
		if isTaskBusy && !urgent {
			queueID, _ := act.Payload["queueId"].(string)
			if queueID == "" {
				queueID = fmt.Sprintf("q-%d", time.Now().UnixNano())
			}
			queueItem := model.QueuedPromptItem{
				ID:          queueID,
				Prompt:      prompt,
				Repo:        repo,
				Engine:      engine,
				Model:       modelName,
				Attachments: worktree.ParseTaskAttachments(rawAtts),
				CreatedAt:   time.Now(),
			}
			_, actionErr = c.ingressMgr.EnqueuePrompt(task.ID, queueItem)
			if actionErr == nil {
				log.Printf("⏳ [Queue] 任务 %s 正在执行中，指令已加入排队待办队列 (当前排队: %d条): %s", task.ID, len(task.QueuedPrompts)+1, prompt)
				c.TriggerFastSync()
			}
			break
		}

		// 显式紧急插话 或 任务当前非运行态：立即执行推进
		targetDir := task.RepoPath
		if targetDir == "" {
			targetDir = task.WorktreePath
		}
		if targetDir == "" && repo != "" {
			targetDir = c.cfg.GetRepoPath(repo)
		}
		if targetDir != "" {
			if savedAssets := worktree.SaveAttachmentsToWorktree(targetDir, rawAtts); len(savedAssets) > 0 {
				prompt = fmt.Sprintf("%s\n\n[附件材料]: 用户上传了截图/附件，已保存至工作区: %s，请使用文件查看工具结合代码现场查阅分析。", prompt, strings.Join(savedAssets, ", "))
			}
		}
		if modelName != "" {
			if _, err := store.GetStore().GetTask(task.ID); err != nil {
				_ = store.GetStore().SaveTask(task)
			}
			_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.Model = modelName
			})
		}
		_, actionErr = c.ingressMgr.CorrectAndResumeTask(task.ID, prompt, repo, map[string]any{
			"attachments":   rawAtts,
			"engine":        engine,
			"model":         modelName,
			"approval_mode": approvalMode,
		})
		if actionErr == nil {
			log.Printf("💡 已对任务 %s 成功注入指引并拉起推进 (紧急插话: %v)", task.ID, urgent)
			c.TriggerFastSync()
		}

	case "approve_gate":
		approvalID, _ := act.Payload["approvalId"].(string)
		var rulePtr *model.ApprovalRule
		if rawRule, ok := act.Payload["rememberRule"].(map[string]any); ok && rawRule != nil {
			kind, _ := rawRule["kind"].(string)
			pattern, _ := rawRule["pattern"].(string)
			label, _ := rawRule["label"].(string)
			if normRule, valid := executor.NormalizeApprovalRule(kind, pattern, label); valid {
				rulePtr = &normRule
			}
		}
		_, actionErr = c.ingressMgr.ApproveAndResumeTask(task.ID, approvalID, false, rulePtr)
		if actionErr == nil {
			c.TriggerFastSync()
		}

	case "clear_approval_rules":
		ruleID, _ := act.Payload["ruleId"].(string)
		_, actionErr = c.ingressMgr.ClearApprovalRules(task.ID, ruleID)
		if actionErr == nil {
			c.TriggerFastSync()
		}

	case "approve_readonly":
		approvalID, _ := act.Payload["approvalId"].(string)
		_, actionErr = c.ingressMgr.ApproveAndResumeTask(task.ID, approvalID, true)
		if actionErr == nil {
			c.TriggerFastSync()
		}

	case "reject_gate":
		approvalID, _ := act.Payload["approvalId"].(string)
		_, actionErr = c.ingressMgr.RejectApprovalGate(task.ID, approvalID)
		if actionErr == nil {
			c.TriggerFastSync()
		}

	case "set_approval_mode":
		if modeStr, ok := act.Payload["approvalMode"].(string); ok {
			normMode := executor.NormalizeApprovalMode(modeStr)
			if normMode != "" {
				actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
					t.ApprovalMode = normMode
				})
				if actionErr == nil {
					c.TriggerFastSync()
				}
			}
		}

	case "revert_file":
		if executor.GetManager().IsRunning(task.ID) {
			actionErr = fmt.Errorf("任务正在运行中，请先暂停再丢弃文件改动")
			break
		}
		relPath, _ := act.Payload["filePath"].(string)
		if strings.TrimSpace(relPath) == "" {
			relPath, _ = act.Payload["path"].(string)
		}
		targetDir := task.WorktreePath
		if targetDir == "" {
			targetDir = task.RepoPath
		}
		if targetDir == "" {
			actionErr = fmt.Errorf("任务未关联本地工作区，无法回滚文件")
			break
		}
		if err := worktree.RevertFile(targetDir, relPath, task.BaseCommitSHA); err != nil {
			actionErr = err
			break
		}
		newDiff, _ := worktree.GetDiff(targetDir, task.BaseCommitSHA)
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.DiffSummary = newDiff
			t.ActionPending = ""
			t.CurrentStage = fmt.Sprintf("↩️ 已丢弃文件改动: %s", relPath)
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("↩️ [%s] Diff 页丢弃单文件改动: %s", time.Now().Format("15:04:05"), relPath))
			for idx := len(t.ChatHistory) - 1; idx >= 0; idx-- {
				if t.ChatHistory[idx].Role == "assistant" {
					t.ChatHistory[idx].DiffSummary = newDiff
					break
				}
			}
		})
		c.TriggerImmediateSync()

	case "rollback_round":
		if executor.GetManager().IsRunning(task.ID) {
			actionErr = fmt.Errorf("任务正在运行中，请先暂停再回滚本轮改动")
			break
		}
		targetDir := task.WorktreePath
		if targetDir == "" {
			targetDir = task.RepoPath
		}
		if targetDir == "" {
			actionErr = fmt.Errorf("任务未关联本地工作区，无法回滚改动")
			break
		}
		if err := worktree.RollbackToBaseline(targetDir, task.BaseCommitSHA); err != nil {
			actionErr = err
			break
		}
		newDiff, _ := worktree.GetDiff(targetDir, task.BaseCommitSHA)
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.DiffSummary = newDiff
			t.ActionPending = ""
			t.CurrentStage = "↩️ 已一键回滚本轮工作区改动"
			t.LogSummary = append(t.LogSummary, fmt.Sprintf("↩️ [%s] Diff 页一键回滚工作区至基线", time.Now().Format("15:04:05")))
			for idx := len(t.ChatHistory) - 1; idx >= 0; idx-- {
				if t.ChatHistory[idx].Role == "assistant" {
					t.ChatHistory[idx].DiffSummary = newDiff
					break
				}
			}
		})
		c.TriggerImmediateSync()

	case "mount_repo":
		targetRepo, _ := act.Payload["repo"].(string)
		targetBranch, _ := act.Payload["branch"].(string)
		instruction, _ := act.Payload["instruction"].(string)
		if targetRepo == "" {
			actionErr = fmt.Errorf("挂载失败: 未提供目标代码仓库")
			break
		}
		if instruction == "" {
			instruction = "已将本会话方案挂载至代码仓库，请根据上述探讨确定的落地方案编写代码，并进行测试验证。"
		}
		_ = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.RepoName = targetRepo
			if targetBranch != "" {
				t.BaseBranch = targetBranch
			}
		})
		_, actionErr = c.ingressMgr.CorrectAndResumeTask(task.ID, instruction, targetRepo, nil, task.Engine)
		if actionErr == nil {
			log.Printf("🚀 任务 %s 已成功中途挂载仓库 %s 并拉起工程代码编写", task.ID, targetRepo)
			c.TriggerFastSync()
		}

	case "resume", "retry":
		if executor.GetManager().IsRunning(task.ID) {
			actionErr = fmt.Errorf("任务 %s 当前已在活跃执行中，无需重复恢复", task.ID)
			break
		}
		resumePrompt := "请基于当前工作区代码现场与上一轮排查进度，继续推进问题的定位、修复与验证。"
		if p, ok := act.Payload["prompt"].(string); ok && strings.TrimSpace(p) != "" {
			resumePrompt = strings.TrimSpace(p)
		}
		_, actionErr = c.ingressMgr.CorrectAndResumeTask(task.ID, resumePrompt, task.RepoName, nil, task.Engine)
		if actionErr == nil {
			log.Printf("▶️ 任务 %s 收到 resume 指令，已成功恢复继续推进", task.ID)
			c.TriggerFastSync()
		}

	case "cancel_queue", "cancel_queued_prompt":
		promptID, _ := act.Payload["promptId"].(string)
		if promptID != "" {
			_, actionErr = c.ingressMgr.CancelQueuedPrompt(task.ID, promptID)
			if actionErr == nil {
				log.Printf("🗑️ [Queue] 任务 %s 已成功撤回排队指令: %s", task.ID, promptID)
				c.TriggerFastSync()
			}
		}

	case "rename":
		if newTitle, ok := act.Payload["title"].(string); ok && strings.TrimSpace(newTitle) != "" {
			cleanTitle := strings.TrimSpace(newTitle)
			actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
				t.Title = cleanTitle
			})
			if actionErr == nil {
				log.Printf("✏️ 任务 %s 标题已成功重命名为: %s", task.ID, cleanTitle)
				c.syncNativeTaskTitle(task, cleanTitle)
				c.TriggerFastSync()
			}
		}

	case "pin":
		actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.IsPinned = true
		})
		if actionErr == nil {
			log.Printf("📌 任务 %s 已成功置顶", task.ID)
			c.TriggerFastSync()
		}

	case "unpin":
		actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.IsPinned = false
		})
		if actionErr == nil {
			log.Printf("📌 任务 %s 已取消置顶", task.ID)
			c.TriggerFastSync()
		}

	case "refresh_diff":
		// 普通受管任务直接在项目根目录执行。被 Airhelm 接管且已记录基线的
		// 原生会话也可计算接管后的累计变更，未接管镜像继续保持隔离。
		managedNative := task.IsExternalMirror && task.BaseCommitSHA != ""
		if task.IsExternalMirror && !managedNative {
			// 未被 Airhelm 接管的镜像会话仍不关联主仓库改动。
			if task.DiffSummary != "" || len(task.ChatHistory) > 0 {
				_ = store.GetStore().UpdateTaskEx(task.ID, false, func(t *model.Task) {
					t.DiffSummary = ""
					for idx := range t.ChatHistory {
						t.ChatHistory[idx].DiffSummary = ""
					}
				})
				c.TriggerFastSync()
			}
			break
		}
		targetDir := task.WorktreePath
		if targetDir == "" {
			targetDir = task.RepoPath
		}
		if targetDir == "" {
			break
		}
		if d, err := worktree.GetDiff(targetDir, task.BaseCommitSHA); err == nil {
			_ = store.GetStore().UpdateTaskEx(task.ID, false, func(t *model.Task) {
				t.DiffSummary = d
				for idx := len(t.ChatHistory) - 1; idx >= 0; idx-- {
					if t.ChatHistory[idx].Role == "assistant" {
						t.ChatHistory[idx].DiffSummary = d
						break
					}
				}
			})
			c.TriggerFastSync()
		}

	case "refresh_repos", "refresh_projects":
		// 按需触发：仅在项目管理/列表刷新时单次重新探测
		c.cfg.InvalidateReposCache()
		c.cfg.DiscoverRepoSummaries(true)
		log.Printf("🔄 收到按需刷新仓库元数据指令，已重新发现可用项目")
		c.TriggerFastSync()

	case "archive":
		actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.IsArchived = true
		})
		if actionErr == nil {
			log.Printf("📦 任务 %s 已成功归档 (工作区现场保留)", task.ID)
			c.TriggerFastSync()
		}

	case "unarchive":
		actionErr = store.GetStore().UpdateTask(task.ID, func(t *model.Task) {
			t.IsArchived = false
		})
		if actionErr == nil {
			log.Printf("📦 任务 %s 已恢复至活跃列表", task.ID)
			c.TriggerFastSync()
		}

	case "delete":
		// 取消当前任务正在运行的操作与模型进程（含级联停止协作子任务）
		agentctx.GetCoordinator().CancelTaskOps(task.ID)
		c.cancelOrchChildren(task.ID)
		_ = executor.GetManager().PauseExecution(task.ID)

		// 安全清理并关闭任务队列
		c.closeTaskQueue(task.ID)

		// 清理隔离工作区 (若存在)
		if task.WorktreePath != "" {
			repoPath := ""
			if repoCfg, ok := c.cfg.Repos[task.RepoName]; ok {
				repoPath = repoCfg.Path
			}
			if repoPath == "" {
				repoPath = filepath.Dir(filepath.Dir(task.WorktreePath))
			}
			_ = worktree.RemoveWorktree(repoPath, task.WorktreePath)
		}

		// 通知服务端按需清理附件存储
		c.deleteRemoteTaskAssets(task.ID)

		// 从 Antigravity Hub, Codex, DeepSeek 与 CodeBuddy 原生底座同步注销删除
		if task.NativeSessionID != "" {
			c.deleteNativeSession(task.ID, task.Engine, task.NativeSessionID, task.RepoPath)
		}

		// 从本地 Store 彻底移除
		actionErr = store.GetStore().DeleteTask(task.ID)
		if actionErr == nil {
			log.Printf("🗑️ 已成功删除本地任务 %s 并清理工作区现场", task.ID)
		}

	default:
		actionErr = fmt.Errorf("不支持的控制指令: %s", act.Action)
	}

	// 记录明确的 ACK 状态，并立即触发回传，减少前端等待确认延迟
	if actionErr != nil {
		c.recordACK(act.ID, act.TaskID, act.Action, "FAILED", actionErr.Error())
	} else {
		c.recordACK(act.ID, act.TaskID, act.Action, "ACKED", "")
	}
	c.TriggerImmediateSync()
}

func effectiveIdleSyncInterval(syncIntervalSec int) time.Duration {
	if syncIntervalSec <= 0 {
		return 12 * time.Second
	}
	d := time.Duration(syncIntervalSec) * time.Second
	if d < 10*time.Second {
		return 10 * time.Second
	}
	return d
}

// StartSyncLoop 启动常驻同步循环 (支持活跃任务高频毫秒级流式同步、服务端指令实时唤醒与空闲节电)
func (c *BrokerClient) StartSyncLoop(stopCh <-chan struct{}) {
	// 启动本地原生 App (Antigravity / Codex) 活跃文件毫秒级监听器
	c.startNativeAppWatcher(stopCh)
	c.startNativeHosts(stopCh)
	c.startActionWakeupStream(stopCh)

	idleInterval := effectiveIdleSyncInterval(c.cfg.RemoteControl.SyncIntervalSec)
	activeInterval := 400 * time.Millisecond

	currentInterval := idleInterval
	ticker := time.NewTicker(currentInterval)
	defer ticker.Stop()

	// 定期热重载凭据，感知外部更新的最新 Token
	tokenTicker := time.NewTicker(30 * time.Second)
	defer tokenTicker.Stop()

	var lastSyncTime time.Time
	c.TriggerFastSync()

	runImmediateSync := func() {
		for len(c.urgentSyncCh) > 0 {
			<-c.urgentSyncCh
		}
		for len(c.notifySyncCh) > 0 {
			<-c.notifySyncCh
		}
		lastSyncTime = time.Now()
		actions, err := c.SendHeartbeatOnce()
		if err != nil {
			log.Printf("⚠️ 实时唤醒心跳同步失败: %v", err)
			return
		}
		if len(actions) > 0 {
			c.ApplyActions(actions)
		}
	}

	for {
		// 优先响应服务端即时唤醒信号，避免 notifySyncCh 同时就绪时被 300ms 流式节流阻塞
		select {
		case <-stopCh:
			return
		case <-c.urgentSyncCh:
			runImmediateSync()
			continue
		default:
		}

		select {
		case <-stopCh:
			return
		case <-tokenTicker.C:
			c.ReloadToken()
		case <-c.urgentSyncCh:
			runImmediateSync()
		case <-c.notifySyncCh:
			// 节流快速同步：确保两次心跳之间至少间隔 300ms，且不阻塞 stopCh/urgentSyncCh 响应
			if len(c.urgentSyncCh) == 0 {
				if elapsed := time.Since(lastSyncTime); elapsed < 300*time.Millisecond {
					waitTimer := time.NewTimer(300*time.Millisecond - elapsed)
					select {
					case <-stopCh:
						waitTimer.Stop()
						return
					case <-c.urgentSyncCh:
						waitTimer.Stop()
						runImmediateSync()
						continue
					case <-waitTimer.C:
					}
				}
			}
			// 排空累积的多余通知
			for len(c.notifySyncCh) > 0 {
				<-c.notifySyncCh
			}
			lastSyncTime = time.Now()
			actions, err := c.SendHeartbeatOnce()
			if err != nil {
				log.Printf("⚠️ 远程流式心跳同步失败: %v", err)
				continue
			}
			if len(actions) > 0 {
				c.ApplyActions(actions)
			}
		case <-ticker.C:
			lastSyncTime = time.Now()
			actions, err := c.SendHeartbeatOnce()
			if err != nil {
				log.Printf("⚠️ 远程心跳同步失败: %v", err)
				continue
			}
			if len(actions) > 0 {
				c.ApplyActions(actions)
			}

			// 复用 SendHeartbeatOnce 内已统计的运行态标记，避免二次深拷贝全量任务
			hasRunning := c.hasRunningManagedTask

			// 仅当用户在控制台打开了会话、且该原生会话处于 RUNNING 状态时，才进入 400ms 高频同步
			if !hasRunning && len(c.GetActiveSubscribedTaskIDs()) > 0 {
				hasRunning = c.hasRunningNativeTask
			}

			// 动态调整心跳频率：任务运行中 400ms 高频同步，空闲时退回 idleInterval
			nextInterval := idleInterval
			if hasRunning {
				nextInterval = activeInterval
			}
			if nextInterval != currentInterval {
				currentInterval = nextInterval
				ticker.Reset(currentInterval)
			}
		}
	}
}

func (c *BrokerClient) startActionWakeupStream(stopCh <-chan struct{}) {
	safego.Go(func() {
		streamTLS := &tls.Config{}
		if c.cfg != nil {
			if built, err := c.cfg.RemoteControl.BuildTLSConfig(); built != nil && err == nil {
				streamTLS = built
			}
		}
		streamClient := &http.Client{
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				ResponseHeaderTimeout: 10 * time.Second,
				ForceAttemptHTTP2:     false,
				TLSNextProto:          make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
				TLSClientConfig:       streamTLS,
				IdleConnTimeout:       60 * time.Second,
			},
		}

		backoff := 500 * time.Millisecond
		const maxBackoff = 5 * time.Second

		wait := func(d time.Duration) bool {
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-stopCh:
				return false
			case <-timer.C:
				return true
			}
		}

		for {
			select {
			case <-stopCh:
				return
			default:
			}

			if c.cfg == nil || strings.TrimSpace(c.cfg.RemoteControl.ServerURL) == "" {
				if !wait(2 * time.Second) {
					return
				}
				continue
			}

			endpoint := strings.TrimRight(c.cfg.RemoteControl.ServerURL, "/") + "/api/agent/actions/stream"
			ctx, cancel := context.WithCancel(context.Background())
			stopWatcher := make(chan struct{})
			go func() {
				select {
				case <-stopCh:
					cancel()
				case <-stopWatcher:
				}
			}()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err != nil {
				close(stopWatcher)
				cancel()
				if !wait(backoff) {
					return
				}
				continue
			}
			req.Header.Set("Accept", "text/event-stream")
			if c.deviceID != "" {
				req.Header.Set("X-Agent-Device-ID", c.deviceID)
			}
			if token := c.GetToken(); token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			if enrollTok := c.GetEnrollToken(); enrollTok != "" {
				req.Header.Set("X-Agent-Enroll-Token", enrollTok)
			}

			resp, err := streamClient.Do(req)
			if err != nil {
				close(stopWatcher)
				cancel()
				if !wait(backoff) {
					return
				}
				backoff = min(backoff*2, maxBackoff)
				continue
			}

			if resp.StatusCode == http.StatusNotFound {
				resp.Body.Close()
				close(stopWatcher)
				cancel()
				if !wait(60 * time.Second) {
					return
				}
				continue
			}
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				resp.Body.Close()
				close(stopWatcher)
				cancel()
				c.ReloadToken()
				if !wait(3 * time.Second) {
					return
				}
				continue
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				close(stopWatcher)
				cancel()
				if !wait(backoff) {
					return
				}
				backoff = min(backoff*2, maxBackoff)
				continue
			}

			watchdog := time.AfterFunc(40*time.Second, cancel)
			scanner := bufio.NewScanner(resp.Body)
			scanner.Buffer(make([]byte, 8*1024), 64*1024)
			eventName := ""
			var eventData strings.Builder
			for scanner.Scan() {
				watchdog.Reset(40 * time.Second)
				line := scanner.Text()
				if line == "" {
					switch eventName {
					case "ready":
						backoff = 500 * time.Millisecond
					case "wakeup":
						backoff = 500 * time.Millisecond
						if raw := strings.TrimSpace(eventData.String()); raw != "" {
							var payload struct {
								ActiveTasks []string `json:"activeTasks"`
							}
							if json.Unmarshal([]byte(raw), &payload) == nil && len(payload.ActiveTasks) > 0 {
								c.SetActiveSubscribedTasks(payload.ActiveTasks)
							}
						}
						c.TriggerImmediateSync()
					}
					eventName = ""
					eventData.Reset()
					continue
				}
				if strings.HasPrefix(line, ":") {
					backoff = 500 * time.Millisecond
					continue
				}
				if val, ok := strings.CutPrefix(line, "event:"); ok {
					eventName = strings.TrimSpace(val)
				} else if val, ok := strings.CutPrefix(line, "data:"); ok {
					if eventData.Len() > 0 {
						eventData.WriteByte('\n')
					}
					eventData.WriteString(strings.TrimSpace(val))
				}
			}
			watchdog.Stop()
			resp.Body.Close()
			close(stopWatcher)
			cancel()

			if !wait(backoff) {
				return
			}
			backoff = min(backoff*2, maxBackoff)
		}
	})
}

func (c *BrokerClient) startNativeAppWatcher(stopCh <-chan struct{}) {
	safego.Go(func() {
		const (
			activeWatchInterval = 500 * time.Millisecond
			idleWatchInterval   = 2500 * time.Millisecond
		)
		currentInterval := idleWatchInterval
		ticker := time.NewTicker(currentInterval)
		defer ticker.Stop()

		type fileSnapshot struct {
			size int64
			mod  time.Time
		}
		type deepseekLockState struct {
			cwd    string
			path   string
			locked bool
		}
		type hubTrajectoryState struct {
			stepCount int
			status    string
			lastMod   string
		}
		lastSnapshots := make(map[string]fileSnapshot)
		deepseekLocks := make(map[string]deepseekLockState)
		lastHubStates := make(map[string]hubTrajectoryState)
		var lastChangeAt time.Time

		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				activeIDs := c.GetActiveSubscribedTaskIDs()
				trackedIDs := c.GetTrackedRunningNativeIDs()
				watchMap := make(map[string]bool, len(activeIDs)+len(trackedIDs))
				for _, id := range activeIDs {
					watchMap[id] = true
				}
				for _, id := range trackedIDs {
					watchMap[id] = true
				}
				if len(watchMap) == 0 {
					if len(lastSnapshots) > 0 || len(lastHubStates) > 0 {
						lastSnapshots = make(map[string]fileSnapshot)
						clear(deepseekLocks)
						clear(lastHubStates)
					}
					if currentInterval != idleWatchInterval {
						currentInterval = idleWatchInterval
						ticker.Reset(currentInterval)
					}
					continue
				}

				hasChange := false
				var hubSummaries map[string]hubclient.TrajectorySummary
				hubQueried := false

				for id := range watchMap {
					parts := strings.SplitN(id, ":", 2)
					if len(parts) != 2 {
						continue
					}
					eng := parts[0]
					sessID := parts[1]

					if model.NormalizeEngine(eng) == "antigravity" {
						if !hubQueried {
							hubQueried = true
							if hub, hErr := hubclient.GetActiveClient(); hErr == nil {
								hCtx, hCancel := context.WithTimeout(context.Background(), 2*time.Second)
								hubSummaries, _ = hub.GetAllCascadeTrajectories(hCtx)
								hCancel()
							}
						}
						if hubSummaries != nil {
							if sum, ok := hubSummaries[sessID]; ok {
								cur := hubTrajectoryState{
									stepCount: sum.StepCount,
									status:    sum.Status,
									lastMod:   sum.LastModifiedTime,
								}
								if prev, exists := lastHubStates[id]; exists && cur != prev {
									hasChange = true
								}
								lastHubStates[id] = cur
							} else if _, exists := lastHubStates[id]; exists {
								delete(lastHubStates, id)
								hasChange = true
							}
						}
					}

					transcriptPath := discovery.FindNativeSessionPath(eng, sessID)
					projectionChanged := false
					if transcriptPath != "" {
						if fi, err := os.Stat(transcriptPath); err == nil {
							prev, exists := lastSnapshots[transcriptPath]
							if !exists || fi.Size() != prev.size || !fi.ModTime().Equal(prev.mod) {
								lastSnapshots[transcriptPath] = fileSnapshot{size: fi.Size(), mod: fi.ModTime()}
								projectionChanged = true
								hasChange = true
							}
						}
					}
					if model.NormalizeEngine(eng) != "deepseek" {
						continue
					}
					state, known := deepseekLocks[id]
					if projectionChanged || !known {
						if detail, err := deepseekclient.ReadSessionDetail(sessID); err == nil {
							state.cwd = detail.Cwd
							state.path = deepseekclient.SessionLockPath(sessID, detail.Cwd)
						}
					}
					if state.path == "" {
						continue
					}
					// Detect advisory flock acquisition/release transitions as well as file mtime updates.
					nowLocked := deepseekclient.IsSessionLocked(sessID, state.cwd)
					if !known || nowLocked != state.locked {
						state.locked = nowLocked
						if known {
							hasChange = true
						}
					}
					deepseekLocks[id] = state

					fi, err := os.Lstat(state.path)
					prev, exists := lastSnapshots[state.path]
					if err == nil && (!exists || !fi.ModTime().Equal(prev.mod)) {
						lastSnapshots[state.path] = fileSnapshot{mod: fi.ModTime()}
						hasChange = true
					} else if os.IsNotExist(err) && exists {
						delete(lastSnapshots, state.path)
						hasChange = true
					}
				}

				if hasChange {
					lastChangeAt = time.Now()
					c.TriggerFastSync()
				}
				nextInterval := idleWatchInterval
				if len(activeIDs) > 0 && (hasChange || c.hasRunningNativeTask || (!lastChangeAt.IsZero() && time.Since(lastChangeAt) < 15*time.Second)) {
					nextInterval = activeWatchInterval
				}
				if nextInterval != currentInterval {
					currentInterval = nextInterval
					ticker.Reset(currentInterval)
				}
			}
		}
	})
}
