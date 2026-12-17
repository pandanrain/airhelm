package orch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

type memStore struct {
	mu    sync.RWMutex
	tasks map[string]*model.Task
}

func newMemStore(initial ...*model.Task) *memStore {
	s := &memStore{tasks: make(map[string]*model.Task)}
	for _, t := range initial {
		cp := *t
		s.tasks[t.ID] = &cp
	}
	return s
}

func (s *memStore) GetTask(id string) (*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	if !ok {
		return nil, fmt.Errorf("not found: %s", id)
	}
	cp := *t
	cp.ChatHistory = append([]model.ChatMessage(nil), t.ChatHistory...)
	cp.QueuedPrompts = append([]model.QueuedPromptItem(nil), t.QueuedPrompts...)
	return &cp, nil
}

func (s *memStore) ListTasks() ([]*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []*model.Task
	for _, t := range s.tasks {
		cp := *t
		list = append(list, &cp)
	}
	return list, nil
}

func (s *memStore) UpdateTask(id string, updateFn func(*model.Task)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("not found: %s", id)
	}
	updateFn(t)
	t.UpdatedAt = time.Now()
	return nil
}

type fakeRuntime struct {
	mu           sync.Mutex
	store        *memStore
	seq          int
	busy         map[string]bool
	resumed      []resumeCall
	enqueued     []enqueueCall
	paused       []string
	nativeWakes  []nativeWakeCall
	nativeLookup map[string]*model.Task
	syncCount    int
}

type resumeCall struct {
	taskID string
	prompt string
	meta   MessageMeta
}

type enqueueCall struct {
	taskID string
	item   model.QueuedPromptItem
}

type nativeWakeCall struct {
	parentID string
	prompt   string
	meta     MessageMeta
}

func newFakeRuntime(st *memStore) *fakeRuntime {
	return &fakeRuntime{
		store:        st,
		busy:         make(map[string]bool),
		nativeLookup: make(map[string]*model.Task),
	}
}

func (r *fakeRuntime) SpawnTask(opts SpawnTaskOptions) (*model.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	id := fmt.Sprintf("CHILD-%d", r.seq)
	t := &model.Task{
		ID:             id,
		Title:          opts.Title,
		Status:         model.StatusRunning,
		Engine:         opts.Engine,
		Model:          opts.Model,
		Env:            opts.Env,
		RepoName:       opts.RepoName,
		RepoPath:       opts.RepoPath,
		ParentTaskID:   opts.ParentTaskID,
		OrchDepth:      opts.Depth,
		OrchLabel:      opts.Label,
		OrchAutoReturn: opts.AutoReturn,
		OrchRound:      1,
		OrchMaxRounds:  opts.MaxRounds,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
		ChatHistory: []model.ChatMessage{
			{
				Role:         "user",
				Content:      opts.Prompt,
				CreatedAt:    time.Now(),
				MessageKind:  MessageKindDirective,
				SenderTaskID: opts.ParentTaskID,
				SenderEngine: opts.SenderEngine,
			},
		},
	}
	r.store.mu.Lock()
	r.store.tasks[id] = t
	r.store.mu.Unlock()
	r.busy[id] = true
	cp := *t
	return &cp, nil
}

func (r *fakeRuntime) ResumeTask(taskID, prompt string, meta MessageMeta) (*model.Task, error) {
	r.mu.Lock()
	r.resumed = append(r.resumed, resumeCall{taskID: taskID, prompt: prompt, meta: meta})
	r.busy[taskID] = true
	r.mu.Unlock()
	_ = r.store.UpdateTask(taskID, func(t *model.Task) {
		t.Status = model.StatusRunning
		t.ChatHistory = append(t.ChatHistory, model.ChatMessage{
			Role:         "user",
			Content:      prompt,
			MessageKind:  meta.MessageKind,
			SenderTaskID: meta.SenderTaskID,
			SenderEngine: meta.SenderEngine,
			SenderLabel:  meta.SenderLabel,
			CreatedAt:    time.Now(),
		})
	})
	return r.store.GetTask(taskID)
}

