package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

const (
	sessionProjectsFileName = "agent_session_projects.json"
	sessionPrefsFileName    = "agent_session_prefs.json"
	deletionStateFileName   = "agent_deletions.json"
	engineRefreshTimeout    = 30 * time.Second
	maxSessionPrefsBytes    = 64 * 1024
)

type sessionTasksCacheEntry struct {
	deviceIDs      []string
	tasks          []*proto.Task
	total          int
	availableRepos []string
	repoDetails    map[string]proto.RepoSummary
	cachedAt       time.Time
}

type sessionDeviceKey struct {
	sessionID string
	deviceID  string
}

type subscription struct {
	sessionID      string
	createdAt      time.Time
	ch             chan *proto.Task
	allowedDevices map[string]bool
	revoked        chan struct{}
	revokeOnce     sync.Once
}

func (s *subscription) revoke() {
	if s != nil && s.revoked != nil {
		s.revokeOnce.Do(func() { close(s.revoked) })
	}
}

type roomEvent struct {
	Reason string `json:"reason"`
	RoomID string `json:"roomId"`
}

type roomSubscription struct {
	roomID     string
	sessionID  string
	createdAt  time.Time
	ch         chan roomEvent
	revoked    chan struct{}
	revokeOnce sync.Once
}

func (s *roomSubscription) revoke() {
	if s != nil && s.revoked != nil {
		s.revokeOnce.Do(func() { close(s.revoked) })
	}
}

type homeEvent struct {
	Reason   string `json:"reason"`
	DeviceID string `json:"deviceId,omitempty"`
}

type homeSubscription struct {
	sessionID      string
	createdAt      time.Time
	ch             chan homeEvent
	allowedDevices map[string]bool
	revoked        chan struct{}
	revokeOnce     sync.Once
}

func (s *homeSubscription) revoke() {
	if s != nil && s.revoked != nil {
		s.revokeOnce.Do(func() { close(s.revoked) })
	}
}

// Broker 在服务端维护各已认证设备的任务快照、待办指令队列与 SSE 实时广播
type Broker struct {
	mu                  sync.RWMutex
	syncRevision        uint64
	clientTasks         map[string][]*proto.Task                  // deviceId -> tasks
	clientHostname      map[string]string                         // deviceId -> hostname
	clientRepos         map[string][]string                       // deviceId -> available repos
	clientRepoDetails   map[string]map[string]proto.RepoSummary   // deviceId -> repoName -> summary
	clientEngines       map[string][]proto.EngineInfo             // deviceId -> engines
	clientSourcePlugins map[string][]proto.SourcePluginDescriptor // deviceId -> installed source plugins
	clientSourceItems   map[string]map[string][]proto.SourceItem  // deviceId -> pluginId -> items
	sourceWaiters       map[string]chan proto.SourceQueryResult   // requestId -> waiter channel
	clientDoctor        map[string]*proto.DoctorReport            // deviceId -> doctor report
	lastHeartbeat       map[string]time.Time                      // deviceId -> last heartbeat
	pendingActions      map[string][]*proto.ActionCommand         // deviceId -> pending actions
	actionHistory       map[string]*proto.ActionCommand           // actionId -> action
	actionWaiters       map[string]chan proto.ActionACK           // actionId -> completion waiter
	agentRuntimes       map[string]proto.AgentRuntimeInfo
	agentUpdates        map[string]agentUpdateRecord
	agentUpdatesPath    string
	agentUpdatesErr     error

	sessionProjects     map[string][]string // sessionId -> watched projects
	sessionProjectsPath string
	sessionPrefs        map[string]map[string]any // sessionId -> user UI preferences
	sessionPrefsPath    string
	sessionTasksCache   map[sessionDeviceKey]*sessionTasksCacheEntry

	deletedTasks       map[string]time.Time // deviceId\x00taskId -> deletedAt
	deletionStatePath  string
	deletionStateErr   error
	deletionStateDirty bool
	sqlite             *brokerSQLiteStore
	lastPersistAt      map[string]time.Time
	persistMu          sync.Mutex
	persistQueue       map[string]persistedDeviceSnapshot
	persistWake        chan struct{}
	persistStop        chan struct{}
	persistDone        chan struct{}
	persistClosed      bool

	subscribersMu           sync.RWMutex
	maxSSEPerSessionFn      func(string) int
	subscribers             map[string]map[*subscription]bool     // taskId -> subscribers
	homeSubscribers         map[*homeSubscription]bool            // active home page SSE streams
	roomSubscribers         map[string]map[*roomSubscription]bool // roomId -> subscribers
	deviceActionSubscribers map[string]map[chan struct{}]bool     // deviceId -> wakeup channels
	taskDevices             map[string]string                     // taskId -> deviceId
	assetDevices            map[string]string                     // assetKey -> deviceId
	assetSessions           map[string]string                     // assetKey -> sessionId
	assetTasks              map[string]string                     // assetKey -> taskId
	activeDetailTasks       map[string]time.Time                  // taskId -> lastRequestedAt
}

// Server 是可独立部署也可挂载到主站路由的 Agent 控制台服务端实例
type Server struct {
	cfg                  Config
	pairing              *PairingStore
	broker               *Broker
	webpush              *webPushManager
	githubLatestMu       sync.Mutex
	githubLatestTag      string
	githubLatestAt       time.Time
	githubLatestFetching bool
	githubLatestClient   *http.Client
}

