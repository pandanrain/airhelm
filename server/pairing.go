package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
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
	sessionCookieName = "gov_agent_session"
	pairCodeTTL       = 3 * time.Minute
	sessionTTL        = 30 * 24 * time.Hour
	pairFailureLimit  = 5
	pairFailureWindow = 5 * time.Minute
	pairBlockDuration = 15 * time.Minute
)

type pairFailureState struct {
	Count        int
	WindowStart  time.Time
	BlockedUntil time.Time
}

type DeviceRecord struct {
	DeviceID   string `json:"deviceId"`
	SecretHash string `json:"secretHash"`
	Hostname   string `json:"hostname,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
}

type SessionRecord struct {
	SessionID     string            `json:"sessionId"`
	SecretHash    string            `json:"secretHash"`
	DeviceIDs     []string          `json:"deviceIds"`
	FirstDeviceID string            `json:"firstDeviceId,omitempty"`
	DeviceNames   map[string]string `json:"deviceNames,omitempty"`
	Label         string            `json:"label,omitempty"`
	CreatedAt     int64             `json:"createdAt"`
	LastActiveAt  int64             `json:"lastActiveAt"`
}

func (s *SessionRecord) OwnsDevice(deviceID string) bool {
	if s == nil || deviceID == "" {
		return false
	}
	return slices.Contains(s.DeviceIDs, deviceID)
}

func (s *SessionRecord) projectKey(deviceID string) string {
	// Existing project lists belonged to the first paired device.
	if deviceID == s.FirstDeviceID {
		return s.SessionID
	}
	return s.SessionID + "/" + deviceID
}

type pairCodeRecord struct {
	Code            string
	ShortCode       string
	Kind            string // "" (device) | "sync"
	DeviceID        string
	Hostname        string
	SourceSessionID string
	DeviceIDs       []string
	DeviceNames     map[string]string
	ExpiresAt       time.Time
	Confirmed       bool
	SessionLabel    string
}

type persistedPairingState struct {
	Devices  map[string]*DeviceRecord  `json:"devices"`
	Sessions map[string]*SessionRecord `json:"sessions"`
}

// PairingStore 独立管理设备身份凭据与手机端扫码绑定关系，持久化在 agent_pairing.json
type PairingStore struct {
	mu                 sync.RWMutex
	filePath           string
	devices            map[string]*DeviceRecord
	sessions           map[string]*SessionRecord
	pairCodes          map[string]*pairCodeRecord
	shortIdx           map[string]string // normalized shortCode -> full code
	pairFailures       map[string]pairFailureState
	bootstrapValidator func(*http.Request) bool
}

func NewPairingStore(dataDir string) *PairingStore {
	ps := &PairingStore{
		filePath:     filepath.Join(dataDir, "agent_pairing.json"),
		devices:      make(map[string]*DeviceRecord),
		sessions:     make(map[string]*SessionRecord),
		pairCodes:    make(map[string]*pairCodeRecord),
		shortIdx:     make(map[string]string),
		pairFailures: make(map[string]pairFailureState),
	}
	ps.load()
	return ps
}

// SetBootstrapValidator configures an authorization check required when an unknown device registers for the first time.
func (ps *PairingStore) SetBootstrapValidator(fn func(*http.Request) bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.bootstrapValidator = fn
}

func pairClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.Trim(strings.TrimSpace(r.RemoteAddr), "[]")
}

func (ps *PairingStore) PairAttemptAllowed(r *http.Request) (bool, int) {
	ip := pairClientIP(r)
	now := time.Now()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	st, ok := ps.pairFailures[ip]
	if !ok {
		return true, 0
	}
	if now.Before(st.BlockedUntil) {
		sec := int(st.BlockedUntil.Sub(now).Seconds())
		if sec < 1 {
			sec = 1
		}
		return false, sec
	}
	if now.Sub(st.WindowStart) >= pairFailureWindow {
		delete(ps.pairFailures, ip)
	}
	return true, 0
}

func (ps *PairingStore) RecordPairFailure(r *http.Request) {
	ip := pairClientIP(r)
	now := time.Now()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.pairFailures) >= 2048 {
		for k, v := range ps.pairFailures {
			if now.After(v.BlockedUntil) && now.Sub(v.WindowStart) >= pairFailureWindow {
				delete(ps.pairFailures, k)
			}
		}
	}
	st := ps.pairFailures[ip]
	if st.WindowStart.IsZero() || now.Sub(st.WindowStart) >= pairFailureWindow {
		st = pairFailureState{WindowStart: now}
	}
	st.Count++
	if st.Count >= pairFailureLimit {
		st.BlockedUntil = now.Add(pairBlockDuration)
	}
	ps.pairFailures[ip] = st
}

func (ps *PairingStore) ClearPairFailures(r *http.Request) {
	ip := pairClientIP(r)
	ps.mu.Lock()
	delete(ps.pairFailures, ip)
	ps.mu.Unlock()
}

func (ps *PairingStore) load() {
	raw, err := os.ReadFile(ps.filePath)
	if err != nil {
		return
	}
	var st persistedPairingState
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	if st.Devices != nil {
		ps.devices = st.Devices
	}
	if st.Sessions != nil {
		ps.sessions = st.Sessions
		for _, sess := range ps.sessions {
			if sess != nil && sess.FirstDeviceID == "" && len(sess.DeviceIDs) > 0 {
				sess.FirstDeviceID = sess.DeviceIDs[0]
			}
		}
	}
}

func (ps *PairingStore) saveLocked() error {
	dir := filepath.Dir(ps.filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	st := persistedPairingState{
		Devices:  ps.devices,
		Sessions: ps.sessions,
	}
	tmp, err := os.CreateTemp(dir, ".agent-pairing-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(st)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), ps.filePath)
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randomShortCode() string {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	out := make([]byte, 9)
	for i := 0; i < 4; i++ {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	out[4] = '-'
	for i := 4; i < 8; i++ {
		out[i+1] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

func normalizeShortCode(raw string) string {
	clean := strings.ToUpper(strings.TrimSpace(raw))
	clean = strings.ReplaceAll(clean, "-", "")
	clean = strings.ReplaceAll(clean, " ", "")
	return clean
}

func extractBearer(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	return ""
}

// AuthenticateDevice 校验来自 airhelm 守护节点的设备身份凭据 (TOFU 首次注册 + 常量时间密钥比对)
func (ps *PairingStore) AuthenticateDevice(r *http.Request, fallbackDeviceID, fallbackHostname string) (string, bool) {
	deviceID := strings.TrimSpace(r.Header.Get("X-Agent-Device-ID"))
	if deviceID == "" {
		deviceID = strings.TrimSpace(fallbackDeviceID)
	}
	secret := extractBearer(r)
	if deviceID == "" || len(secret) < 16 {
		return "", false
	}
	// 拒绝历史未升级守护进程携带的治理平台 2FA JWT 令牌，避免误触发 TOFU 污染设备密钥
	if strings.HasPrefix(secret, "eyJ") && strings.Count(secret, ".") == 2 {
		return "", false
	}

	secretHash := sha256Hex(secret)
	now := time.Now().Unix()

	ps.mu.Lock()
	defer ps.mu.Unlock()

	rec, exists := ps.devices[deviceID]
	if !exists || rec == nil {
		if ps.bootstrapValidator != nil && !ps.bootstrapValidator(r) {
			return "", false
		}
		if expectedBootstrap := strings.TrimSpace(os.Getenv("AGENT_BOOTSTRAP_SECRET")); expectedBootstrap != "" {
			gotBootstrap := strings.TrimSpace(r.Header.Get("X-Agent-Bootstrap-Token"))
			if subtle.ConstantTimeCompare([]byte(gotBootstrap), []byte(expectedBootstrap)) != 1 {
				return "", false
			}
		}
		ps.devices[deviceID] = &DeviceRecord{
			DeviceID:   deviceID,
			SecretHash: secretHash,
			Hostname:   strings.TrimSpace(fallbackHostname),
			CreatedAt:  now,
			LastSeenAt: now,
		}
		_ = ps.saveLocked()
		return deviceID, true
	}

	if subtle.ConstantTimeCompare([]byte(rec.SecretHash), []byte(secretHash)) != 1 {
		return "", false
	}
	rec.LastSeenAt = now
	if fallbackHostname != "" && rec.Hostname != fallbackHostname {
		rec.Hostname = fallbackHostname
		_ = ps.saveLocked()
	}
	return deviceID, true
}

// VerifyRegisteredDevice validates an already-paired airhelm device credential
// using a read lock without performing TOFU registration.
func (ps *PairingStore) VerifyRegisteredDevice(r *http.Request) (string, bool) {
	if ps == nil || r == nil {
		return "", false
	}
	deviceID := strings.TrimSpace(r.Header.Get("X-Agent-Device-ID"))
	secret := extractBearer(r)
	if deviceID == "" || len(secret) < 16 {
		return "", false
	}
	if strings.HasPrefix(secret, "eyJ") && strings.Count(secret, ".") == 2 {
		return "", false
	}
	secretHash := sha256Hex(secret)
	ps.mu.RLock()
	rec, exists := ps.devices[deviceID]
	ps.mu.RUnlock()
	if !exists || rec == nil {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(rec.SecretHash), []byte(secretHash)) != 1 {
		return "", false
	}
	return deviceID, true
}

// AuthenticateSession 从 Cookie / Bearer / query 解析并校验手机/Web 控制端绑定会话
func (ps *PairingStore) AuthenticateSession(r *http.Request) (*SessionRecord, bool) {
	rawToken := ""
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		rawToken = strings.TrimSpace(c.Value)
	}
	if rawToken == "" {
		rawToken = extractBearer(r)
	}
	sid, secret, ok := strings.Cut(rawToken, ".")
	if !ok || sid == "" || secret == "" {
		return nil, false
	}

	secretHash := sha256Hex(secret)
	now := time.Now().Unix()

	ps.mu.Lock()
	defer ps.mu.Unlock()

	rec, exists := ps.sessions[sid]
	if !exists || rec == nil || len(rec.DeviceIDs) == 0 {
		return nil, false
	}
	if rec.LastActiveAt > 0 && now-rec.LastActiveAt > int64(sessionTTL.Seconds()) {
		delete(ps.sessions, sid)
		_ = ps.saveLocked()
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(rec.SecretHash), []byte(secretHash)) != 1 {
		return nil, false
	}
	rec.LastActiveAt = now
	cp := *rec
	cp.DeviceIDs = slices.Clone(rec.DeviceIDs)
	cp.DeviceNames = nil
	return &cp, true
}

func (ps *PairingStore) SetSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
}

func (ps *PairingStore) ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS,
	})
}

func (ps *PairingStore) cleanupExpiredPairsLocked(now time.Time) {
	for code, rec := range ps.pairCodes {
		if now.After(rec.ExpiresAt.Add(5 * time.Minute)) {
			delete(ps.shortIdx, normalizeShortCode(rec.ShortCode))
			delete(ps.pairCodes, code)
		}
	}
}

func (ps *PairingStore) StartPair(deviceID, hostname string) (*proto.PairStartResponse, error) {
	if deviceID == "" {
		return nil, fmt.Errorf("missing deviceId")
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	now := time.Now()
	ps.cleanupExpiredPairsLocked(now)

	code := randomHex(16)
	shortCode := randomShortCode()
	for _, exists := ps.shortIdx[normalizeShortCode(shortCode)]; exists; _, exists = ps.shortIdx[normalizeShortCode(shortCode)] {
		shortCode = randomShortCode()
	}
	expiresAt := now.Add(pairCodeTTL)
	ps.pairCodes[code] = &pairCodeRecord{
		Code:      code,
		ShortCode: shortCode,
		DeviceID:  deviceID,
		Hostname:  hostname,
		ExpiresAt: expiresAt,
	}
	ps.shortIdx[normalizeShortCode(shortCode)] = code

	return &proto.PairStartResponse{
		Code:       code,
		ShortCode:  shortCode,
		ExpiresAt:  expiresAt.Unix(),
		ExpiresSec: int(pairCodeTTL.Seconds()),
	}, nil
}

func (ps *PairingStore) lookupPairLocked(codeOrShort string) (*pairCodeRecord, bool) {
	raw := strings.TrimSpace(codeOrShort)
	if raw == "" {
		return nil, false
	}
	if rec, ok := ps.pairCodes[raw]; ok {
		return rec, true
	}
	if fullCode, ok := ps.shortIdx[normalizeShortCode(raw)]; ok {
		if rec, ok2 := ps.pairCodes[fullCode]; ok2 {
			return rec, true
		}
	}
	return nil, false
}

func (ps *PairingStore) deviceLabelsLocked(deviceIDs []string, deviceNames map[string]string) []string {
	labels := make([]string, 0, len(deviceIDs))
	for _, devID := range deviceIDs {
		label := strings.TrimSpace(deviceNames[devID])
		if label == "" {
			if rec := ps.devices[devID]; rec != nil && strings.TrimSpace(rec.Hostname) != "" {
				label = strings.TrimSpace(rec.Hostname)
			} else {
				label = devID
			}
		}
		labels = append(labels, label)
	}
	return labels
}

// StartSessionSync generates a one-time short-lived sync code/token for an already-paired session
// so another browser or Dock Web App can inherit the same device bindings without terminal commands.
func (ps *PairingStore) StartSessionSync(sess *SessionRecord) (*pairCodeRecord, []string, error) {
	if sess == nil || sess.SessionID == "" {
		return nil, nil, fmt.Errorf("未找到有效配对会话")
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	live := ps.sessions[sess.SessionID]
	if live == nil || len(live.DeviceIDs) == 0 {
		return nil, nil, fmt.Errorf("当前会话尚未绑定任何设备")
	}
	now := time.Now()
	ps.cleanupExpiredPairsLocked(now)

	code := randomHex(16)
	shortCode := randomShortCode()
	for _, exists := ps.shortIdx[normalizeShortCode(shortCode)]; exists; _, exists = ps.shortIdx[normalizeShortCode(shortCode)] {
		shortCode = randomShortCode()
	}
	expiresAt := now.Add(pairCodeTTL)
	devIDs := slices.Clone(live.DeviceIDs)
	devNames := maps.Clone(live.DeviceNames)
	labels := ps.deviceLabelsLocked(devIDs, devNames)
	rec := &pairCodeRecord{
		Code:            code,
		ShortCode:       shortCode,
		Kind:            "sync",
		DeviceID:        devIDs[0],
		Hostname:        fmt.Sprintf("同步 %d 台已绑定设备", len(devIDs)),
		SourceSessionID: live.SessionID,
		DeviceIDs:       devIDs,
		DeviceNames:     devNames,
		ExpiresAt:       expiresAt,
	}
	ps.pairCodes[code] = rec
	ps.shortIdx[normalizeShortCode(shortCode)] = code
	cp := *rec
	cp.DeviceIDs = slices.Clone(rec.DeviceIDs)
	cp.DeviceNames = maps.Clone(rec.DeviceNames)
	return &cp, labels, nil
}

func (ps *PairingStore) GetSessionSnapshot(sessionID string) *SessionRecord {
	if sessionID == "" {
		return nil
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	sess := ps.sessions[sessionID]
	if sess == nil {
		return nil
	}
	cp := *sess
	cp.DeviceIDs = slices.Clone(sess.DeviceIDs)
	cp.DeviceNames = maps.Clone(sess.DeviceNames)
	return &cp
}

func (ps *PairingStore) GetSyncSourceSessionID(codeOrShort string) string {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	rec, ok := ps.lookupPairLocked(codeOrShort)
	if !ok || rec.Kind != "sync" {
		return ""
	}
	return rec.SourceSessionID
}

func (ps *PairingStore) GetPairInfo(codeOrShort string) (*proto.PairInfoResponse, bool) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	rec, ok := ps.lookupPairLocked(codeOrShort)
	if !ok || time.Now().After(rec.ExpiresAt) {
		return nil, false
	}
	resp := &proto.PairInfoResponse{
		Kind:      rec.Kind,
		Code:      rec.Code,
		ShortCode: rec.ShortCode,
		DeviceID:  rec.DeviceID,
		Hostname:  rec.Hostname,
		ExpiresAt: rec.ExpiresAt.Unix(),
		Confirmed: rec.Confirmed,
	}
	if rec.Kind == "sync" {
		resp.DeviceCount = len(rec.DeviceIDs)
		resp.DeviceNames = ps.deviceLabelsLocked(rec.DeviceIDs, rec.DeviceNames)
	}
	return resp, true
}

func (ps *PairingStore) ConfirmPair(codeOrShort, label string, existing *SessionRecord, isOnlineFn func(string) (bool, int64, string)) (string, *proto.PairConfirmResponse, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	rec, ok := ps.lookupPairLocked(codeOrShort)
	if !ok {
		return "", nil, fmt.Errorf("配对码不存在或已失效，请重新生成")
	}
	if time.Now().After(rec.ExpiresAt) {
		return "", nil, fmt.Errorf("配对码已过期，请重新生成")
	}
	if rec.Confirmed {
		return "", nil, fmt.Errorf("该配对码已被使用，请重新生成")
	}

	now := time.Now().Unix()
	var sess *SessionRecord
	var rawToken string

	if existing != nil {
		if cur, ok := ps.sessions[existing.SessionID]; ok && cur != nil {
			sess = cur
		}
	}

	targetDeviceIDs := []string{rec.DeviceID}
	if rec.Kind == "sync" && len(rec.DeviceIDs) > 0 {
		targetDeviceIDs = rec.DeviceIDs
	}

	if sess == nil {
		sid := "sess_" + randomHex(12)
		secret := randomHex(24)
		var devNames map[string]string
		if rec.Kind == "sync" && len(rec.DeviceNames) > 0 {
			devNames = maps.Clone(rec.DeviceNames)
		}
		sess = &SessionRecord{
			SessionID:     sid,
			SecretHash:    sha256Hex(secret),
			DeviceIDs:     slices.Clone(targetDeviceIDs),
			FirstDeviceID: targetDeviceIDs[0],
			DeviceNames:   devNames,
			Label:         strings.TrimSpace(label),
			CreatedAt:     now,
			LastActiveAt:  now,
		}
		ps.sessions[sid] = sess
		rawToken = sid + "." + secret
	} else {
		for _, devID := range targetDeviceIDs {
			if devID != "" && !slices.Contains(sess.DeviceIDs, devID) {
				sess.DeviceIDs = append(sess.DeviceIDs, devID)
			}
		}
		if rec.Kind == "sync" && len(rec.DeviceNames) > 0 {
			if sess.DeviceNames == nil {
				sess.DeviceNames = make(map[string]string)
			}
			for devID, name := range rec.DeviceNames {
				if name != "" && sess.DeviceNames[devID] == "" {
					sess.DeviceNames[devID] = name
				}
			}
		}
		if label != "" && sess.Label == "" {
			sess.Label = strings.TrimSpace(label)
		}
		sess.LastActiveAt = now
		// 保持旧会话 secret 不变，但若需要下发新密钥给新调用方则仅限无 Cookie 场景
	}

	rec.Confirmed = true
	rec.SessionLabel = strings.TrimSpace(label)

	if err := ps.saveLocked(); err != nil {
		return "", nil, err
	}

	devices := ps.buildSessionDevicesLocked(sess, isOnlineFn)
	var matched proto.PairedDeviceInfo
	for _, d := range devices {
		if d.DeviceID == targetDeviceIDs[0] {
			matched = d
			break
		}
	}
	return rawToken, &proto.PairConfirmResponse{
		SessionToken: rawToken,
		SessionID:    sess.SessionID,
		Device:       matched,
		Devices:      devices,
	}, nil
}

func (ps *PairingStore) GetPairStatus(code string) (*proto.PairStatusResponse, bool) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	rec, ok := ps.lookupPairLocked(code)
	if !ok {
		return nil, false
	}
	boundCount := 0
	for _, sess := range ps.sessions {
		if sess != nil && sess.OwnsDevice(rec.DeviceID) {
			boundCount++
		}
	}
	return &proto.PairStatusResponse{
		Confirmed:    rec.Confirmed,
		Expired:      !rec.Confirmed && time.Now().After(rec.ExpiresAt),
		BoundCount:   boundCount,
		SessionLabel: rec.SessionLabel,
	}, true
}

func (ps *PairingStore) ListDeviceSessions(deviceID string) []proto.PairedSessionSummary {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	var list []proto.PairedSessionSummary
	for _, sess := range ps.sessions {
		if sess != nil && sess.OwnsDevice(deviceID) {
			list = append(list, proto.PairedSessionSummary{
				SessionID:    sess.SessionID,
				Label:        sess.Label,
				CreatedAt:    sess.CreatedAt,
				LastActiveAt: sess.LastActiveAt,
			})
		}
	}
	slices.SortFunc(list, func(a, b proto.PairedSessionSummary) int {
		if a.LastActiveAt > b.LastActiveAt {
			return -1
		}
		if a.LastActiveAt < b.LastActiveAt {
			return 1
		}
		return strings.Compare(a.SessionID, b.SessionID)
	})
	return list
}

// ListSessionPeers returns all active browser/mobile sessions that share any owned device
// (or the specified targetDeviceID) with currentSession, marking Current=true on the caller.
func (ps *PairingStore) ListSessionPeers(currentSession *SessionRecord, targetDeviceID string) []proto.PairedSessionSummary {
	if currentSession == nil {
		return nil
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	var scopeDevices []string
	if targetDeviceID != "" {
		if !currentSession.OwnsDevice(targetDeviceID) {
			return nil
		}
		scopeDevices = []string{targetDeviceID}
	} else {
		scopeDevices = currentSession.DeviceIDs
	}

	list := make([]proto.PairedSessionSummary, 0)
	for _, sess := range ps.sessions {
		if sess == nil || len(sess.DeviceIDs) == 0 {
			continue
		}
		var shared []string
		for _, d := range scopeDevices {
			if sess.OwnsDevice(d) {
				shared = append(shared, d)
			}
		}
		if len(shared) == 0 {
			continue
		}
		list = append(list, proto.PairedSessionSummary{
			SessionID:    sess.SessionID,
			Label:        sess.Label,
			CreatedAt:    sess.CreatedAt,
			LastActiveAt: sess.LastActiveAt,
			Current:      sess.SessionID == currentSession.SessionID,
			DeviceIDs:    shared,
		})
	}
	slices.SortFunc(list, func(a, b proto.PairedSessionSummary) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		if a.LastActiveAt > b.LastActiveAt {
			return -1
		}
		if a.LastActiveAt < b.LastActiveAt {
			return 1
		}
		return strings.Compare(a.SessionID, b.SessionID)
	})
	return list
}

func (ps *PairingStore) RevokeFromDevice(deviceID, targetSessionID string, revokeAll bool) (int, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	removed := 0
	for sid, sess := range ps.sessions {
		if sess == nil || !sess.OwnsDevice(deviceID) {
			continue
		}
		if !revokeAll && sid != targetSessionID {
			continue
		}
		var kept []string
		for _, d := range sess.DeviceIDs {
			if d != deviceID {
				kept = append(kept, d)
			}
		}
		if len(kept) == 0 {
			delete(ps.sessions, sid)
		} else {
			sess.DeviceIDs = kept
			delete(sess.DeviceNames, deviceID)
		}
		removed++
	}
	if removed > 0 {
		if err := ps.saveLocked(); err != nil {
			return 0, err
		}
	}
	return removed, nil
}

func (ps *PairingStore) RevokeFromSession(sessionID, targetDeviceID string, revokeAll bool) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	sess, ok := ps.sessions[sessionID]
	if !ok || sess == nil {
		return nil
	}
	if revokeAll || targetDeviceID == "" {
		delete(ps.sessions, sessionID)
		return ps.saveLocked()
	}
	var kept []string
	for _, d := range sess.DeviceIDs {
		if d != targetDeviceID {
			kept = append(kept, d)
		}
	}
	if len(kept) == 0 {
		delete(ps.sessions, sessionID)
	} else {
		sess.DeviceIDs = kept
		delete(sess.DeviceNames, targetDeviceID)
	}
	return ps.saveLocked()
}

func (ps *PairingStore) RenameSessionDevice(sessionID, deviceID, name string) (bool, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	sess := ps.sessions[sessionID]
	if !sess.OwnsDevice(deviceID) {
		return false, nil
	}
	oldName := sess.DeviceNames[deviceID]
	if oldName == name {
		return true, nil
	}
	if sess.DeviceNames == nil {
		sess.DeviceNames = make(map[string]string)
	}
	if name == "" {
		delete(sess.DeviceNames, deviceID)
	} else {
		sess.DeviceNames[deviceID] = name
	}
	if err := ps.saveLocked(); err != nil {
		if oldName == "" {
			delete(sess.DeviceNames, deviceID)
		} else {
			sess.DeviceNames[deviceID] = oldName
		}
		return false, err
	}
	return true, nil
}

func (ps *PairingStore) SessionDevices(sess *SessionRecord, isOnlineFn func(string) (bool, int64, string)) []proto.PairedDeviceInfo {
	if sess == nil {
		return nil
	}
	return ps.SessionDevicesByID(sess.SessionID, isOnlineFn)
}

func (ps *PairingStore) SessionDevicesByID(sessionID string, isOnlineFn func(string) (bool, int64, string)) []proto.PairedDeviceInfo {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return ps.buildSessionDevicesLocked(ps.sessions[sessionID], isOnlineFn)
}

func (ps *PairingStore) buildSessionDevicesLocked(sess *SessionRecord, isOnlineFn func(string) (bool, int64, string)) []proto.PairedDeviceInfo {
	if sess == nil {
		return nil
	}
	out := make([]proto.PairedDeviceInfo, 0, len(sess.DeviceIDs))
	for _, devID := range sess.DeviceIDs {
		hostname := ""
		var lastSeen int64
		if rec := ps.devices[devID]; rec != nil {
			hostname = rec.Hostname
			lastSeen = rec.LastSeenAt
		}
		online := false
		if isOnlineFn != nil {
			o, ls, hn := isOnlineFn(devID)
			online = o
			if ls > 0 {
				lastSeen = ls
			}
			if hn != "" {
				hostname = hn
			}
		}
		out = append(out, proto.PairedDeviceInfo{
			DeviceID: devID,
			Hostname: hostname,
			Name:     sess.DeviceNames[devID],
			Online:   online,
			LastSeen: lastSeen,
		})
	}
	return out
}
