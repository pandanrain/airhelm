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
	sessionCookieName = "airhelm_session"
	pairCodeTTL       = 3 * time.Minute
	sharePairCodeTTL  = 10 * time.Minute
	sessionTTL        = 30 * 24 * time.Hour
	pairFailureLimit  = 10
	pairFailureWindow = 5 * time.Minute
	pairBlockDuration = 3 * time.Minute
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

const (
	GrantRoleOwner = "owner"
	GrantRoleShare = "share"

	ApprovalCeilingReadOnly = "read-only"
	ApprovalCeilingAsk      = "ask"
	ApprovalCeilingAuto     = "auto"
)

func cloneDeviceGrant(g *proto.DeviceGrant) *proto.DeviceGrant {
	if g == nil {
		return nil
	}
	cp := *g
	if g.AllowedRepos != nil {
		cp.AllowedRepos = slices.Clone(g.AllowedRepos)
	}
	if g.AllowedEngines != nil {
		cp.AllowedEngines = slices.Clone(g.AllowedEngines)
	}
	return &cp
}

func normalizeGrantList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		clean := strings.TrimSpace(item)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// NormalizeApprovalCeiling 规范化分享会话的最高审批等级，默认只读。
func NormalizeApprovalCeiling(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ApprovalCeilingAuto:
		return ApprovalCeilingAuto
	case ApprovalCeilingAsk:
		return ApprovalCeilingAsk
	default:
		return ApprovalCeilingReadOnly
	}
}

// NormalizeShareGrant 规范化受限分享授权；只要非空就强制 role="share" 且 ceiling 默认 read-only。
func NormalizeShareGrant(g *proto.DeviceGrant) *proto.DeviceGrant {
	if g == nil {
		return nil
	}
	var expiresAt int64
	if g.ExpiresAt > 0 {
		expiresAt = g.ExpiresAt
	}
	return &proto.DeviceGrant{
		Role:            GrantRoleShare,
		AllowedRepos:    normalizeGrantList(g.AllowedRepos),
		AllowedEngines:  normalizeGrantList(g.AllowedEngines),
		ApprovalCeiling: NormalizeApprovalCeiling(g.ApprovalCeiling),
		ExpiresAt:       expiresAt,
	}
}

type SessionRecord struct {
	SessionID     string                        `json:"sessionId"`
	SecretHash    string                        `json:"secretHash"`
	DeviceIDs     []string                      `json:"deviceIds"`
	FirstDeviceID string                        `json:"firstDeviceId,omitempty"`
	DeviceNames   map[string]string             `json:"deviceNames,omitempty"`
	Grants        map[string]*proto.DeviceGrant `json:"grants,omitempty"`
	Label         string                        `json:"label,omitempty"`
	CreatedAt     int64                         `json:"createdAt"`
	LastActiveAt  int64                         `json:"lastActiveAt"`
}

func (s *SessionRecord) isGrantExpired(deviceID string, nowUnix int64) bool {
	if s == nil || len(s.Grants) == 0 {
		return false
	}
	g := s.Grants[deviceID]
	if g == nil {
		return false
	}
	return g.Role == GrantRoleShare && g.ExpiresAt > 0 && nowUnix > g.ExpiresAt
}

func (s *SessionRecord) OwnsDevice(deviceID string) bool {
	if s == nil || deviceID == "" {
		return false
	}
	if !slices.Contains(s.DeviceIDs, deviceID) {
		return false
	}
	return !s.isGrantExpired(deviceID, time.Now().Unix())
}

// DeviceGrantFor 返回会话在指定设备上的有效权限授权；未绑定的设备返回 nil，未显式配置 grant 的兼容会话视为 owner。
func (s *SessionRecord) DeviceGrantFor(deviceID string) *proto.DeviceGrant {
	if !s.OwnsDevice(deviceID) {
		return nil
	}
	if len(s.Grants) > 0 {
		if g := s.Grants[deviceID]; g != nil && strings.EqualFold(strings.TrimSpace(g.Role), GrantRoleShare) {
			return cloneDeviceGrant(NormalizeShareGrant(g))
		}
	}
	return &proto.DeviceGrant{Role: GrantRoleOwner}
}

func (s *SessionRecord) IsDeviceOwner(deviceID string) bool {
	g := s.DeviceGrantFor(deviceID)
	return g != nil && g.Role == GrantRoleOwner
}

func (s *SessionRecord) HasAnyOwnedDevice() bool {
	if s == nil {
		return false
	}
	for _, devID := range s.DeviceIDs {
		if s.IsDeviceOwner(devID) {
			return true
		}
	}
	return false
}

func (s *SessionRecord) ApprovalCeilingFor(deviceID string) string {
	g := s.DeviceGrantFor(deviceID)
	if g == nil {
		return ""
	}
	if g.Role == GrantRoleOwner {
		return "auto"
	}
	return NormalizeApprovalCeiling(g.ApprovalCeiling)
}

func (s *SessionRecord) RepoAllowed(deviceID, repoName string) bool {
	if !s.OwnsDevice(deviceID) {
		return false
	}
	g := s.DeviceGrantFor(deviceID)
	if g == nil || g.Role == GrantRoleOwner || len(g.AllowedRepos) == 0 {
		return true
	}
	clean := strings.TrimSpace(repoName)
	if clean == "" || clean == "未指定仓库" {
		return false
	}
	return slices.Contains(g.AllowedRepos, clean)
}

func (s *SessionRecord) EngineAllowed(deviceID, engine string) bool {
	if !s.OwnsDevice(deviceID) {
		return false
	}
	g := s.DeviceGrantFor(deviceID)
	if g == nil || g.Role == GrantRoleOwner || len(g.AllowedEngines) == 0 {
		return true
	}
	clean := strings.TrimSpace(engine)
	if clean == "" {
		return false
	}
	norm := proto.NormalizeEngine(clean)
	for _, allowed := range g.AllowedEngines {
		if strings.EqualFold(allowed, clean) || (norm != "" && proto.NormalizeEngine(allowed) == norm) {
			return true
		}
	}
	return false
}