func (r *fakeRuntime) EnqueuePrompt(taskID string, item model.QueuedPromptItem) (*model.Task, error) {
	r.mu.Lock()
	r.enqueued = append(r.enqueued, enqueueCall{taskID: taskID, item: item})
	r.mu.Unlock()
	_ = r.store.UpdateTask(taskID, func(t *model.Task) {
		t.QueuedPrompts = append(t.QueuedPrompts, item)
	})
	return r.store.GetTask(taskID)
}

func (r *fakeRuntime) IsTaskBusy(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.busy[taskID]
}

func (r *fakeRuntime) PauseTask(taskID string) error {
	r.mu.Lock()
	r.paused = append(r.paused, taskID)
	r.busy[taskID] = false
	r.mu.Unlock()
	_ = r.store.UpdateTask(taskID, func(t *model.Task) {
		t.Status = model.StatusPaused
	})
	return nil
}

func (r *fakeRuntime) ResolveNativeParent(taskID string) (*model.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.nativeLookup[taskID]; ok {
		cp := *t
		return &cp, nil
	}
	return nil, fmt.Errorf("not cached")
}

func (r *fakeRuntime) WakeNativeParent(parentTaskID, prompt string, meta MessageMeta) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nativeWakes = append(r.nativeWakes, nativeWakeCall{parentID: parentTaskID, prompt: prompt, meta: meta})
	return nil
}

func (r *fakeRuntime) TriggerSync() {
	r.mu.Lock()
	r.syncCount++
	r.mu.Unlock()
}

func TestSpawnGuardrailsAndInheritance(t *testing.T) {
	parent := &model.Task{
		ID:       "TASK-PARENT-1",
		Engine:   "antigravity",
		RepoName: "airhelm",
		RepoPath: "/tmp/repo",
		Env:      "test",
		Status:   model.StatusRunning,
	}
	st := newMemStore(parent)
	rt := newFakeRuntime(st)
	mgr := NewManager(st, rt)

	// Reject test -> prod escalation.
	if _, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Env:          "prod",
		Prompt:       "check prod",
	}); err == nil || !strings.Contains(err.Error(), "prod") {
		t.Fatalf("expected prod escalation error, got: %v", err)
	}

	// Normal spawn inherits repo & env and is idempotent by requestId.
	res1, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Label:        "codex-review",
		Title:        "feat/call_gift 审查",
		Prompt:       "review diff",
		RequestID:    "req-1",
	})
	if err != nil {
		t.Fatalf("spawn failed: %v", err)
	}
	if res1.Depth != 1 || res1.MaxRounds != DefaultMaxRounds || !res1.AutoReturn {
		t.Fatalf("unexpected spawn result: %+v", res1)
	}
	child, _ := st.GetTask(res1.ChildTaskID)
	if child.RepoName != "airhelm" || child.RepoPath != "/tmp/repo" || child.Env != "test" {
		t.Fatalf("child did not inherit parent context: %+v", child)
	}
	if child.Title != "[codex-review] feat/call_gift 审查" {
		t.Fatalf("unexpected labeled child title: %q", child.Title)
	}

	// Idempotent retry returns same child without spawning second one.
	res2, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Prompt:       "review diff",
		RequestID:    "req-1",
	})
	if err != nil {
		t.Fatalf("idempotent spawn failed: %v", err)
	}
	if !res2.Deduplicated || res2.ChildTaskID != res1.ChildTaskID {
		t.Fatalf("expected deduplicated child %s, got %+v", res1.ChildTaskID, res2)
	}

	// MaxDepth=1 forbids child from spawning grandchild.
	if _, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: res1.ChildTaskID,
		Engine:       "deepseek",
		Prompt:       "nested call",
	}); err == nil || !strings.Contains(err.Error(), "嵌套深度") {
		t.Fatalf("expected max depth error, got: %v", err)
	}
}

