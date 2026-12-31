package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/pandanrain/airhelm/proto"
)

var (
	errRoomNotFound        = errors.New("room not found")
	errRoomAgentNotFound   = errors.New("room agent not found")
	errMentionNameConflict = errors.New("mention name already taken in this room")
)

func (s *brokerSQLiteStore) createRoom(room proto.Room, owner proto.RoomMember) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		INSERT INTO rooms (id, name, invite_code, created_by_session_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, room.ID, room.Name, room.InviteCode, room.CreatedBySessionID, room.CreatedAt.UnixNano(), room.UpdatedAt.UnixNano()); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO room_members (room_id, session_id, display_name, role, joined_at)
		VALUES (?, ?, ?, ?, ?)
	`, owner.RoomID, owner.SessionID, owner.DisplayName, owner.Role, owner.JoinedAt.UnixNano()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *brokerSQLiteStore) getRoomByID(roomID string) (*proto.Room, error) {
	if s == nil || s.db == nil {
		return nil, errRoomNotFound
	}
	var (
		r                    proto.Room
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, name, invite_code, created_by_session_id, created_at, updated_at
		FROM rooms WHERE id = ?
	`, roomID).Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = time.Unix(0, createdNs)
	r.UpdatedAt = time.Unix(0, updatedNs)
	return &r, nil
}