// ClampApprovalForDevice 校验并按授权上限收敛会话请求的审批等级；share 会话最高不可超过 ceiling。
func (s *SessionRecord) ClampApprovalForDevice(deviceID, requestedMode string) (string, bool, string) {
	if s.IsDeviceOwner(deviceID) {
		return requestedMode, true, ""
	}
	ceiling := s.ApprovalCeilingFor(deviceID)
	if ceiling == "" {
		return "", false, "设备未绑定或授权已过期"
	}
	req := strings.ToLower(strings.TrimSpace(requestedMode))
	if req == "" {
		return ceiling, true, ""
	}
	switch req {
	case ApprovalCeilingAuto:
		if ceiling != ApprovalCeilingAuto {
			if ceiling == ApprovalCeilingReadOnly {
				return ApprovalCeilingReadOnly, false, "当前分享会话为只读权限，禁止使用 auto 自动放行模式"
			}
			return ApprovalCeilingAsk, false, "当前分享会话最高仅支持 ask 审批写入，禁止使用 auto"
		}
		return ApprovalCeilingAuto, true, ""
	case ApprovalCeilingAsk:
		if ceiling == ApprovalCeilingReadOnly {
			return ApprovalCeilingReadOnly, false, "当前分享会话为只读权限，禁止切换为写入审批模式"
		}
		return ApprovalCeilingAsk, true, ""
	case ApprovalCeilingReadOnly:
		return ApprovalCeilingReadOnly, true, ""
	default:
		return ceiling, false, "无效的执行权限模式"
	}
}

func (s *SessionRecord) ActiveDeviceIDs() []string {
	if s == nil || len(s.DeviceIDs) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.DeviceIDs))
	for _, devID := range s.DeviceIDs {
		if s.OwnsDevice(devID) {
			out = append(out, devID)
		}
	}
	return out
}

func (s *SessionRecord) Clone() *SessionRecord {
	if s == nil {
		return nil
	}
	cp := *s
	cp.DeviceIDs = slices.Clone(s.DeviceIDs)
	cp.DeviceNames = maps.Clone(s.DeviceNames)
	if len(s.Grants) > 0 {
		cp.Grants = make(map[string]*proto.DeviceGrant, len(s.Grants))
		for devID, g := range s.Grants {
			if g != nil {
				cp.Grants[devID] = cloneDeviceGrant(g)
			}
		}
	}
	return &cp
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
	ShareGrant      *proto.DeviceGrant
	ExpiresAt       time.Time
	Confirmed       bool
	SessionLabel    string
}