func New(cfg Config) *Server {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = "data"
	}
	cfg.DataDir = dataDir
	if strings.TrimSpace(cfg.BinDir) == "" {
		cfg.BinDir = "bin"
	}
	if cfg.AssetStore == nil {
		cfg.AssetStore = NewLocalAssetStore(dataDir)
	}

	b := &Broker{
		clientTasks:         make(map[string][]*proto.Task),
		clientHostname:      make(map[string]string),
		clientRepos:         make(map[string][]string),
		clientRepoDetails:   make(map[string]map[string]proto.RepoSummary),
		clientEngines:       make(map[string][]proto.EngineInfo),
		clientSourcePlugins: make(map[string][]proto.SourcePluginDescriptor),
		clientSourceItems:   make(map[string]map[string][]proto.SourceItem),
		sourceWaiters:       make(map[string]chan proto.SourceQueryResult),
		clientDoctor:        make(map[string]*proto.DoctorReport),
		lastHeartbeat:       make(map[string]time.Time),
		pendingActions:      make(map[string][]*proto.ActionCommand),
		actionHistory:       make(map[string]*proto.ActionCommand),
		actionWaiters:       make(map[string]chan proto.ActionACK),
		agentRuntimes:       make(map[string]proto.AgentRuntimeInfo),
		agentUpdates:        make(map[string]agentUpdateRecord),
		agentUpdatesPath:    filepath.Join(dataDir, "agent_updates.json"),
		sessionProjects:     make(map[string][]string),
		sessionProjectsPath: filepath.Join(dataDir, sessionProjectsFileName),
		sessionPrefs:        make(map[string]map[string]any),
		sessionPrefsPath:    filepath.Join(dataDir, sessionPrefsFileName),
		sessionTasksCache:   make(map[sessionDeviceKey]*sessionTasksCacheEntry),
		deletedTasks:        make(map[string]time.Time),
		deletionStatePath:   filepath.Join(dataDir, deletionStateFileName),
		lastPersistAt:       make(map[string]time.Time),
		maxSSEPerSessionFn: func() func(string) int {
			if cfg.Hooks != nil {
				return cfg.Hooks.MaxSSEPerSession
			}
			return nil
		}(),
		subscribers:             make(map[string]map[*subscription]bool),
		homeSubscribers:         make(map[*homeSubscription]bool),
		roomSubscribers:         make(map[string]map[*roomSubscription]bool),
		deviceActionSubscribers: make(map[string]map[chan struct{}]bool),
		taskDevices:             make(map[string]string),
		assetDevices:            make(map[string]string),
		assetSessions:           make(map[string]string),
		assetTasks:              make(map[string]string),
		activeDetailTasks:       make(map[string]time.Time),
	}

	if data, err := os.ReadFile(b.sessionProjectsPath); err == nil {
		var loaded map[string][]string
		if json.Unmarshal(data, &loaded) == nil && loaded != nil {
			b.sessionProjects = loaded
		}
	}
	if data, err := os.ReadFile(b.sessionPrefsPath); err == nil {
		var loaded map[string]map[string]any
		if json.Unmarshal(data, &loaded) == nil && loaded != nil {
			b.sessionPrefs = loaded
		}
	}
	b.deletionStateErr = b.loadDeletions()
	b.agentUpdatesErr = b.loadAgentUpdates()
	if b.deletionStateErr != nil {
		log.Printf("[AgentServer] 无法恢复会话删除记录: %v", b.deletionStateErr)
	}
	b.initSQLite(dataDir)

	ps := NewPairingStore(dataDir)
	ps.ConfigureAccess(cfg.EnrollMode, cfg.BootstrapSecret, cfg.AdminDeviceIDs, cfg.AdminSessionIDs)
	ps.SetHooks(cfg.Hooks)

	return &Server{
		cfg:     cfg,
		pairing: ps,
		broker:  b,
		webpush: newWebPushManager(b.sqlite, cfg.VAPIDSubject),
	}
}

func (s *Server) Pairing() *PairingStore {
	return s.pairing
}

func (b *Broker) deviceStatusLocked(deviceID string) (online bool, lastSeen int64, hostname string) {
	if t, ok := b.lastHeartbeat[deviceID]; ok && !t.IsZero() {
		lastSeen = t.Unix()
		online = time.Since(t) < 35*time.Second
	}
	hostname = b.clientHostname[deviceID]
	return online, lastSeen, hostname
}

func (b *Broker) DeviceStatus(deviceID string) (online bool, lastSeen int64, hostname string) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.deviceStatusLocked(deviceID)
}

func (b *Broker) InvalidateDeviceCachesLocked(deviceID string) {
	if deviceID == "" {
		clear(b.sessionTasksCache)
		return
	}
	for key, entry := range b.sessionTasksCache {
		if key.deviceID == deviceID || (entry != nil && slices.Contains(entry.deviceIDs, deviceID)) {
			delete(b.sessionTasksCache, key)
		}
	}
}

func (b *Broker) InvalidateSessionCache(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key := range b.sessionTasksCache {
		if key.sessionID == sessionID {
			delete(b.sessionTasksCache, key)
		}
	}
}

