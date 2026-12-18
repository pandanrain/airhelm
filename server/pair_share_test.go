package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestSharePairGrantsAndHardcodedBoundaries(t *testing.T) {
	srv := New(Config{
		DataDir:        t.TempDir(),
		BinDir:         t.TempDir(),
		AdminDeviceIDs: []string{"dev-owner"},
	})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	doJSON := func(method, path, token, body string, wantCode int, out any) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "airhelm.example.com"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s status=%d want=%d body=%s", method, path, rec.Code, wantCode, rec.Body.String())
		}
		if out != nil {
			var env struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode envelope: %v (%s)", err, rec.Body.String())
			}
			if err := json.Unmarshal(env.Data, out); err != nil {
				t.Fatalf("decode data: %v (%s)", err, string(env.Data))
			}
		}
		return rec
	}

	const devID = "dev-owner"
	const devSecret = "dev-secret-owner-1234567890"

	// 1. Register device heartbeat with repos, engines, tasks, and source plugins.
	hbPayload, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID:       devID,
		Hostname:       "mac-owner.local",
		AvailableRepos: []string{"gochat", "secret-repo"},
		RepoDetails: []proto.RepoSummary{
			{Name: "gochat", Path: "/ws/gochat", BaseBranch: "main"},
			{Name: "secret-repo", Path: "/ws/secret-repo", BaseBranch: "main"},
		},
		Engines: []proto.EngineInfo{
			{Value: "codex", Label: "Codex", Available: true},
			{Value: "antigravity", Label: "Antigravity", Available: true},
		},
		SourcePlugins: []proto.SourcePluginDescriptor{
			{ID: "zentao", Name: "Zentao"},
		},
		Tasks: []*proto.Task{
			{
				ID:           "task-gochat",
				Title:        "Fix gochat order",
				RepoName:     "gochat",
				Engine:       "codex",
				Status:       proto.StatusWaitingApproval,
				ApprovalMode: "auto",
				UpdatedAt:    time.Now(),
			},
			{
				ID:           "task-secret",
				Title:        "Secret payroll refactor",
				RepoName:     "secret-repo",
				Engine:       "antigravity",
				Status:       proto.StatusPaused,
				ApprovalMode: "auto",
				UpdatedAt:    time.Now(),
			},
		},
	})
	doJSON(http.MethodPost, "/api/agent/heartbeat", devSecret, string(hbPayload), http.StatusOK, nil)

	// 2. Owner pairs normally.
	var ownerStart proto.PairStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/start", devSecret, `{"deviceId":"dev-owner","hostname":"mac-owner.local"}`, http.StatusOK, &ownerStart)
	var ownerConfirm proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+ownerStart.Code+`","label":"Owner Mac"}`, http.StatusOK, &ownerConfirm)

	// Owner must have admin rights and no share restriction.
	var ownerSession proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", ownerConfirm.SessionToken, "", http.StatusOK, &ownerSession)
	if !ownerSession.IsAdmin || len(ownerSession.Devices) != 1 || ownerSession.Devices[0].Grant.Role != GrantRoleOwner {
		t.Fatalf("unexpected owner session: %+v", ownerSession)
	}

	// 3. Start a --share pair with default ceiling (empty -> server normalizes to "read-only").
	var shareStart proto.PairStartResponse
	shareStartReq := `{"deviceId":"dev-owner","hostname":"mac-owner.local","shareGrant":{"role":"share","allowedRepos":["gochat"],"allowedEngines":["codex"]}}`
	doJSON(http.MethodPost, "/api/agent/pair/start", devSecret, shareStartReq, http.StatusOK, &shareStart)

	var pairInfo proto.PairInfoResponse
	doJSON(http.MethodGet, "/api/agent/pair/info?code="+shareStart.Code, "", "", http.StatusOK, &pairInfo)
	if pairInfo.ShareGrant == nil || pairInfo.ShareGrant.Role != GrantRoleShare || pairInfo.ShareGrant.ApprovalCeiling != ApprovalCeilingReadOnly {
		t.Fatalf("expected default share info normalized to read-only, got %+v", pairInfo.ShareGrant)
	}

	var shareConfirm proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+shareStart.Code+`","label":"Teammate Phone"}`, http.StatusOK, &shareConfirm)
	shareToken := shareConfirm.SessionToken

	// 4. Share session must NEVER inherit admin privilege from admin device!
	var shareSession proto.SessionStatusResponse
	doJSON(http.MethodGet, "/api/agent/session", shareToken, "", http.StatusOK, &shareSession)
	if shareSession.IsAdmin {
		t.Fatalf("share session on admin device must NOT have isAdmin=true")
	}
	if len(shareSession.Devices) != 1 || shareSession.Devices[0].Grant == nil || shareSession.Devices[0].Grant.Role != GrantRoleShare {
		t.Fatalf("expected share grant on device, got %+v", shareSession.Devices)
	}

	// 5. Task list and availableRepos are filtered to AllowedRepos.
	var tasksResp struct {
		Tasks          []*proto.Task `json:"tasks"`
		AvailableRepos []string      `json:"availableRepos"`
	}
	doJSON(http.MethodGet, "/api/agent/tasks", shareToken, "", http.StatusOK, &tasksResp)
	if len(tasksResp.Tasks) != 1 || tasksResp.Tasks[0].ID != "task-gochat" {
		t.Fatalf("expected only task-gochat for share session, got %+v", tasksResp.Tasks)
	}
	if len(tasksResp.AvailableRepos) != 1 || tasksResp.AvailableRepos[0] != "gochat" {
		t.Fatalf("expected only gochat repo, got %+v", tasksResp.AvailableRepos)
	}

	// 6. Task detail / SSE blocked on secret-repo (403), allowed on gochat (200).
	doJSON(http.MethodGet, "/api/agent/tasks/detail?id=task-secret", shareToken, "", http.StatusForbidden, nil)
	doJSON(http.MethodGet, "/api/agent/tasks/detail?id=task-gochat", shareToken, "", http.StatusOK, nil)
	doJSON(http.MethodGet, "/api/agent/tasks/stream?id=task-secret", shareToken, "", http.StatusForbidden, nil)

	// 7. Engines filtered to AllowedEngines.
	var enginesResp struct {
		Engines []proto.EngineInfo `json:"engines"`
	}
	doJSON(http.MethodGet, "/api/agent/engines", shareToken, "", http.StatusOK, &enginesResp)
	if len(enginesResp.Engines) != 1 || enginesResp.Engines[0].Value != "codex" {
		t.Fatalf("expected only codex engine, got %+v", enginesResp.Engines)
	}
	doJSON(http.MethodGet, "/api/agent/engines?engine=antigravity", shareToken, "", http.StatusForbidden, nil)

	// 8. Claim & task actions respect Repo, Engine, and ApprovalCeiling.
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"hello","repo":"secret-repo","agent":"codex","deviceId":"dev-owner"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"hello","repo":"gochat","agent":"antigravity","deviceId":"dev-owner"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"hello","repo":"gochat","agent":"codex","approvalMode":"auto","deviceId":"dev-owner"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"hello","repo":"gochat","agent":"codex","approvalMode":"ask","deviceId":"dev-owner"}`, http.StatusForbidden, nil)

	var claimOK struct {
		TaskID string `json:"taskId"`
	}
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"check order","repo":"gochat","agent":"codex","deviceId":"dev-owner"}`, http.StatusOK, &claimOK)
	claimedTask := srv.broker.GetTaskByIDForSession(claimOK.TaskID, &SessionRecord{SessionID: shareConfirm.SessionID, DeviceIDs: []string{devID}})
	if claimedTask == nil || claimedTask.ApprovalMode != ApprovalCeilingReadOnly {
		t.Fatalf("expected new claim from read-only share to lock approvalMode=read-only, got %+v", claimedTask)
	}

	// Read-only share cannot approve write gate, mount unauthorized/write repo, or raise mode.
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"approve_gate"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"mount_repo","payload":{"repo":"secret-repo"}}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"mount_repo","payload":{"repo":"gochat"}}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"set_approval_mode","payload":{"approvalMode":"ask"}}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"prompt","payload":{"prompt":"edit files","approvalMode":"ask"}}`, http.StatusForbidden, nil)
	// Prompt without elevated mode is clamped to read-only.
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"prompt","payload":{"prompt":"analyze only"}}`, http.StatusOK, nil)

	// 9. Hardcoded 403 boundaries for share sessions.
	doJSON(http.MethodPost, "/api/agent/tasks/delete?id=task-gochat", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/assets/delete?taskId=task-gochat", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodGet, "/api/agent/doctor?deviceId=dev-owner", shareToken, "", http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/doctor/refresh?deviceId=dev-owner", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/devices/update?deviceId=dev-owner", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodGet, "/api/agent/sources/plugins", shareToken, "", http.StatusForbidden, nil)
	doJSON(http.MethodGet, "/api/agent/sources/items?pluginId=zentao", shareToken, "", http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/pair/sync/start", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/pair/rename", shareToken, `{"deviceId":"dev-owner","name":"Hacked"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/pair/revoke", shareToken, `{"sessionId":"`+ownerConfirm.SessionID+`","deviceId":"dev-owner"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/pair/grant", shareToken, `{"sessionId":"`+shareConfirm.SessionID+`","deviceId":"dev-owner","approvalCeiling":"ask"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/pair/start", shareToken, `{"deviceId":"dev-owner","shareGrant":{"role":"owner"}}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/projects/init", shareToken, `{"name":"unauthorized-proj","deviceId":"dev-owner"}`, http.StatusForbidden, nil)

	// Owner can initialize an empty workspace project; device heartbeat ACK completes the request.
	initDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/agent/projects/init", strings.NewReader(`{"name":"new-empty-app","deviceId":"dev-owner"}`))
		req.Host = "airhelm.example.com"
		req.Header.Set("Authorization", "Bearer "+ownerConfirm.SessionToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		initDone <- rec
	}()
	var initActionID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var hbResp proto.HeartbeatResponse
		rec := doJSON(http.MethodPost, "/api/agent/heartbeat", devSecret, string(hbPayload), http.StatusOK, nil)
		_ = json.Unmarshal(rec.Body.Bytes(), &hbResp)
		for _, a := range hbResp.Actions {
			if a.Action == "init_project" {
				initActionID = a.ID
				break
			}
		}
		if initActionID != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if initActionID == "" {
		t.Fatalf("expected init_project action to be dispatched to owner device")
	}
	ackBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID:         devID,
		Hostname:         "mac-owner.local",
		AvailableRepos:   []string{"gochat", "secret-repo", "new-empty-app"},
		CompletedActions: []proto.ActionACK{{ID: initActionID, Action: "init_project", Status: "ACKED"}},
	})
	doJSON(http.MethodPost, "/api/agent/heartbeat", devSecret, string(ackBody), http.StatusOK, nil)
	if rec := <-initDone; rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner init project, got %d: %s", rec.Code, rec.Body.String())
	}
	doJSON(http.MethodPost, "/api/agent/heartbeat", devSecret, string(hbPayload), http.StatusOK, nil)

	// Owner browser can generate a share QR/link directly (even if role:"owner" is attempted, server forces role:"share").
	var webShareStart proto.PairStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/start", ownerConfirm.SessionToken, `{"deviceId":"dev-owner","shareGrant":{"role":"owner","allowedRepos":["gochat"],"approvalCeiling":"ask"}}`, http.StatusOK, &webShareStart)
	if webShareStart.PairURL == "" || webShareStart.QRDataURL == "" {
		t.Fatalf("expected pairUrl and qrDataUrl for web share start, got %+v", webShareStart)
	}
	var webShareInfo proto.PairInfoResponse
	doJSON(http.MethodGet, "/api/agent/pair/info?code="+webShareStart.Code, "", "", http.StatusOK, &webShareInfo)
	if webShareInfo.ShareGrant == nil || webShareInfo.ShareGrant.Role != GrantRoleShare {
		t.Fatalf("browser-initiated pair/start must force role=share, got %+v", webShareInfo.ShareGrant)
	}

	// Create room as owner, then verify share session cannot bind dev-owner into the room (403).
	var roomSnap struct {
		Room proto.Room `json:"room"`
	}
	doJSON(http.MethodPost, "/api/agent/rooms", ownerConfirm.SessionToken, `{"name":"Ops Room"}`, http.StatusOK, &roomSnap)
	doJSON(http.MethodPost, "/api/agent/rooms/join", shareToken, `{"inviteCode":"`+roomSnap.Room.InviteCode+`","displayName":"Guest"}`, http.StatusOK, nil)
	doJSON(http.MethodPost, "/api/agent/rooms/agents?roomId="+roomSnap.Room.ID, shareToken, `{"deviceId":"dev-owner","mentionName":"guestbot","engine":"codex"}`, http.StatusForbidden, nil)

	// Share session list must NOT leak owner session ID.
	var peerResp struct {
		Sessions []proto.PairedSessionSummary `json:"sessions"`
	}
	doJSON(http.MethodGet, "/api/agent/pair/list", shareToken, "", http.StatusOK, &peerResp)
	if len(peerResp.Sessions) != 1 || peerResp.Sessions[0].SessionID != shareConfirm.SessionID {
		t.Fatalf("share session list should only show self, got %+v", peerResp.Sessions)
	}

	// 10. Owner updates share session scope to allow ask ceiling & secret-repo.
	doJSON(http.MethodPost, "/api/agent/pair/grant", ownerConfirm.SessionToken, `{
		"sessionId":"`+shareConfirm.SessionID+`",
		"deviceId":"dev-owner",
		"allowedRepos":["gochat","secret-repo"],
		"allowedEngines":["codex"],
		"approvalCeiling":"ask"
	}`, http.StatusOK, nil)

	doJSON(http.MethodGet, "/api/agent/tasks/detail?id=task-secret", shareToken, "", http.StatusOK, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"approve_gate"}`, http.StatusOK, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"set_approval_mode","payload":{"approvalMode":"auto"}}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"set_approval_mode","payload":{"approvalMode":"ask"}}`, http.StatusOK, nil)

	// 10b. Owner updates share session ceiling to auto: auto writes are allowed inside allowedRepos/engines,
	// while forbidden repos/engines and hardcoded owner boundaries remain 403.
	doJSON(http.MethodPost, "/api/agent/pair/grant", ownerConfirm.SessionToken, `{
		"sessionId":"`+shareConfirm.SessionID+`",
		"deviceId":"dev-owner",
		"allowedRepos":["gochat"],
		"allowedEngines":["codex"],
		"approvalCeiling":"auto"
	}`, http.StatusOK, nil)
	var autoClaimOK struct {
		TaskID string `json:"taskId"`
	}
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"auto edit order","repo":"gochat","agent":"codex","approvalMode":"auto","deviceId":"dev-owner"}`, http.StatusOK, &autoClaimOK)
	autoClaimedTask := srv.broker.GetTaskByIDForSession(autoClaimOK.TaskID, &SessionRecord{SessionID: shareConfirm.SessionID, DeviceIDs: []string{devID}})
	if autoClaimedTask == nil || autoClaimedTask.ApprovalMode != ApprovalCeilingAuto {
		t.Fatalf("expected auto share claim to keep approvalMode=auto, got %+v", autoClaimedTask)
	}
	doJSON(http.MethodPost, "/api/agent/claim", shareToken, `{"input":"auto secret","repo":"secret-repo","agent":"codex","approvalMode":"auto","deviceId":"dev-owner"}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/action?id=task-gochat", shareToken, `{"action":"set_approval_mode","payload":{"approvalMode":"auto"}}`, http.StatusOK, nil)
	doJSON(http.MethodPost, "/api/agent/tasks/delete?id=task-gochat", shareToken, `{}`, http.StatusForbidden, nil)
	doJSON(http.MethodPost, "/api/agent/projects/init", shareToken, `{"name":"forbidden-auto-proj","deviceId":"dev-owner"}`, http.StatusForbidden, nil)

	// 11. Scanning a share code inside an existing owner browser must not downgrade owner -> share,
	// AND scanning a share code for a NEW device into an existing owner browser must store role=share for that new device.
	var shareForSelf proto.PairStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/start", devSecret, shareStartReq, http.StatusOK, &shareForSelf)
	doJSON(http.MethodPost, "/api/agent/pair/confirm", ownerConfirm.SessionToken, `{"code":"`+shareForSelf.Code+`"}`, http.StatusOK, nil)
	doJSON(http.MethodGet, "/api/agent/session", ownerConfirm.SessionToken, "", http.StatusOK, &ownerSession)
	if ownerSession.Devices[0].Grant.Role != GrantRoleOwner {
		t.Fatalf("existing owner must never be downgraded by share code, got %+v", ownerSession.Devices[0].Grant)
	}

	const secondDevID = "dev-second"
	const secondDevSecret = "dev-secret-second-1234567890"
	hbSecond, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: secondDevID, Hostname: "mac-second.local"})
	doJSON(http.MethodPost, "/api/agent/heartbeat", secondDevSecret, string(hbSecond), http.StatusOK, nil)
	var secondShare proto.PairStartResponse
	doJSON(http.MethodPost, "/api/agent/pair/start", secondDevSecret, `{"deviceId":"dev-second","hostname":"mac-second.local","shareGrant":{"role":"share","allowedRepos":["docs"],"approvalCeiling":"read-only"}}`, http.StatusOK, &secondShare)
	doJSON(http.MethodPost, "/api/agent/pair/confirm", ownerConfirm.SessionToken, `{"code":"`+secondShare.Code+`"}`, http.StatusOK, nil)
	doJSON(http.MethodGet, "/api/agent/session", ownerConfirm.SessionToken, "", http.StatusOK, &ownerSession)
	var gotSecond *proto.PairedDeviceInfo
	for i := range ownerSession.Devices {
		if ownerSession.Devices[i].DeviceID == secondDevID {
			gotSecond = &ownerSession.Devices[i]
		}
	}
	if gotSecond == nil || gotSecond.Grant == nil || gotSecond.Grant.Role != GrantRoleShare {
		t.Fatalf("existing owner scanning new shared device must keep role=share on new device, got %+v", ownerSession.Devices)
	}

	// 12. Share self-logout works cleanly.
	doJSON(http.MethodPost, "/api/agent/pair/revoke", shareToken, `{"deviceId":"dev-owner"}`, http.StatusOK, nil)
	doJSON(http.MethodGet, "/api/agent/tasks", shareToken, "", http.StatusUnauthorized, nil)

	// 13. Expired TTL automatically revokes share session.
	var expStart proto.PairStartResponse
	expiredAt := time.Now().Add(-10 * time.Second).Unix()
	expReq, _ := json.Marshal(proto.PairStartRequest{
		DeviceID: devID,
		Hostname: "mac-owner.local",
		ShareGrant: &proto.DeviceGrant{
			Role:            GrantRoleShare,
			ApprovalCeiling: ApprovalCeilingReadOnly,
			ExpiresAt:       expiredAt,
		},
	})
	doJSON(http.MethodPost, "/api/agent/pair/start", devSecret, string(expReq), http.StatusOK, &expStart)
	var expConfirm proto.PairConfirmResponse
	doJSON(http.MethodPost, "/api/agent/pair/confirm", "", `{"code":"`+expStart.Code+`","label":"Expired Phone"}`, http.StatusOK, &expConfirm)
	doJSON(http.MethodGet, "/api/agent/tasks", expConfirm.SessionToken, "", http.StatusUnauthorized, nil)
}

func TestPairRateLimitProxyIsolationAndValidFullCodeBypass(t *testing.T) {
	srv := New(Config{
		DataDir: t.TempDir(),
		BinDir:  t.TempDir(),
	})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devID = "dev-rate"
	const devSecret = "dev-secret-rate-1234567890"
	hb, _ := json.Marshal(proto.HeartbeatRequest{DeviceID: devID, Hostname: "mac-rate.local"})
	reqHB := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", strings.NewReader(string(hb)))
	reqHB.Header.Set("Authorization", "Bearer "+devSecret)
	recHB := httptest.NewRecorder()
	mux.ServeHTTP(recHB, reqHB)
	if recHB.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", recHB.Code)
	}

	reqStart := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", strings.NewReader(`{"deviceId":"dev-rate","shareGrant":{"role":"share"}}`))
	reqStart.Header.Set("Authorization", "Bearer "+devSecret)
	reqStart.Host = "airhelm.example.com"
	recStart := httptest.NewRecorder()
	mux.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusOK {
		t.Fatalf("pair/start failed: %d %s", recStart.Code, recStart.Body.String())
	}
	var startEnv struct {
		Data proto.PairStartResponse `json:"data"`
	}
	if err := json.Unmarshal(recStart.Body.Bytes(), &startEnv); err != nil {
		t.Fatal(err)
	}
	fullCode := startEnv.Data.Code
	shortCode := startEnv.Data.ShortCode

	// Trigger pairFailureLimit failures from proxy IP A (behind loopback reverse proxy).
	for i := 0; i < pairFailureLimit; i++ {
		r := httptest.NewRequest(http.MethodGet, "/api/agent/pair/info?code=BADCODE1", nil)
		r.RemoteAddr = "127.0.0.1:45678"
		r.Header.Set("X-Real-IP", "198.51.100.10")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on failure #%d, got %d", i+1, rec.Code)
		}
	}

	// Same IP A is now blocked for invalid or short-code lookups (429).
	rBlocked := httptest.NewRequest(http.MethodGet, "/api/agent/pair/info?code="+shortCode, nil)
	rBlocked.RemoteAddr = "127.0.0.1:45678"
	rBlocked.Header.Set("X-Real-IP", "198.51.100.10")
	recBlocked := httptest.NewRecorder()
	mux.ServeHTTP(recBlocked, rBlocked)
	if recBlocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on blocked IP short-code lookup, got %d", recBlocked.Code)
	}

	// Another client IP B behind the same reverse proxy is NOT affected.
	rOther := httptest.NewRequest(http.MethodGet, "/api/agent/pair/info?code="+shortCode, nil)
	rOther.RemoteAddr = "127.0.0.1:45678"
	rOther.Header.Set("X-Real-IP", "198.51.100.20")
	recOther := httptest.NewRecorder()
	mux.ServeHTTP(recOther, rOther)
	if recOther.Code != http.StatusOK {
		t.Fatalf("expected 200 for separate proxied client IP, got %d: %s", recOther.Code, recOther.Body.String())
	}

	// Even blocked IP A opening a brand-new valid 32-char share link succeeds for info & confirm!
	rValidFull := httptest.NewRequest(http.MethodGet, "/api/agent/pair/info?code="+fullCode, nil)
	rValidFull.RemoteAddr = "127.0.0.1:45678"
	rValidFull.Header.Set("X-Real-IP", "198.51.100.10")
	recValidFull := httptest.NewRecorder()
	mux.ServeHTTP(recValidFull, rValidFull)
	if recValidFull.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid 32-char full code even on blocked IP, got %d: %s", recValidFull.Code, recValidFull.Body.String())
	}

	rConfirmFull := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", strings.NewReader(`{"code":"`+fullCode+`","label":"Colleague"}`))
	rConfirmFull.RemoteAddr = "127.0.0.1:45678"
	rConfirmFull.Header.Set("X-Real-IP", "198.51.100.10")
	recConfirmFull := httptest.NewRecorder()
	mux.ServeHTTP(recConfirmFull, rConfirmFull)
	if recConfirmFull.Code != http.StatusOK {
		t.Fatalf("expected 200 confirming valid 32-char full code, got %d: %s", recConfirmFull.Code, recConfirmFull.Body.String())
	}
}
