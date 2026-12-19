package db

import (
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/version"
)

// TimeSpan represents created/updated/archived timestamps in milliseconds.
type TimeSpan struct {
	Created  int64  `json:"created"`
	Updated  int64  `json:"updated"`
	Archived *int64 `json:"archived,omitempty"`
}

// LocationRef matches OpenCode's LocationRef.
type LocationRef struct {
	Directory string `json:"directory"`
}

// ModelRef identifies a provider/model/variant selection.
type ModelRef struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
	Variant    string `json:"variant,omitempty"`
}

// TokenCacheUsage tracks cached input token counts.
type TokenCacheUsage struct {
	Read  int64 `json:"read"`
	Write int64 `json:"write"`
}

// TokenUsage tracks input/output/reasoning/cache tokens.
type TokenUsage struct {
	Input     int64           `json:"input"`
	Output    int64           `json:"output"`
	Reasoning int64           `json:"reasoning"`
	Cache     TokenCacheUsage `json:"cache"`
}

// SessionInfo matches OpenCode's v2 SessionInfo JSON payload.
type SessionInfo struct {
	ID        string      `json:"id"`
	ProjectID string      `json:"projectID"`
	ParentID  *string     `json:"parentID,omitempty"`
	Slug      string      `json:"slug"`
	Location  LocationRef `json:"location"`
	Title     string      `json:"title"`
	Version   string      `json:"version"`
	Agent     string      `json:"agent,omitempty"`
	Model     *ModelRef   `json:"model,omitempty"`
	Cost      float64     `json:"cost"`
	Tokens    TokenUsage  `json:"tokens"`
	Time      TimeSpan    `json:"time"`
}

// SessionPart represents a message content part (text, reasoning, tool).
type SessionPart struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name,omitempty"`
	Executed bool           `json:"executed,omitempty"`
	State    map[string]any `json:"state,omitempty"`
	Native   map[string]any `json:"native,omitempty"`
}

// SessionMessage matches OpenCode's stored/projected session message.
type SessionMessage struct {
	ID        string         `json:"id"`
	SessionID string         `json:"sessionID"`
	Type      string         `json:"type"` // "user", "assistant", "idle", "compaction"
	Seq       int            `json:"seq"`
	Text      string         `json:"text,omitempty"`
	Content   []SessionPart  `json:"content,omitempty"`
	Agent     string         `json:"agent,omitempty"`
	Model     *ModelRef      `json:"model,omitempty"`
	Finish    string         `json:"finish,omitempty"`
	Outcome   string         `json:"outcome,omitempty"`
	Error     map[string]any `json:"error,omitempty"`
	Cost      float64        `json:"cost,omitempty"`
	Tokens    *TokenUsage    `json:"tokens,omitempty"`
	Time      TimeSpan       `json:"time"`
}

// SessionExport represents the JSON bundle emitted by `session export` and accepted by `session import`.
type SessionExport struct {
	Info     SessionInfo      `json:"info"`
	Messages []SessionMessage `json:"messages"`
}

// NewID generates a monotonic-style prefixed ID like ses_... or msg_...
func NewID(prefix string) string {
	now := time.Now().UnixMilli()
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%012x%s", prefix, now, hex.EncodeToString(b[:]))
}

