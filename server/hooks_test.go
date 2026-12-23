package server

import (
	"bytes"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

func TestHooksDeviceSessionSSEAndAssetControl(t *testing.T) {
	dir := t.TempDir()

	blockedDevices := map[string]bool{}
	var enrolled []string

	srv := New(Config{
		DataDir:    dir,
		EnrollMode: "invite",
		Hooks: &Hooks{
			AuthorizeDevice: func(deviceID string, _ bool, _, _ string) error {
				if blockedDevices[deviceID] {
					return errors.New("device blocked")
				}
				return nil
			},
			OnDeviceEnrolled: func(deviceID, _, tokID, tokLabel string) {
				enrolled = append(enrolled, deviceID+":"+tokID+":"+tokLabel)
			},
			AllowSessionPair: func(_ string, isShare bool, ownerCount, shareCount int) error {
				if !isShare && ownerCount >= 1 {
					return errors.New("owner cap reached")
				}
				if isShare && shareCount >= 1 {
					return errors.New("share cap reached")
				}
				return nil
			},
			MaxSSEPerSession: func(_ string) int { return 2 },
			AllowAssetUpload: func(_ string, used, add int64) error {
				if used+add > 512 {
					return errors.New("asset quota exceeded")
				}
				return nil
			},
		},
	})
	defer func() { _ = srv.Close() }()

	rawTok, info, err := srv.CreateEnrollToken("team-a", 10*time.Minute)
	if err != nil {
		t.Fatalf("CreateEnrollToken failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/agent/heartbeat", nil)
	req.Header.Set("X-Agent-Device-ID", "dev-1")
	req.Header.Set("Authorization", "Bearer secret-1234567890123456")
	req.Header.Set("X-Agent-Enroll-Token", rawTok)
	devID, ok := srv.Pairing().AuthenticateDevice(req, "dev-1", "mac-1")
	if !ok || devID != "dev-1" {
		t.Fatalf("expected enroll success, got ok=%v devID=%q", ok, devID)
	}
	if len(enrolled) != 1 || enrolled[0] != "dev-1:"+info.ID+":team-a" {
		t.Fatalf("unexpected OnDeviceEnrolled calls: %v", enrolled)
	}

	p1, err := srv.Pairing().StartPair("dev-1", "mac-1")
	if err != nil {
		t.Fatalf("StartPair 1 failed: %v", err)
	}
	_, resp1, err := srv.Pairing().ConfirmPair(p1.Code, "phone-1", nil, nil)
	if err != nil {
		t.Fatalf("ConfirmPair 1 failed: %v", err)
	}
	p2, err := srv.Pairing().StartPair("dev-1", "mac-1")
	if err != nil {
		t.Fatalf("StartPair 2 failed: %v", err)
	}
	if _, _, err := srv.Pairing().ConfirmPair(p2.Code, "phone-2", nil, nil); err == nil {
		t.Fatal("expected 2nd owner session to be rejected by AllowSessionPair hook")
	}

	g := &proto.DeviceGrant{Role: "guest", AllowedRepos: []string{"repo-a"}}
	sp1, err := srv.Pairing().StartPairWithGrant("dev-1", "mac-1", g)
	if err != nil {
		t.Fatalf("StartPairWithGrant 1 failed: %v", err)
	}
	if _, _, err := srv.Pairing().ConfirmPair(sp1.Code, "guest-1", nil, nil); err != nil {
		t.Fatalf("ConfirmPair share 1 failed: %v", err)
	}
	sp2, err := srv.Pairing().StartPairWithGrant("dev-1", "mac-1", g)
	if err != nil {
		t.Fatalf("StartPairWithGrant 2 failed: %v", err)
	}
	if _, _, err := srv.Pairing().ConfirmPair(sp2.Code, "guest-2", nil, nil); err == nil {
		t.Fatal("expected 2nd share session to be rejected by AllowSessionPair hook")
	}

	_, rev1, unsub1 := srv.broker.SubscribeHomeSession(resp1.SessionID, []string{"dev-1"})
	defer unsub1()
	_, rev2, unsub2 := srv.broker.SubscribeTaskSession("t1", resp1.SessionID, []string{"dev-1"})
	defer unsub2()
	_, _, unsub3 := srv.broker.SubscribeTaskSession("t2", resp1.SessionID, []string{"dev-1"})
	defer unsub3()
	select {
	case <-rev1:
	default:
		t.Fatal("expected oldest SSE stream to be evicted")
	}
	select {
	case <-rev2:
		t.Fatal("did not expect 2nd SSE stream to be evicted")
	default:
	}

	upload := func(name string, size int) int {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write(bytes.Repeat([]byte("a"), size))
		_ = mw.WriteField("taskId", "t1")
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPost, "/api/agent/assets/upload", &buf)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("X-Agent-Device-ID", "dev-1")
		r.Header.Set("Authorization", "Bearer secret-1234567890123456")
		w := httptest.NewRecorder()
		srv.HandlePostAssetUpload(w, r)
		return w.Code
	}
	if code := upload("ok.bin", 300); code != http.StatusOK {
		t.Fatalf("expected 200 for first upload, got %d", code)
	}
	if code := upload("over.bin", 300); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for quota-exceeding upload, got %d", code)
	}

	blockedDevices["dev-1"] = true
	verifyReq := httptest.NewRequest(http.MethodGet, "/api/agent/actions/stream", nil)
	verifyReq.Header.Set("X-Agent-Device-ID", "dev-1")
	verifyReq.Header.Set("Authorization", "Bearer secret-1234567890123456")
	if _, ok := srv.Pairing().VerifyRegisteredDevice(verifyReq); ok {
		t.Fatal("expected blocked device to fail VerifyRegisteredDevice")
	}

	stats := srv.ServerStats()
	if stats.DeviceCount != 1 || stats.SessionCount != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	devs := srv.ListDevices()
	if len(devs) != 1 || devs[0].OwnerSessionCount != 1 || devs[0].ShareSessionCount != 1 {
		t.Fatalf("unexpected device summaries: %+v", devs)
	}
}
