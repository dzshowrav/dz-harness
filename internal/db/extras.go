package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

// ProjectRecord matches /api/project rows.
type ProjectRecord struct {
	ID       string   `json:"id"`
	Worktree string   `json:"worktree"`
	VCS      string   `json:"vcs,omitempty"`
	Name     string   `json:"name,omitempty"`
	Time     TimeSpan `json:"time"`
}

func (s *Store) ListProjects() ([]ProjectRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, worktree, COALESCE(vcs, ''), COALESCE(name, ''), time_created, time_updated, time_archived FROM project ORDER BY time_active DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectRecord{}
	for rows.Next() {
		var r ProjectRecord
		var arch sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Worktree, &r.VCS, &r.Name, &r.Time.Created, &r.Time.Updated, &arch); err != nil {
			return nil, err
		}
		if arch.Valid {
			v := arch.Int64
			r.Time.Archived = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateProject(id string, name *string) (*ProjectRecord, error) {
	now := time.Now().UnixMilli()
	if name != nil {
		if _, err := s.SQL.Exec(`UPDATE project SET name = ?, time_updated = ? WHERE id = ?`, *name, now, id); err != nil {
			return nil, err
		}
	}
	list, err := s.ListProjects()
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		if p.ID == id {
			return &p, nil
		}
	}
	return nil, fmt.Errorf("Project not found: %s", id)
}

// ForkSession copies a session and its messages into a new session.
func (s *Store) ForkSession(sourceID string, title string) (SessionInfo, error) {
	src, err := s.GetSession(sourceID)
	if err != nil || src == nil {
		return SessionInfo{}, fmt.Errorf("Session not found: %s", sourceID)
	}
	if title == "" {
		title = src.Title + " (fork)"
	}
	forked, err := s.CreateSession("", src.Location.Directory, title, src.Agent, src.Model, &src.ID, false)
	if err != nil {
		return SessionInfo{}, err
	}
	msgs, err := s.ListMessages(sourceID, false, 10000)
	if err == nil {
		for _, m := range msgs {
			m.ID = NewID("msg")
			m.SessionID = forked.ID
			_ = s.AppendMessage(m)
		}
	}
	return forked, nil
}

// WorktreeRecord tracks git worktrees for a project.
type WorktreeRecord struct {
	ProjectID string `json:"projectID"`
	Directory string `json:"directory"`
	Strategy  string `json:"strategy,omitempty"`
	Created   int64  `json:"timeCreated"`
}

func (s *Store) ListWorktrees(projectID string) ([]WorktreeRecord, error) {
	q := `SELECT project_id, directory, COALESCE(strategy, ''), time_created FROM worktree`
	var args []any
	if projectID != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	rows, err := s.SQL.Query(q+` ORDER BY time_created DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorktreeRecord{}
	for rows.Next() {
		var r WorktreeRecord
		if err := rows.Scan(&r.ProjectID, &r.Directory, &r.Strategy, &r.Created); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateGitWorktree creates a real git worktree and registers it in SQLite.
func (s *Store) CreateGitWorktree(baseDir, name string) (WorktreeRecord, error) {
	pid, root, _, err := s.ResolveProjectID(baseDir)
	if err != nil {
		return WorktreeRecord{}, err
	}
	if name == "" {
		name = "wt-" + NewID("wt")[3:11]
	}
	wtDir := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-"+name)
	out, err := exec.Command("git", "-C", root, "worktree", "add", "-b", "opencode/"+name, wtDir).CombinedOutput()
	if err != nil {
		return WorktreeRecord{}, fmt.Errorf("git worktree add failed: %w: %s", err, string(out))
	}
	now := time.Now().UnixMilli()
	_, _ = s.SQL.Exec(`INSERT OR REPLACE INTO worktree (project_id, directory, strategy, time_created) VALUES (?, ?, 'git', ?)`, pid, wtDir, now)
	return WorktreeRecord{ProjectID: pid, Directory: wtDir, Strategy: "git", Created: now}, nil
}

func (s *Store) RemoveGitWorktree(directory string) error {
	_ = exec.Command("git", "-C", directory, "worktree", "remove", "--force", directory).Run()
	_, err := s.SQL.Exec(`DELETE FROM worktree WHERE directory = ?`, directory)
	return err
}

// AddMachine inserts or replaces a machine entry in the `machine` table.
func (s *Store) AddMachine(name, key string) (MachineRecord, error) {
	now := time.Now().UnixMilli()
	_, err := s.SQL.Exec(`INSERT OR REPLACE INTO machine (id, key, time_created) VALUES (?, ?, ?)`, name, key, now)
	if err != nil {
		return MachineRecord{}, err
	}
	return MachineRecord{ID: name, Name: key, Created: now}, nil
}

func (s *Store) RemoveMachine(name string) error {
	res, err := s.SQL.Exec(`DELETE FROM machine WHERE id = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("Machine not found: %s", name)
	}
	return nil
}

// PermissionRuleRecord matches saved permissions table.
type PermissionRuleRecord struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"projectID"`
	Action    string   `json:"action"`
	Resource  string   `json:"resource"`
	Time      TimeSpan `json:"time"`
}

func (s *Store) ListSavedPermissions(projectID string) ([]PermissionRuleRecord, error) {
	q := `SELECT id, project_id, action, resource, time_created, time_updated FROM permission`
	var args []any
	if projectID != "" {
		q += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	rows, err := s.SQL.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PermissionRuleRecord{}
	for rows.Next() {
		var r PermissionRuleRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Action, &r.Resource, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSavedPermission(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM permission WHERE id = ?`, id)
	return err
}