func TestSendOwnershipRoundsAndQueueing(t *testing.T) {
	parent := &model.Task{ID: "TASK-P", Engine: "antigravity", Status: model.StatusFinished}
	other := &model.Task{ID: "TASK-OTHER", Engine: "antigravity", Status: model.StatusFinished}
	st := newMemStore(parent, other)
	rt := newFakeRuntime(st)
	mgr := NewManager(st, rt)

	spawnRes, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Prompt:       "round 1 review",
		MaxRounds:    2,
	})
	if err != nil {
		t.Fatalf("spawn failed: %v", err)
	}

	// Non-owner caller rejected.
	if _, err := mgr.Send(SendRequest{
		CallerTaskID: other.ID,
		TargetTaskID: spawnRes.ChildTaskID,
		Prompt:       "hijack",
	}); err == nil || !strings.Contains(err.Error(), "越权") {
		t.Fatalf("expected ownership refusal, got: %v", err)
	}

	// While child is busy, Send queues prompt and increments round to 2.
	sendRes, err := mgr.Send(SendRequest{
		CallerTaskID: parent.ID,
		TargetTaskID: spawnRes.ChildTaskID,
		Prompt:       "round 2 re-review",
		RequestID:    "send-1",
	})
	if err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if sendRes.Delivery != "queued" || sendRes.Round != 2 {
		t.Fatalf("expected queued round 2, got %+v", sendRes)
	}

	// Reaching maxRounds=2 blocks a 3rd round.
	rt.busy[spawnRes.ChildTaskID] = false
	if _, err := mgr.Send(SendRequest{
		CallerTaskID: parent.ID,
		TargetTaskID: spawnRes.ChildTaskID,
		Prompt:       "round 3 too many",
	}); err == nil || !strings.Contains(err.Error(), "轮次上限") {
		t.Fatalf("expected max rounds error, got: %v", err)
	}
}

func TestAutoReturnIdleBusyNativeAndCancel(t *testing.T) {
	parent := &model.Task{ID: "TASK-P", Engine: "antigravity", Status: model.StatusFinished}
	st := newMemStore(parent)
	rt := newFakeRuntime(st)
	mgr := NewManager(st, rt)

	// 1) Idle parent gets resumed directly on child finish.
	spawnRes, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Label:        "codex-review",
		Prompt:       "review code",
		MaxRounds:    2,
	})
	if err != nil {
		t.Fatalf("spawn failed: %v", err)
	}
	_ = st.UpdateTask(spawnRes.ChildTaskID, func(tk *model.Task) {
		tk.Status = model.StatusFinished
		tk.CurrentExecutionID = "exec-1"
		tk.ChatHistory = append(tk.ChatHistory, model.ChatMessage{
			Role:        "assistant",
			ExecutionID: "exec-1",
			Content:     "发现 1 个空指针风险，建议修复。",
		})
	})
	rt.busy[spawnRes.ChildTaskID] = false

	mgr.HandleTaskExecutionFinished(spawnRes.ChildTaskID, false)
	// Duplicate callback for same executionID must be deduplicated.
	mgr.HandleTaskExecutionFinished(spawnRes.ChildTaskID, false)

	if len(rt.resumed) != 1 {
		t.Fatalf("expected 1 parent resume, got %d", len(rt.resumed))
	}
	if rt.resumed[0].taskID != parent.ID || rt.resumed[0].meta.MessageKind != MessageKindReport {
		t.Fatalf("unexpected resume call: %+v", rt.resumed[0])
	}
	if !strings.Contains(rt.resumed[0].prompt, "发现 1 个空指针风险") {
		t.Fatalf("report missing child reply: %s", rt.resumed[0].prompt)
	}

	// 2) Busy parent receives report in QueuedPrompts.
	rt.busy[parent.ID] = true
	_ = st.UpdateTask(spawnRes.ChildTaskID, func(tk *model.Task) {
		tk.OrchRound = 2
		tk.CurrentExecutionID = "exec-2"
		tk.ChatHistory = append(tk.ChatHistory, model.ChatMessage{
			Role:        "assistant",
			ExecutionID: "exec-2",
			Content:     "LGTM",
		})
	})
	mgr.HandleTaskExecutionFinished(spawnRes.ChildTaskID, false)
	if len(rt.enqueued) != 1 {
		t.Fatalf("expected 1 queued report for busy parent, got %d", len(rt.enqueued))
	}
	if !strings.Contains(rt.enqueued[0].item.Prompt, "已达到自动协作轮次上限 (2/2)") {
		t.Fatalf("expected max-round convergence notice, got: %s", rt.enqueued[0].item.Prompt)
	}

	// 3) Native parent (`agy:...`) gets woken via WakeNativeParent.
	rt.nativeLookup["agy:conv-123"] = &model.Task{
		ID:               "agy:conv-123",
		Engine:           "antigravity",
		NativeSessionID:  "conv-123",
		RepoPath:         "/tmp/repo",
		IsExternalMirror: true,
	}
	nativeChild, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: "agy:conv-123",
		Engine:       "deepseek",
		Prompt:       "check logs",
	})
	if err != nil {
		t.Fatalf("native parent spawn failed: %v", err)
	}
	_ = st.UpdateTask(nativeChild.ChildTaskID, func(tk *model.Task) {
		tk.Status = model.StatusFinished
		tk.CurrentExecutionID = "exec-native-1"
		tk.ChatHistory = append(tk.ChatHistory, model.ChatMessage{
			Role:        "assistant",
			ExecutionID: "exec-native-1",
			Content:     "日志正常，无 panic。",
		})
	})
	mgr.HandleTaskExecutionFinished(nativeChild.ChildTaskID, false)
	if len(rt.nativeWakes) != 1 || rt.nativeWakes[0].parentID != "agy:conv-123" {
		t.Fatalf("expected native wake for agy:conv-123, got %+v", rt.nativeWakes)
	}

	// 4) CancelChildren pauses running child and suppresses auto-return.
	c3, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "codex",
		Prompt:       "long task",
	})
	if err != nil {
		t.Fatalf("spawn c3 failed: %v", err)
	}
	cancelled := mgr.CancelChildren(parent.ID)
	if len(cancelled) == 0 {
		t.Fatalf("expected cancelled children")
	}
	enqBefore := len(rt.enqueued)
	resBefore := len(rt.resumed)
	mgr.HandleTaskExecutionFinished(c3.ChildTaskID, false)
	if len(rt.enqueued) != enqBefore || len(rt.resumed) != resBefore {
		t.Fatalf("cancelled child must not trigger parent wake")
	}
}

