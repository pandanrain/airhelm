package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestDevicePairingAndIsolationFlow(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "mac-a"
	const secretA = "secret-a-0123456789abcdef0123456789abcdef"
	const devB = "mac-b"
	const secretB = "secret-b-0123456789abcdef0123456789abcdef"

	// 0. Legacy 2FA JWT bearer token must be rejected without poisoning TOFU device secret
	startBody, _ := json.Marshal(proto.PairStartRequest{DeviceID: devA, Hostname: "MacBook-A"})
	legacyReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(startBody))
	legacyReq.Header.Set("X-Agent-Device-ID", devA)
	legacyReq.Header.Set("Authorization", "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhZG1pbiJ9.signature1234567890")
	legacyRec := httptest.NewRecorder()
	mux.ServeHTTP(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for legacy JWT token, got %d", legacyRec.Code)
	}

	// 1. Device A starts pairing -> gets QR code and shortCode
	req := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(startBody))
	req.Header.Set("X-Agent-Device-ID", devA)
	req.Header.Set("Authorization", "Bearer "+secretA)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair start failed: %d %s", rec.Code, rec.Body.String())
	}
	var startResp struct {
		Data proto.PairStartResponse `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &startResp)
	if startResp.Data.Code == "" || startResp.Data.ShortCode == "" {
		t.Fatalf("expected pair code and shortCode, got %+v", startResp.Data)
	}

	// 2. Spoofed secret for devA must be rejected
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/start", bytes.NewReader(startBody))
	spoofReq.Header.Set("X-Agent-Device-ID", devA)
	spoofReq.Header.Set("Authorization", "Bearer wrong-secret-0123456789abcdef")
	spoofRec := httptest.NewRecorder()
	mux.ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for spoofed device secret, got %d", spoofRec.Code)
	}

	// 3. Unauthenticated session check returns authenticated=false
	sessReq := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	sessRec := httptest.NewRecorder()
	mux.ServeHTTP(sessRec, sessReq)
	var sessOut struct {
		Data proto.SessionStatusResponse `json:"data"`
	}
	_ = json.Unmarshal(sessRec.Body.Bytes(), &sessOut)
	if sessOut.Data.Authenticated {
		t.Fatal("expected unauthenticated before pairing")
	}

	// 4. Mobile confirms pairing using shortCode without dashes
	shortNoDash := strings.ReplaceAll(startResp.Data.ShortCode, "-", "")
	confBody, _ := json.Marshal(proto.PairConfirmRequest{Code: shortNoDash, Label: "iPhone"})
	confReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/confirm", bytes.NewReader(confBody))
	confRec := httptest.NewRecorder()
	mux.ServeHTTP(confRec, confReq)
	if confRec.Code != http.StatusOK {
		t.Fatalf("pair confirm failed: %d %s", confRec.Code, confRec.Body.String())
	}
	var confOut struct {
		Data proto.PairConfirmResponse `json:"data"`
	}
	_ = json.Unmarshal(confRec.Body.Bytes(), &confOut)
	if confOut.Data.SessionToken == "" || len(confOut.Data.Devices) != 1 || confOut.Data.Devices[0].DeviceID != devA {
		t.Fatalf("unexpected confirm response: %+v", confOut.Data)
	}
	cookies := confRec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookieName {
		t.Fatalf("expected session cookie, got %+v", cookies)
	}
	sessionCookie := cookies[0]

	// 5. Device B sends heartbeat with its own task; mobile bound only to devA must NOT see devB's task
	hbB, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: devB,
		Hostname: "MacBook-B",
		Tasks:    []*proto.Task{{ID: "TASK-B-1", Title: "Secret B Task", Status: proto.StatusRunning, UpdatedAt: time.Now()}},
	})
	hbBReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbB))
	hbBReq.Header.Set("X-Agent-Device-ID", devB)
	hbBReq.Header.Set("Authorization", "Bearer "+secretB)
	hbBRec := httptest.NewRecorder()
	mux.ServeHTTP(hbBRec, hbBReq)
	if hbBRec.Code != http.StatusOK {
		t.Fatalf("heartbeat B failed: %d", hbBRec.Code)
	}

	hbA, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: devA,
		Hostname: "MacBook-A",
		Tasks:    []*proto.Task{{ID: "TASK-A-1", Title: "Allowed A Task", Status: proto.StatusRunning, UpdatedAt: time.Now()}},
	})
	hbAReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(hbA))
	hbAReq.Header.Set("X-Agent-Device-ID", devA)
	hbAReq.Header.Set("Authorization", "Bearer "+secretA)
	hbARec := httptest.NewRecorder()
	mux.ServeHTTP(hbARec, hbAReq)
	if hbARec.Code != http.StatusOK {
		t.Fatalf("heartbeat A failed: %d", hbARec.Code)
	}

	tasksReq := httptest.NewRequest(http.MethodGet, "/api/agent/tasks", nil)
	tasksReq.AddCookie(sessionCookie)
	tasksRec := httptest.NewRecorder()
	mux.ServeHTTP(tasksRec, tasksReq)
	var tasksOut struct {
		Data struct {
			Tasks []*proto.Task `json:"tasks"`
		} `json:"data"`
	}
	_ = json.Unmarshal(tasksRec.Body.Bytes(), &tasksOut)
	if len(tasksOut.Data.Tasks) != 1 || tasksOut.Data.Tasks[0].ID != "TASK-A-1" {
		t.Fatalf("expected only TASK-A-1, got %+v", tasksOut.Data.Tasks)
	}

	// 6. Device A revokes mobile session -> mobile immediately loses access
	revBody, _ := json.Marshal(proto.RevokePairRequest{All: true})
	revReq := httptest.NewRequest(http.MethodPost, "/api/agent/pair/revoke", bytes.NewReader(revBody))
	revReq.Header.Set("X-Agent-Device-ID", devA)
	revReq.Header.Set("Authorization", "Bearer "+secretA)
	revRec := httptest.NewRecorder()
	mux.ServeHTTP(revRec, revReq)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke failed: %d", revRec.Code)
	}

	tasksReq2 := httptest.NewRequest(http.MethodGet, "/api/agent/tasks", nil)
	tasksReq2.AddCookie(sessionCookie)
	tasksRec2 := httptest.NewRecorder()
	mux.ServeHTTP(tasksRec2, tasksReq2)
	if tasksRec2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revoke, got %d", tasksRec2.Code)
	}
}

func TestLocalAssetStoreUploadAndViewIsolation(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const devA = "mac-asset-a"
	const secretA = "asset-secret-a-0123456789abcdef0123456789"
	const devB = "mac-asset-b"
	const secretB = "asset-secret-b-0123456789abcdef0123456789"

	// Upload as devA
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("taskId", "TASK-ASSET-1")
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="shot.png"`)
	h.Set("Content-Type", "image/png")
	part, _ := mw.CreatePart(h)
	_, _ = part.Write([]byte("png-bytes"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-Agent-Device-ID", devA)
	upReq.Header.Set("Authorization", "Bearer "+secretA)
	upRec := httptest.NewRecorder()
	mux.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upOut struct {
		Data struct {
			Key        string `json:"key"`
			PreviewURL string `json:"previewUrl"`
		} `json:"data"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upOut)
	if upOut.Data.Key == "" || upOut.Data.PreviewURL == "" {
		t.Fatalf("unexpected upload output: %+v", upOut.Data)
	}

	// View as devA succeeds
	viewReq := httptest.NewRequest(http.MethodGet, upOut.Data.PreviewURL, nil)
	viewReq.Header.Set("X-Agent-Device-ID", devA)
	viewReq.Header.Set("Authorization", "Bearer "+secretA)
	viewRec := httptest.NewRecorder()
	mux.ServeHTTP(viewRec, viewReq)
	if viewRec.Code != http.StatusOK {
		t.Fatalf("view as owner failed: %d", viewRec.Code)
	}
	raw, _ := io.ReadAll(viewRec.Body)
	if string(raw) != "png-bytes" {
		t.Fatalf("unexpected asset payload: %q", string(raw))
	}

	// View as devB is forbidden
	otherReq := httptest.NewRequest(http.MethodGet, upOut.Data.PreviewURL, nil)
	otherReq.Header.Set("X-Agent-Device-ID", devB)
	otherReq.Header.Set("Authorization", "Bearer "+secretB)
	otherRec := httptest.NewRecorder()
	mux.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unrelated device, got %d", otherRec.Code)
	}
}

func TestTaskRequestsCheckUnindexedAttachments(t *testing.T) {
	const deviceID = "attachment-device"
	const taskID = "TASK-ATTACHMENTS"
	const allowedKey = "agent_assets/temp/known.png"
	const unknownKey = "agent_assets/temp/unknown.png"
	attachments := `[{"key":"` + allowedKey + `"},{"key":"` + unknownKey + `"}]`

	for _, test := range []struct {
		name, path, body string
	}{
		{"claim", "/api/agent/claim", `{"input":"Check screenshot","attachments":` + attachments + `}`},
		{"action", "/api/agent/tasks/action?id=" + taskID, `{"action":"chat","payload":{"prompt":"Check screenshot","attachments":` + attachments + `}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv := New(Config{DataDir: t.TempDir()})
			mux := http.NewServeMux()
			srv.RegisterRoutes(mux)
			srv.broker.lastHeartbeat[deviceID] = time.Now()
			srv.broker.clientTasks[deviceID] = []*proto.Task{{
				ID: taskID, Attachments: []proto.TaskAttachment{{Key: allowedKey}},
			}}

			pair, err := srv.pairing.StartPair(deviceID, "test-device")
			if err != nil {
				t.Fatal(err)
			}
			token, _, err := srv.pairing.ConfirmPair(pair.Code, "test-client", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				mux.ServeHTTP(rec, req)
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("request blocked while checking attachment permissions")
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("expected HTTP 200, got %d: %s", rec.Code, rec.Body.String())
			}
			actions := srv.broker.pendingActions[deviceID]
			if len(actions) != 1 {
				t.Fatalf("expected one pending action, got %d", len(actions))
			}
			got := proto.ParseTaskAttachments(actions[0].Payload["attachments"])
			if len(got) != 1 || got[0].Key != allowedKey {
				t.Fatalf("expected only the authorized attachment, got %+v", got)
			}
		})
	}
}