func (b *Broker) saveSessionProjectsLocked() error {
	dir := filepath.Dir(b.sessionProjectsPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-projects-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(b.sessionProjects)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), b.sessionProjectsPath)
}

func (b *Broker) getSessionProjectsLocked(sessionID string) []string {
	if sessionID == "" || b.sessionProjects == nil {
		return []string{}
	}
	list := b.sessionProjects[sessionID]
	if list == nil {
		return []string{}
	}
	res := make([]string, len(list))
	copy(res, list)
	return res
}

func (b *Broker) GetSessionProjects(sessionID string) []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.getSessionProjectsLocked(sessionID)
}

func (b *Broker) updateSessionProject(key, project string, add bool) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	previous := b.sessionProjects[key]
	index := slices.Index(previous, project)
	if add == (index >= 0) {
		return b.getSessionProjectsLocked(key), nil
	}
	updated := b.getSessionProjectsLocked(key)
	if add {
		updated = append(updated, project)
	} else {
		updated = slices.Delete(updated, index, index+1)
	}
	b.sessionProjects[key] = updated
	if err := b.saveSessionProjectsLocked(); err != nil {
		b.sessionProjects[key] = previous
		return nil, err
	}
	return updated, nil
}

// CopySessionProjects copies watched custom projects per device from srcSess to dstSess.
func (b *Broker) CopySessionProjects(srcSess, dstSess *SessionRecord) {
	if srcSess == nil || dstSess == nil || b.sessionProjects == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := false
	for _, devID := range srcSess.DeviceIDs {
		if devID == "" {
			continue
		}
		srcKey := srcSess.projectKey(devID)
		dstKey := dstSess.projectKey(devID)
		if srcKey == dstKey {
			continue
		}
		srcProjects := b.sessionProjects[srcKey]
		if len(srcProjects) == 0 {
			continue
		}
		dstProjects := b.getSessionProjectsLocked(dstKey)
		for _, proj := range srcProjects {
			if proj != "" && !slices.Contains(dstProjects, proj) {
				dstProjects = append(dstProjects, proj)
				changed = true
			}
		}
		b.sessionProjects[dstKey] = dstProjects
	}
	if changed {
		_ = b.saveSessionProjectsLocked()
	}
}

func (b *Broker) saveSessionPrefsLocked() error {
	if b.sessionPrefsPath == "" {
		return nil
	}
	dir := filepath.Dir(b.sessionPrefsPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-session-prefs-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(b.sessionPrefs)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), b.sessionPrefsPath)
}

