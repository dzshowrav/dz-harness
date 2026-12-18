package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// CredentialRecord matches OpenCode's /api/credential payload and legacy export format.
type CredentialRecord struct {
	ID            string         `json:"id"`
	IntegrationID string         `json:"integrationID"`
	Label         string         `json:"label"`
	Value         map[string]any `json:"value"`
	ConnectorID   *string        `json:"connectorID,omitempty"`
	MethodID      *string        `json:"methodID,omitempty"`
	Active        bool           `json:"active"`
	Time          TimeSpan       `json:"time"`
}

// ListCredentials returns stored credentials ordered by time_created.
func (s *Store) ListCredentials() ([]CredentialRecord, error) {
	rows, err := s.SQL.Query(`
		SELECT id, COALESCE(integration_id, ''), label, value, connector_id, method_id,
		       COALESCE(active, 0), time_created, time_updated
		FROM credential ORDER BY time_created ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []CredentialRecord{}
	for rows.Next() {
		var rec CredentialRecord
		var valRaw string
		var connID, methID sql.NullString
		var activeInt int
		if err := rows.Scan(&rec.ID, &rec.IntegrationID, &rec.Label, &valRaw, &connID, &methID, &activeInt, &rec.Time.Created, &rec.Time.Updated); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(valRaw), &rec.Value)
		if connID.Valid {
			rec.ConnectorID = &connID.String
		}
		if methID.Valid {
			rec.MethodID = &methID.String
		}
		rec.Active = activeInt != 0
		out = append(out, rec)
	}
	return out, rows.Err()
}

// CreateCredential inserts a new credential, optionally activating it for its integration.
func (s *Store) CreateCredential(rec CredentialRecord) (CredentialRecord, bool, error) {
	var exists int
	if err := s.SQL.QueryRow(`SELECT COUNT(1) FROM credential WHERE id = ?`, rec.ID).Scan(&exists); err == nil && exists > 0 {
		return CredentialRecord{}, true, nil
	}
	if rec.ID == "" {
		rec.ID = NewID("crd")
	}
	now := time.Now().UnixMilli()
	rec.Time = TimeSpan{Created: now, Updated: now}
	valBytes, err := json.Marshal(rec.Value)
	if err != nil {
		return CredentialRecord{}, false, err
	}

	tx, err := s.SQL.Begin()
	if err != nil {
		return CredentialRecord{}, false, err
	}
	defer func() { _ = tx.Rollback() }()

	if rec.Active && rec.IntegrationID != "" {
		_, _ = tx.Exec(`UPDATE credential SET active = 0 WHERE integration_id = ?`, rec.IntegrationID)
	}
	activeInt := 0
	if rec.Active {
		activeInt = 1
	}
	_, err = tx.Exec(`
		INSERT INTO credential (id, integration_id, label, value, connector_id, method_id, active, time_created, time_updated)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, rec.ID, nullableStr(rec.IntegrationID), rec.Label, string(valBytes), rec.ConnectorID, rec.MethodID, activeInt, now, now)
	if err != nil {
		return CredentialRecord{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return CredentialRecord{}, false, err
	}
	return rec, false, nil
}

// ActivateCredential sets a credential as active for its integration.
func (s *Store) ActivateCredential(id string) error {
	var integID sql.NullString
	if err := s.SQL.QueryRow(`SELECT integration_id FROM credential WHERE id = ?`, id).Scan(&integID); err != nil {
		return fmt.Errorf("Credential not found: %s", id)
	}
	tx, err := s.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if integID.Valid && integID.String != "" {
		_, _ = tx.Exec(`UPDATE credential SET active = 0 WHERE integration_id = ?`, integID.String)
	}
	_, err = tx.Exec(`UPDATE credential SET active = 1, time_updated = ? WHERE id = ?`, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteCredential removes a credential by ID.
func (s *Store) DeleteCredential(id string) error {
	res, err := s.SQL.Exec(`DELETE FROM credential WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("Credential not found: %s", id)
	}
	return nil
}