func TestGetTasksIncludesDeviceMetadataForMultiDeviceSession(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	now := time.Now()
	srv.broker.lastHeartbeat["dev-a"] = now
	srv.broker.clientHostname["dev-a"] = "mac-a.local"
	srv.broker.clientTasks["dev-a"] = []*proto.Task{{ID: "codex:t-a", Engine: "codex", Title: "Task A", UpdatedAt: now}}

	srv.broker.lastHeartbeat["dev-b"] = now
	srv.broker.clientHostname["dev-b"] = "mac-b.local"
	srv.broker.clientTasks["dev-b"] = []*proto.Task{{ID: "codex:t-b", Engine: "codex", Title: "Task B", UpdatedAt: now}}

	pairA, err := srv.pairing.StartPair("dev-a", "mac-a.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pairA.Code, "iphone", nil, srv.broker.DeviceStatus)
	if err != nil {
		t.Fatal(err)
	}
	sessReq := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	sessReq.Header.Set("Authorization", "Bearer "+token)
	sess, ok := srv.pairing.AuthenticateSession(sessReq)
	if !ok {
		t.Fatal("expected valid session")
	}

	getTasks := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/tasks", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	if rec := getTasks(); rec.Code != http.StatusOK {
		t.Fatalf("failed to warm the single-device cache: %d %s", rec.Code, rec.Body.String())
	}

	pairB, err := srv.pairing.StartPair("dev-b", "mac-b.local")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.pairing.ConfirmPair(pairB.Code, "iphone", sess, srv.broker.DeviceStatus); err != nil {
		t.Fatal(err)
	}

	rec := getTasks()
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Code int `json:"code"`
		Data struct {
			ClientCount int          `json:"clientCount"`
			Tasks       []proto.Task `json:"tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.ClientCount != 2 || len(out.Data.Tasks) != 2 {
		t.Fatalf("expected 2 online devices and 2 tasks, got clientCount=%d tasks=%+v", out.Data.ClientCount, out.Data.Tasks)
	}
	byID := map[string]proto.Task{}
	for _, task := range out.Data.Tasks {
		byID[task.ID] = task
	}
	if byID["codex:t-a"].DeviceID != "dev-a" || byID["codex:t-a"].ClientHostname != "mac-a.local" {
		t.Fatalf("unexpected metadata for task A: %+v", byID["codex:t-a"])
	}
	if byID["codex:t-b"].DeviceID != "dev-b" || byID["codex:t-b"].ClientHostname != "mac-b.local" {
		t.Fatalf("unexpected metadata for task B: %+v", byID["codex:t-b"])
	}

	t.Run("doctor follows the selected device", func(t *testing.T) {
		srv.broker.clientDoctor["dev-a"] = &proto.DoctorReport{DeviceID: "dev-a"}
		srv.broker.clientDoctor["dev-b"] = &proto.DoctorReport{DeviceID: "dev-b"}
		doctorRequest := func(method, endpoint string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, "/api/agent/doctor"+endpoint, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			return rec
		}
		var doctor struct {
			Data struct {
				Online   bool                `json:"isOnline"`
				Hostname string              `json:"hostname"`
				Report   *proto.DoctorReport `json:"report"`
			} `json:"data"`
		}
		rec := doctorRequest(http.MethodGet, "?deviceId=dev-b")
		if err := json.Unmarshal(rec.Body.Bytes(), &doctor); rec.Code != http.StatusOK || err != nil ||
			!doctor.Data.Online || doctor.Data.Hostname != "mac-b.local" || doctor.Data.Report == nil || doctor.Data.Report.DeviceID != "dev-b" {
			t.Fatalf("expected device B's report, got %d %s", rec.Code, rec.Body.String())
		}

		rec = doctorRequest(http.MethodPost, "/refresh?deviceId=dev-b")
		if rec.Code != http.StatusOK || len(srv.broker.pendingActions["dev-a"]) != 0 ||
			len(srv.broker.pendingActions["dev-b"]) != 1 || srv.broker.pendingActions["dev-b"][0].Action != "refresh_doctor" {
			t.Fatalf("expected refresh to target device B, got %d %s", rec.Code, rec.Body.String())
		}

		rec = doctorRequest(http.MethodGet, "?deviceId=unbound")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for unbound device, got %d", rec.Code)
		}
		rec = doctorRequest(http.MethodPost, "/refresh?deviceId=unbound")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for refresh on an unbound device, got %d", rec.Code)
		}

		srv.broker.lastHeartbeat["dev-b"] = now.Add(-time.Minute)
		rec = doctorRequest(http.MethodGet, "?deviceId=dev-b")
		doctor.Data.Report = nil
		if err := json.Unmarshal(rec.Body.Bytes(), &doctor); rec.Code != http.StatusOK || err != nil ||
			doctor.Data.Online || doctor.Data.Report != nil {
			t.Fatalf("expected device B to be offline while A is online, got %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestDeviceScopedConsole(t *testing.T) {
	dir := t.TempDir()
	srv := New(Config{DataDir: dir})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	first, err := srv.pairing.StartPair("first", "first.local")
	if err != nil {
		t.Fatal(err)
	}
	token, confirm, err := srv.pairing.ConfirmPair(first.Code, "phone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int, dst any) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/agent"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		if dst != nil {
			var envelope struct{ Data json.RawMessage }
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(envelope.Data, dst); err != nil {
				t.Fatal(err)
			}
		}
	}
	request(http.MethodPost, "/projects", `{"project":"legacy-project","action":"add"}`, http.StatusOK, nil)

	// Simulate state persisted before firstDeviceId was introduced.
	srv.pairing.sessions[confirm.SessionID].FirstDeviceID = ""
	if err := srv.pairing.saveLocked(); err != nil {
		t.Fatal(err)
	}
	srv.pairing = NewPairingStore(dir)
	sess := srv.pairing.sessions[confirm.SessionID]
	second, err := srv.pairing.StartPair("second", "second.local")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.pairing.ConfirmPair(second.Code, "phone", sess, nil); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for _, deviceID := range []string{"first", "second"} {
		srv.broker.lastHeartbeat[deviceID] = now
		srv.broker.clientHostname[deviceID] = deviceID + ".local"
		srv.broker.clientRepos[deviceID] = []string{"shared", "placeholder"}
		srv.broker.clientRepoDetails[deviceID] = map[string]proto.RepoSummary{
			"shared":      {Name: "shared", Path: "/work/" + deviceID + "/shared"},
			"placeholder": {Name: "placeholder", BaseBranch: "main"},
		}
		srv.broker.clientTasks[deviceID] = []*proto.Task{
			{ID: "codex:shared-task", Title: deviceID, IsArchived: true, UpdatedAt: now,
				ChatHistory: []proto.ChatMessage{{Role: "user", Content: deviceID}}},
		}
		srv.broker.clientEngines[deviceID] = []proto.EngineInfo{
			{Value: "codex", Balance: deviceID, ScopedQuotaRefresh: true},
			{Value: "gemini-app", Balance: "Gemini.app 任务模式就绪", ScopedQuotaRefresh: true},
		}
	}
	srv.broker.lastHeartbeat["first"] = now.Add(time.Second)

	var listing struct {
		Tasks          []proto.Task
		AvailableRepos []string
		CustomProjects []string
		RepoDetails    map[string]proto.RepoSummary
	}
	assertList := func(deviceID, project string) {
		t.Helper()
		request(http.MethodGet, "/tasks?deviceId="+deviceID, "", http.StatusOK, &listing)
		if len(listing.Tasks) != 1 || listing.Tasks[0].DeviceID != deviceID || !listing.Tasks[0].IsArchived ||
			!slices.Equal(listing.AvailableRepos, []string{"shared"}) || len(listing.RepoDetails) != 1 ||
			listing.RepoDetails["shared"].Path != "/work/"+deviceID+"/shared" ||
			!slices.Equal(listing.CustomProjects, []string{project}) {
			t.Fatalf("unexpected task and project scope: %+v", listing)
		}
	}

	request(http.MethodPost, "/projects?deviceId=second", `{"project":"second-project","action":"add"}`, http.StatusOK, nil)
	assertList("first", "legacy-project")
	assertList("second", "second-project")
	request(http.MethodGet, "/tasks?deviceId=unbound", "", http.StatusNotFound, nil)

	srv.broker.SetTaskDevice("codex:shared-task", "first")
	var detail proto.Task
	request(http.MethodGet, "/tasks/detail?id=codex:shared-task&deviceId=second", "", http.StatusOK, &detail)
	if detail.DeviceID != "second" || detail.Title != "second" {
		t.Fatalf("unexpected device-specific conversation: %+v", detail)
	}

	var quota struct {
		Engines    []proto.EngineInfo
		Online     bool
		Refreshing bool
	}
	request(http.MethodGet, "/engines?deviceId=second&refresh=true&engine=codex", "", http.StatusOK, &quota)
	if !quota.Online || !quota.Refreshing || quota.Engines[0].Balance != "second" ||
		len(srv.broker.pendingActions["first"]) != 0 || len(srv.broker.pendingActions["second"]) != 1 {
		t.Fatalf("unexpected quota: %+v", quota)
	}
	srv.broker.pendingActions["second"] = nil
	request(http.MethodGet, "/engines?deviceId=second&refresh=true&engine=gemini-app", "", http.StatusOK, &quota)
	if !quota.Online || !quota.Refreshing || len(srv.broker.pendingActions["second"]) != 1 {
		t.Fatalf("expected scoped refresh allowed for external engine gemini-app: %+v", quota)
	}
	srv.broker.pendingActions["second"] = nil
	request(http.MethodGet, "/engines?deviceId=second&refresh=true&engine=codebuddy", "", http.StatusBadRequest, nil)
	request(http.MethodGet, "/engines?deviceId=unbound", "", http.StatusNotFound, nil)
	srv.broker.lastHeartbeat["second"] = now.Add(-time.Minute)
	request(http.MethodGet, "/engines?deviceId=second", "", http.StatusOK, &quota)
	if quota.Online || quota.Refreshing || quota.Engines[0].Balance != "second" {
		t.Fatalf("expected the last result from the offline device: %+v", quota)
	}

	request(http.MethodPost, "/claim", `{"deviceId":"second","repo":"shared","input":"hello"}`, http.StatusServiceUnavailable, nil)
	srv.broker.lastHeartbeat["second"] = now
	var claim struct{ DeviceID string }
	request(http.MethodPost, "/claim", `{"deviceId":"second","repo":"shared","input":"hello"}`, http.StatusOK, &claim)
	if claim.DeviceID != "second" || len(srv.broker.pendingActions["first"]) != 0 {
		t.Fatalf("unexpected claim target: %+v", claim)
	}
	srv.broker.clientTasks["second"] = append(srv.broker.clientTasks["second"], &proto.Task{
		ID:       "codex:nested-task",
		RepoName: "ai_novel",
		RepoPath: "/work/second/ai_gratewall_plan/ai_novel",
		Engine:   "codex",
	})
	request(http.MethodPost, "/claim", `{"deviceId":"second","repo":"ai_novel","agent":"codex","input":"有未提交代码吗"}`, http.StatusOK, &claim)
	lastAct := srv.broker.pendingActions["second"][len(srv.broker.pendingActions["second"])-1]
	if lastAct.Payload["repo_path"] != "/work/second/ai_gratewall_plan/ai_novel" {
		t.Fatalf("expected repo_path in claim payload, got %+v", lastAct.Payload)
	}

	assertClaimErr := func(body, wantSubstr string) {
		t.Helper()
		var errResp struct{ Message string }
		request(http.MethodPost, "/claim", body, http.StatusServiceUnavailable, nil)
		req := httptest.NewRequest(http.MethodPost, "/api/agent/claim", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
		if !strings.Contains(errResp.Message, wantSubstr) {
			t.Fatalf("expected error containing %q, got %q", wantSubstr, errResp.Message)
		}
	}
	assertClaimErr(`{"deviceId":"second","repo":"placeholder","input":"hello"}`, "本地路径未就绪")
	assertClaimErr(`{"deviceId":"second","repo":"missing-repo","input":"hello"}`, "缺少目标仓库【missing-repo】")
	assertClaimErr(`{"deviceId":"second","repo":"shared","agent":"antigravity","input":"hello"}`, "缺少可用引擎【antigravity】")

	request(http.MethodPost, "/pair/rename", `{"deviceId":"unbound","name":"其他电脑"}`, http.StatusNotFound, nil)
	request(http.MethodPost, "/pair/rename", `{"deviceId":"second","name":"  工作 Mac  "}`, http.StatusOK, nil)
	request(http.MethodPost, "/pair/revoke", `{"deviceId":"first"}`, http.StatusOK, nil)
	srv.pairing = NewPairingStore(dir)
	var status proto.SessionStatusResponse
	request(http.MethodGet, "/session", "", http.StatusOK, &status)
	if len(status.Devices) != 1 || status.Devices[0].Name != "工作 Mac" || status.Devices[0].Hostname != "second.local" {
		t.Fatalf("unexpected persisted device name: %+v", status.Devices)
	}
	var projects struct{ Projects []string }
	request(http.MethodGet, "/projects", "", http.StatusOK, &projects)
	if !slices.Equal(projects.Projects, []string{"second-project"}) {
		t.Fatalf("legacy projects moved after unbinding: %v", projects.Projects)
	}
}

func TestDeviceActionsSSEWakeup(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	const deviceID = "mac-sse-wake"
	const deviceSecret = "secret-sse-0123456789abcdef0123456789"

	// 1. Unauthenticated device stream is rejected
	unauthReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/agent/actions/stream", nil)
	unauthRec, err := ts.Client().Do(unauthReq)
	if err != nil {
		t.Fatal(err)
	}
	unauthRec.Body.Close()
	if unauthRec.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated device stream, got %d", unauthRec.StatusCode)
	}

	// 2. Pair device & report heartbeat
	pair, err := srv.pairing.StartPair(deviceID, "mac-sse.local")
	if err != nil {
		t.Fatal(err)
	}
	sessToken, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	hbBody, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: deviceID,
		Hostname: "mac-sse.local",
		Tasks: []*proto.Task{{
			ID: "codex:wake-task", Engine: "codex", NativeControl: "codex",
			IsExternalMirror: true, Status: proto.StatusFinished,
			NativeCapabilities: &proto.NativeCapabilities{Send: true, Queue: true, HostConnected: true},
			UpdatedAt:          time.Now(),
		}},
	})
	hbReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/heartbeat", bytes.NewReader(hbBody))
	hbReq.Header.Set("X-Agent-Device-ID", deviceID)
	hbReq.Header.Set("Authorization", "Bearer "+deviceSecret)
	hbResp, err := ts.Client().Do(hbReq)
	if err != nil {
		t.Fatal(err)
	}
	hbResp.Body.Close()
	if hbResp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", hbResp.StatusCode)
	}

	// 3. Connect device wakeup SSE stream
	sseReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/agent/actions/stream", nil)
	sseReq.Header.Set("X-Agent-Device-ID", deviceID)
	sseReq.Header.Set("Authorization", "Bearer "+deviceSecret)
	sseResp, err := ts.Client().Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on device wakeup stream, got %d", sseResp.StatusCode)
	}

	lines := make(chan string, 32)
	go func() {
		buf := make([]byte, 4096)
		var pending string
		for {
			n, err := sseResp.Body.Read(buf)
			if n > 0 {
				pending += string(buf[:n])
				for {
					idx := strings.IndexByte(pending, '\n')
					if idx < 0 {
						break
					}
					lines <- strings.TrimRight(pending[:idx], "\r")
					pending = pending[idx+1:]
				}
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()

	waitLine := func(want string) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					t.Fatalf("stream closed before receiving %q", want)
				}
				if line == want {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %q", want)
			}
		}
	}

	waitLine("event: ready")

	// 4. Posting a user action immediately triggers wakeup event on device stream
	actReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/agent/tasks/action?id=codex:wake-task", strings.NewReader(`{"action":"prompt","payload":{"prompt":"hello"}}`))
	actReq.Header.Set("Authorization", "Bearer "+sessToken)
	actResp, err := ts.Client().Do(actReq)
	if err != nil {
		t.Fatal(err)
	}
	actResp.Body.Close()
	if actResp.StatusCode != http.StatusOK {
		t.Fatalf("action post failed: %d", actResp.StatusCode)
	}

	waitLine("event: wakeup")
}

func TestHeartbeatSkipsBroadcastAndCacheInvalidationWhenTaskUnchanged(t *testing.T) {
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const deviceID = "mac-unchanged"
	const deviceSecret = "secret-unchanged-0123456789abcdef0123"
	pair, err := srv.pairing.StartPair(deviceID, "mac-unchanged.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Millisecond)
	sendHB := func(stage string) {
		t.Helper()
		body, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID:       deviceID,
			Hostname:       "mac-unchanged.local",
			AvailableRepos: []string{"airhelm"},
			Tasks: []*proto.Task{{
				ID:                 "codex:idle-1",
				Engine:             "codex",
				Title:              "Idle Session",
				Status:             proto.StatusFinished,
				CurrentStage:       stage,
				NativeHistoryReady: true,
				UpdatedAt:          now,
				ChatHistory:        []proto.ChatMessage{{ID: "u1", Role: "user", Content: "hi"}},
			}},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
		req.Header.Set("X-Agent-Device-ID", deviceID)
		req.Header.Set("Authorization", "Bearer "+deviceSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	sendHB("ready")

	// Warm /api/agent/tasks cache
	tasksReq := httptest.NewRequest(http.MethodGet, "/api/agent/tasks", nil)
	tasksReq.Header.Set("Authorization", "Bearer "+token)
	tasksRec := httptest.NewRecorder()
	mux.ServeHTTP(tasksRec, tasksReq)
	if tasksRec.Code != http.StatusOK {
		t.Fatalf("tasks request failed: %d", tasksRec.Code)
	}
	if len(srv.broker.sessionTasksCache) == 0 {
		t.Fatal("expected sessionTasksCache to be populated")
	}

	subCh, unsub := srv.broker.SubscribeTask("codex:idle-1", []string{deviceID})
	defer unsub()

	// Unchanged heartbeat should not broadcast SSE or wipe task list cache
	sendHB("ready")
	select {
	case ev := <-subCh:
		t.Fatalf("expected no SSE broadcast for unchanged task, got %+v", ev)
	default:
	}
	if len(srv.broker.sessionTasksCache) == 0 {
		t.Fatal("expected sessionTasksCache to remain intact on unchanged heartbeat")
	}

	// Changed stage should broadcast SSE and invalidate cache
	sendHB("working")
	select {
	case ev := <-subCh:
		if ev == nil || ev.CurrentStage != "working" {
			t.Fatalf("expected SSE broadcast with updated stage, got %+v", ev)
		}
	default:
		t.Fatal("expected SSE broadcast when task changed")
	}
}

func TestHandleGetTasksSortsByRecentActivity(t *testing.T) {
	t.Parallel()
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const deviceID = "dev-sort-order"
	const deviceSecret = "secret-sort-order-0123456789abcdef"
	pair, err := srv.pairing.StartPair(deviceID, "mac-sort.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().Truncate(time.Second)
	body, _ := json.Marshal(proto.HeartbeatRequest{
		DeviceID: deviceID,
		Hostname: "mac-sort.local",
		Tasks: []*proto.Task{
			{ID: "codex:older", Engine: "codex", Title: "Older", UpdatedAt: base.Add(-10 * time.Minute)},
			{ID: "agy:same-b", Engine: "antigravity", Title: "Same B", UpdatedAt: base.Add(-2 * time.Minute)},
			{ID: "agy:newest", Engine: "antigravity", Title: "Newest", UpdatedAt: base},
			{ID: "agy:same-a", Engine: "antigravity", Title: "Same A", UpdatedAt: base.Add(-2 * time.Minute)},
		},
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
	hbReq.Header.Set("X-Agent-Device-ID", deviceID)
	hbReq.Header.Set("Authorization", "Bearer "+deviceSecret)
	hbRec := httptest.NewRecorder()
	mux.ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", hbRec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/agent/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tasks request failed: %d", rec.Code)
	}

	var resp struct {
		Data struct {
			Tasks []proto.Task `json:"tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.Tasks) != 4 {
		t.Fatalf("expected 4 tasks, got %d (body=%s)", len(resp.Data.Tasks), rec.Body.String())
	}
	want := []string{"agy:newest", "agy:same-a", "agy:same-b", "codex:older"}
	for i, id := range want {
		if resp.Data.Tasks[i].ID != id {
			t.Fatalf("task[%d] = %s, want %s (full: %+v)", i, resp.Data.Tasks[i].ID, id, resp.Data.Tasks)
		}
	}
}