type enrollTokenRecord struct {
	ID        string `json:"id"`
	TokenHash string `json:"tokenHash"`
	Label     string `json:"label,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

type persistedPairingState struct {
	Devices      map[string]*DeviceRecord      `json:"devices"`
	Sessions     map[string]*SessionRecord     `json:"sessions"`
	EnrollTokens map[string]*enrollTokenRecord `json:"enrollTokens,omitempty"`
}

// PairingStore 独立管理设备身份凭据与手机端扫码绑定关系，持久化在 agent_pairing.json
type PairingStore struct {
	mu                 sync.RWMutex
	filePath           string
	devices            map[string]*DeviceRecord
	sessions           map[string]*SessionRecord
	adminDeviceIDs     map[string]bool
	adminSessionIDs    map[string]bool
	enrollTokens       map[string]*enrollTokenRecord
	enrollMode         string // ""/"open" | "invite"
	bootstrapSecret    string
	pairCodes          map[string]*pairCodeRecord
	shortIdx           map[string]string // normalized shortCode -> full code
	pairFailures       map[string]pairFailureState
	bootstrapValidator func(*http.Request) bool
	hooks              *Hooks
}

func NewPairingStore(dataDir string) *PairingStore {
	ps := &PairingStore{
		filePath:        filepath.Join(dataDir, "agent_pairing.json"),
		devices:         make(map[string]*DeviceRecord),
		sessions:        make(map[string]*SessionRecord),
		adminDeviceIDs:  make(map[string]bool),
		adminSessionIDs: make(map[string]bool),
		enrollTokens:    make(map[string]*enrollTokenRecord),
		pairCodes:       make(map[string]*pairCodeRecord),
		shortIdx:        make(map[string]string),
		pairFailures:    make(map[string]pairFailureState),
	}
	ps.ConfigureAccess("", "", nil, nil)
	ps.load()
	return ps
}

// ConfigureAccess configures enrollment mode, optional bootstrap secret, and explicit admin device/session IDs.
func (ps *PairingStore) ConfigureAccess(enrollMode, bootstrapSecret string, adminDevices, adminSessions []string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	ps.enrollMode = strings.ToLower(strings.TrimSpace(enrollMode))
	ps.bootstrapSecret = strings.TrimSpace(bootstrapSecret)

	ps.adminDeviceIDs = make(map[string]bool)
	for _, id := range adminDevices {
		if clean := strings.TrimSpace(id); clean != "" {
			ps.adminDeviceIDs[clean] = true
		}
	}

	ps.adminSessionIDs = make(map[string]bool)
	for _, id := range adminSessions {
		if clean := strings.TrimSpace(id); clean != "" {
			ps.adminSessionIDs[clean] = true
		}
	}
}

// SetHooks configures optional runtime extension hooks on the pairing store.
func (ps *PairingStore) SetHooks(h *Hooks) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.hooks = h
}

func (ps *PairingStore) SetEnrollMode(mode string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.enrollMode = strings.ToLower(strings.TrimSpace(mode))
}

func (ps *PairingStore) IsInviteOnlyLocked() bool {
	return ps.enrollMode == "invite"
}

func (ps *PairingStore) IsInviteOnly() bool {
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	return ps.IsInviteOnlyLocked()
}

// SetBootstrapValidator configures an authorization check required when an unknown device registers for the first time.
func (ps *PairingStore) SetBootstrapValidator(fn func(*http.Request) bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.bootstrapValidator = fn
}

func parseHeaderIP(raw string) string {
	clean := strings.Trim(strings.TrimSpace(raw), "[]")
	if host, _, err := net.SplitHostPort(clean); err == nil && host != "" {
		clean = host
	}
	if ip := net.ParseIP(clean); ip != nil {
		return ip.String()
	}
	return ""
}

func pairClientIP(r *http.Request) string {
	remoteHost, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil || remoteHost == "" {
		remoteHost = strings.Trim(strings.TrimSpace(r.RemoteAddr), "[]")
	}
	remoteIP := net.ParseIP(remoteHost)
	// Only trust proxy forwarding headers when the direct peer is loopback or private
	// (e.g. nginx, stgw, or local cloudflared tunnel), preventing header spoofing on direct exposure.
	if remoteIP != nil && (remoteIP.IsLoopback() || remoteIP.IsPrivate()) {
		if cfIP := parseHeaderIP(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			return cfIP
		}
		if realIP := parseHeaderIP(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			for _, part := range strings.Split(xff, ",") {
				if parsed := parseHeaderIP(part); parsed != "" {
					return parsed
				}
			}
		}
	}
	if remoteIP != nil {
		return remoteIP.String()
	}
	return remoteHost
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
	if st.EnrollTokens != nil {
		now := time.Now().Unix()
		for h, rec := range st.EnrollTokens {
			if rec != nil && (rec.ExpiresAt == 0 || rec.ExpiresAt >= now) {
				ps.enrollTokens[h] = rec
			}
		}
	}
}

func (ps *PairingStore) saveLocked() error {
	dir := filepath.Dir(ps.filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	st := persistedPairingState{
		Devices:      ps.devices,
		Sessions:     ps.sessions,
		EnrollTokens: ps.enrollTokens,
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
		if expectedBootstrap := strings.TrimSpace(ps.bootstrapSecret); expectedBootstrap != "" {
			gotBootstrap := strings.TrimSpace(r.Header.Get("X-Agent-Bootstrap-Token"))
			if subtle.ConstantTimeCompare([]byte(gotBootstrap), []byte(expectedBootstrap)) != 1 {
				return "", false
			}
		}
		var consumedToken *enrollTokenRecord
		// 若开启严格准入模式，未在管理员白名单内的新设备首次 TOFU 注册必须携带一次性准入码
		if ps.IsInviteOnlyLocked() && !ps.adminDeviceIDs[deviceID] {
			ip := pairClientIP(r)
			if st, hasFail := ps.pairFailures[ip]; hasFail && time.Now().Before(st.BlockedUntil) {
				return "", false
			}
			rawEnroll := strings.TrimSpace(r.Header.Get("X-Agent-Enroll-Token"))
			var ok bool
			consumedToken, ok = ps.consumeEnrollTokenLocked(rawEnroll, now)
			if !ok {
				ps.recordEnrollFailureLocked(ip, time.Now())
				return "", false
			}
			delete(ps.pairFailures, ip)
		}
		var tokID, tokLabel string
		if consumedToken != nil {
			tokID = consumedToken.ID
			tokLabel = consumedToken.Label
		}
		if ps.hooks != nil && ps.hooks.AuthorizeDevice != nil {
			if err := ps.hooks.AuthorizeDevice(deviceID, true, tokID, tokLabel); err != nil {
				return "", false
			}
		}
		hostname := strings.TrimSpace(fallbackHostname)
		ps.devices[deviceID] = &DeviceRecord{
			DeviceID:   deviceID,
			SecretHash: secretHash,
			Hostname:   hostname,
			CreatedAt:  now,
			LastSeenAt: now,
		}
		_ = ps.saveLocked()
		if ps.hooks != nil && ps.hooks.OnDeviceEnrolled != nil {
			ps.hooks.OnDeviceEnrolled(deviceID, hostname, tokID, tokLabel)
		}
		return deviceID, true
	}

	if ps.hooks != nil && ps.hooks.AuthorizeDevice != nil {
		if err := ps.hooks.AuthorizeDevice(deviceID, false, "", ""); err != nil {
			return "", false
		}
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
	hooks := ps.hooks
	ps.mu.RUnlock()
	if !exists || rec == nil {
		return "", false
	}
	if hooks != nil && hooks.AuthorizeDevice != nil {
		if err := hooks.AuthorizeDevice(deviceID, false, "", ""); err != nil {
			return "", false
		}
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
	changed := ps.pruneExpiredGrantsLocked(rec, now)
	if len(rec.DeviceIDs) == 0 {
		delete(ps.sessions, sid)
		_ = ps.saveLocked()
		return nil, false
	}
	rec.LastActiveAt = now
	if changed {
		_ = ps.saveLocked()
	}
	cp := rec.Clone()
	cp.DeviceNames = nil
	return cp, true
}

func (ps *PairingStore) pruneExpiredGrantsLocked(rec *SessionRecord, nowUnix int64) bool {
	if rec == nil || len(rec.Grants) == 0 {
		return false
	}
	changed := false
	kept := make([]string, 0, len(rec.DeviceIDs))
	for _, devID := range rec.DeviceIDs {
		if rec.isGrantExpired(devID, nowUnix) {
			delete(rec.Grants, devID)
			delete(rec.DeviceNames, devID)
			changed = true
			continue
		}
		kept = append(kept, devID)
	}
	if changed {
		rec.DeviceIDs = kept
		if len(rec.Grants) == 0 {
			rec.Grants = nil
		}
	}
	return changed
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
	return ps.StartPairWithGrant(deviceID, hostname, nil)
}

func (ps *PairingStore) StartPairWithGrant(deviceID, hostname string, shareGrant *proto.DeviceGrant) (*proto.PairStartResponse, error) {
	if deviceID == "" {
		return nil, fmt.Errorf("missing deviceId")
	}
	normShare := NormalizeShareGrant(shareGrant)
	ps.mu.Lock()
	defer ps.mu.Unlock()

	now := time.Now()
	ps.cleanupExpiredPairsLocked(now)

	code := randomHex(16)
	shortCode := randomShortCode()
	for _, exists := ps.shortIdx[normalizeShortCode(shortCode)]; exists; _, exists = ps.shortIdx[normalizeShortCode(shortCode)] {
		shortCode = randomShortCode()
	}
	ttl := pairCodeTTL
	if normShare != nil {
		ttl = sharePairCodeTTL
	}
	expiresAt := now.Add(ttl)
	ps.pairCodes[code] = &pairCodeRecord{
		Code:       code,
		ShortCode:  shortCode,
		DeviceID:   deviceID,
		Hostname:   hostname,
		ShareGrant: normShare,
		ExpiresAt:  expiresAt,
	}
	ps.shortIdx[normalizeShortCode(shortCode)] = code

	return &proto.PairStartResponse{
		Code:       code,
		ShortCode:  shortCode,
		ExpiresAt:  expiresAt.Unix(),
		ExpiresSec: int(ttl.Seconds()),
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
	return ps.StartSessionSyncWithOptions(sess, nil, nil)
}

// StartSessionSyncWithOptions supports full owner sync (shareGrant == nil) as well as
// restricted share sync codes (shareGrant != nil) scoped to specific owned devices.
func (ps *PairingStore) StartSessionSyncWithOptions(sess *SessionRecord, shareGrant *proto.DeviceGrant, filterDeviceIDs []string) (*pairCodeRecord, []string, error) {
	if sess == nil || sess.SessionID == "" {
		return nil, nil, fmt.Errorf("未找到有效配对会话")
	}
	normShare := NormalizeShareGrant(shareGrant)
	filterSet := make(map[string]bool, len(filterDeviceIDs))
	for _, id := range filterDeviceIDs {
		if clean := strings.TrimSpace(id); clean != "" {
			filterSet[clean] = true
		}
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	live := ps.sessions[sess.SessionID]
	if live == nil || len(live.DeviceIDs) == 0 {
		return nil, nil, fmt.Errorf("当前会话尚未绑定任何设备")
	}
	devIDs := make([]string, 0, len(live.DeviceIDs))
	for _, devID := range live.DeviceIDs {
		if !live.IsDeviceOwner(devID) {
			continue
		}
		if len(filterSet) > 0 && !filterSet[devID] {
			continue
		}
		devIDs = append(devIDs, devID)
	}
	if len(devIDs) == 0 {
		return nil, nil, fmt.Errorf("当前仅包含受限分享设备或未选中自有设备，不支持同步")
	}
	now := time.Now()
	ps.cleanupExpiredPairsLocked(now)

	code := randomHex(16)
	shortCode := randomShortCode()
	for _, exists := ps.shortIdx[normalizeShortCode(shortCode)]; exists; _, exists = ps.shortIdx[normalizeShortCode(shortCode)] {
		shortCode = randomShortCode()
	}
	expiresAt := now.Add(pairCodeTTL)
	var devNames map[string]string
	if len(live.DeviceNames) > 0 {
		devNames = make(map[string]string)
		for _, devID := range devIDs {
			if name := live.DeviceNames[devID]; name != "" {
				devNames[devID] = name
			}
		}
	}
	labels := ps.deviceLabelsLocked(devIDs, devNames)
	hostname := fmt.Sprintf("同步 %d 台已绑定设备", len(devIDs))
	if normShare != nil {
		hostname = fmt.Sprintf("分享 %d 台已绑定设备", len(devIDs))
	}
	rec := &pairCodeRecord{
		Code:            code,
		ShortCode:       shortCode,
		Kind:            "sync",
		DeviceID:        devIDs[0],
		Hostname:        hostname,
		SourceSessionID: live.SessionID,
		DeviceIDs:       devIDs,
		DeviceNames:     devNames,
		ShareGrant:      normShare,
		ExpiresAt:       expiresAt,
	}
	ps.pairCodes[code] = rec
	ps.shortIdx[normalizeShortCode(shortCode)] = code
	cp := *rec
	cp.DeviceIDs = slices.Clone(rec.DeviceIDs)
	cp.DeviceNames = maps.Clone(rec.DeviceNames)
	cp.ShareGrant = cloneDeviceGrant(rec.ShareGrant)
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
	return sess.Clone()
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

func (ps *PairingStore) IsActiveFullPairCode(code string) bool {
	clean := strings.TrimSpace(code)
	if len(clean) < 32 {
		return false
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	rec, ok := ps.pairCodes[clean]
	return ok && rec != nil && !time.Now().After(rec.ExpiresAt)
}

func (ps *PairingStore) GetPairInfo(codeOrShort string) (*proto.PairInfoResponse, bool) {
	ps.mu.RLock()
	defer ps.mu.RUnlock()

	rec, ok := ps.lookupPairLocked(codeOrShort)
	if !ok || time.Now().After(rec.ExpiresAt) {
		return nil, false
	}
	resp := &proto.PairInfoResponse{
		Kind:       rec.Kind,
		Code:       rec.Code,
		ShortCode:  rec.ShortCode,
		DeviceID:   rec.DeviceID,
		Hostname:   rec.Hostname,
		ShareGrant: cloneDeviceGrant(rec.ShareGrant),
		ExpiresAt:  rec.ExpiresAt.Unix(),
		Confirmed:  rec.Confirmed,
	}
	if rec.Kind == "sync" {
		resp.DeviceCount = len(rec.DeviceIDs)
		resp.DeviceNames = ps.deviceLabelsLocked(rec.DeviceIDs, rec.DeviceNames)
	}
	return resp, true
}

func (ps *PairingStore) ConfirmPair(codeOrShort, label string, existing *SessionRecord, isOnlineFn func(string) (bool, int64, string)) (string, *proto.PairConfirmResponse, error) {
	var rawToken string
	var confirmResp *proto.PairConfirmResponse
	var primaryDeviceID string

	err := func() error {
		ps.mu.Lock()
		defer ps.mu.Unlock()

		rec, ok := ps.lookupPairLocked(codeOrShort)
		if !ok {
			return fmt.Errorf("配对码不存在或已失效，请重新生成")
		}
		if time.Now().After(rec.ExpiresAt) {
			return fmt.Errorf("配对码已过期，请重新生成")
		}
		if rec.Confirmed {
			return fmt.Errorf("该配对码已被使用，请重新生成")
		}

		now := time.Now().Unix()
		var sess *SessionRecord

		if existing != nil {
			if cur, ok := ps.sessions[existing.SessionID]; ok && cur != nil {
				sess = cur
			}
		}

		targetDeviceIDs := []string{rec.DeviceID}
		if rec.Kind == "sync" && len(rec.DeviceIDs) > 0 {
			targetDeviceIDs = rec.DeviceIDs
		}

		if ps.hooks != nil {
			for _, devID := range targetDeviceIDs {
				if devID == "" {
					continue
				}
				if ps.hooks.AuthorizeDevice != nil {
					if err := ps.hooks.AuthorizeDevice(devID, false, "", ""); err != nil {
						return err
					}
				}
				if ps.hooks.AllowSessionPair != nil {
					isShare := rec.ShareGrant != nil
					alreadyCovered := (isShare && sess != nil && sess.OwnsDevice(devID)) || (!isShare && sess != nil && sess.IsDeviceOwner(devID))
					if !alreadyCovered {
						ownerCount, shareCount := ps.countDeviceSessionsLocked(devID, now)
						if err := ps.hooks.AllowSessionPair(devID, isShare, ownerCount, shareCount); err != nil {
							return err
						}
					}
				}
			}
		}

		if sess == nil {
			sid := "sess_" + randomHex(12)
			secret := randomHex(24)
			var devNames map[string]string
			if rec.Kind == "sync" && len(rec.DeviceNames) > 0 {
				devNames = maps.Clone(rec.DeviceNames)
			}
			var grants map[string]*proto.DeviceGrant
			if rec.ShareGrant != nil {
				grants = make(map[string]*proto.DeviceGrant, len(targetDeviceIDs))
				for _, devID := range targetDeviceIDs {
					if devID != "" {
						grants[devID] = cloneDeviceGrant(rec.ShareGrant)
					}
				}
			}
			sess = &SessionRecord{
				SessionID:     sid,
				SecretHash:    sha256Hex(secret),
				DeviceIDs:     slices.Clone(targetDeviceIDs),
				FirstDeviceID: targetDeviceIDs[0],
				DeviceNames:   devNames,
				Grants:        grants,
				Label:         strings.TrimSpace(label),
				CreatedAt:     now,
				LastActiveAt:  now,
			}
			ps.sessions[sid] = sess
			rawToken = sid + "." + secret
		} else {
			wasOwner := make(map[string]bool, len(targetDeviceIDs))
			for _, devID := range targetDeviceIDs {
				if devID != "" {
					wasOwner[devID] = sess.IsDeviceOwner(devID)
					if !slices.Contains(sess.DeviceIDs, devID) {
						sess.DeviceIDs = append(sess.DeviceIDs, devID)
					}
				}
			}
			if rec.ShareGrant != nil {
				// 若已有该设备的 owner 权限，不被 share 码降级覆盖；否则写入/更新受限授权。
				for _, devID := range targetDeviceIDs {
					if devID == "" || wasOwner[devID] {
						continue
					}
					if sess.Grants == nil {
						sess.Grants = make(map[string]*proto.DeviceGrant)
					}
					sess.Grants[devID] = cloneDeviceGrant(rec.ShareGrant)
				}
			} else if len(sess.Grants) > 0 {
				// 普通 owner 配对或 sync 会话绑定，视为拥有该设备全量权限。
				for _, devID := range targetDeviceIDs {
					delete(sess.Grants, devID)
				}
				if len(sess.Grants) == 0 {
					sess.Grants = nil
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
			return err
		}

		primaryDeviceID = targetDeviceIDs[0]
		confirmResp = &proto.PairConfirmResponse{
			SessionToken: rawToken,
			SessionID:    sess.SessionID,
			Devices:      ps.snapshotSessionDevicesLocked(sess),
		}
		return nil
	}()
	if err != nil {
		return "", nil, err
	}

	// Enrich online status after releasing ps.mu to avoid lock-order inversion with Broker.
	confirmResp.Devices = enrichPairedDevicesOnlineStatus(confirmResp.Devices, isOnlineFn)
	for _, d := range confirmResp.Devices {
		if d.DeviceID == primaryDeviceID {
			confirmResp.Device = d
			break
		}
	}
	return rawToken, confirmResp, nil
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
			var grants map[string]*proto.DeviceGrant
			if g := sess.DeviceGrantFor(deviceID); g != nil {
				grants = map[string]*proto.DeviceGrant{deviceID: g}
			}
			list = append(list, proto.PairedSessionSummary{
				SessionID:    sess.SessionID,
				Label:        sess.Label,
				CreatedAt:    sess.CreatedAt,
				LastActiveAt: sess.LastActiveAt,
				Grants:       grants,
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

// OwnerPeerSessionIDs returns sess.SessionID plus any other active sessions that
// share at least one owner-granted device with sess (excluding restricted share grants).
// This allows a user's desktop browser and mobile browser paired to the same owned
// machine to seamlessly share room memberships and room-agent management.
func (ps *PairingStore) OwnerPeerSessionIDs(sess *SessionRecord) []string {
	if sess == nil || sess.SessionID == "" {
		return nil
	}
	seen := map[string]bool{sess.SessionID: true}
	out := []string{sess.SessionID}
	if ps == nil {
		return out
	}

	nowUnix := time.Now().Unix()
	ownedDevices := make(map[string]bool)
	for _, devID := range sess.DeviceIDs {
		if devID != "" && sess.IsDeviceOwner(devID) {
			ownedDevices[devID] = true
		}
	}
	if len(ownedDevices) == 0 {
		return out
	}

	ps.mu.RLock()
	defer ps.mu.RUnlock()
	for sid, peer := range ps.sessions {
		if peer == nil || sid == "" || seen[sid] {
			continue
		}
		if peer.LastActiveAt > 0 && nowUnix-peer.LastActiveAt > int64(sessionTTL.Seconds()) {
			continue
		}
		for _, devID := range peer.DeviceIDs {
			if ownedDevices[devID] && peer.IsDeviceOwner(devID) && !peer.isGrantExpired(devID, nowUnix) {
				seen[sid] = true
				out = append(out, sid)
				break
			}
		}
	}
	return out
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
		scopeDevices = currentSession.ActiveDeviceIDs()
	}

	list := make([]proto.PairedSessionSummary, 0)
	for _, sess := range ps.sessions {
		if sess == nil || len(sess.DeviceIDs) == 0 {
			continue
		}
		var shared []string
		var grants map[string]*proto.DeviceGrant
		for _, d := range scopeDevices {
			if !sess.OwnsDevice(d) {
				continue
			}
			// 受限 share 会话仅可见自己在该设备上的授权信息，不可枚举 owner 或其他用户的会话。
			if !currentSession.IsDeviceOwner(d) && sess.SessionID != currentSession.SessionID {
				continue
			}
			shared = append(shared, d)
			if g := sess.DeviceGrantFor(d); g != nil {
				if grants == nil {
					grants = make(map[string]*proto.DeviceGrant)
				}
				grants[d] = g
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
			Grants:       grants,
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

func (ps *PairingStore) detachDeviceFromSessionsLocked(deviceID, targetSessionID string, revokeAll bool) (int, []string) {
	removed := 0
	var deletedSessions []string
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
			deletedSessions = append(deletedSessions, sid)
		} else {
			sess.DeviceIDs = kept
			delete(sess.DeviceNames, deviceID)
			delete(sess.Grants, deviceID)
		}
		removed++
	}
	return removed, deletedSessions
}

func (ps *PairingStore) RevokeFromDevice(deviceID, targetSessionID string, revokeAll bool) (int, []string, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	removed, deletedSessions := ps.detachDeviceFromSessionsLocked(deviceID, targetSessionID, revokeAll)
	if removed > 0 {
		if err := ps.saveLocked(); err != nil {
			return 0, nil, err
		}
	}
	return removed, deletedSessions, nil
}

func (ps *PairingStore) RevokeFromSession(sessionID, targetDeviceID string, revokeAll bool) (string, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	sess, ok := ps.sessions[sessionID]
	if !ok || sess == nil {
		return "", nil
	}
	deletedSession := ""
	if revokeAll || targetDeviceID == "" {
		delete(ps.sessions, sessionID)
		deletedSession = sessionID
		return deletedSession, ps.saveLocked()
	}
	var kept []string
	for _, d := range sess.DeviceIDs {
		if d != targetDeviceID {
			kept = append(kept, d)
		}
	}
	if len(kept) == 0 {
		delete(ps.sessions, sessionID)
		deletedSession = sessionID
	} else {
		sess.DeviceIDs = kept
		delete(sess.DeviceNames, targetDeviceID)
		delete(sess.Grants, targetDeviceID)
	}
	return deletedSession, ps.saveLocked()
}

// UpdateDeviceGrant 由设备拥有者或设备凭据调整目标 share 会话在该设备上的授权范围。
func (ps *PairingStore) UpdateDeviceGrant(targetSessionID, deviceID string, patch *proto.UpdatePairGrantRequest) (*proto.DeviceGrant, error) {
	if targetSessionID == "" || deviceID == "" || patch == nil {
		return nil, fmt.Errorf("missing sessionId or deviceId")
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	sess := ps.sessions[targetSessionID]
	if sess == nil || !sess.OwnsDevice(deviceID) {
		return nil, fmt.Errorf("目标会话未绑定该设备")
	}
	if sess.IsDeviceOwner(deviceID) {
		return nil, fmt.Errorf("拥有者会话无需且不可修改分享权限")
	}
	cur := sess.DeviceGrantFor(deviceID)
	next := cloneDeviceGrant(cur)
	if next == nil {
		next = &proto.DeviceGrant{Role: GrantRoleShare}
	}
	next.AllowedRepos = normalizeGrantList(patch.AllowedRepos)
	next.AllowedEngines = normalizeGrantList(patch.AllowedEngines)
	if patch.ApprovalCeiling != "" {
		next.ApprovalCeiling = NormalizeApprovalCeiling(patch.ApprovalCeiling)
	} else {
		next.ApprovalCeiling = NormalizeApprovalCeiling(next.ApprovalCeiling)
	}
	if patch.ExpiresAt != nil {
		if *patch.ExpiresAt > 0 {
			next.ExpiresAt = *patch.ExpiresAt
		} else {
			next.ExpiresAt = 0
		}
	}
	next = NormalizeShareGrant(next)
	if sess.Grants == nil {
		sess.Grants = make(map[string]*proto.DeviceGrant)
	}
	prev := sess.Grants[deviceID]
	sess.Grants[deviceID] = next
	if err := ps.saveLocked(); err != nil {
		if prev == nil {
			delete(sess.Grants, deviceID)
		} else {
			sess.Grants[deviceID] = prev
		}
		return nil, err
	}
	return cloneDeviceGrant(next), nil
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
	devices := ps.snapshotSessionDevicesLocked(ps.sessions[sessionID])
	ps.mu.RUnlock()
	return enrichPairedDevicesOnlineStatus(devices, isOnlineFn)
}

func (ps *PairingStore) snapshotSessionDevicesLocked(sess *SessionRecord) []proto.PairedDeviceInfo {
	if sess == nil {
		return nil
	}
	out := make([]proto.PairedDeviceInfo, 0, len(sess.DeviceIDs))
	for _, devID := range sess.DeviceIDs {
		if !sess.OwnsDevice(devID) {
			continue
		}
		hostname := ""
		var lastSeen int64
		if rec := ps.devices[devID]; rec != nil {
			hostname = rec.Hostname
			lastSeen = rec.LastSeenAt
		}
		out = append(out, proto.PairedDeviceInfo{
			DeviceID: devID,
			Hostname: hostname,
			Name:     sess.DeviceNames[devID],
			LastSeen: lastSeen,
			Grant:    sess.DeviceGrantFor(devID),
		})
	}
	return out
}

func enrichPairedDevicesOnlineStatus(out []proto.PairedDeviceInfo, isOnlineFn func(string) (bool, int64, string)) []proto.PairedDeviceInfo {
	if isOnlineFn == nil || len(out) == 0 {
		return out
	}
	for i := range out {
		o, ls, hn := isOnlineFn(out[i].DeviceID)
		out[i].Online = o
		if ls > 0 {
			out[i].LastSeen = ls
		}
		if hn != "" {
			out[i].Hostname = hn
		}
	}
	return out
}

func (ps *PairingStore) recordEnrollFailureLocked(ip string, now time.Time) {
	if ip == "" {
		return
	}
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

func (ps *PairingStore) cleanupExpiredEnrollTokensLocked(nowUnix int64) bool {
	removed := false
	for h, rec := range ps.enrollTokens {
		if rec == nil || (rec.ExpiresAt > 0 && nowUnix > rec.ExpiresAt) {
			delete(ps.enrollTokens, h)
			removed = true
		}
	}
	return removed
}

func (ps *PairingStore) countDeviceSessionsLocked(deviceID string, nowUnix int64) (ownerCount, shareCount int) {
	for _, sess := range ps.sessions {
		if sess == nil || !slices.Contains(sess.DeviceIDs, deviceID) || sess.isGrantExpired(deviceID, nowUnix) {
			continue
		}
		if sess.IsDeviceOwner(deviceID) {
			ownerCount++
		} else {
			shareCount++
		}
	}
	return ownerCount, shareCount
}

func (ps *PairingStore) reloadEnrollTokensFromDiskLocked(nowUnix int64) {
	if ps.filePath == "" {
		return
	}
	raw, err := os.ReadFile(ps.filePath)
	if err != nil {
		return
	}
	var st persistedPairingState
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	next := make(map[string]*enrollTokenRecord, len(st.EnrollTokens))
	for h, rec := range st.EnrollTokens {
		if rec != nil && (rec.ExpiresAt == 0 || rec.ExpiresAt >= nowUnix) {
			next[h] = rec
		}
	}
	ps.enrollTokens = next
}

func (ps *PairingStore) consumeEnrollTokenLocked(rawToken string, nowUnix int64) (*enrollTokenRecord, bool) {
	clean := strings.TrimSpace(rawToken)
	if len(clean) < 16 {
		return nil, false
	}
	ps.reloadEnrollTokensFromDiskLocked(nowUnix)
	ps.cleanupExpiredEnrollTokensLocked(nowUnix)
	h := sha256Hex(clean)
	rec, ok := ps.enrollTokens[h]
	if !ok || rec == nil {
		return nil, false
	}
	if rec.ExpiresAt > 0 && nowUnix > rec.ExpiresAt {
		delete(ps.enrollTokens, h)
		return nil, false
	}
	// 原子单次消费：立即吊销
	delete(ps.enrollTokens, h)
	cp := *rec
	return &cp, true
}

func (ps *PairingStore) IsAdminSession(sessionID string) bool {
	if ps == nil || sessionID == "" {
		return false
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	if ps.adminSessionIDs[sessionID] {
		return true
	}
	sess := ps.sessions[sessionID]
	if sess == nil {
		return false
	}
	for _, devID := range sess.DeviceIDs {
		if ps.adminDeviceIDs[devID] && sess.IsDeviceOwner(devID) {
			return true
		}
	}
	return false
}

func (ps *PairingStore) CreateEnrollToken(label string, ttl time.Duration) (string, proto.EnrollTokenInfo, error) {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if ttl > 24*time.Hour {
		ttl = 24 * time.Hour
	}
	raw := "enr_" + randomHex(24)
	now := time.Now()
	nowUnix := now.Unix()
	expUnix := now.Add(ttl).Unix()
	rec := &enrollTokenRecord{
		ID:        "tok_" + randomHex(6),
		TokenHash: sha256Hex(raw),
		Label:     strings.TrimSpace(label),
		CreatedAt: nowUnix,
		ExpiresAt: expUnix,
	}

	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.cleanupExpiredEnrollTokensLocked(nowUnix)
	if ps.enrollTokens == nil {
		ps.enrollTokens = make(map[string]*enrollTokenRecord)
	}
	ps.enrollTokens[rec.TokenHash] = rec
	if err := ps.saveLocked(); err != nil {
		delete(ps.enrollTokens, rec.TokenHash)
		return "", proto.EnrollTokenInfo{}, err
	}
	return raw, proto.EnrollTokenInfo{
		ID:        rec.ID,
		Label:     rec.Label,
		CreatedAt: rec.CreatedAt,
		ExpiresAt: rec.ExpiresAt,
	}, nil
}

func (ps *PairingStore) ListEnrollTokens() []proto.EnrollTokenInfo {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	nowUnix := time.Now().Unix()
	ps.reloadEnrollTokensFromDiskLocked(nowUnix)
	if ps.cleanupExpiredEnrollTokensLocked(nowUnix) {
		_ = ps.saveLocked()
	}
	out := make([]proto.EnrollTokenInfo, 0, len(ps.enrollTokens))
	for _, rec := range ps.enrollTokens {
		if rec == nil {
			continue
		}
		out = append(out, proto.EnrollTokenInfo{
			ID:        rec.ID,
			Label:     rec.Label,
			CreatedAt: rec.CreatedAt,
			ExpiresAt: rec.ExpiresAt,
		})
	}
	slices.SortFunc(out, func(a, b proto.EnrollTokenInfo) int {
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func (ps *PairingStore) DeleteEnrollToken(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	for h, rec := range ps.enrollTokens {
		if rec != nil && rec.ID == id {
			delete(ps.enrollTokens, h)
			if err := ps.saveLocked(); err != nil {
				ps.enrollTokens[h] = rec
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

func (ps *PairingStore) AdminCounts() (devices int, sessions int, pendingTokens int) {
	if ps == nil {
		return 0, 0, 0
	}
	ps.mu.RLock()
	defer ps.mu.RUnlock()
	nowUnix := time.Now().Unix()
	for _, rec := range ps.enrollTokens {
		if rec != nil && (rec.ExpiresAt == 0 || rec.ExpiresAt >= nowUnix) {
			pendingTokens++
		}
	}
	return len(ps.devices), len(ps.sessions), pendingTokens
}

func (ps *PairingStore) AdminListDevices(adminSess *SessionRecord, isOnlineFn func(string) (bool, int64, string)) []proto.AdminDeviceInfo {
	out := func() []proto.AdminDeviceInfo {
		ps.mu.RLock()
		defer ps.mu.RUnlock()

		nowUnix := time.Now().Unix()
		ownerCount := make(map[string]int, len(ps.devices))
		shareCount := make(map[string]int, len(ps.devices))
		for _, sess := range ps.sessions {
			if sess == nil {
				continue
			}
			for _, devID := range sess.DeviceIDs {
				if sess.isGrantExpired(devID, nowUnix) {
					continue
				}
				if sess.IsDeviceOwner(devID) {
					ownerCount[devID]++
				} else {
					shareCount[devID]++
				}
			}
		}

		items := make([]proto.AdminDeviceInfo, 0, len(ps.devices))
		for devID, rec := range ps.devices {
			if rec == nil {
				continue
			}
			items = append(items, proto.AdminDeviceInfo{
				DeviceID:     devID,
				Hostname:     rec.Hostname,
				LastSeen:     rec.LastSeenAt,
				CreatedAt:    rec.CreatedAt,
				SessionCount: ownerCount[devID] + shareCount[devID],
				IsSelf:       adminSess != nil && adminSess.OwnsDevice(devID),
			})
		}
		return items
	}()

	if isOnlineFn != nil {
		for i := range out {
			o, ls, hn := isOnlineFn(out[i].DeviceID)
			out[i].Online = o
			if ls > 0 {
				out[i].LastSeen = ls
			}
			if hn != "" {
				out[i].Hostname = hn
			}
		}
	}
	slices.SortFunc(out, func(a, b proto.AdminDeviceInfo) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(a.DeviceID, b.DeviceID)
	})
	return out
}

// ListDeviceSummaries 返回所有已注册设备的状态与 owner/share 会话统计快照
func (ps *PairingStore) ListDeviceSummaries(isOnlineFn func(string) (bool, int64, string)) []DeviceSummary {
	out := func() []DeviceSummary {
		ps.mu.RLock()
		defer ps.mu.RUnlock()

		nowUnix := time.Now().Unix()
		ownerCount := make(map[string]int, len(ps.devices))
		shareCount := make(map[string]int, len(ps.devices))
		for _, sess := range ps.sessions {
			if sess == nil {
				continue
			}
			for _, devID := range sess.DeviceIDs {
				if sess.isGrantExpired(devID, nowUnix) {
					continue
				}
				if sess.IsDeviceOwner(devID) {
					ownerCount[devID]++
				} else {
					shareCount[devID]++
				}
			}
		}

		items := make([]DeviceSummary, 0, len(ps.devices))
		for devID, rec := range ps.devices {
			if rec == nil {
				continue
			}
			oc := ownerCount[devID]
			sc := shareCount[devID]
			items = append(items, DeviceSummary{
				DeviceID:          devID,
				Hostname:          rec.Hostname,
				LastSeen:          rec.LastSeenAt,
				CreatedAt:         rec.CreatedAt,
				SessionCount:      oc + sc,
				OwnerSessionCount: oc,
				ShareSessionCount: sc,
			})
		}
		return items
	}()

	if isOnlineFn != nil {
		for i := range out {
			o, ls, hn := isOnlineFn(out[i].DeviceID)
			out[i].Online = o
			if ls > 0 {
				out[i].LastSeen = ls
			}
			if hn != "" {
				out[i].Hostname = hn
			}
		}
	}
	slices.SortFunc(out, func(a, b DeviceSummary) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(a.DeviceID, b.DeviceID)
	})
	return out
}

func (ps *PairingStore) AdminRevokeDevice(deviceID string) (bool, []string, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return false, nil, nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if _, exists := ps.devices[deviceID]; !exists {
		return false, nil, nil
	}
	delete(ps.devices, deviceID)
	_, deletedSessions := ps.detachDeviceFromSessionsLocked(deviceID, "", true)
	if err := ps.saveLocked(); err != nil {
		return false, nil, err
	}
	return true, deletedSessions, nil
}
