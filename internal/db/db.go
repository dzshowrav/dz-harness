package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database connection for opencode.db.
type Store struct {
	SQL  *sql.DB
	Path string
}

// Open opens (or creates) the SQLite database at dbPath and applies the full v2 schema.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, err
		}
	}
	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	} else {
		dsn = ":memory:?_pragma=foreign_keys(1)"
	}
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	s := &Store{SQL: conn, Path: dbPath}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("database migration failed: %w", err)
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.SQL == nil {
		return nil
	}
	return s.SQL.Close()
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS "migration" (id TEXT PRIMARY KEY, time_completed INTEGER NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS account (
			id text PRIMARY KEY,
			email text NOT NULL,
			url text NOT NULL,
			access_token text NOT NULL,
			refresh_token text NOT NULL,
			token_expiry integer,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS account_state (
			id integer PRIMARY KEY,
			active_account_id text,
			active_org_id text,
			CONSTRAINT fk_account_state_active_account_id_account_id_fk FOREIGN KEY (active_account_id) REFERENCES account(id) ON DELETE SET NULL
		);`,
		`CREATE TABLE IF NOT EXISTS control_account (
			email text NOT NULL,
			url text NOT NULL,
			access_token text NOT NULL,
			refresh_token text NOT NULL,
			token_expiry integer,
			active integer NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			CONSTRAINT control_account_pk PRIMARY KEY(email, url)
		);`,
		`CREATE TABLE IF NOT EXISTS project (
			id text PRIMARY KEY,
			worktree text NOT NULL,
			vcs text,
			name text,
			icon_url text,
			icon_url_override text,
			icon_color text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			time_initialized integer,
			time_active integer DEFAULT 0 NOT NULL,
			time_archived integer,
			sandboxes text NOT NULL,
			commands text
		);`,
		`CREATE TABLE IF NOT EXISTS project_directory (
			project_id text NOT NULL,
			directory text NOT NULL,
			type text,
			strategy text,
			time_created integer NOT NULL,
			CONSTRAINT project_directory_pk PRIMARY KEY(project_id, directory),
			CONSTRAINT fk_project_directory_project_id_project_id_fk FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS worktree (
			project_id text NOT NULL,
			directory text NOT NULL,
			strategy text,
			time_created integer NOT NULL,
			CONSTRAINT worktree_pk PRIMARY KEY(project_id, directory),
			CONSTRAINT fk_worktree_project_id_project_id_fk FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS workspace (
			id text PRIMARY KEY,
			provider text NOT NULL,
			binding text,
			created_at integer NOT NULL,
			last_used_at integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS session_v2 (
			id text PRIMARY KEY,
			project_id text NOT NULL,
			workspace_id text,
			parent_id text,
			fork_session_id text,
			fork_boundary text,
			slug text NOT NULL,
			directory text NOT NULL,
			path text,
			title text,
			version text NOT NULL,
			share_url text,
			summary_additions integer,
			summary_deletions integer,
			summary_files integer,
			summary_diffs text,
			metadata text,
			cost real DEFAULT 0 NOT NULL,
			tokens_input integer DEFAULT 0 NOT NULL,
			tokens_output integer DEFAULT 0 NOT NULL,
			tokens_reasoning integer DEFAULT 0 NOT NULL,
			tokens_cache_read integer DEFAULT 0 NOT NULL,
			tokens_cache_write integer DEFAULT 0 NOT NULL,
			revert text,
			permission text,
			agent text,
			model text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			time_busy integer,
			time_idle integer,
			time_viewed integer,
			idle_outcome text,
			time_compacting integer,
			time_archived integer,
			time_suspended integer,
			resume_attempts integer DEFAULT 0 NOT NULL,
			CONSTRAINT fk_session_v2_project_id_project_id_fk FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS session_message (
			id text PRIMARY KEY,
			session_id text NOT NULL,
			type text NOT NULL,
			seq integer NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			data text NOT NULL,
			CONSTRAINT fk_session_message_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS session_part (
			message_id text NOT NULL,
			session_id text NOT NULL,
			ordinal integer NOT NULL,
			type text NOT NULL,
			call_id text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			data text NOT NULL,
			CONSTRAINT session_part_pk PRIMARY KEY(message_id, ordinal),
			CONSTRAINT fk_session_part_message_id_session_message_id_fk FOREIGN KEY (message_id) REFERENCES session_message(id) ON DELETE CASCADE,
			CONSTRAINT fk_session_part_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS session_inbox (
			id text PRIMARY KEY,
			session_id text NOT NULL,
			type text NOT NULL,
			payload text NOT NULL,
			delivery text NOT NULL,
			wake_on_restart integer DEFAULT false NOT NULL,
			enqueued_seq integer NOT NULL,
			time_created integer NOT NULL,
			CONSTRAINT fk_session_inbox_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS blob (
			hash text PRIMARY KEY,
			mime text NOT NULL,
			bytes integer NOT NULL,
			width integer,
			height integer,
			data blob NOT NULL,
			time_created integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS blob_ref (
			session_id text NOT NULL,
			message_id text NOT NULL,
			hash text NOT NULL,
			seq integer NOT NULL,
			CONSTRAINT blob_ref_pk PRIMARY KEY(session_id, message_id, hash),
			CONSTRAINT fk_blob_ref_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE,
			CONSTRAINT fk_blob_ref_hash_blob_hash_fk FOREIGN KEY (hash) REFERENCES blob(hash) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS blob_v2 (
			id text PRIMARY KEY,
			session_id text,
			hash text NOT NULL,
			mime text NOT NULL,
			bytes integer NOT NULL,
			name text,
			width integer,
			height integer,
			duration_ms integer,
			metadata text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS blob_ref_v2 (
			session_id text NOT NULL,
			message_id text NOT NULL,
			blob_id text NOT NULL,
			seq integer NOT NULL,
			CONSTRAINT blob_ref_v2_pk PRIMARY KEY(session_id, message_id, blob_id),
			CONSTRAINT fk_blob_ref_v2_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE,
			CONSTRAINT fk_blob_ref_v2_blob_id_blob_v2_id_fk FOREIGN KEY (blob_id) REFERENCES blob_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS session_asset (
			id text PRIMARY KEY,
			session_id text NOT NULL,
			message_id text NOT NULL,
			seq integer NOT NULL,
			position integer NOT NULL,
			call_id text,
			source text NOT NULL,
			type text NOT NULL,
			mime text NOT NULL,
			name text,
			key text NOT NULL,
			blob_id text,
			path text,
			environment_id text,
			bytes integer,
			width integer,
			height integer,
			duration_ms integer,
			text text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			CONSTRAINT fk_session_asset_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE,
			CONSTRAINT fk_session_asset_blob_id_blob_v2_id_fk FOREIGN KEY (blob_id) REFERENCES blob_v2(id) ON DELETE SET NULL
		);`,
		`CREATE TABLE IF NOT EXISTS instruction_blob (
			hash text PRIMARY KEY,
			value text
		);`,
		`CREATE TABLE IF NOT EXISTS instruction_entry (
			session_id text NOT NULL,
			key text NOT NULL,
			value text,
			removed integer DEFAULT false NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			CONSTRAINT instruction_entry_pk PRIMARY KEY(session_id, key),
			CONSTRAINT fk_instruction_entry_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS instruction_state (
			session_id text PRIMARY KEY,
			epoch_start integer NOT NULL,
			through_seq integer NOT NULL,
			initial_values text NOT NULL,
			current_values text NOT NULL,
			CONSTRAINT fk_instruction_state_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS codemode_repl_blob (
			hash text PRIMARY KEY,
			bytes integer NOT NULL,
			data blob NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS codemode_repl_blob_ref (
			session_id text NOT NULL,
			hash text NOT NULL,
			CONSTRAINT codemode_repl_blob_ref_pk PRIMARY KEY(session_id, hash),
			CONSTRAINT fk_codemode_repl_blob_ref_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS codemode_repl_session (
			session_id text PRIMARY KEY,
			visible_seq integer NOT NULL,
			root_blob blob NOT NULL,
			bytes integer NOT NULL,
			metadata text,
			time_updated integer NOT NULL,
			CONSTRAINT fk_codemode_repl_session_session_id_session_v2_id_fk FOREIGN KEY (session_id) REFERENCES session_v2(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS artifact (
			id text PRIMARY KEY,
			project_id text NOT NULL,
			session_id text,
			directory text NOT NULL,
			provider text NOT NULL,
			title text NOT NULL,
			entry text NOT NULL,
			url text NOT NULL,
			visibility text,
			destination text,
			manifest text DEFAULT '{"spa":false,"bindings":[],"crons":[]}' NOT NULL,
			receipt text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS automation (
			id text PRIMARY KEY,
			project_id text NOT NULL,
			session_id text,
			directory text NOT NULL,
			name text NOT NULL,
			trigger text NOT NULL,
			tz text NOT NULL,
			action text NOT NULL,
			status text DEFAULT 'active' NOT NULL,
			next_due_at integer,
			expires_at integer,
			run_count integer DEFAULT 0 NOT NULL,
			failures integer DEFAULT 0 NOT NULL,
			last_run_at integer,
			last_message_id text,
			last_outcome text,
			last_output text,
			timeout text,
			retry_at integer,
			state text,
			event_position text,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS credential (
			id text PRIMARY KEY,
			integration_id text,
			label text NOT NULL,
			value text NOT NULL,
			connector_id text,
			method_id text,
			active integer,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS env_secret (
			id text PRIMARY KEY,
			name text NOT NULL,
			scope text NOT NULL,
			scope_key text NOT NULL,
			project_id text,
			value text NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			CONSTRAINT fk_env_secret_project_id_project_id_fk FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS event_sequence (
			aggregate_id text PRIMARY KEY,
			seq integer NOT NULL,
			owner_id text
		);`,
		`CREATE TABLE IF NOT EXISTS event (
			id text PRIMARY KEY,
			aggregate_id text NOT NULL,
			seq integer NOT NULL,
			created integer DEFAULT 0 NOT NULL,
			type text NOT NULL,
			data text NOT NULL,
			CONSTRAINT fk_event_aggregate_id_event_sequence_aggregate_id_fk FOREIGN KEY (aggregate_id) REFERENCES event_sequence(aggregate_id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS job (
			notification_id text PRIMARY KEY,
			id text NOT NULL,
			session_id text NOT NULL,
			child_session_id text,
			kind text NOT NULL,
			title text,
			status text NOT NULL,
			output text,
			error text,
			recovery text NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS kv (
			key text PRIMARY KEY,
			value text NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS machine (
			id text PRIMARY KEY,
			key text,
			time_created integer NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS permission (
			id text PRIMARY KEY,
			project_id text NOT NULL,
			action text NOT NULL,
			resource text NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			CONSTRAINT fk_permission_project_id_project_id_fk FOREIGN KEY (project_id) REFERENCES project(id) ON DELETE CASCADE
		);`,
		`CREATE TABLE IF NOT EXISTS space (
			space text NOT NULL,
			key text NOT NULL,
			value text,
			revision integer NOT NULL,
			CONSTRAINT space_pk PRIMARY KEY(space, key)
		);`,
		`CREATE TABLE IF NOT EXISTS agent_memory (
			id text PRIMARY KEY,
			project_id text NOT NULL,
			scope text NOT NULL DEFAULT 'project',
			content text NOT NULL,
			tags_json text NOT NULL DEFAULT '[]',
			metadata_json text NOT NULL DEFAULT '{}',
			created_at integer NOT NULL,
			updated_at integer NOT NULL,
			accessed_at integer NOT NULL,
			access_count integer NOT NULL DEFAULT 0
		);`,
		`CREATE INDEX IF NOT EXISTS idx_agent_memory_project ON agent_memory(project_id, scope);`,
		`CREATE TABLE IF NOT EXISTS agent_memory_link (
			source_id text NOT NULL,
			target_id text NOT NULL,
			link_type text NOT NULL DEFAULT 'related',
			created_at integer NOT NULL,
			PRIMARY KEY (source_id, target_id, link_type),
			CONSTRAINT fk_mem_link_src FOREIGN KEY (source_id) REFERENCES agent_memory(id) ON DELETE CASCADE,
			CONSTRAINT fk_mem_link_dst FOREIGN KEY (target_id) REFERENCES agent_memory(id) ON DELETE CASCADE
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.SQL.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}
