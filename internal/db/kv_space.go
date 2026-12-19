package db

import (
	"database/sql"
	"sort"
	"time"
)

// SessionStatsInfo matches OpenCode's /api/experimental/session/stats response.
type SessionStatsInfo struct {
	Range      StatsRange          `json:"range"`
	Sessions   int                 `json:"sessions"`
	Subagents  int                 `json:"subagents"`
	Prompts    int                 `json:"prompts"`
	Steps      int                 `json:"steps"`
	Tokens     TokenUsage          `json:"tokens"`
	Cost       float64             `json:"cost"`
	Tools      StatsTools          `json:"tools"`
	ActiveDays int                 `json:"activeDays"`
	Streak     int                 `json:"streak"`
	Activity   []ActivityDay       `json:"activity"`
	Models     []ModelUsageSummary `json:"models"`
}

type StatsRange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type StatsTools struct {
	Mode   string          `json:"mode"`
	Totals StatsToolTotals `json:"totals"`
	Usage  []StatsToolRow  `json:"usage"`
}

type StatsToolTotals struct {
	Calls      int `json:"calls"`
	Succeeded  int `json:"succeeded"`
	Failed     int `json:"failed"`
	Unfinished int `json:"unfinished"`
}

type StatsToolRow struct {
	Name        string   `json:"name"`
	Calls       int      `json:"calls"`
	Succeeded   int      `json:"succeeded"`
	Failed      int      `json:"failed"`
	DurationP50 *float64 `json:"durationP50,omitempty"`
}

type ActivityDay struct {
	Date  string `json:"date"`
	Steps int    `json:"steps"`
}

type ModelUsageSummary struct {
	Model  ModelRef   `json:"model"`
	Tokens TokenUsage `json:"tokens"`
	Steps  int        `json:"steps"`
	Cost   float64    `json:"cost"`
}

// ComputeSessionStats aggregates session, message, token, cost, and tool statistics.
func (s *Store) ComputeSessionStats(from, to int64, projectID, toolsMode string) (SessionStatsInfo, error) {
	if to == 0 {
		to = time.Now().UnixMilli() + 1
	}
	if toolsMode == "" {
		toolsMode = "detail"
	}
	out := SessionStatsInfo{
		Range: StatsRange{From: from, To: to},
		Tools: StatsTools{
			Mode:  toolsMode,
			Usage: []StatsToolRow{},
		},
		Activity: []ActivityDay{},
		Models:   []ModelUsageSummary{},
	}

	q := `SELECT id, parent_id, cost, tokens_input, tokens_output, tokens_reasoning,
	             tokens_cache_read, tokens_cache_write, time_created
	      FROM session_v2 WHERE time_created >= ? AND time_created < ?`
	args := []any{from, to}
	if projectID != "" {
		q += ` AND project_id = ?`
		args = append(args, projectID)
	}
	rows, err := s.SQL.Query(q, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	dayCounts := map[string]int{}
	var sessionIDs []string
	for rows.Next() {
		var id string
		var parentID sql.NullString
		var cost float64
		var ti, toTok, tr, tcr, tcw, created int64
		if err := rows.Scan(&id, &parentID, &cost, &ti, &toTok, &tr, &tcr, &tcw, &created); err != nil {
			return out, err
		}
		if parentID.Valid && parentID.String != "" {
			out.Subagents++
		} else {
			out.Sessions++
		}
		out.Cost += cost
		out.Tokens.Input += ti
		out.Tokens.Output += toTok
		out.Tokens.Reasoning += tr
		out.Tokens.Cache.Read += tcr
		out.Tokens.Cache.Write += tcw
		sessionIDs = append(sessionIDs, id)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	for _, sid := range sessionIDs {
		msgs, err := s.ListMessages(sid, false, 10000)
		if err != nil {
			continue
		}
		for _, m := range msgs {
			if m.Time.Created < from || m.Time.Created >= to {
				continue
			}
			switch m.Type {
			case "user":
				out.Prompts++
			case "assistant":
				out.Steps++
				day := time.UnixMilli(m.Time.Created).UTC().Format("2006-01-02")
				dayCounts[day]++
			}
		}
	}

	if len(dayCounts) > 0 {
		days := make([]string, 0, len(dayCounts))
		for d := range dayCounts {
			days = append(days, d)
		}
		sort.Strings(days)
		out.ActiveDays = len(days)
		for _, d := range days {
			out.Activity = append(out.Activity, ActivityDay{Date: d, Steps: dayCounts[d]})
		}
		// Compute longest streak of consecutive days.
		best, cur := 0, 0
		var prev time.Time
		for _, d := range days {
			t, err := time.Parse("2006-01-02", d)
			if err != nil {
				continue
			}
			if !prev.IsZero() && t.Sub(prev) == 24*time.Hour {
				cur++
			} else {
				cur = 1
			}
			if cur > best {
				best = cur
			}
			prev = t
		}
		out.Streak = best
	}
	return out, nil
}

// MachineRecord matches experimental machine table rows.
type MachineRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Created int64  `json:"created"`
}

func (s *Store) ListMachines() ([]MachineRecord, error) {
	rows, err := s.SQL.Query(`SELECT id, COALESCE(key, ''), time_created FROM machine ORDER BY time_created ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MachineRecord{}
	for rows.Next() {
		var r MachineRecord
		if err := rows.Scan(&r.ID, &r.Name, &r.Created); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetKV reads a string value from the SQLite `kv` table.
func (s *Store) GetKV(key string) (string, bool) {
	var val string
	if err := s.SQL.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&val); err != nil {
		return "", false
	}
	return val, true
}

// SetKV writes or updates a string value in the SQLite `kv` table.
func (s *Store) SetKV(key, value string) error {
	now := time.Now().UnixMilli()
	_, err := s.SQL.Exec(`INSERT INTO kv (key, value, time_created, time_updated) VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, time_updated = excluded.time_updated`,
		key, value, now, now)
	return err
}