// BlobRecord represents blob_v2 metadata.
type BlobRecord struct {
	ID        string   `json:"id"`
	SessionID string   `json:"sessionID,omitempty"`
	Hash      string   `json:"hash"`
	Mime      string   `json:"mime"`
	Bytes     int64    `json:"bytes"`
	Name      string   `json:"name,omitempty"`
	Time      TimeSpan `json:"time"`
}

func (s *Store) CreateBlob(sessionID, mime, name string, data []byte) (BlobRecord, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	now := time.Now().UnixMilli()
	id := NewID("blb")
	_, _ = s.SQL.Exec(`INSERT OR IGNORE INTO blob (hash, mime, bytes, data, time_created) VALUES (?, ?, ?, ?, ?)`, hash, mime, len(data), data, now)
	_, err := s.SQL.Exec(`INSERT INTO blob_v2 (id, session_id, hash, mime, bytes, name, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, nullableStr(sessionID), hash, mime, len(data), nullableStr(name), now, now)
	if err != nil {
		return BlobRecord{}, err
	}
	return BlobRecord{ID: id, SessionID: sessionID, Hash: hash, Mime: mime, Bytes: int64(len(data)), Name: name, Time: TimeSpan{Created: now, Updated: now}}, nil
}

func (s *Store) ListBlobs() ([]BlobRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, COALESCE(session_id, ''), hash, mime, bytes, COALESCE(name, ''), time_created, time_updated FROM blob_v2 ORDER BY time_created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlobRecord{}
	for rows.Next() {
		var r BlobRecord
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Hash, &r.Mime, &r.Bytes, &r.Name, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetBlobContent(id string) ([]byte, string, error) {
	var data []byte
	var mime string
	err := s.SQL.QueryRow(`SELECT b.data, b.mime FROM blob b JOIN blob_v2 v ON b.hash = v.hash WHERE v.id = ?`, id).Scan(&data, &mime)
	return data, mime, err
}

func (s *Store) DeleteBlob(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM blob_v2 WHERE id = ?`, id)
	return err
}

// SecretRecord stores env_secret entries.
type SecretRecord struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Scope    string   `json:"scope"`
	ScopeKey string   `json:"scopeKey"`
	Value    string   `json:"value"`
	Time     TimeSpan `json:"time"`
}

func (s *Store) ListSecrets() ([]SecretRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, name, scope, scope_key, value, time_created, time_updated FROM env_secret`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SecretRecord{}
	for rows.Next() {
		var r SecretRecord
		if err := rows.Scan(&r.ID, &r.Name, &r.Scope, &r.ScopeKey, &r.Value, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) SetSecret(name, scope, scopeKey, value string) (SecretRecord, error) {
	now := time.Now().UnixMilli()
	id := NewID("sec")
	if scope == "" {
		scope = "global"
	}
	if scopeKey == "" {
		scopeKey = "global"
	}
	_, err := s.SQL.Exec(`INSERT OR REPLACE INTO env_secret (id, name, scope, scope_key, value, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, name, scope, scopeKey, value, now, now)
	return SecretRecord{ID: id, Name: name, Scope: scope, ScopeKey: scopeKey, Value: value, Time: TimeSpan{Created: now, Updated: now}}, err
}

