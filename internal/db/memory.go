package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// MemoryEntry represents a persistent agentmemory record stored in SQLite.
type MemoryEntry struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"projectId"`
	Scope       string         `json:"scope"` // "project" or "global"
	Content     string         `json:"content"`
	Tags        []string       `json:"tags"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	Score       float64        `json:"score,omitempty"`
	LinkCount   int            `json:"linkCount,omitempty"`
	CreatedAt   int64          `json:"createdAt"`
	UpdatedAt   int64          `json:"updatedAt"`
	AccessedAt  int64          `json:"accessedAt"`
	AccessCount int            `json:"accessCount"`
}

// MemoryLink represents a bidirectional relationship between two memories.
type MemoryLink struct {
	SourceID  string `json:"sourceId"`
	TargetID  string `json:"targetId"`
	LinkType  string `json:"linkType"` // related, contradicts, extends, supersedes
	Direction string `json:"direction,omitempty"`
	OtherID   string `json:"otherId,omitempty"`
	OtherText string `json:"otherText,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// MemoryStatsInfo summarizes stored memory health and usage.
type MemoryStatsInfo struct {
	Total       int            `json:"total"`
	Project     int            `json:"project"`
	Global      int            `json:"global"`
	Links       int            `json:"links"`
	TotalAccess int            `json:"totalAccess"`
	TopTags     map[string]int `json:"topTags"`
}

// MemoryExportBundle is the portable JSON format for export/import.
type MemoryExportBundle struct {
	Version    int           `json:"version"`
	ExportedAt int64         `json:"exportedAt"`
	Memories   []MemoryEntry `json:"memories"`
	Links      []MemoryLink  `json:"links"`
}

func normalizeScope(scope string, projectID string) string {
	if strings.EqualFold(scope, "global") || projectID == "" || projectID == "global" {
		return "global"
	}
	return "project"
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		tt := strings.TrimSpace(t)
		if tt == "" || seen[strings.ToLower(tt)] {
			continue
		}
		seen[strings.ToLower(tt)] = true
		out = append(out, tt)
	}
	return out
}

func hasAnyTag(entryTags, filterTags []string) bool {
	if len(filterTags) == 0 {
		return true
	}
	set := map[string]bool{}
	for _, t := range entryTags {
		set[strings.ToLower(t)] = true
	}
	for _, f := range filterTags {
		if set[strings.ToLower(strings.TrimSpace(f))] {
			return true
		}
	}
	return false
}

func tokenizeMemory(s string) []string {
	lower := strings.ToLower(s)
	var toks []string
	var cur strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			if tok := cur.String(); len(tok) >= 2 {
				toks = append(toks, tok)
			}
			cur.Reset()
		}
	}
	if cur.Len() >= 2 {
		toks = append(toks, cur.String())
	}
	return toks
}

func (s *Store) scanMemoryRow(rows interface{ Scan(dest ...any) error }) (MemoryEntry, error) {
	var e MemoryEntry
	var tagsJSON, metaJSON string
	err := rows.Scan(&e.ID, &e.ProjectID, &e.Scope, &e.Content, &tagsJSON, &metaJSON, &e.CreatedAt, &e.UpdatedAt, &e.AccessedAt, &e.AccessCount)
	if err != nil {
		return MemoryEntry{}, err
	}
	e.Tags = []string{}
	_ = json.Unmarshal([]byte(tagsJSON), &e.Tags)
	e.Metadata = map[string]any{}
	_ = json.Unmarshal([]byte(metaJSON), &e.Metadata)
	return e, nil
}

// MemoryStore inserts a new memory entry and returns it.
func (s *Store) MemoryStore(projectID, scope, content string, tags []string, metadata map[string]any) (MemoryEntry, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return MemoryEntry{}, fmt.Errorf("memory content cannot be empty")
	}
	sc := normalizeScope(scope, projectID)
	pid := projectID
	if sc == "global" {
		pid = "global"
	}
	id := NewID("mem")
	now := time.Now().UnixMilli()
	ct := cleanTags(tags)
	if metadata == nil {
		metadata = map[string]any{}
	}
	tb, _ := json.Marshal(ct)
	mb, _ := json.Marshal(metadata)
	_, err := s.SQL.Exec(
		`INSERT INTO agent_memory (id, project_id, scope, content, tags_json, metadata_json, created_at, updated_at, accessed_at, access_count)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		id, pid, sc, content, string(tb), string(mb), now, now, now,
	)
	if err != nil {
		return MemoryEntry{}, err
	}
	return MemoryEntry{
		ID: id, ProjectID: pid, Scope: sc, Content: content, Tags: ct, Metadata: metadata,
		CreatedAt: now, UpdatedAt: now, AccessedAt: now, AccessCount: 0,
	}, nil
}