// ResolveProjectID derives a deterministic project ID for a directory (git root commit or directory hash) and ensures a project row exists.
func (s *Store) ResolveProjectID(directory string) (string, string, string, error) {
	abs, err := filepath.Abs(directory)
	if err != nil {
		abs = directory
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	worktree := abs
	vcs := ""
	projectID := ""

	if out, err := exec.Command("git", "-C", abs, "rev-parse", "--show-toplevel").Output(); err == nil {
		top := strings.TrimSpace(string(out))
		if top != "" {
			worktree = top
			vcs = "git"
			if rootOut, err := exec.Command("git", "-C", top, "rev-list", "--max-parents=0", "HEAD").Output(); err == nil {
				lines := strings.Fields(string(rootOut))
				if len(lines) > 0 {
					projectID = lines[0]
				}
			}
		}
	}
	if projectID == "" {
		sum := sha1.Sum([]byte(worktree))
		projectID = hex.EncodeToString(sum[:])
	}

	now := time.Now().UnixMilli()
	name := filepath.Base(worktree)
	_, err = s.SQL.Exec(`
		INSERT INTO project (id, worktree, vcs, name, time_created, time_updated, time_active, sandboxes)
		VALUES (?, ?, ?, ?, ?, ?, ?, '[]')
		ON CONFLICT(id) DO UPDATE SET time_active = excluded.time_active, time_updated = excluded.time_updated
	`, projectID, worktree, nullableStr(vcs), name, now, now, now)
	if err != nil {
		return "", "", "", err
	}
	return projectID, worktree, vcs, nil
}

// CreateSession inserts a new session_v2 row.
func (s *Store) CreateSession(id, directory, title, agent string, model *ModelRef, parentID *string, archived bool) (SessionInfo, error) {
	if id == "" {
		id = NewID("ses")
	}
	projectID, _, _, err := s.ResolveProjectID(directory)
	if err != nil {
		return SessionInfo{}, err
	}
	now := time.Now().UnixMilli()
	slug := id[max(0, len(id)-8):]
	if title == "" {
		title = "New session - " + time.UnixMilli(now).UTC().Format(time.RFC3339)
	}
	var modelJSON *string
	if model != nil {
		b, _ := json.Marshal(model)
		ms := string(b)
		modelJSON = &ms
	}
	var archivedAt *int64
	if archived {
		archivedAt = &now
	}
	_, err = s.SQL.Exec(`
		INSERT INTO session_v2 (
			id, project_id, parent_id, slug, directory, title, version, agent, model,
			time_created, time_updated, time_archived
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, projectID, parentID, slug, directory, title, version.Version, nullableStr(agent), modelJSON, now, now, archivedAt)
	if err != nil {
		return SessionInfo{}, err
	}
	return SessionInfo{
		ID:        id,
		ProjectID: projectID,
		ParentID:  parentID,
		Slug:      slug,
		Location:  LocationRef{Directory: directory},
		Title:     title,
		Version:   version.Version,
		Agent:     agent,
		Model:     model,
		Time:      TimeSpan{Created: now, Updated: now, Archived: archivedAt},
	}, nil
}

// GetSession retrieves a session by ID.
func (s *Store) GetSession(id string) (*SessionInfo, error) {
	row := s.SQL.QueryRow(`
		SELECT id, project_id, parent_id, slug, directory, COALESCE(title, ''), version,
		       COALESCE(agent, ''), model, cost, tokens_input, tokens_output, tokens_reasoning,
		       tokens_cache_read, tokens_cache_write, time_created, time_updated, time_archived
		FROM session_v2 WHERE id = ?
	`, id)
	var info SessionInfo
	var parentID, modelJSON sql.NullString
	var archived sql.NullInt64
	err := row.Scan(
		&info.ID, &info.ProjectID, &parentID, &info.Slug, &info.Location.Directory,
		&info.Title, &info.Version, &info.Agent, &modelJSON, &info.Cost,
		&info.Tokens.Input, &info.Tokens.Output, &info.Tokens.Reasoning,
		&info.Tokens.Cache.Read, &info.Tokens.Cache.Write,
		&info.Time.Created, &info.Time.Updated, &archived,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if parentID.Valid {
		info.ParentID = &parentID.String
	}
	if modelJSON.Valid && modelJSON.String != "" {
		var m ModelRef
		if json.Unmarshal([]byte(modelJSON.String), &m) == nil {
			info.Model = &m
		}
	}
	if archived.Valid {
		v := archived.Int64
		info.Time.Archived = &v
	}
	return &info, nil
}

// ListSessions lists sessions matching project/directory filters, newest first.
func (s *Store) ListSessions(projectID, directory string, topLevelOnly bool, limit int) ([]SessionInfo, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id, project_id, parent_id, slug, directory, COALESCE(title, ''), version,
	             COALESCE(agent, ''), model, cost, tokens_input, tokens_output, tokens_reasoning,
	             tokens_cache_read, tokens_cache_write, time_created, time_updated, time_archived
	      FROM session_v2 WHERE time_archived IS NULL`
	var args []any
	if projectID != "" {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
	if directory != "" {
		q += ` AND directory = ?`
		args = append(args, directory)
	}
	if topLevelOnly {
		q += ` AND parent_id IS NULL`
	}
	q += ` ORDER BY time_updated DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.SQL.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SessionInfo{}
	for rows.Next() {
		var info SessionInfo
		var parentID, modelJSON sql.NullString
		var archived sql.NullInt64
		if err := rows.Scan(
			&info.ID, &info.ProjectID, &parentID, &info.Slug, &info.Location.Directory,
			&info.Title, &info.Version, &info.Agent, &modelJSON, &info.Cost,
			&info.Tokens.Input, &info.Tokens.Output, &info.Tokens.Reasoning,
			&info.Tokens.Cache.Read, &info.Tokens.Cache.Write,
			&info.Time.Created, &info.Time.Updated, &archived,
		); err != nil {
			return nil, err
		}
		if parentID.Valid {
			info.ParentID = &parentID.String
		}
		if modelJSON.Valid && modelJSON.String != "" {
			var m ModelRef
			if json.Unmarshal([]byte(modelJSON.String), &m) == nil {
				info.Model = &m
			}
		}
		if archived.Valid {
			v := archived.Int64
			info.Time.Archived = &v
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

// UpdateSession updates title, archived, agent, or model on a session.
func (s *Store) UpdateSession(id string, title *string, archived *bool, agent *string, model *ModelRef) error {
	now := time.Now().UnixMilli()
	if title != nil {
		if _, err := s.SQL.Exec(`UPDATE session_v2 SET title = ?, time_updated = ? WHERE id = ?`, *title, now, id); err != nil {
			return err
		}
	}
	if archived != nil {
		var val *int64
		if *archived {
			val = &now
		}
		if _, err := s.SQL.Exec(`UPDATE session_v2 SET time_archived = ?, time_updated = ? WHERE id = ?`, val, now, id); err != nil {
			return err
		}
	}
	if agent != nil {
		if _, err := s.SQL.Exec(`UPDATE session_v2 SET agent = ?, time_updated = ? WHERE id = ?`, *agent, now, id); err != nil {
			return err
		}
	}
	if model != nil {
		b, _ := json.Marshal(model)
		if _, err := s.SQL.Exec(`UPDATE session_v2 SET model = ?, time_updated = ? WHERE id = ?`, string(b), now, id); err != nil {
			return err
		}
	}
	return nil
}

// UpdateSessionDirectory moves a session to a new working directory and re-links project_id cleanly.
func (s *Store) UpdateSessionDirectory(id, dir string) error {
	pid, _, _, err := s.ResolveProjectID(dir)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	_, err = s.SQL.Exec(`UPDATE session_v2 SET directory = ?, project_id = ?, time_updated = ? WHERE id = ?`, dir, pid, now, id)
	return err
}

// DeleteSession deletes a session and its descendant child sessions.
func (s *Store) DeleteSession(id string) error {
	res, err := s.SQL.Exec(`DELETE FROM session_v2 WHERE id = ? OR parent_id = ?`, id, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("Session not found: %s", id)
	}
	return nil
}

// AppendMessage inserts a message and its parts into session_message / session_part and updates session stats.
func (s *Store) AppendMessage(msg SessionMessage) error {
	if msg.ID == "" {
		msg.ID = NewID("msg")
	}
	now := time.Now().UnixMilli()
	if msg.Time.Created == 0 {
		msg.Time.Created = now
	}
	if msg.Time.Updated == 0 {
		msg.Time.Updated = now
	}
	if msg.Seq == 0 {
		var maxSeq sql.NullInt64
		_ = s.SQL.QueryRow(`SELECT MAX(seq) FROM session_message WHERE session_id = ?`, msg.SessionID).Scan(&maxSeq)
		if maxSeq.Valid {
			msg.Seq = int(maxSeq.Int64) + 1
		} else {
			msg.Seq = 1
		}
	}
	dataBytes, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	tx, err := s.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`
		INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, msg.ID, msg.SessionID, msg.Type, msg.Seq, msg.Time.Created, msg.Time.Updated, string(dataBytes))
	if err != nil {
		return err
	}
	for i, part := range msg.Content {
		pb, _ := json.Marshal(part)
		var callID *string
		if part.ID != "" {
			cid := part.ID
			callID = &cid
		}
		_, err = tx.Exec(`
			INSERT INTO session_part (message_id, session_id, ordinal, type, call_id, time_created, time_updated, data)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, msg.ID, msg.SessionID, i, part.Type, callID, msg.Time.Created, msg.Time.Updated, string(pb))
		if err != nil {
			return err
		}
	}
	if msg.Tokens != nil || msg.Cost > 0 {
		var ti, to, tr, tcr, tcw int64
		if msg.Tokens != nil {
			ti, to, tr = msg.Tokens.Input, msg.Tokens.Output, msg.Tokens.Reasoning
			tcr, tcw = msg.Tokens.Cache.Read, msg.Tokens.Cache.Write
		}
		_, err = tx.Exec(`
			UPDATE session_v2 SET
				cost = cost + ?,
				tokens_input = tokens_input + ?,
				tokens_output = tokens_output + ?,
				tokens_reasoning = tokens_reasoning + ?,
				tokens_cache_read = tokens_cache_read + ?,
				tokens_cache_write = tokens_cache_write + ?,
				time_updated = ?
			WHERE id = ?
		`, msg.Cost, ti, to, tr, tcr, tcw, now, msg.SessionID)
		if err != nil {
			return err
		}
	} else {
		_, _ = tx.Exec(`UPDATE session_v2 SET time_updated = ? WHERE id = ?`, now, msg.SessionID)
	}
	return tx.Commit()
}

// ListMessages returns messages for a session ordered by seq asc (or desc).
func (s *Store) ListMessages(sessionID string, desc bool, limit int) ([]SessionMessage, error) {
	if limit <= 0 {
		limit = 200
	}
	order := "ASC"
	if desc {
		order = "DESC"
	}
	rows, err := s.SQL.Query(fmt.Sprintf(`
		SELECT data FROM session_message WHERE session_id = ? ORDER BY seq %s LIMIT ?
	`, order), sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionMessage{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var m SessionMessage
		if json.Unmarshal([]byte(raw), &m) == nil {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// ExportSession builds a SessionExport JSON struct.
func (s *Store) ExportSession(sessionID string, sanitize bool) (*SessionExport, error) {
	info, err := s.GetSession(sessionID)
	if err != nil || info == nil {
		return nil, err
	}
	msgs, err := s.ListMessages(sessionID, false, 10000)
	if err != nil {
		return nil, err
	}
	if sanitize {
		for i := range msgs {
			for j := range msgs[i].Content {
				if msgs[i].Content[j].Type == "tool" {
					msgs[i].Content[j].State = map[string]any{"status": "redacted"}
				}
			}
		}
	}
	return &SessionExport{Info: *info, Messages: msgs}, nil
}

// ImportSession imports an exported session into directory. Returns (info, conflict, err).
func (s *Store) ImportSession(exp SessionExport, directory string) (*SessionInfo, bool, error) {
	existing, err := s.GetSession(exp.Info.ID)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		return nil, true, nil
	}
	dir := directory
	if dir == "" {
		dir = exp.Info.Location.Directory
	}
	created, err := s.CreateSession(exp.Info.ID, dir, exp.Info.Title, exp.Info.Agent, exp.Info.Model, exp.Info.ParentID, exp.Info.Time.Archived != nil)
	if err != nil {
		return nil, false, err
	}
	for _, m := range exp.Messages {
		m.SessionID = created.ID
		if err := s.AppendMessage(m); err != nil {
			return nil, false, err
		}
	}
	return &created, false, nil
}

func nullableStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