func TestResolveCallerViaCodexThreadID(t *testing.T) {
	codexTask := &model.Task{
		ID:              "TASK-CODEX-1",
		Engine:          "codex",
		NativeSessionID: "thread-abc",
		RepoName:        "airhelm",
	}
	st := newMemStore(codexTask)
	rt := newFakeRuntime(st)
	mgr := NewManager(st, rt)

	id, tk, err := mgr.ResolveCaller("", "thread-abc")
	if err != nil || id != "TASK-CODEX-1" || tk == nil {
		t.Fatalf("expected resolved store task TASK-CODEX-1, got id=%s err=%v", id, err)
	}

	id2, tk2, err := mgr.ResolveCaller("", "thread-external")
	if err != nil || id2 != "codex:thread-external" || tk2 == nil || !tk2.IsExternalMirror {
		t.Fatalf("expected native fallback codex:thread-external, got id=%s err=%v", id2, err)
	}
}

func TestSpawnExternalEnginePlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".airhelm")
	t.Setenv("AIRHELM_DIR", dir)

	pluginDir := filepath.Join(dir, "engines", "gemini-app")
	if err := os.MkdirAll(pluginDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := "id: gemini-app\nname: Gemini App\ncommand:\n  - python3\n  - ./run.py\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "engine.yaml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}

	parent := &model.Task{
		ID:       "TASK-PARENT-EXT",
		Engine:   "antigravity",
		RepoName: "airhelm",
		RepoPath: "/tmp/airhelm",
		Env:      "test",
	}
	st := newMemStore(parent)
	rt := newFakeRuntime(st)
	mgr := NewManager(st, rt)

	res, err := mgr.Spawn(SpawnRequest{
		ParentTaskID: parent.ID,
		Engine:       "gemini-app",
		Prompt:       "检查 README 结构",
		Label:        "gemini-doc",
	})
	if err != nil {
		t.Fatalf("Spawn external engine failed: %v", err)
	}
	if res.Engine != "gemini-app" {
		t.Fatalf("res.Engine = %q, want gemini-app", res.Engine)
	}
}