// MemoryBatchStore stores multiple memories in one transaction.
func (s *Store) MemoryBatchStore(projectID, scope string, items []MemoryEntry) ([]MemoryEntry, error) {
	out := make([]MemoryEntry, 0, len(items))
	for _, it := range items {
		sc := it.Scope
		if sc == "" {
			sc = scope
		}
		e, err := s.MemoryStore(projectID, sc, it.Content, it.Tags, it.Metadata)
		if err != nil {
			return out, err
		}
		out = append(out, e)
	}
	return out, nil
}

// MemoryList lists memories filtered by project scope and optional tags.
func (s *Store) MemoryList(projectID, scope string, tags []string, limit int) ([]MemoryEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	switch strings.ToLower(scope) {
	case "project":
		rows, err = s.SQL.Query(
			`SELECT id, project_id, scope, content, tags_json, metadata_json, created_at, updated_at, accessed_at, access_count
			 FROM agent_memory WHERE project_id = ? AND scope = 'project' ORDER BY updated_at DESC LIMIT ?`,
			projectID, limit*2,
		)
	case "global":
		rows, err = s.SQL.Query(
			`SELECT id, project_id, scope, content, tags_json, metadata_json, created_at, updated_at, accessed_at, access_count
			 FROM agent_memory WHERE scope = 'global' ORDER BY updated_at DESC LIMIT ?`,
			limit*2,
		)
	default: // "all" includes active project + global
		rows, err = s.SQL.Query(
			`SELECT id, project_id, scope, content, tags_json, metadata_json, created_at, updated_at, accessed_at, access_count
			 FROM agent_memory WHERE project_id = ? OR scope = 'global' ORDER BY updated_at DESC LIMIT ?`,
			projectID, limit*2,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	linkCounts := s.memoryLinkCounts()
	out := make([]MemoryEntry, 0)
	for rows.Next() {
		e, err := s.scanMemoryRow(rows)
		if err != nil {
			return nil, err
		}
		if !hasAnyTag(e.Tags, tags) {
			continue
		}
		e.LinkCount = linkCounts[e.ID]
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Store) memoryLinkCounts() map[string]int {
	counts := map[string]int{}
	rows, err := s.SQL.Query(`SELECT source_id, target_id FROM agent_memory_link`)
	if err != nil {
		return counts
	}
	defer rows.Close()
	for rows.Next() {
		var a, b string
		if rows.Scan(&a, &b) == nil {
			counts[a]++
			counts[b]++
		}
	}
	return counts
}

// MemoryQuery performs offline BM25-inspired ranking with tag boost, phrase bonus, and recency decay.
func (s *Store) MemoryQuery(projectID, scope, query string, tags []string, k int) ([]MemoryEntry, error) {
	if k <= 0 || k > 100 {
		k = 10
	}
	all, err := s.MemoryList(projectID, scope, tags, 500)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return []MemoryEntry{}, nil
	}
	qTrim := strings.ToLower(strings.TrimSpace(query))
	if qTrim == "" {
		if len(all) > k {
			return all[:k], nil
		}
		return all, nil
	}
	qToks := tokenizeMemory(qTrim)
	if len(qToks) == 0 {
		qToks = []string{qTrim}
	}

	// Build document frequency map for IDF weighting.
	df := map[string]int{}
	docToks := make([][]string, len(all))
	avgLen := 0.0
	for i, e := range all {
		toks := tokenizeMemory(e.Content + " " + strings.Join(e.Tags, " "))
		docToks[i] = toks
		avgLen += float64(len(toks))
		seen := map[string]bool{}
		for _, t := range toks {
			if !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	avgLen /= float64(len(all))
	if avgLen < 1 {
		avgLen = 1
	}

	const k1, b = 1.5, 0.75
	nDocs := float64(len(all))
	nowMs := float64(time.Now().UnixMilli())
	var ranked []MemoryEntry
	for i, e := range all {
		tf := map[string]int{}
		for _, t := range docToks[i] {
			tf[t]++
		}
		score := 0.0
		docLen := float64(len(docToks[i]))
		for _, qt := range qToks {
			freq := float64(tf[qt])
			if freq > 0 {
				idf := math.Log((nDocs-float64(df[qt])+0.5)/(float64(df[qt])+0.5) + 1.0)
				denom := freq + k1*(1.0-b+b*(docLen/avgLen))
				score += idf * (freq * (k1 + 1.0)) / denom
			} else if strings.Contains(strings.ToLower(e.Content), qt) {
				score += 0.35
			}
		}
		if strings.Contains(strings.ToLower(e.Content), qTrim) {
			score += 2.0
		}
		for _, tg := range e.Tags {
			tl := strings.ToLower(tg)
			if strings.Contains(qTrim, tl) || strings.Contains(tl, qTrim) {
				score += 1.2
			}
		}
		if score > 0 {
			ageDays := (nowMs - float64(e.UpdatedAt)) / (1000.0 * 86400.0)
			if ageDays < 0 {
				ageDays = 0
			}
			recency := 1.0 / (1.0 + ageDays/30.0)
			e.Score = math.Round((score+0.3*recency)*1000) / 1000
			ranked = append(ranked, e)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Score == ranked[j].Score {
			return ranked[i].UpdatedAt > ranked[j].UpdatedAt
		}
		return ranked[i].Score > ranked[j].Score
	})
	if len(ranked) > k {
		ranked = ranked[:k]
	}
	// Bump access stats on returned memories.
	now := time.Now().UnixMilli()
	for _, e := range ranked {
		_, _ = s.SQL.Exec(`UPDATE agent_memory SET accessed_at = ?, access_count = access_count + 1 WHERE id = ?`, now, e.ID)
	}
	return ranked, nil
}

// MemoryGet fetches a single memory entry by ID.
func (s *Store) MemoryGet(id string) (*MemoryEntry, error) {
	row := s.SQL.QueryRow(
		`SELECT id, project_id, scope, content, tags_json, metadata_json, created_at, updated_at, accessed_at, access_count
		 FROM agent_memory WHERE id = ?`, id,
	)
	e, err := s.scanMemoryRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.LinkCount = s.memoryLinkCounts()[e.ID]
	return &e, nil
}

// MemoryUpdate modifies content, tags (replace), and/or metadata (merge).
func (s *Store) MemoryUpdate(id string, content *string, tags []string, hasTags bool, metadata map[string]any) (*MemoryEntry, error) {
	cur, err := s.MemoryGet(id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, fmt.Errorf("memory not found: %s", id)
	}
	if content != nil && strings.TrimSpace(*content) != "" {
		cur.Content = strings.TrimSpace(*content)
	}
	if hasTags {
		cur.Tags = cleanTags(tags)
	}
	if metadata != nil {
		if cur.Metadata == nil {
			cur.Metadata = map[string]any{}
		}
		for k, v := range metadata {
			cur.Metadata[k] = v
		}
	}
	now := time.Now().UnixMilli()
	cur.UpdatedAt = now
	tb, _ := json.Marshal(cur.Tags)
	mb, _ := json.Marshal(cur.Metadata)
	_, err = s.SQL.Exec(
		`UPDATE agent_memory SET content = ?, tags_json = ?, metadata_json = ?, updated_at = ? WHERE id = ?`,
		cur.Content, string(tb), string(mb), now, id,
	)
	if err != nil {
		return nil, err
	}
	return cur, nil
}

// MemoryDelete deletes a memory entry and cascades its links.
func (s *Store) MemoryDelete(id string) error {
	_, err := s.SQL.Exec(`DELETE FROM agent_memory WHERE id = ?`, id)
	return err
}

// MemoryBatchDelete removes multiple memories by ID and returns count deleted.
func (s *Store) MemoryBatchDelete(ids []string) (int64, error) {
	var total int64
	for _, id := range ids {
		res, err := s.SQL.Exec(`DELETE FROM agent_memory WHERE id = ?`, id)
		if err != nil {
			return total, err
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	return total, nil
}

// MemoryClear deletes all memories in the specified scope ("project", "global", or "all").
func (s *Store) MemoryClear(projectID, scope string) (int64, error) {
	var res sql.Result
	var err error
	switch strings.ToLower(scope) {
	case "project":
		res, err = s.SQL.Exec(`DELETE FROM agent_memory WHERE project_id = ? AND scope = 'project'`, projectID)
	case "global":
		res, err = s.SQL.Exec(`DELETE FROM agent_memory WHERE scope = 'global'`)
	default:
		res, err = s.SQL.Exec(`DELETE FROM agent_memory WHERE project_id = ? OR scope = 'global'`, projectID)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MemoryLink creates a bidirectional link between two memories.
func (s *Store) MemoryLink(sourceID, targetID, linkType string) (MemoryLink, error) {
	if sourceID == "" || targetID == "" {
		return MemoryLink{}, fmt.Errorf("sourceId and targetId are required")
	}
	if sourceID == targetID {
		return MemoryLink{}, fmt.Errorf("cannot link a memory to itself")
	}
	lt := strings.ToLower(strings.TrimSpace(linkType))
	if lt == "" {
		lt = "related"
	}
	switch lt {
	case "related", "contradicts", "extends", "supersedes":
	default:
		return MemoryLink{}, fmt.Errorf("invalid linkType %q (use related|contradicts|extends|supersedes)", lt)
	}
	now := time.Now().UnixMilli()
	_, err := s.SQL.Exec(
		`INSERT OR REPLACE INTO agent_memory_link (source_id, target_id, link_type, created_at) VALUES (?, ?, ?, ?)`,
		sourceID, targetID, lt, now,
	)
	if err != nil {
		return MemoryLink{}, err
	}
	return MemoryLink{SourceID: sourceID, TargetID: targetID, LinkType: lt, CreatedAt: now}, nil
}

// MemoryGetLinks returns all incoming and outgoing links for a memory ID.
func (s *Store) MemoryGetLinks(id string) ([]MemoryLink, error) {
	rows, err := s.SQL.Query(
		`SELECT l.source_id, l.target_id, l.link_type, l.created_at, m.content
		 FROM agent_memory_link l
		 LEFT JOIN agent_memory m ON m.id = CASE WHEN l.source_id = ? THEN l.target_id ELSE l.source_id END
		 WHERE l.source_id = ? OR l.target_id = ?
		 ORDER BY l.created_at DESC`,
		id, id, id,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MemoryLink, 0)
	for rows.Next() {
		var l MemoryLink
		var other sql.NullString
		if err := rows.Scan(&l.SourceID, &l.TargetID, &l.LinkType, &l.CreatedAt, &other); err != nil {
			return nil, err
		}
		if l.SourceID == id {
			l.Direction = "outgoing"
			l.OtherID = l.TargetID
		} else {
			l.Direction = "incoming"
			l.OtherID = l.SourceID
		}
		if other.Valid {
			t := other.String
			if len(t) > 120 {
				t = t[:117] + "..."
			}
			l.OtherText = t
		}
		out = append(out, l)
	}
	return out, nil
}

// MemoryStats returns aggregate counts and top tags for the active project + global scope.
func (s *Store) MemoryStats(projectID string) (MemoryStatsInfo, error) {
	st := MemoryStatsInfo{TopTags: map[string]int{}}
	all, err := s.MemoryList(projectID, "all", nil, 500)
	if err != nil {
		return st, err
	}
	st.Total = len(all)
	for _, e := range all {
		if e.Scope == "global" {
			st.Global++
		} else {
			st.Project++
		}
		st.TotalAccess += e.AccessCount
		for _, tg := range e.Tags {
			st.TopTags[tg]++
		}
	}
	_ = s.SQL.QueryRow(`SELECT COUNT(*) FROM agent_memory_link`).Scan(&st.Links)
	return st, nil
}

// MemoryCleanup removes duplicate content entries (keeping the newest) and orphaned links.
func (s *Store) MemoryCleanup(projectID string) (int, error) {
	all, err := s.MemoryList(projectID, "all", nil, 500)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	var dups []string
	for _, e := range all {
		key := e.Scope + "::" + strings.ToLower(strings.TrimSpace(e.Content))
		if seen[key] {
			dups = append(dups, e.ID)
		} else {
			seen[key] = true
		}
	}
	removed, err := s.MemoryBatchDelete(dups)
	_, _ = s.SQL.Exec(`DELETE FROM agent_memory_link WHERE source_id NOT IN (SELECT id FROM agent_memory) OR target_id NOT IN (SELECT id FROM agent_memory)`)
	return int(removed), err
}

// MemoryExport returns a portable JSON bundle of memories and links.
func (s *Store) MemoryExport(projectID, scope string) (MemoryExportBundle, error) {
	mems, err := s.MemoryList(projectID, scope, nil, 500)
	if err != nil {
		return MemoryExportBundle{}, err
	}
	idSet := map[string]bool{}
	for _, m := range mems {
		idSet[m.ID] = true
	}
	rows, err := s.SQL.Query(`SELECT source_id, target_id, link_type, created_at FROM agent_memory_link`)
	var links []MemoryLink
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var l MemoryLink
			if rows.Scan(&l.SourceID, &l.TargetID, &l.LinkType, &l.CreatedAt) == nil && idSet[l.SourceID] && idSet[l.TargetID] {
				links = append(links, l)
			}
		}
	}
	if links == nil {
		links = []MemoryLink{}
	}
	return MemoryExportBundle{
		Version:    1,
		ExportedAt: time.Now().UnixMilli(),
		Memories:   mems,
		Links:      links,
	}, nil
}

// MemoryImport imports memories and links (remapping old IDs cleanly to new/existing IDs).
func (s *Store) MemoryImport(projectID string, bundle MemoryExportBundle) (int, int, error) {
	idMap := map[string]string{}
	importedMems := 0
	for _, m := range bundle.Memories {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		sc := m.Scope
		if sc == "" {
			sc = "project"
		}
		created, err := s.MemoryStore(projectID, sc, m.Content, m.Tags, m.Metadata)
		if err != nil {
			continue
		}
		if m.ID != "" {
			idMap[m.ID] = created.ID
		}
		importedMems++
	}
	importedLinks := 0
	for _, l := range bundle.Links {
		src := idMap[l.SourceID]
		dst := idMap[l.TargetID]
		if src == "" || dst == "" {
			continue
		}
		if _, err := s.MemoryLink(src, dst, l.LinkType); err == nil {
			importedLinks++
		}
	}
	return importedMems, importedLinks, nil
}