func (s *Store) DeleteSecret(name string) error {
	_, err := s.SQL.Exec(`DELETE FROM env_secret WHERE name = ? OR id = ?`, name, name)
	return err
}

// AutomationRecord stores automation rows.
type AutomationRecord struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"projectID"`
	Directory string   `json:"directory"`
	Name      string   `json:"name"`
	Trigger   string   `json:"trigger"`
	TZ        string   `json:"tz"`
	Action    string   `json:"action"`
	Status    string   `json:"status"`
	Time      TimeSpan `json:"time"`
}

func (s *Store) ListAutomations() ([]AutomationRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, project_id, directory, name, trigger, tz, action, status, time_created, time_updated FROM automation`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutomationRecord{}
	for rows.Next() {
		var r AutomationRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Directory, &r.Name, &r.Trigger, &r.TZ, &r.Action, &r.Status, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateAutomation(a AutomationRecord) (AutomationRecord, error) {
	if a.ID == "" {
		a.ID = NewID("aut")
	}
	if a.Status == "" {
		a.Status = "active"
	}
	if a.TZ == "" {
		a.TZ = "UTC"
	}
	now := time.Now().UnixMilli()
	a.Time = TimeSpan{Created: now, Updated: now}
	_, err := s.SQL.Exec(`INSERT INTO automation (id, project_id, directory, name, trigger, tz, action, status, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ProjectID, a.Directory, a.Name, a.Trigger, a.TZ, a.Action, a.Status, now, now)
	return a, err
}

func (s *Store) UpdateAutomationStatus(id, status string) error {
	_, err := s.SQL.Exec(`UPDATE automation SET status = ?, time_updated = ? WHERE id = ?`, status, time.Now().UnixMilli(), id)
	return err
}

func (s *Store) GetAutomation(id string) (*AutomationRecord, error) {
	var r AutomationRecord
	err := s.SQL.QueryRow(`SELECT id, project_id, directory, name, trigger, tz, action, status, time_created, time_updated FROM automation WHERE id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.Directory, &r.Name, &r.Trigger, &r.TZ, &r.Action, &r.Status, &r.Time.Created, &r.Time.Updated)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) UpdateAutomation(id string, name, trigger, tz, action *string) (*AutomationRecord, error) {
	now := time.Now().UnixMilli()
	if name != nil {
		_, _ = s.SQL.Exec(`UPDATE automation SET name = ?, time_updated = ? WHERE id = ?`, *name, now, id)
	}
	if trigger != nil {
		_, _ = s.SQL.Exec(`UPDATE automation SET trigger = ?, time_updated = ? WHERE id = ?`, *trigger, now, id)
	}
	if tz != nil {
		_, _ = s.SQL.Exec(`UPDATE automation SET tz = ?, time_updated = ? WHERE id = ?`, *tz, now, id)
	}
	if action != nil {
		_, _ = s.SQL.Exec(`UPDATE automation SET action = ?, time_updated = ? WHERE id = ?`, *action, now, id)
	}
	return s.GetAutomation(id)
}

func (s *Store) DeleteAutomation(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM automation WHERE id = ?`, id)
	return err
}

// SpaceWrite writes a key-value revision into `space` table.
func (s *Store) SpaceWrite(space, key string, val any) (int, error) {
	var rev int
	_ = s.SQL.QueryRow(`SELECT COALESCE(MAX(revision), 0) FROM space WHERE space = ? AND key = ?`, space, key).Scan(&rev)
	rev++
	b, _ := json.Marshal(val)
	_, err := s.SQL.Exec(`INSERT OR REPLACE INTO space (space, key, value, revision) VALUES (?, ?, ?, ?)`, space, key, string(b), rev)
	return rev, err
}

func (s *Store) SpaceSync(space string) (map[string]any, error) {
	rows, err := s.SQL.Query(`SELECT key, value FROM space WHERE space = ?`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			var parsed any
			_ = json.Unmarshal([]byte(v), &parsed)
			out[k] = parsed
		}
	}
	return out, rows.Err()
}

// RevertSessionLastTurn removes the last user+assistant turn (or trailing messages
// back to and including the last user message) and stacks them in session_v2.revert
// so UnrevertSession can restore them across restarts.
func (s *Store) RevertSessionLastTurn(sessionID string) (reverted []SessionMessage, remaining []SessionMessage, err error) {
	msgs, err := s.ListMessages(sessionID, false, 10000)
	if err != nil {
		return nil, nil, err
	}
	// Strip trailing idle records from the boundary search, but remove them along with the turn.
	cut := len(msgs)
	for cut > 0 && msgs[cut-1].Type == "idle" {
		cut--
	}
	if cut == 0 {
		return nil, msgs, nil
	}
	// Walk backward to the start of the last turn (last user message, or just the last message).
	start := cut - 1
	for start >= 0 && msgs[start].Type != "user" {
		start--
	}
	if start < 0 {
		start = cut - 1
	}
	toRevert := make([]SessionMessage, len(msgs[start:]))
	copy(toRevert, msgs[start:])

	var stack [][]SessionMessage
	var rawRevert sql.NullString
	_ = s.SQL.QueryRow(`SELECT revert FROM session_v2 WHERE id = ?`, sessionID).Scan(&rawRevert)
	if rawRevert.Valid && rawRevert.String != "" {
		_ = json.Unmarshal([]byte(rawRevert.String), &stack)
	}
	stack = append(stack, toRevert)
	stackBytes, _ := json.Marshal(stack)

	tx, err := s.SQL.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range toRevert {
		if _, err := tx.Exec(`DELETE FROM session_message WHERE id = ? AND session_id = ?`, m.ID, sessionID); err != nil {
			return nil, nil, err
		}
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`UPDATE session_v2 SET revert = ?, time_updated = ? WHERE id = ?`, string(stackBytes), now, sessionID); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	rem := make([]SessionMessage, start)
	copy(rem, msgs[:start])
	return toRevert, rem, nil
}

// UnrevertSession pops the most recently reverted turn from session_v2.revert and restores it.
func (s *Store) UnrevertSession(sessionID string) (restored []SessionMessage, all []SessionMessage, err error) {
	var rawRevert sql.NullString
	if err := s.SQL.QueryRow(`SELECT revert FROM session_v2 WHERE id = ?`, sessionID).Scan(&rawRevert); err != nil {
		return nil, nil, err
	}
	if !rawRevert.Valid || rawRevert.String == "" {
		msgs, err := s.ListMessages(sessionID, false, 10000)
		return nil, msgs, err
	}
	var stack [][]SessionMessage
	if err := json.Unmarshal([]byte(rawRevert.String), &stack); err != nil || len(stack) == 0 {
		msgs, err := s.ListMessages(sessionID, false, 10000)
		return nil, msgs, err
	}
	restored = stack[len(stack)-1]
	stack = stack[:len(stack)-1]
	var nextRevert any
	if len(stack) > 0 {
		b, _ := json.Marshal(stack)
		nextRevert = string(b)
	}
	for _, m := range restored {
		m.SessionID = sessionID
		if err := s.AppendMessage(m); err != nil {
			return nil, nil, err
		}
	}
	_, _ = s.SQL.Exec(`UPDATE session_v2 SET revert = ?, time_updated = ? WHERE id = ?`, nextRevert, time.Now().UnixMilli(), sessionID)
	msgs, err := s.ListMessages(sessionID, false, 10000)
	return restored, msgs, err
}

// ArtifactRecord represents a row in the SQLite `artifact` table.
type ArtifactRecord struct {
	ID          string   `json:"id"`
	ProjectID   string   `json:"projectID"`
	SessionID   string   `json:"sessionID,omitempty"`
	Directory   string   `json:"directory"`
	Provider    string   `json:"provider"`
	Title       string   `json:"title"`
	Entry       string   `json:"entry"`
	URL         string   `json:"url"`
	Visibility  string   `json:"visibility,omitempty"`
	Destination string   `json:"destination,omitempty"`
	Manifest    string   `json:"manifest,omitempty"`
	Time        TimeSpan `json:"time"`
}

func (s *Store) ListArtifacts(projectID, sessionID string) ([]ArtifactRecord, error) {
	q := `SELECT id, project_id, COALESCE(session_id, ''), directory, provider, title, entry, url, COALESCE(visibility, ''), COALESCE(destination, ''), manifest, time_created, time_updated FROM artifact WHERE 1=1`
	var args []any
	if projectID != "" {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
	if sessionID != "" {
		q += ` AND session_id = ?`
		args = append(args, sessionID)
	}
	rows, err := s.SQL.Query(q+` ORDER BY time_updated DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArtifactRecord{}
	for rows.Next() {
		var r ArtifactRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.SessionID, &r.Directory, &r.Provider, &r.Title, &r.Entry, &r.URL, &r.Visibility, &r.Destination, &r.Manifest, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateArtifact(a ArtifactRecord) (ArtifactRecord, error) {
	if a.ID == "" {
		a.ID = NewID("art")
	}
	if a.Provider == "" {
		a.Provider = "local"
	}
	if a.Manifest == "" {
		a.Manifest = `{"spa":false,"bindings":[],"crons":[]}`
	}
	now := time.Now().UnixMilli()
	a.Time = TimeSpan{Created: now, Updated: now}
	_, err := s.SQL.Exec(`INSERT INTO artifact (id, project_id, session_id, directory, provider, title, entry, url, visibility, destination, manifest, time_created, time_updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ProjectID, nullableStr(a.SessionID), a.Directory, a.Provider, a.Title, a.Entry, a.URL, nullableStr(a.Visibility), nullableStr(a.Destination), a.Manifest, now, now)
	return a, err
}

func (s *Store) GetArtifact(id string) (*ArtifactRecord, error) {
	var r ArtifactRecord
	err := s.SQL.QueryRow(`SELECT id, project_id, COALESCE(session_id, ''), directory, provider, title, entry, url, COALESCE(visibility, ''), COALESCE(destination, ''), manifest, time_created, time_updated FROM artifact WHERE id = ?`, id).
		Scan(&r.ID, &r.ProjectID, &r.SessionID, &r.Directory, &r.Provider, &r.Title, &r.Entry, &r.URL, &r.Visibility, &r.Destination, &r.Manifest, &r.Time.Created, &r.Time.Updated)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) UpdateArtifact(id string, title, entry, urlStr, manifest *string) (*ArtifactRecord, error) {
	now := time.Now().UnixMilli()
	if title != nil {
		if _, err := s.SQL.Exec(`UPDATE artifact SET title = ?, time_updated = ? WHERE id = ?`, *title, now, id); err != nil {
			return nil, err
		}
	}
	if entry != nil {
		if _, err := s.SQL.Exec(`UPDATE artifact SET entry = ?, time_updated = ? WHERE id = ?`, *entry, now, id); err != nil {
			return nil, err
		}
	}
	if urlStr != nil {
		if _, err := s.SQL.Exec(`UPDATE artifact SET url = ?, time_updated = ? WHERE id = ?`, *urlStr, now, id); err != nil {
			return nil, err
		}
	}
	if manifest != nil {
		if _, err := s.SQL.Exec(`UPDATE artifact SET manifest = ?, time_updated = ? WHERE id = ?`, *manifest, now, id); err != nil {
			return nil, err
		}
	}
	return s.GetArtifact(id)
}

func (s *Store) DeleteArtifact(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM artifact WHERE id = ?`, id)
	return err
}

// SavePermissionRule persists an "always allow" permission decision to SQLite.
func (s *Store) SavePermissionRule(projectID, action, resource string) (PermissionRuleRecord, error) {
	now := time.Now().UnixMilli()
	id := NewID("prm")
	_, err := s.SQL.Exec(`INSERT INTO permission (id, project_id, action, resource, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?)`,
		id, projectID, action, resource, now, now)
	return PermissionRuleRecord{
		ID:        id,
		ProjectID: projectID,
		Action:    action,
		Resource:  resource,
		Time:      TimeSpan{Created: now, Updated: now},
	}, err
}

// HasPermissionRule reports whether an always-allow rule matches projectID, action, and resource.
func (s *Store) HasPermissionRule(projectID, action, resource string) bool {
	var count int
	_ = s.SQL.QueryRow(`SELECT COUNT(1) FROM permission WHERE project_id = ? AND action = ? AND (resource = ? OR resource = '*')`,
		projectID, action, resource).Scan(&count)
	return count > 0
}

// JobRecord maps to the SQLite `job` table.
type JobRecord struct {
	NotificationID string   `json:"notificationID"`
	ID             string   `json:"id"`
	SessionID      string   `json:"sessionID"`
	Kind           string   `json:"kind"`
	Title          string   `json:"title,omitempty"`
	Status         string   `json:"status"`
	Output         string   `json:"output,omitempty"`
	Error          string   `json:"error,omitempty"`
	Recovery       string   `json:"recovery"`
	Time           TimeSpan `json:"time"`
}

func (s *Store) ListJobs(sessionID string) ([]JobRecord, error) {
	q := `SELECT notification_id, id, session_id, kind, COALESCE(title, ''), status, COALESCE(output, ''), COALESCE(error, ''), recovery, time_created, time_updated FROM job`
	var args []any
	if sessionID != "" {
		q += ` WHERE session_id = ?`
		args = append(args, sessionID)
	}
	rows, err := s.SQL.Query(q+` ORDER BY time_updated DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobRecord{}
	for rows.Next() {
		var r JobRecord
		if err := rows.Scan(&r.NotificationID, &r.ID, &r.SessionID, &r.Kind, &r.Title, &r.Status, &r.Output, &r.Error, &r.Recovery, &r.Time.Created, &r.Time.Updated); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateJob(j JobRecord) (JobRecord, error) {
	if j.ID == "" {
		j.ID = NewID("job")
	}
	if j.NotificationID == "" {
		j.NotificationID = NewID("ntf")
	}
	if j.Kind == "" {
		j.Kind = "task"
	}
	if j.Status == "" {
		j.Status = "queued"
	}
	if j.Recovery == "" {
		j.Recovery = "retry"
	}
	now := time.Now().UnixMilli()
	j.Time = TimeSpan{Created: now, Updated: now}
	_, err := s.SQL.Exec(`INSERT INTO job (notification_id, id, session_id, kind, title, status, output, error, recovery, time_created, time_updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.NotificationID, j.ID, j.SessionID, j.Kind, nullableStr(j.Title), j.Status, nullableStr(j.Output), nullableStr(j.Error), j.Recovery, now, now)
	return j, err
}

func (s *Store) DeleteJob(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM job WHERE id = ? OR notification_id = ?`, id, id)
	return err
}

// InboxRecord maps to the SQLite `session_inbox` table.
type InboxRecord struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionID"`
	Type      string `json:"type"`
	Payload   string `json:"payload"`
	Delivery  string `json:"delivery"`
	Seq       int    `json:"enqueuedSeq"`
	Created   int64  `json:"timeCreated"`
}

func (s *Store) ListInbox(sessionID string) ([]InboxRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, session_id, type, payload, delivery, enqueued_seq, time_created FROM session_inbox WHERE session_id = ? ORDER BY enqueued_seq ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxRecord{}
	for rows.Next() {
		var r InboxRecord
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Type, &r.Payload, &r.Delivery, &r.Seq, &r.Created); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) EnqueueInbox(r InboxRecord) (InboxRecord, error) {
	if r.ID == "" {
		r.ID = NewID("inb")
	}
	if r.Type == "" {
		r.Type = "prompt"
	}
	if r.Delivery == "" {
		r.Delivery = "steer"
	}
	var maxSeq int
	_ = s.SQL.QueryRow(`SELECT COALESCE(MAX(enqueued_seq), 0) FROM session_inbox WHERE session_id = ?`, r.SessionID).Scan(&maxSeq)
	r.Seq = maxSeq + 1
	r.Created = time.Now().UnixMilli()
	_, err := s.SQL.Exec(`INSERT INTO session_inbox (id, session_id, type, payload, delivery, wake_on_restart, enqueued_seq, time_created)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?)`,
		r.ID, r.SessionID, r.Type, r.Payload, r.Delivery, r.Seq, r.Created)
	return r, err
}

func (s *Store) DeleteInbox(sessionID, id string) error {
	_, err := s.SQL.Exec(`DELETE FROM session_inbox WHERE session_id = ? AND id = ?`, sessionID, id)
	return err
}
