package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestObservabilityWeeklyStatsAndWorktreesRPC(t *testing.T) {
	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{"dev-obs"},
	})
	defer func() { _ = srv.Close() }()

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	doReq := func(method, path, token string, body any, wantCode int, out any) []byte {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			r = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, "http://airhelm.local"+path, r)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		resp := rec.Result()
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantCode {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, resp.StatusCode, wantCode, string(raw))
		}
		if out != nil {
			var env struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("decode envelope: %v (%s)", err, string(raw))
			}
			if err := json.Unmarshal(env.Data, out); err != nil {
				t.Fatalf("decode data: %v (%s)", err, string(env.Data))
			}
		}
		return raw
	}

	const devID = "dev-obs"
	const devSecret = "dev-secret-obs-1234567890"
	now := time.Now()
	t1Start := now.Add(-2 * time.Hour)
	t1End := t1Start.Add(45 * time.Second)
	t2Start := now.Add(-24 * time.Hour)
	t2End := t2Start.Add(90 * time.Second)
	oldTime := now.Add(-12 * 24 * time.Hour)
	oldEnd := oldTime.Add(30 * time.Second)

	hbReq := proto.HeartbeatRequest{
		DeviceID:       devID,
		Hostname:       "mac-obs.local",
		AvailableRepos: []string{"airhelm", "gochat"},
		Tasks: []*proto.Task{
			{
				ID:        "task-obs-1",
				Title:     "Fix worktree",
				RepoName:  "airhelm",
				Engine:    "claude",
				Status:    proto.StatusFinished,
				CreatedAt: t1Start,
				UpdatedAt: t1End,
				ChatHistory: []proto.ChatMessage{
					{Role: "user", Content: "fix", CreatedAt: t1Start},
					{
						Role:      "assistant",
						Content:   "done",
						CreatedAt: t1Start,
						EndedAt:   &t1End,
						Usage: &proto.TokenUsage{
							InputTokens:     1000,
							OutputTokens:    500,
							CacheReadTokens: 200,
							TotalTokens:     1700,
							CostUSD:         0.025,
						},
					},
				},
			},
			{
				ID:        "task-obs-2",
				Title:     "Refactor bot",
				RepoName:  "gochat",
				Engine:    "codex",
				Status:    proto.StatusFinished,
				CreatedAt: t2Start,
				UpdatedAt: t2End,
				ChatHistory: []proto.ChatMessage{
					{Role: "user", Content: "refactor", CreatedAt: t2Start},
					{
						Role:      "assistant",
						Content:   "done",
						CreatedAt: t2Start,
						EndedAt:   &t2End,
						Usage: &proto.TokenUsage{
							InputTokens:  3000,
							OutputTokens: 1000,
							TotalTokens:  4000,
							CostUSD:      0.06,
						},
					},
				},
			},
			{
				ID:        "task-obs-old",
				Title:     "Old task 12 days ago",
				RepoName:  "airhelm",
				Engine:    "claude",
				Status:    proto.StatusFinished,
				CreatedAt: oldTime,
				UpdatedAt: oldEnd,
				ChatHistory: []proto.ChatMessage{
					{
						Role:      "assistant",
						Content:   "old",
						CreatedAt: oldTime,
						EndedAt:   &oldEnd,
						Usage:     &proto.TokenUsage{InputTokens: 500, OutputTokens: 100, TotalTokens: 600, CostUSD: 0.01},
					},
				},
			},
		},
	}
	doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, hbReq, http.StatusOK, nil)

	// Pair owner & restricted share session (airhelm only)
	var ownerStart proto.PairStartResponse
	doReq(http.MethodPost, "/api/agent/pair/start", devSecret, map[string]any{"deviceId": devID, "hostname": "mac-obs.local"}, http.StatusOK, &ownerStart)
	var ownerConfirm proto.PairConfirmResponse
	doReq(http.MethodPost, "/api/agent/pair/confirm", "", map[string]any{"code": ownerStart.Code, "label": "Owner"}, http.StatusOK, &ownerConfirm)
	ownerToken := ownerConfirm.SessionToken

	var shareStart proto.PairStartResponse
	doReq(http.MethodPost, "/api/agent/pair/start", devSecret, map[string]any{
		"deviceId": devID,
		"hostname": "mac-obs.local",
		"shareGrant": map[string]any{
			"role":            "share",
			"allowedRepos":    []string{"airhelm"},
			"allowedEngines":  []string{"claude"},
			"approvalCeiling": "read-only",
		},
	}, http.StatusOK, &shareStart)
	var shareConfirm proto.PairConfirmResponse
	doReq(http.MethodPost, "/api/agent/pair/confirm", "", map[string]any{"code": shareStart.Code, "label": "Guest"}, http.StatusOK, &shareConfirm)
	shareToken := shareConfirm.SessionToken

	// 1. Weekly stats (7 days) for owner: 2 tasks, 5700 tokens, 135s
	var stats7 proto.WeeklyStatsResponse
	doReq(http.MethodGet, "/api/agent/stats/weekly?deviceId="+devID+"&days=7", ownerToken, nil, http.StatusOK, &stats7)
	if stats7.TotalTasks != 2 || stats7.TotalTokens != 5700 || stats7.TotalDurationSec != 135 {
		t.Fatalf("unexpected 7d stats: %+v", stats7)
	}
	if len(stats7.ByEngine) != 2 || stats7.ByEngine[0].Key != "codex" || stats7.ByEngine[1].Key != "claude" {
		t.Fatalf("unexpected byEngine sorting: %+v", stats7.ByEngine)
	}
	if len(stats7.ByProject) != 2 || stats7.ByProject[0].Key != "gochat" || stats7.ByProject[1].Key != "airhelm" {
		t.Fatalf("unexpected byProject sorting: %+v", stats7.ByProject)
	}

	// 2. 30-day stats include the 12-day-old task
	var stats30 proto.WeeklyStatsResponse
	doReq(http.MethodGet, "/api/agent/stats/weekly?deviceId="+devID+"&days=30", ownerToken, nil, http.StatusOK, &stats30)
	if stats30.TotalTasks != 3 || stats30.TotalTokens != 6300 {
		t.Fatalf("unexpected 30d stats: %+v", stats30)
	}

	// 3. Share session only sees allowed repo (airhelm)
	var shareStats proto.WeeklyStatsResponse
	doReq(http.MethodGet, "/api/agent/stats/weekly?deviceId="+devID+"&days=7", shareToken, nil, http.StatusOK, &shareStats)
	if shareStats.TotalTasks != 1 || shareStats.TotalTokens != 1700 {
		t.Fatalf("expected share session to only see airhelm stats, got %+v", shareStats)
	}

	// 4. Share session is forbidden from worktrees list & prune
	doReq(http.MethodGet, "/api/agent/worktrees?deviceId="+devID, shareToken, nil, http.StatusForbidden, nil)
	doReq(http.MethodPost, "/api/agent/worktrees/prune?deviceId="+devID, shareToken, map[string]any{"mode": "idle"}, http.StatusForbidden, nil)

	// 5. Owner calls GET /api/agent/worktrees while simulated daemon replies via heartbeat ACK
	doneList := make(chan proto.WorktreesResponse, 1)
	go func() {
		var wtResp proto.WorktreesResponse
		doReq(http.MethodGet, "/api/agent/worktrees?deviceId="+devID, ownerToken, nil, http.StatusOK, &wtResp)
		doneList <- wtResp
	}()

	// Poll heartbeat until list_worktrees arrives, then ACK with mock snapshot
	deadline := time.Now().Add(3 * time.Second)
	ackedList := false
	for time.Now().Before(deadline) && !ackedList {
		rawHB := doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, hbReq, http.StatusOK, nil)
		var hbResp proto.HeartbeatResponse
		_ = json.Unmarshal(rawHB, &hbResp)
		for _, act := range hbResp.Actions {
			if act.Action == "list_worktrees" {
				snapBytes, _ := json.Marshal(proto.WorktreesResponse{
					DeviceID:       devID,
					WorkspaceRoot:  "/tmp/ws",
					WorktreesDir:   "/tmp/ws/.worktrees",
					MaxWorktrees:   9,
					IdleTTLHours:   72,
					TotalCount:     1,
					IdleCount:      1,
					PrunableCount:  1,
					TotalSizeBytes: 204800,
					Items: []proto.WorktreeItem{
						{Name: "wt-1", Path: "/tmp/ws/.worktrees/wt-1", RepoName: "airhelm", Branch: "feat/x", SizeBytes: 204800, Idle: true, Prunable: true},
					},
				})
				ackReq := hbReq
				ackReq.CompletedActions = []proto.ActionACK{{
					ID:     act.ID,
					Action: act.Action,
					Status: "ACKED",
					Result: snapBytes,
				}}
				doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, ackReq, http.StatusOK, nil)
				ackedList = true
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ackedList {
		t.Fatalf("did not receive list_worktrees action in heartbeat")
	}
	gotList := <-doneList
	if gotList.TotalCount != 1 || gotList.MaxWorktrees != 9 || gotList.TotalSizeBytes != 204800 {
		t.Fatalf("unexpected worktrees response: %+v", gotList)
	}

	// 6. Owner calls POST /api/agent/worktrees/prune while simulated daemon replies
	donePrune := make(chan proto.PruneWorktreesResult, 1)
	go func() {
		var pruneResp proto.PruneWorktreesResult
		doReq(http.MethodPost, "/api/agent/worktrees/prune?deviceId="+devID, ownerToken, map[string]any{"mode": "idle"}, http.StatusOK, &pruneResp)
		donePrune <- pruneResp
	}()

	deadline = time.Now().Add(3 * time.Second)
	ackedPrune := false
	for time.Now().Before(deadline) && !ackedPrune {
		rawHB := doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, hbReq, http.StatusOK, nil)
		var hbResp proto.HeartbeatResponse
		_ = json.Unmarshal(rawHB, &hbResp)
		for _, act := range hbResp.Actions {
			if act.Action == "prune_worktrees" {
				resBytes, _ := json.Marshal(proto.PruneWorktreesResult{
					RemovedCount: 1,
					FreedBytes:   204800,
					RemovedPaths: []string{"/tmp/ws/.worktrees/wt-1"},
					Snapshot: &proto.WorktreesResponse{
						DeviceID:     devID,
						MaxWorktrees: 9,
						IdleTTLHours: 72,
						Items:        []proto.WorktreeItem{},
					},
				})
				ackReq := hbReq
				ackReq.CompletedActions = []proto.ActionACK{{
					ID:     act.ID,
					Action: act.Action,
					Status: "ACKED",
					Result: resBytes,
				}}
				doReq(http.MethodPost, "/api/agent/heartbeat", devSecret, ackReq, http.StatusOK, nil)
				ackedPrune = true
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ackedPrune {
		t.Fatalf("did not receive prune_worktrees action in heartbeat")
	}
	gotPrune := <-donePrune
	if gotPrune.RemovedCount != 1 || gotPrune.FreedBytes != 204800 {
		t.Fatalf("unexpected prune result: %+v", gotPrune)
	}
}
