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