func TestNativeQueuedPromptSurvivesPreSyncHeartbeat(t *testing.T) {
	t.Parallel()
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const deviceID = "dev-native-queue"
	const deviceSecret = "secret-native-queue-0123456789abcd"
	pair, err := srv.pairing.StartPair(deviceID, "mac-queue.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sendHB := func(queued []proto.QueuedPromptItem) {
		t.Helper()
		body, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID: deviceID,
			Hostname: "mac-queue.local",
			Tasks: []*proto.Task{{
				ID:                 "agy:conv-q",
				Engine:             "antigravity",
				Title:              "Native Queue",
				Status:             proto.StatusRunning,
				IsExternalMirror:   true,
				NativeControl:      "idle",
				NativeCapabilities: &proto.NativeCapabilities{Send: true, Queue: true},
				NativeHistoryReady: true,
				ChatHistory:        []proto.ChatMessage{{ID: "u1", Role: "user", Content: "first"}},
				QueuedPrompts:      queued,
				UpdatedAt:          time.Now(),
			}},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
		req.Header.Set("X-Agent-Device-ID", deviceID)
		req.Header.Set("Authorization", "Bearer "+deviceSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	sendHB(nil)

	actBody := strings.NewReader(`{"action":"prompt","payload":{"prompt":"follow up","queueId":"q-keep-me"}}`)
	actReq := httptest.NewRequest(http.MethodPost, "/api/agent/tasks/action?id=agy:conv-q", actBody)
	actReq.Header.Set("Authorization", "Bearer "+token)
	actRec := httptest.NewRecorder()
	mux.ServeHTTP(actRec, actReq)
	if actRec.Code != http.StatusOK {
		t.Fatalf("action failed: %d %s", actRec.Code, actRec.Body.String())
	}

	// Pre-sync heartbeat from device before queueNativePrompt runs must not drop q-keep-me
	sendHB(nil)

	detailReq := httptest.NewRequest(http.MethodGet, "/api/agent/tasks/detail?id=agy:conv-q", nil)
	detailReq.Header.Set("Authorization", "Bearer "+token)
	detailRec := httptest.NewRecorder()
	mux.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detail failed: %d %s", detailRec.Code, detailRec.Body.String())
	}
	var detail struct {
		Data proto.Task `json:"data"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Data.QueuedPrompts) != 1 || detail.Data.QueuedPrompts[0].ID != "q-keep-me" {
		t.Fatalf("expected queued prompt q-keep-me preserved across pre-sync heartbeat, got %+v", detail.Data.QueuedPrompts)
	}
}

func TestDetailOmittedHeartbeatHydratesOnDetailOpenAndListOmitsDiff(t *testing.T) {
	t.Parallel()
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const deviceID = "dev-detail-hydrate"
	const deviceSecret = "secret-detail-hydrate-0123456789ab"
	pair, err := srv.pairing.StartPair(deviceID, "mac-hydrate.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	postGzipHB := func(tasks []*proto.Task) {
		t.Helper()
		raw, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID: deviceID,
			Hostname: "mac-hydrate.local",
			Tasks:    tasks,
		})
		var gzBuf bytes.Buffer
		gz := gzip.NewWriter(&gzBuf)
		if _, wErr := gz.Write(raw); wErr != nil {
			t.Fatal(wErr)
		}
		if cErr := gz.Close(); cErr != nil {
			t.Fatal(cErr)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", &gzBuf)
		req.Header.Set("Content-Encoding", "gzip")
		req.Header.Set("X-Agent-Device-ID", deviceID)
		req.Header.Set("Authorization", "Bearer "+deviceSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("gzip heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	wakeCh, unsubWake := srv.broker.SubscribeDeviceActions(deviceID)
	defer unsubWake()

	// 1. Initial idle heartbeat omits heavy detail
	now := time.Now().Truncate(time.Millisecond)
	postGzipHB([]*proto.Task{{
		ID:              "TASK-H-1",
		Title:           "Hydration Task",
		Status:          proto.StatusFinished,
		DetailOmitted:   true,
		LastMessageRole: "assistant",
		LastMessageAt:   now,
		UpdatedAt:       now,
	}})

	// 2. Detail request triggers device wakeup and receives full hydrated task once sent
	detailDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/tasks/detail?id=TASK-H-1", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		detailDone <- rec
	}()

	select {
	case <-wakeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected HandleGetTaskDetail to wake device when DetailOmitted is true")
	}

	postGzipHB([]*proto.Task{{
		ID:            "TASK-H-1",
		Title:         "Hydration Task",
		Status:        proto.StatusFinished,
		DetailOmitted: false,
		DiffSummary:   "diff --git a/main.go b/main.go",
		LogSummary:    []string{"done"},
		ChatHistory:   []proto.ChatMessage{{ID: "m1", Role: "assistant", Content: "all fixed", CreatedAt: now}},
		UpdatedAt:     now,
	}})

	detailRec := <-detailDone
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detail request failed: %d %s", detailRec.Code, detailRec.Body.String())
	}
	var detailResp struct {
		Data proto.Task `json:"data"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detailResp); err != nil {
		t.Fatal(err)
	}
	if detailResp.Data.DetailOmitted || len(detailResp.Data.ChatHistory) != 1 || detailResp.Data.DiffSummary == "" {
		t.Fatalf("expected hydrated detail response, got %+v", detailResp.Data)
	}

	// 3. Subsequent idle heartbeat with DetailOmitted=true preserves cached server detail
	postGzipHB([]*proto.Task{{
		ID:              "TASK-H-1",
		Title:           "Hydration Task",
		Status:          proto.StatusFinished,
		DetailOmitted:   true,
		LastMessageRole: "assistant",
		LastMessageAt:   now,
		UpdatedAt:       now,
	}})

	// List endpoint must strip ChatHistory, DiffSummary, and LogSummary
	listReq := httptest.NewRequest(http.MethodGet, "/api/agent/tasks?refresh=true", nil)
	listReq.Header.Set("Authorization", "Bearer "+token)
	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list request failed: %d", listRec.Code)
	}
	var listResp struct {
		Data struct {
			Tasks []proto.Task `json:"tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data.Tasks) != 1 {
		t.Fatalf("expected 1 task in list, got %d", len(listResp.Data.Tasks))
	}
	if len(listResp.Data.Tasks[0].ChatHistory) != 0 || listResp.Data.Tasks[0].DiffSummary != "" || len(listResp.Data.Tasks[0].LogSummary) != 0 {
		t.Fatalf("expected list endpoint to strip heavy detail fields, got %+v", listResp.Data.Tasks[0])
	}

	// Detail endpoint still has cached ChatHistory & DiffSummary
	detailReq2 := httptest.NewRequest(http.MethodGet, "/api/agent/tasks/detail?id=TASK-H-1", nil)
	detailReq2.Header.Set("Authorization", "Bearer "+token)
	detailRec2 := httptest.NewRecorder()
	mux.ServeHTTP(detailRec2, detailReq2)
	if detailRec2.Code != http.StatusOK {
		t.Fatalf("second detail request failed: %d", detailRec2.Code)
	}
	var detailResp2 struct {
		Data proto.Task `json:"data"`
	}
	if err := json.Unmarshal(detailRec2.Body.Bytes(), &detailResp2); err != nil {
		t.Fatal(err)
	}
	if len(detailResp2.Data.ChatHistory) != 1 || detailResp2.Data.DiffSummary == "" {
		t.Fatalf("expected cached detail preserved after omitted heartbeat, got %+v", detailResp2.Data)
	}
}

func TestNativePromptTransitionsStatusToRunningAcrossPreActionHeartbeat(t *testing.T) {
	t.Parallel()
	srv := New(Config{DataDir: t.TempDir(), BinDir: t.TempDir()})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)

	const deviceID = "dev-native-running"
	const deviceSecret = "secret-native-running-0123456789ab"
	pair, err := srv.pairing.StartPair(deviceID, "mac-native.local")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := srv.pairing.ConfirmPair(pair.Code, "iphone", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	sendHB := func(status proto.TaskStatus, ack ...proto.ActionACK) {
		body, _ := json.Marshal(proto.HeartbeatRequest{
			DeviceID:         deviceID,
			Hostname:         "mac-native.local",
			CompletedActions: ack,
			Tasks: []*proto.Task{{
				ID:               "agy:conv-run-1",
				Engine:           "antigravity",
				IsExternalMirror: true,
				NativeSessionID:  "conv-run-1",
				NativeControl:    "idle",
				NativeCapabilities: &proto.NativeCapabilities{
					Send: true, Queue: true, HostConnected: true, SessionLoaded: true,
				},
				Status: status,
			}},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(body))
		req.Header.Set("X-Agent-Device-ID", deviceID)
		req.Header.Set("Authorization", "Bearer "+deviceSecret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat failed: %d %s", rec.Code, rec.Body.String())
		}
	}

	sendHB(proto.StatusFinished)

	actReq := httptest.NewRequest(http.MethodPost, "/api/agent/tasks/action?id=agy:conv-run-1", strings.NewReader(`{"action":"prompt","payload":{"prompt":"continue work"}}`))
	actReq.Header.Set("Authorization", "Bearer "+token)
	actRec := httptest.NewRecorder()
	mux.ServeHTTP(actRec, actReq)
	if actRec.Code != http.StatusOK {
		t.Fatalf("action failed: %d %s", actRec.Code, actRec.Body.String())
	}

	// Pre-action heartbeat still reporting StatusFinished must stay StatusRunning while prompt is pending.
	sendHB(proto.StatusFinished)

	detailReq := httptest.NewRequest(http.MethodGet, "/api/agent/tasks/detail?id=agy:conv-run-1", nil)
	detailReq.Header.Set("Authorization", "Bearer "+token)
	detailRec := httptest.NewRecorder()
	mux.ServeHTTP(detailRec, detailReq)
	var detail struct {
		Data proto.Task `json:"data"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Data.Status != proto.StatusRunning {
		t.Fatalf("expected StatusRunning while prompt action is pending, got %s", detail.Data.Status)
	}
}