func clonePrefsMap(src map[string]any) map[string]any {
	if len(src) == 0 {
		return map[string]any{}
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func (b *Broker) GetSessionPrefs(sessionID string) map[string]any {
	if sessionID == "" {
		return map[string]any{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return clonePrefsMap(b.sessionPrefs[sessionID])
}

func (b *Broker) MergeSessionPrefs(sessionID string, patch map[string]any) (map[string]any, error) {
	if sessionID == "" {
		return map[string]any{}, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessionPrefs == nil {
		b.sessionPrefs = make(map[string]map[string]any)
	}
	prev := clonePrefsMap(b.sessionPrefs[sessionID])
	next := clonePrefsMap(prev)
	for k, v := range patch {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if v == nil {
			delete(next, key)
		} else {
			next[key] = v
		}
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxSessionPrefsBytes {
		return nil, fmt.Errorf("偏好配置超过大小限制")
	}
	b.sessionPrefs[sessionID] = next
	if err := b.saveSessionPrefsLocked(); err != nil {
		b.sessionPrefs[sessionID] = prev
		return nil, err
	}
	return clonePrefsMap(next), nil
}

func (b *Broker) CopySessionPrefs(srcSessionID, dstSessionID string) {
	if srcSessionID == "" || dstSessionID == "" || srcSessionID == dstSessionID {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	src := b.sessionPrefs[srcSessionID]
	if len(src) == 0 {
		return
	}
	if b.sessionPrefs == nil {
		b.sessionPrefs = make(map[string]map[string]any)
	}
	dst := clonePrefsMap(b.sessionPrefs[dstSessionID])
	changed := false
	for k, v := range src {
		if _, exists := dst[k]; !exists {
			dst[k] = v
			changed = true
		}
	}
	if changed {
		b.sessionPrefs[dstSessionID] = dst
		_ = b.saveSessionPrefsLocked()
	}
}

func (b *Broker) SetTaskDevice(taskID, deviceID string) {
	if taskID == "" || deviceID == "" {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	b.taskDevices[taskID] = deviceID
}

func (b *Broker) GetTaskDevice(taskID string) string {
	b.subscribersMu.RLock()
	defer b.subscribersMu.RUnlock()
	return b.taskDevices[taskID]
}

// WasTaskDeletedByDevice reports whether devID has a deletion tombstone for taskID.
func (b *Broker) WasTaskDeletedByDevice(devID, taskID string) bool {
	if devID == "" || taskID == "" {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if _, ok := b.deletedTasks[deletionKey(devID, taskID)]; ok {
		return true
	}
	stripped := proto.StripEnginePrefix(taskID)
	if stripped != "" && stripped != taskID {
		if _, ok := b.deletedTasks[deletionKey(devID, stripped)]; ok {
			return true
		}
	}
	return false
}

func (b *Broker) RegisterAsset(key, deviceID, sessionID, taskID string) {
	if key == "" {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	if deviceID != "" {
		b.assetDevices[key] = deviceID
	}
	if sessionID != "" {
		b.assetSessions[key] = sessionID
	}
	if taskID != "" {
		b.assetTasks[key] = taskID
	}
}

// RegisterSourceItemsAssets records device ownership for attachments reported by
// local source plugins (e.g. cached Feishu/issue screenshots) so they remain
// accessible via /api/agent/assets/view even after a server restart clears memory.
func (b *Broker) RegisterSourceItemsAssets(deviceID string, items ...proto.SourceItem) {
	if deviceID == "" || len(items) == 0 {
		return
	}
	var keys []string
	for _, item := range items {
		for _, att := range item.Attachments {
			if k := strings.TrimSpace(att.Key); k != "" {
				keys = append(keys, k)
			}
		}
	}
	if len(keys) == 0 {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	for _, k := range keys {
		if b.assetDevices[k] == "" {
			b.assetDevices[k] = deviceID
		}
	}
}

func (b *Broker) CanSessionAccessAsset(key string, sess *SessionRecord) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.canSessionAccessAssetLocked(key, sess)
}

func (b *Broker) canSessionAccessAssetLocked(key string, sess *SessionRecord) bool {
	if key == "" || sess == nil {
		return false
	}
	b.subscribersMu.RLock()
	if b.assetSessions[key] == sess.SessionID {
		b.subscribersMu.RUnlock()
		return true
	}
	if devID := b.assetDevices[key]; devID != "" && sess.IsDeviceOwner(devID) {
		b.subscribersMu.RUnlock()
		return true
	}
	targetTaskID := b.assetTasks[key]
	b.subscribersMu.RUnlock()

	if b.sqlite != nil && b.sqlite.canSessionAccessRoomAsset(key, sess.SessionID) {
		return true
	}

	if targetTaskID == "" {
		parts := strings.Split(strings.Trim(key, "/"), "/")
		if len(parts) >= 2 {
			candidate := parts[1]
			if candidate != "temp" && !strings.HasPrefix(candidate, "temp_") {
				targetTaskID = candidate
			}
		}
	}
	if targetTaskID != "" {
		if devID := b.GetTaskDevice(targetTaskID); devID != "" && sess.IsDeviceOwner(devID) {
			return true
		}
	}

	for _, devID := range sess.DeviceIDs {
		if !sess.OwnsDevice(devID) {
			continue
		}
		if sess.IsDeviceOwner(devID) {
			for _, items := range b.clientSourceItems[devID] {
				for _, item := range items {
					for _, att := range item.Attachments {
						if att.Key == key {
							return true
						}
					}
				}
			}
		}
		for _, t := range b.clientTasks[devID] {
			if t != nil && (!sess.IsDeviceOwner(devID) && !sess.RepoAllowed(devID, t.RepoName)) {
				continue
			}
			if targetTaskID != "" && t.ID == targetTaskID {
				return true
			}
			for _, att := range t.Attachments {
				if att.Key == key {
					return true
				}
			}
			for _, msg := range t.ChatHistory {
				for _, att := range msg.Attachments {
					if att.Key == key {
						return true
					}
				}
			}
		}
	}
	return false
}

func (b *Broker) CanDeviceAccessAsset(key, deviceID string) bool {
	if key == "" || deviceID == "" {
		return false
	}
	b.subscribersMu.RLock()
	if b.assetDevices[key] == deviceID || b.assetDevices[key] == "" {
		if b.assetDevices[key] == deviceID {
			b.subscribersMu.RUnlock()
			return true
		}
	}
	targetTaskID := b.assetTasks[key]
	b.subscribersMu.RUnlock()

	if targetTaskID != "" && b.GetTaskDevice(targetTaskID) == deviceID {
		return true
	}
	if b.sqlite != nil && b.sqlite.canDeviceAccessRoomAsset(key, deviceID) {
		return true
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, t := range b.clientTasks[deviceID] {
		if t == nil {
			continue
		}
		if targetTaskID != "" && t.ID == targetTaskID {
			return true
		}
		for _, att := range t.Attachments {
			if att.Key == key {
				return true
			}
		}
		for _, msg := range t.ChatHistory {
			for _, att := range msg.Attachments {
				if att.Key == key {
					return true
				}
			}
		}
	}
	return false
}

func (b *Broker) SubscribeTask(taskID string, allowedDevices []string) (chan *proto.Task, func()) {
	ch, _, unsub := b.SubscribeTaskSession(taskID, "", allowedDevices)
	return ch, unsub
}

// enforceSessionSSELimitLocked evicts oldest SSE streams for sessionID when MaxSSEPerSession hook returns a positive cap.
// Caller must hold b.subscribersMu.Lock().
func (b *Broker) enforceSessionSSELimitLocked(sessionID string) {
	if sessionID == "" || b.maxSSEPerSessionFn == nil {
		return
	}
	limit := b.maxSSEPerSessionFn(sessionID)
	if limit <= 0 {
		return
	}
	for {
		count := 0
		var oldestKind string
		var oldestTime time.Time
		var oldestTaskID string
		var oldestTaskSub *subscription
		var oldestHomeSub *homeSubscription
		var oldestRoomID string
		var oldestRoomSub *roomSubscription

		for tid, subs := range b.subscribers {
			for sub := range subs {
				if sub.sessionID != sessionID {
					continue
				}
				count++
				if oldestKind == "" || sub.createdAt.Before(oldestTime) {
					oldestKind = "task"
					oldestTime = sub.createdAt
					oldestTaskID = tid
					oldestTaskSub = sub
				}
			}
		}
		for sub := range b.homeSubscribers {
			if sub.sessionID != sessionID {
				continue
			}
			count++
			if oldestKind == "" || sub.createdAt.Before(oldestTime) {
				oldestKind = "home"
				oldestTime = sub.createdAt
				oldestHomeSub = sub
			}
		}
		for rid, subs := range b.roomSubscribers {
			for sub := range subs {
				if sub.sessionID != sessionID {
					continue
				}
				count++
				if oldestKind == "" || sub.createdAt.Before(oldestTime) {
					oldestKind = "room"
					oldestTime = sub.createdAt
					oldestRoomID = rid
					oldestRoomSub = sub
				}
			}
		}
		if count < limit || oldestKind == "" {
			return
		}
		switch oldestKind {
		case "task":
			if subs := b.subscribers[oldestTaskID]; subs != nil {
				delete(subs, oldestTaskSub)
				if len(subs) == 0 {
					delete(b.subscribers, oldestTaskID)
				}
			}
			oldestTaskSub.revoke()
		case "home":
			delete(b.homeSubscribers, oldestHomeSub)
			oldestHomeSub.revoke()
		case "room":
			if subs := b.roomSubscribers[oldestRoomID]; subs != nil {
				delete(subs, oldestRoomSub)
				if len(subs) == 0 {
					delete(b.roomSubscribers, oldestRoomID)
				}
			}
			oldestRoomSub.revoke()
		}
	}
}

func (b *Broker) ActiveSSECount() int {
	if b == nil {
		return 0
	}
	b.subscribersMu.RLock()
	defer b.subscribersMu.RUnlock()
	n := len(b.homeSubscribers)
	for _, subs := range b.subscribers {
		n += len(subs)
	}
	for _, subs := range b.roomSubscribers {
		n += len(subs)
	}
	return n
}

func (b *Broker) OnlineDeviceCount() int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	n := 0
	for _, t := range b.lastHeartbeat {
		if !t.IsZero() && time.Since(t) < 35*time.Second {
			n++
		}
	}
	return n
}

func (b *Broker) DeviceAssetKeys(deviceID string) []string {
	if b == nil || deviceID == "" {
		return nil
	}
	seen := make(map[string]bool)
	b.subscribersMu.RLock()
	for k, did := range b.assetDevices {
		if did == deviceID && k != "" {
			seen[k] = true
		}
	}
	b.subscribersMu.RUnlock()

	b.mu.RLock()
	for _, t := range b.clientTasks[deviceID] {
		if t == nil {
			continue
		}
		for _, att := range t.Attachments {
			if att.Key != "" {
				seen[att.Key] = true
			}
		}
		for _, msg := range t.ChatHistory {
			for _, att := range msg.Attachments {
				if att.Key != "" {
					seen[att.Key] = true
				}
			}
		}
	}
	b.mu.RUnlock()

	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	return out
}

func (b *Broker) SubscribeTaskSession(taskID, sessionID string, allowedDevices []string) (chan *proto.Task, <-chan struct{}, func()) {
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()

	b.enforceSessionSSELimitLocked(sessionID)

	ch := make(chan *proto.Task, 32)
	revoked := make(chan struct{})
	allowed := make(map[string]bool, len(allowedDevices))
	for _, d := range allowedDevices {
		if d != "" {
			allowed[d] = true
		}
	}
	sub := &subscription{
		sessionID:      sessionID,
		createdAt:      time.Now(),
		ch:             ch,
		allowedDevices: allowed,
		revoked:        revoked,
	}
	if b.subscribers[taskID] == nil {
		b.subscribers[taskID] = make(map[*subscription]bool)
	}
	b.subscribers[taskID][sub] = true

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.subscribersMu.Lock()
			defer b.subscribersMu.Unlock()
			if subs, ok := b.subscribers[taskID]; ok {
				delete(subs, sub)
				if len(subs) == 0 {
					delete(b.subscribers, taskID)
				}
			}
			close(ch)
		})
	}
	return ch, revoked, unsubscribe
}

func (b *Broker) SubscribeHome(allowedDevices []string) (chan homeEvent, func()) {
	ch, _, unsub := b.SubscribeHomeSession("", allowedDevices)
	return ch, unsub
}

func (b *Broker) SubscribeHomeSession(sessionID string, allowedDevices []string) (chan homeEvent, <-chan struct{}, func()) {
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()

	b.enforceSessionSSELimitLocked(sessionID)

	ch := make(chan homeEvent, 8)
	revoked := make(chan struct{})
	allowed := make(map[string]bool, len(allowedDevices))
	for _, d := range allowedDevices {
		if d != "" {
			allowed[d] = true
		}
	}
	sub := &homeSubscription{
		sessionID:      sessionID,
		createdAt:      time.Now(),
		ch:             ch,
		allowedDevices: allowed,
		revoked:        revoked,
	}
	b.homeSubscribers[sub] = true

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.subscribersMu.Lock()
			defer b.subscribersMu.Unlock()
			delete(b.homeSubscribers, sub)
			close(ch)
		})
	}
	return ch, revoked, unsubscribe
}

// RevokeSubscriptions closes active task, home, and room SSE streams matching sessionID and/or deviceID.
func (b *Broker) RevokeSubscriptions(sessionID, deviceID string) {
	if sessionID == "" && deviceID == "" {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()

	for taskID, subs := range b.subscribers {
		for sub := range subs {
			if sessionID != "" && sub.sessionID != sessionID {
				continue
			}
			if deviceID != "" && !sub.allowedDevices[deviceID] {
				continue
			}
			delete(subs, sub)
			sub.revoke()
		}
		if len(subs) == 0 {
			delete(b.subscribers, taskID)
		}
	}

	for sub := range b.homeSubscribers {
		if sessionID != "" && sub.sessionID != sessionID {
			continue
		}
		if deviceID != "" && !sub.allowedDevices[deviceID] {
			continue
		}
		delete(b.homeSubscribers, sub)
		sub.revoke()
	}

	if sessionID != "" {
		for roomID, subs := range b.roomSubscribers {
			for sub := range subs {
				if sub.sessionID == sessionID {
					delete(subs, sub)
					sub.revoke()
				}
			}
			if len(subs) == 0 {
				delete(b.roomSubscribers, roomID)
			}
		}
	}
}

// RevokeRoomSubscriptions closes and removes all SSE subscribers for a dissolved room.
func (b *Broker) RevokeRoomSubscriptions(roomID string) {
	if b == nil || roomID == "" {
		return
	}
	b.subscribersMu.Lock()
	subs := b.roomSubscribers[roomID]
	delete(b.roomSubscribers, roomID)
	b.subscribersMu.Unlock()
	for sub := range subs {
		sub.revoke()
	}
}

// DeleteAssetKeys removes in-memory asset ownership mappings for the provided keys.
func (b *Broker) DeleteAssetKeys(keys []string) {
	if b == nil || len(keys) == 0 {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	for _, k := range keys {
		if k != "" {
			delete(b.assetDevices, k)
			delete(b.assetSessions, k)
			delete(b.assetTasks, k)
		}
	}
}

// DeleteTaskAssetsMemory removes in-memory asset and task routing entries for a deleted task.
func (b *Broker) DeleteTaskAssetsMemory(task *proto.Task) {
	if b == nil || task == nil {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	delete(b.taskDevices, task.ID)
	for _, att := range task.Attachments {
		if att.Key != "" {
			delete(b.assetDevices, att.Key)
			delete(b.assetSessions, att.Key)
			delete(b.assetTasks, att.Key)
		}
	}
	for _, m := range task.ChatHistory {
		for _, att := range m.Attachments {
			if att.Key != "" {
				delete(b.assetDevices, att.Key)
				delete(b.assetSessions, att.Key)
				delete(b.assetTasks, att.Key)
			}
		}
	}
	for k, tid := range b.assetTasks {
		if tid == task.ID {
			delete(b.assetDevices, k)
			delete(b.assetSessions, k)
			delete(b.assetTasks, k)
		}
	}
}

// CleanupSessionState removes persisted prefs, watched projects, and asset links for a removed session.
func (b *Broker) CleanupSessionState(sessionID string) {
	if b == nil || sessionID == "" {
		return
	}
	b.mu.Lock()
	prefsChanged := false
	if _, ok := b.sessionPrefs[sessionID]; ok {
		delete(b.sessionPrefs, sessionID)
		prefsChanged = true
	}
	if prefsChanged {
		_ = b.saveSessionPrefsLocked()
	}

	projectsChanged := false
	if _, ok := b.sessionProjects[sessionID]; ok {
		delete(b.sessionProjects, sessionID)
		projectsChanged = true
	}
	prefix := sessionID + "/"
	for k := range b.sessionProjects {
		if strings.HasPrefix(k, prefix) {
			delete(b.sessionProjects, k)
			projectsChanged = true
		}
	}
	if projectsChanged {
		_ = b.saveSessionProjectsLocked()
	}
	b.mu.Unlock()

	b.subscribersMu.Lock()
	for k, sid := range b.assetSessions {
		if sid == sessionID {
			delete(b.assetSessions, k)
		}
	}
	b.subscribersMu.Unlock()
}

// CleanupDeviceDataLocked removes all server-side state for a revoked device under b.mu
// and returns task IDs / asset keys whose files should be cleaned up.
func (b *Broker) CleanupDeviceDataLocked(deviceID string) (taskIDs []string, assetKeys []string) {
	seenTasks := make(map[string]bool)
	for _, t := range b.clientTasks[deviceID] {
		if t == nil {
			continue
		}
		if t.ID != "" && !seenTasks[t.ID] {
			seenTasks[t.ID] = true
			taskIDs = append(taskIDs, t.ID)
		}
		for _, att := range t.Attachments {
			if att.Key != "" {
				assetKeys = append(assetKeys, att.Key)
			}
		}
		for _, m := range t.ChatHistory {
			for _, att := range m.Attachments {
				if att.Key != "" {
					assetKeys = append(assetKeys, att.Key)
				}
			}
		}
	}

	delete(b.clientTasks, deviceID)
	delete(b.clientHostname, deviceID)
	delete(b.clientRepos, deviceID)
	delete(b.clientRepoDetails, deviceID)
	delete(b.clientEngines, deviceID)
	delete(b.clientSourcePlugins, deviceID)
	delete(b.clientSourceItems, deviceID)
	delete(b.clientDoctor, deviceID)
	delete(b.agentRuntimes, deviceID)
	delete(b.lastHeartbeat, deviceID)

	for _, act := range b.pendingActions[deviceID] {
		if act != nil && act.ID != "" {
			delete(b.actionHistory, act.ID)
		}
	}
	delete(b.pendingActions, deviceID)
	delPrefix := deleteActionPrefix(deviceID)
	for actID := range b.actionHistory {
		if strings.HasPrefix(actID, delPrefix) {
			delete(b.actionHistory, actID)
		}
	}

	if _, ok := b.agentUpdates[deviceID]; ok {
		delete(b.agentUpdates, deviceID)
		_ = b.persistAgentUpdatesLocked()
	}

	tombPrefix := deviceID + "\x00"
	tombChanged := false
	for k := range b.deletedTasks {
		if strings.HasPrefix(k, tombPrefix) {
			delete(b.deletedTasks, k)
			tombChanged = true
		}
	}
	if tombChanged {
		_ = b.persistDeletionsLocked()
	}

	projSuffix := "/" + deviceID
	projChanged := false
	for k := range b.sessionProjects {
		if strings.HasSuffix(k, projSuffix) {
			delete(b.sessionProjects, k)
			projChanged = true
		}
	}
	if projChanged {
		_ = b.saveSessionProjectsLocked()
	}

	b.InvalidateDeviceCachesLocked(deviceID)
	b.cancelPendingPersist(deviceID)
	if b.sqlite != nil {
		_ = b.sqlite.deleteDevice(deviceID)
	}

	b.subscribersMu.Lock()
	for tid, did := range b.taskDevices {
		if did == deviceID {
			if !seenTasks[tid] {
				seenTasks[tid] = true
				taskIDs = append(taskIDs, tid)
			}
			delete(b.taskDevices, tid)
		}
	}
	for k, did := range b.assetDevices {
		if did == deviceID {
			assetKeys = append(assetKeys, k)
			delete(b.assetDevices, k)
			delete(b.assetSessions, k)
			delete(b.assetTasks, k)
		}
	}
	b.subscribersMu.Unlock()

	return taskIDs, assetKeys
}

func (b *Broker) persistAgentUpdatesLocked() error {
	if b.agentUpdatesPath == "" {
		return nil
	}
	dir := filepath.Dir(b.agentUpdatesPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agent-updates-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(b.agentUpdates)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), b.agentUpdatesPath)
}

func (b *Broker) NotifyHomeEvent(deviceID, reason string) {
	if reason == "" {
		reason = "tasks"
	}
	b.subscribersMu.RLock()
	defer b.subscribersMu.RUnlock()

	if len(b.homeSubscribers) == 0 {
		return
	}
	ev := homeEvent{Reason: reason, DeviceID: deviceID}
	for sub := range b.homeSubscribers {
		if deviceID != "" && len(sub.allowedDevices) > 0 && !sub.allowedDevices[deviceID] {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

// SubscribeDeviceActions registers a wakeup channel notified whenever new actions are queued for deviceID.
func (b *Broker) SubscribeDeviceActions(deviceID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 4)
	if deviceID == "" {
		close(ch)
		return ch, func() {}
	}
	b.subscribersMu.Lock()
	if b.deviceActionSubscribers[deviceID] == nil {
		b.deviceActionSubscribers[deviceID] = make(map[chan struct{}]bool)
	}
	b.deviceActionSubscribers[deviceID][ch] = true
	b.subscribersMu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.subscribersMu.Lock()
			if subs, ok := b.deviceActionSubscribers[deviceID]; ok {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(b.deviceActionSubscribers, deviceID)
				}
			}
			b.subscribersMu.Unlock()
		})
	}
	return ch, unsubscribe
}

// NotifyDeviceAction wakes up any connected airhelm stream for deviceID.
func (b *Broker) NotifyDeviceAction(deviceID string) {
	if deviceID == "" {
		return
	}
	b.subscribersMu.RLock()
	subs := b.deviceActionSubscribers[deviceID]
	for ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	b.subscribersMu.RUnlock()
}

// HasPendingActions reports whether deviceID currently has queued actions waiting for delivery.
func (b *Broker) HasPendingActions(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.pendingActions[deviceID]) > 0
}

func (b *Broker) deviceTasksHomeDigestLocked(deviceID string) string {
	tasks := b.clientTasks[deviceID]
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d:", len(tasks))
	for _, t := range tasks {
		if t == nil {
			continue
		}
		fmt.Fprintf(&sb, "%s|%s|%d|%v|%v|%s|%s|%s;",
			t.ID, t.Status, t.UpdatedAt.UnixNano(), t.IsPinned, t.IsArchived, t.Title, t.MRURL, t.ActionPending)
	}
	return sb.String()
}

func (b *Broker) MarkDetailTaskActive(taskID string) {
	if taskID == "" {
		return
	}
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()
	b.activeDetailTasks[taskID] = time.Now()
}

func (b *Broker) GetActiveSubscribedTasks(deviceID string) []string {
	b.subscribersMu.Lock()
	defer b.subscribersMu.Unlock()

	taskSet := make(map[string]bool)
	for tid, subs := range b.subscribers {
		if len(subs) == 0 {
			continue
		}
		matched := false
		for sub := range subs {
			if len(sub.allowedDevices) == 0 || sub.allowedDevices[deviceID] {
				matched = true
				break
			}
		}
		if matched {
			taskSet[tid] = true
		}
	}

	now := time.Now()
	for tid, reqTime := range b.activeDetailTasks {
		if now.Sub(reqTime) > 60*time.Second {
			delete(b.activeDetailTasks, tid)
			continue
		}
		if ownerDev := b.taskDevices[tid]; ownerDev == "" || ownerDev == deviceID {
			taskSet[tid] = true
		}
	}

	if len(taskSet) == 0 {
		return nil
	}
	res := make([]string, 0, len(taskSet))
	for tid := range taskSet {
		res = append(res, tid)
	}
	return res
}

// BroadcastTask 必须在持有 b.mu.Lock() 或无竞态上下文中调用
func (b *Broker) BroadcastTask(deviceID string, task *proto.Task) {
	if task == nil || task.ID == "" {
		return
	}
	revision := uint64(time.Now().UnixMicro())
	if revision <= b.syncRevision {
		revision = b.syncRevision + 1
	}
	b.syncRevision, task.SyncRevision = revision, revision

	if deviceID != "" {
		b.InvalidateDeviceCachesLocked(deviceID)
	}

	b.subscribersMu.RLock()
	defer b.subscribersMu.RUnlock()

	subs, ok := b.subscribers[task.ID]
	if !ok || len(subs) == 0 {
		return
	}

	taskSnapshot := copyAgentTaskSnapshot(task)
	taskSnapshot.DeviceID = deviceID
	taskSnapshot.ClientHostname = b.clientHostname[deviceID]
	for sub := range subs {
		if len(sub.allowedDevices) > 0 && !sub.allowedDevices[deviceID] {
			continue
		}
		select {
		case sub.ch <- taskSnapshot:
		default:
		}
	}
}

func (b *Broker) GetTaskByIDForSession(taskID string, sess *SessionRecord) *proto.Task {
	if sess == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()

	for _, devID := range sess.DeviceIDs {
		if !sess.OwnsDevice(devID) {
			continue
		}
		for _, t := range b.clientTasks[devID] {
			if t != nil && t.ID == taskID {
				if !sess.RepoAllowed(devID, t.RepoName) {
					return nil
				}
				taskCopy := *t
				taskCopy.DeviceID = devID
				taskCopy.ClientHostname = b.clientHostname[devID]
				if len(t.ChatHistory) > 0 {
					taskCopy.ChatHistory = append([]proto.ChatMessage(nil), t.ChatHistory...)
				}
				if len(t.Attachments) > 0 {
					taskCopy.Attachments = append([]proto.TaskAttachment(nil), t.Attachments...)
				}
				if len(t.QueuedPrompts) > 0 {
					taskCopy.QueuedPrompts = append([]proto.QueuedPromptItem(nil), t.QueuedPrompts...)
				}
				if !t.IsExternalMirror && !proto.IsNativeTaskID(t.ID) {
					for _, act := range b.actionHistory {
						if act.TaskID == taskID {
							if taskCopy.LastAction == nil || (!act.CompletedAt.IsZero() && act.CompletedAt.After(taskCopy.LastAction.CompletedAt)) {
								taskCopy.LastAction = &proto.ActionSummary{
									ID:           act.ID,
									Action:       act.Action,
									Status:       act.Status,
									ErrorMessage: act.ErrorMessage,
									CompletedAt:  act.CompletedAt,
								}
							}
						}
					}
				}
				return &taskCopy
			}
		}
	}
	return nil
}

func (b *Broker) getActiveClientInfoLocked(deviceIDs []string) (int, string) {
	activeCount := 0
	activeHostname := ""
	for _, devID := range deviceIDs {
		if lastTime, ok := b.lastHeartbeat[devID]; ok && time.Since(lastTime) < 35*time.Second {
			activeCount++
			if activeHostname == "" && b.clientHostname[devID] != "" {
				activeHostname = b.clientHostname[devID]
			}
		}
	}
	return activeCount, activeHostname
}

func cleanContentForCompare(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, "[附件材料]"); idx != -1 {
		s = strings.TrimSpace(s[:idx])
	}
	if idx := strings.Index(s, "<USER_REQUEST>"); idx != -1 {
		rest := s[idx+len("<USER_REQUEST>"):]
		if end := strings.Index(rest, "</USER_REQUEST>"); end != -1 {
			s = rest[:end]
		} else {
			s = rest
		}
	}
	return strings.TrimSpace(s)
}

// SetBootstrapValidator registers a validation hook for first-time device registration.
func (s *Server) SetBootstrapValidator(fn func(*http.Request) bool) {
	if s != nil && s.pairing != nil {
		s.pairing.SetBootstrapValidator(fn)
	}
}

func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) (*SessionRecord, bool) {
	sess, ok := s.pairing.AuthenticateSession(r)
	if !ok || sess == nil {
		writeError(w, http.StatusUnauthorized, "未绑定设备或会话已失效，请先扫码绑定电脑")
		return nil, false
	}
	return sess, true
}