func (s *brokerSQLiteStore) getRoomByInviteCode(code string) (*proto.Room, error) {
	if s == nil || s.db == nil {
		return nil, errRoomNotFound
	}
	var (
		r                    proto.Room
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, name, invite_code, created_by_session_id, created_at, updated_at
		FROM rooms WHERE UPPER(invite_code) = UPPER(?)
	`, strings.TrimSpace(code)).Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	r.CreatedAt = time.Unix(0, createdNs)
	r.UpdatedAt = time.Unix(0, updatedNs)
	return &r, nil
}

func (s *brokerSQLiteStore) listRoomsForSession(sessionID string) ([]proto.Room, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	return s.listRoomsForSessions([]string{sessionID})
}

func (s *brokerSQLiteStore) listRoomsForSessions(sessionIDs []string) ([]proto.Room, error) {
	if s == nil || s.db == nil || len(sessionIDs) == 0 {
		return nil, nil
	}
	placeholders := make([]string, 0, len(sessionIDs))
	args := make([]any, 0, len(sessionIDs))
	for _, sid := range sessionIDs {
		if clean := strings.TrimSpace(sid); clean != "" {
			placeholders = append(placeholders, "?")
			args = append(args, clean)
		}
	}
	if len(args) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT DISTINCT r.id, r.name, r.invite_code, r.created_by_session_id, r.created_at, r.updated_at
		FROM rooms r
		INNER JOIN room_members m ON m.room_id = r.id
		WHERE m.session_id IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY r.updated_at DESC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.Room
	for rows.Next() {
		var (
			r                    proto.Room
			createdNs, updatedNs int64
		)
		if err := rows.Scan(&r.ID, &r.Name, &r.InviteCode, &r.CreatedBySessionID, &createdNs, &updatedNs); err != nil {
			return nil, err
		}
		r.CreatedAt = time.Unix(0, createdNs)
		r.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) upsertRoomMember(m proto.RoomMember) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	_, err := s.db.Exec(`
		INSERT INTO room_members (room_id, session_id, display_name, role, joined_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(room_id, session_id) DO UPDATE SET
			display_name = excluded.display_name
	`, m.RoomID, m.SessionID, m.DisplayName, m.Role, m.JoinedAt.UnixNano())
	return err
}

func (s *brokerSQLiteStore) getRoomMember(roomID, sessionID string) (*proto.RoomMember, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var (
		m        proto.RoomMember
		joinedNs int64
	)
	err := s.db.QueryRow(`
		SELECT room_id, session_id, display_name, role, joined_at
		FROM room_members WHERE room_id = ? AND session_id = ?
	`, roomID, sessionID).Scan(&m.RoomID, &m.SessionID, &m.DisplayName, &m.Role, &joinedNs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m.JoinedAt = time.Unix(0, joinedNs)
	return &m, nil
}

func (s *brokerSQLiteStore) listRoomMembers(roomID string) ([]proto.RoomMember, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT room_id, session_id, display_name, role, joined_at
		FROM room_members WHERE room_id = ?
		ORDER BY joined_at ASC
	`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomMember
	for rows.Next() {
		var (
			m        proto.RoomMember
			joinedNs int64
		)
		if err := rows.Scan(&m.RoomID, &m.SessionID, &m.DisplayName, &m.Role, &joinedNs); err != nil {
			return nil, err
		}
		m.JoinedAt = time.Unix(0, joinedNs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func marshalRoomRepoNames(repoName string, repoNames []string) (string, string) {
	primary, all := normalizeRoomRepos(repoName, repoNames)
	if len(all) == 0 {
		return "", "[]"
	}
	b, err := json.Marshal(all)
	if err != nil {
		return primary, "[]"
	}
	return primary, string(b)
}

func unmarshalRoomRepoNames(repoName, rawJSON string) (string, []string) {
	var parsed []string
	if strings.TrimSpace(rawJSON) != "" && strings.TrimSpace(rawJSON) != "[]" {
		_ = json.Unmarshal([]byte(rawJSON), &parsed)
	}
	return normalizeRoomRepos(repoName, parsed)
}

func (s *brokerSQLiteStore) createRoomAgent(a proto.RoomAgent) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	primaryRepo, repoNamesJSON := marshalRoomRepoNames(a.RepoName, a.RepoNames)
	_, err := s.db.Exec(`
		INSERT INTO room_agents (
			id, room_id, owner_session_id, owner_name, device_id, device_name,
			mention_name, engine, model, effort, repo_name, repo_names_json, approval_mode, max_replies, reply_count,
			last_seen_message_id, local_task_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, a.ID, a.RoomID, a.OwnerSessionID, a.OwnerName, a.DeviceID, a.DeviceName,
		a.MentionName, a.Engine, a.Model, a.Effort, primaryRepo, repoNamesJSON, a.ApprovalMode, a.MaxReplies, a.ReplyCount,
		a.LastSeenMessageID, a.LocalTaskID, a.CreatedAt.UnixNano(), a.UpdatedAt.UnixNano())
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
		return errMentionNameConflict
	}
	return err
}

func (s *brokerSQLiteStore) updateRoomAgent(a proto.RoomAgent) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	primaryRepo, repoNamesJSON := marshalRoomRepoNames(a.RepoName, a.RepoNames)
	res, err := s.db.Exec(`
		UPDATE room_agents SET
			mention_name = ?, engine = ?, model = ?, effort = ?, repo_name = ?, repo_names_json = ?, approval_mode = ?,
			max_replies = ?, reply_count = ?, device_name = ?, owner_name = ?, updated_at = ?
		WHERE id = ? AND room_id = ?
	`, a.MentionName, a.Engine, a.Model, a.Effort, primaryRepo, repoNamesJSON, a.ApprovalMode,
		a.MaxReplies, a.ReplyCount, a.DeviceName, a.OwnerName, a.UpdatedAt.UnixNano(), a.ID, a.RoomID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return errMentionNameConflict
		}
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errRoomAgentNotFound
	}
	return nil
}

func (s *brokerSQLiteStore) deleteRoomAgent(roomID, agentID string) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	res, err := s.db.Exec(`DELETE FROM room_agents WHERE id = ? AND room_id = ?`, agentID, roomID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errRoomAgentNotFound
	}
	return nil
}

func (s *brokerSQLiteStore) getRoomAgent(roomID, agentID string) (*proto.RoomAgent, error) {
	if s == nil || s.db == nil {
		return nil, errRoomAgentNotFound
	}
	var (
		a                    proto.RoomAgent
		repoNamesRaw         string
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, room_id, owner_session_id, owner_name, device_id, device_name,
		       mention_name, engine, model, effort, repo_name, repo_names_json, approval_mode, max_replies, reply_count,
		       last_seen_message_id, local_task_id, created_at, updated_at
		FROM room_agents WHERE id = ? AND room_id = ?
	`, agentID, roomID).Scan(
		&a.ID, &a.RoomID, &a.OwnerSessionID, &a.OwnerName, &a.DeviceID, &a.DeviceName,
		&a.MentionName, &a.Engine, &a.Model, &a.Effort, &a.RepoName, &repoNamesRaw, &a.ApprovalMode, &a.MaxReplies, &a.ReplyCount,
		&a.LastSeenMessageID, &a.LocalTaskID, &createdNs, &updatedNs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errRoomAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	a.RepoName, a.RepoNames = unmarshalRoomRepoNames(a.RepoName, repoNamesRaw)
	a.CreatedAt = time.Unix(0, createdNs)
	a.UpdatedAt = time.Unix(0, updatedNs)
	return &a, nil
}

func (s *brokerSQLiteStore) listRoomAgents(roomID string) ([]proto.RoomAgent, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT id, room_id, owner_session_id, owner_name, device_id, device_name,
		       mention_name, engine, model, effort, repo_name, repo_names_json, approval_mode, max_replies, reply_count,
		       last_seen_message_id, local_task_id, created_at, updated_at
		FROM room_agents WHERE room_id = ?
		ORDER BY created_at ASC
	`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomAgent
	for rows.Next() {
		var (
			a                    proto.RoomAgent
			repoNamesRaw         string
			createdNs, updatedNs int64
		)
		if err := rows.Scan(
			&a.ID, &a.RoomID, &a.OwnerSessionID, &a.OwnerName, &a.DeviceID, &a.DeviceName,
			&a.MentionName, &a.Engine, &a.Model, &a.Effort, &a.RepoName, &repoNamesRaw, &a.ApprovalMode, &a.MaxReplies, &a.ReplyCount,
			&a.LastSeenMessageID, &a.LocalTaskID, &createdNs, &updatedNs,
		); err != nil {
			return nil, err
		}
		a.RepoName, a.RepoNames = unmarshalRoomRepoNames(a.RepoName, repoNamesRaw)
		a.CreatedAt = time.Unix(0, createdNs)
		a.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) updateRoomAgentDispatchState(roomID, agentID, lastSeenMsgID, localTaskID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	nowNs := time.Now().UnixNano()
	if lastSeenMsgID != "" && localTaskID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET last_seen_message_id = ?, local_task_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, lastSeenMsgID, localTaskID, nowNs, agentID, roomID)
		return err
	}
	if lastSeenMsgID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET last_seen_message_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, lastSeenMsgID, nowNs, agentID, roomID)
		return err
	}
	if localTaskID != "" {
		_, err := s.db.Exec(`
			UPDATE room_agents SET local_task_id = ?, updated_at = ?
			WHERE id = ? AND room_id = ?
		`, localTaskID, nowNs, agentID, roomID)
		return err
	}
	return nil
}

func (s *brokerSQLiteStore) tryReserveRoomAgentReply(roomID, agentID, lastSeenMsgID string) (bool, int, int, error) {
	if s == nil || s.db == nil {
		return true, 0, 0, nil
	}
	nowNs := time.Now().UnixNano()
	res, err := s.db.Exec(`
		UPDATE room_agents
		SET reply_count = reply_count + 1,
		    last_seen_message_id = CASE WHEN ? != '' THEN ? ELSE last_seen_message_id END,
		    updated_at = ?
		WHERE id = ? AND room_id = ? AND (max_replies <= 0 OR reply_count < max_replies)
	`, lastSeenMsgID, lastSeenMsgID, nowNs, agentID, roomID)
	if err != nil {
		return false, 0, 0, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, 0, 0, nil
	}
	var curCount, maxLim int
	if qErr := s.db.QueryRow(`SELECT reply_count, max_replies FROM room_agents WHERE id = ? AND room_id = ?`, agentID, roomID).Scan(&curCount, &maxLim); qErr != nil {
		return false, 0, 0, qErr
	}
	return false, curCount, maxLim, nil
}

func (s *brokerSQLiteStore) ensureRoomMigrations() error {
	migrations := []struct {
		table  string
		column string
		def    string
	}{
		{"room_messages", "attachments_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"room_agents", "max_replies", "INTEGER NOT NULL DEFAULT 0"},
		{"room_agents", "reply_count", "INTEGER NOT NULL DEFAULT 0"},
		{"room_agents", "effort", "TEXT NOT NULL DEFAULT ''"},
		{"room_agents", "repo_names_json", "TEXT NOT NULL DEFAULT '[]'"},
	}
	for _, m := range migrations {
		if err := s.ensureTableColumn(m.table, m.column, m.def); err != nil {
			return err
		}
	}
	return nil
}

func (s *brokerSQLiteStore) ensureTableColumn(table, column, colDef string) error {
	if s == nil || s.db == nil {
		return nil
	}
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	hasCol := false
	for rows.Next() {
		var (
			cid       int
			name, typ string
			notnull   int
			dflt      sql.NullString
			pk        int
		)
		if rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk) == nil && name == column {
			hasCol = true
		}
	}
	_ = rows.Close()
	if hasCol {
		return nil
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + colDef)
	return err
}

func (s *brokerSQLiteStore) insertRoomMessage(msg proto.RoomMessage) error {
	if s == nil || s.db == nil {
		return errors.New("sqlite store unavailable")
	}
	mentionsJSON, err := json.Marshal(msg.MentionAgentIDs)
	if err != nil {
		mentionsJSON = []byte("[]")
	}
	attachmentsJSON, err := json.Marshal(msg.Attachments)
	if err != nil || len(msg.Attachments) == 0 {
		attachmentsJSON = []byte("[]")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		INSERT INTO room_messages (
			id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
			sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
			target_agent_id, status, content, attachments_json, error, created_at_ns, updated_at_ns
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, msg.ID, msg.RoomID, msg.Kind, msg.SenderType, msg.SenderSessionID, msg.SenderAgentID,
		msg.SenderName, msg.SenderEngine, string(mentionsJSON), msg.ReplyToMessageID,
		msg.TargetAgentID, msg.Status, msg.Content, string(attachmentsJSON), msg.Error, msg.CreatedAt.UnixNano(), msg.UpdatedAt.UnixNano()); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE rooms SET updated_at = ? WHERE id = ?`, msg.UpdatedAt.UnixNano(), msg.RoomID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *brokerSQLiteStore) updateRoomMessageCallback(roomID, messageID, targetAgentID, status, content, errMsg string, updatedAt time.Time) (*proto.RoomMessage, bool, error) {
	if s == nil || s.db == nil {
		return nil, false, errors.New("sqlite store unavailable")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var prevStatus string
	if err := tx.QueryRow(`
		SELECT status FROM room_messages
		WHERE id = ? AND room_id = ? AND target_agent_id = ?
	`, messageID, roomID, targetAgentID).Scan(&prevStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, errors.New("room message not found")
		}
		return nil, false, err
	}

	if _, err := tx.Exec(`
		UPDATE room_messages SET
			status = ?,
			content = CASE WHEN ? = 'failed' THEN '' WHEN ? != '' THEN ? ELSE content END,
			error = ?,
			updated_at_ns = ?
		WHERE id = ? AND room_id = ? AND target_agent_id = ?
	`, status, status, content, content, errMsg, updatedAt.UnixNano(), messageID, roomID, targetAgentID); err != nil {
		return nil, false, err
	}
	_, _ = tx.Exec(`UPDATE rooms SET updated_at = ? WHERE id = ?`, updatedAt.UnixNano(), roomID)
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	msg, err := s.getRoomMessage(roomID, messageID)
	justCompleted := status == "completed" && prevStatus != "completed"
	return msg, justCompleted, err
}

func (s *brokerSQLiteStore) getRoomMessage(roomID, messageID string) (*proto.RoomMessage, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var (
		m                    proto.RoomMessage
		mentionsRaw          string
		attachmentsRaw       string
		createdNs, updatedNs int64
	)
	err := s.db.QueryRow(`
		SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
		       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
		       target_agent_id, status, content, attachments_json, error, created_at_ns, updated_at_ns
		FROM room_messages WHERE id = ? AND room_id = ?
	`, messageID, roomID).Scan(
		&m.ID, &m.RoomID, &m.Kind, &m.SenderType, &m.SenderSessionID, &m.SenderAgentID,
		&m.SenderName, &m.SenderEngine, &mentionsRaw, &m.ReplyToMessageID,
		&m.TargetAgentID, &m.Status, &m.Content, &attachmentsRaw, &m.Error, &createdNs, &updatedNs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if mentionsRaw != "" {
		_ = json.Unmarshal([]byte(mentionsRaw), &m.MentionAgentIDs)
	}
	if attachmentsRaw != "" && attachmentsRaw != "[]" {
		_ = json.Unmarshal([]byte(attachmentsRaw), &m.Attachments)
	}
	m.CreatedAt = time.Unix(0, createdNs)
	m.UpdatedAt = time.Unix(0, updatedNs)
	return &m, nil
}

func (s *brokerSQLiteStore) listRoomMessages(roomID string, limit int) ([]proto.RoomMessage, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`
		SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
		       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
		       target_agent_id, status, content, attachments_json, error, created_at_ns, updated_at_ns
		FROM (
			SELECT id, room_id, kind, sender_type, sender_session_id, sender_agent_id,
			       sender_name, sender_engine, mention_agent_ids_json, reply_to_message_id,
			       target_agent_id, status, content, attachments_json, error, created_at_ns, updated_at_ns
			FROM room_messages
			WHERE room_id = ?
			ORDER BY created_at_ns DESC
			LIMIT ?
		) sub
		ORDER BY created_at_ns ASC
	`, roomID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []proto.RoomMessage
	for rows.Next() {
		var (
			m                    proto.RoomMessage
			mentionsRaw          string
			attachmentsRaw       string
			createdNs, updatedNs int64
		)
		if err := rows.Scan(
			&m.ID, &m.RoomID, &m.Kind, &m.SenderType, &m.SenderSessionID, &m.SenderAgentID,
			&m.SenderName, &m.SenderEngine, &mentionsRaw, &m.ReplyToMessageID,
			&m.TargetAgentID, &m.Status, &m.Content, &attachmentsRaw, &m.Error, &createdNs, &updatedNs,
		); err != nil {
			return nil, err
		}
		if mentionsRaw != "" {
			_ = json.Unmarshal([]byte(mentionsRaw), &m.MentionAgentIDs)
		}
		if attachmentsRaw != "" && attachmentsRaw != "[]" {
			_ = json.Unmarshal([]byte(attachmentsRaw), &m.Attachments)
		}
		m.CreatedAt = time.Unix(0, createdNs)
		m.UpdatedAt = time.Unix(0, updatedNs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *brokerSQLiteStore) listSessionRoomIDs(sessionID string) ([]string, error) {
	if s == nil || s.db == nil || sessionID == "" {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT room_id FROM room_members WHERE session_id = ?`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var rid string
		if rows.Scan(&rid) == nil && rid != "" {
			ids = append(ids, rid)
		}
	}
	return ids, rows.Err()
}

func deleteRoomRecordsTx(tx *sql.Tx, roomID string) ([]string, error) {
	var assetKeys []string
	if rows, qErr := tx.Query(`SELECT asset_key FROM room_assets WHERE room_id = ?`, roomID); qErr == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil && k != "" {
				assetKeys = append(assetKeys, k)
			}
		}
		_ = rows.Close()
	}
	for _, q := range []string{
		`DELETE FROM room_messages WHERE room_id = ?`,
		`DELETE FROM room_agents WHERE room_id = ?`,
		`DELETE FROM room_members WHERE room_id = ?`,
		`DELETE FROM room_assets WHERE room_id = ?`,
		`DELETE FROM rooms WHERE id = ?`,
	} {
		if _, err := tx.Exec(q, roomID); err != nil {
			return nil, err
		}
	}
	return assetKeys, nil
}

func (s *brokerSQLiteStore) deleteRoomByID(roomID string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("sqlite store unavailable")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM rooms WHERE id = ?`, roomID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errRoomNotFound
		}
		return nil, err
	}
	assetKeys, err := deleteRoomRecordsTx(tx, roomID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return assetKeys, nil
}

func (s *brokerSQLiteStore) leaveOrDeleteRoom(roomID, sessionID string) (bool, []string, error) {
	return s.leaveOrDeleteRoomForSessions(roomID, []string{sessionID})
}

func (s *brokerSQLiteStore) leaveOrDeleteRoomForSessions(roomID string, sessionIDs []string) (bool, []string, error) {
	if s == nil || s.db == nil {
		return false, nil, errors.New("sqlite store unavailable")
	}
	placeholders := make([]string, 0, len(sessionIDs))
	args := make([]any, 0, len(sessionIDs)+1)
	args = append(args, roomID)
	for _, sid := range sessionIDs {
		if clean := strings.TrimSpace(sid); clean != "" {
			placeholders = append(placeholders, "?")
			args = append(args, clean)
		}
	}
	if len(placeholders) == 0 {
		return false, nil, nil
	}
	inClause := strings.Join(placeholders, ",")

	tx, err := s.db.Begin()
	if err != nil {
		return false, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM room_agents WHERE room_id = ? AND owner_session_id IN (`+inClause+`)`, args...); err != nil {
		return false, nil, err
	}
	if _, err := tx.Exec(`DELETE FROM room_members WHERE room_id = ? AND session_id IN (`+inClause+`)`, args...); err != nil {
		return false, nil, err
	}
	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(1) FROM room_members WHERE room_id = ?`, roomID).Scan(&remaining); err != nil {
		return false, nil, err
	}
	dissolved := remaining == 0
	var assetKeys []string
	if dissolved {
		if assetKeys, err = deleteRoomRecordsTx(tx, roomID); err != nil {
			return false, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, nil, err
	}
	return dissolved, assetKeys, nil
}

func (s *brokerSQLiteStore) clearRoomAgentLocalTaskID(deviceID, taskID string) {
	if s == nil || s.db == nil || deviceID == "" || taskID == "" {
		return
	}
	_, _ = s.db.Exec(`UPDATE room_agents SET local_task_id = '' WHERE device_id = ? AND local_task_id = ?`, deviceID, taskID)
}

func (s *brokerSQLiteStore) registerRoomAssets(roomID string, keys []string) error {
	if s == nil || s.db == nil || roomID == "" || len(keys) == 0 {
		return nil
	}
	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, k := range keys {
		clean := strings.TrimSpace(k)
		if clean == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO room_assets (asset_key, room_id, created_at)
			VALUES (?, ?, ?)
		`, clean, roomID, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *brokerSQLiteStore) canSessionAccessRoomAsset(key, sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		return false
	}
	return s.canSessionsAccessRoomAsset(key, []string{sessionID})
}

func (s *brokerSQLiteStore) canSessionsAccessRoomAsset(key string, sessionIDs []string) bool {
	if s == nil || s.db == nil || key == "" || len(sessionIDs) == 0 {
		return false
	}
	placeholders := make([]string, 0, len(sessionIDs))
	args := make([]any, 0, len(sessionIDs)+1)
	args = append(args, key)
	for _, sid := range sessionIDs {
		if clean := strings.TrimSpace(sid); clean != "" {
			placeholders = append(placeholders, "?")
			args = append(args, clean)
		}
	}
	if len(placeholders) == 0 {
		return false
	}
	var hit int
	err := s.db.QueryRow(`
		SELECT 1
		FROM room_assets a
		INNER JOIN room_members m ON m.room_id = a.room_id
		WHERE a.asset_key = ? AND m.session_id IN (`+strings.Join(placeholders, ",")+`)
		LIMIT 1
	`, args...).Scan(&hit)
	return err == nil && hit == 1
}

func (s *brokerSQLiteStore) canDeviceAccessRoomAsset(key, deviceID string) bool {
	if s == nil || s.db == nil || key == "" || deviceID == "" {
		return false
	}
	var hit int
	err := s.db.QueryRow(`
		SELECT 1
		FROM room_assets a
		INNER JOIN room_agents ag ON ag.room_id = a.room_id
		WHERE a.asset_key = ? AND ag.device_id = ?
		LIMIT 1
	`, key, deviceID).Scan(&hit)
	return err == nil && hit == 1
}

func (s *brokerSQLiteStore) deleteRoomAgentsByDevice(deviceID string) ([]string, error) {
	if s == nil || s.db == nil || deviceID == "" {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT DISTINCT room_id FROM room_agents WHERE device_id = ?`, deviceID)
	if err != nil {
		return nil, err
	}
	var roomIDs []string
	for rows.Next() {
		var rid string
		if rows.Scan(&rid) == nil && rid != "" {
			roomIDs = append(roomIDs, rid)
		}
	}
	_ = rows.Close()
	if _, err := s.db.Exec(`DELETE FROM room_agents WHERE device_id = ?`, deviceID); err != nil {
		return nil, err
	}
	return roomIDs, nil
}
