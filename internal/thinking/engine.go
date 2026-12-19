package thinking

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/provider"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// ThoughtRecord represents a single sequentialthinking step.
type ThoughtRecord struct {
	Thought           string `json:"thought"`
	ThoughtNumber     int    `json:"thoughtNumber"`
	TotalThoughts     int    `json:"totalThoughts"`
	NextThoughtNeeded bool   `json:"nextThoughtNeeded"`
	IsRevision        bool   `json:"isRevision,omitempty"`
	RevisesThought    int    `json:"revisesThought,omitempty"`
	BranchFromThought int    `json:"branchFromThought,omitempty"`
	BranchID          string `json:"branchId,omitempty"`
	NeedsMoreThoughts bool   `json:"needsMoreThoughts,omitempty"`
	Timestamp         int64  `json:"timestamp"`
}

// SessionState holds the ordered thought history and named branches for a session.
type SessionState struct {
	History  []ThoughtRecord            `json:"history"`
	Branches map[string][]ThoughtRecord `json:"branches"`
}

// StepResult matches the official sequentialthinking MCP response payload.
type StepResult struct {
	ThoughtNumber        int      `json:"thoughtNumber"`
	TotalThoughts        int      `json:"totalThoughts"`
	NextThoughtNeeded    bool     `json:"nextThoughtNeeded"`
	Branches             []string `json:"branches"`
	ThoughtHistoryLength int      `json:"thoughtHistoryLength"`
}

// Engine manages per-session sequential-thinking chains with optional SQLite kv persistence.
type Engine struct {
	mu       sync.Mutex
	store    *db.Store
	sessions map[string]*SessionState
}

// NewEngine creates a sequential-thinking engine backed by store (optional).
func NewEngine(store *db.Store) *Engine {
	return &Engine{
		store:    store,
		sessions: map[string]*SessionState{},
	}
}

// Spec returns the exact sequentialthinking ToolSpec matching the official schema.
func Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Name: "sequentialthinking",
		Description: `A detailed tool for dynamic and reflective problem-solving through thoughts.
Each thought can build on, question, or revise previous insights as understanding deepens.

When to use this tool:
- Breaking down complex problems into steps
- Planning and design with room for revision
- Analysis that might need course correction
- Problems where the full scope might not be clear initially
- Tasks that need to maintain context over multiple steps
- Situations where irrelevant information needs to be filtered out

You should:
1. Estimate totalThoughts up front and adjust it up or down as you go; thoughtNumber may exceed it
2. Question or revise earlier thoughts (isRevision with revisesThought), or branch (branchFromThought with branchId)
3. Express uncertainty, and ignore information irrelevant to the current step
4. Generate a solution hypothesis, verify it against the earlier steps, and repeat until satisfied
5. Set nextThoughtNeeded to false only when truly done and a satisfactory answer is reached`,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"thought": map[string]any{
					"type":        "string",
					"description": "Your current thinking step",
				},
				"nextThoughtNeeded": map[string]any{
					"type":        []string{"boolean", "string"},
					"description": "Whether another thought step is needed",
				},
				"thoughtNumber": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Current thought number (numeric value, e.g., 1, 2, 3)",
				},
				"totalThoughts": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Estimated total thoughts needed (numeric value, e.g., 5, 10)",
				},
				"isRevision": map[string]any{
					"type":        []string{"boolean", "string"},
					"description": "Whether this revises previous thinking",
				},
				"revisesThought": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Which thought is being reconsidered",
				},
				"branchFromThought": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"description": "Branching point thought number",
				},
				"branchId": map[string]any{
					"type":        "string",
					"description": "Branch identifier",
				},
				"needsMoreThoughts": map[string]any{
					"type":        []string{"boolean", "string"},
					"description": "If more thoughts are needed",
				},
			},
			"required": []string{"thought", "nextThoughtNeeded", "thoughtNumber", "totalThoughts"},
		},
	}
}

func parseBoolish(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(strings.ToLower(x)))
		if err != nil {
			return false, fmt.Errorf("invalid boolean string %q", x)
		}
		return b, nil
	default:
		return false, fmt.Errorf("expected boolean")
	}
}

func parseIntish(v any) (int, error) {
	switch x := v.(type) {
	case int:
		return x, nil
	case int64:
		return int(x), nil
	case float64:
		return int(x), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, err
		}
		return n, nil
	default:
		return 0, fmt.Errorf("expected integer")
	}
}

func (e *Engine) getOrLoadLocked(sessionID string) *SessionState {
	if sessionID == "" {
		sessionID = "default"
	}
	if st, ok := e.sessions[sessionID]; ok {
		return st
	}
	st := &SessionState{
		History:  []ThoughtRecord{},
		Branches: map[string][]ThoughtRecord{},
	}
	if e.store != nil {
		if raw, ok := e.store.GetKV("seqthink:" + sessionID); ok && raw != "" {
			_ = json.Unmarshal([]byte(raw), st)
			if st.Branches == nil {
				st.Branches = map[string][]ThoughtRecord{}
			}
		}
	}
	e.sessions[sessionID] = st
	return st
}

func (e *Engine) persistLocked(sessionID string, st *SessionState) {
	if e.store == nil {
		return
	}
	if sessionID == "" {
		sessionID = "default"
	}
	if b, err := json.Marshal(st); err == nil {
		_ = e.store.SetKV("seqthink:"+sessionID, string(b))
	}
}

// State returns a snapshot of the thought history and branches for sessionID.
func (e *Engine) State(sessionID string) SessionState {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.getOrLoadLocked(sessionID)
	hist := make([]ThoughtRecord, len(st.History))
	copy(hist, st.History)
	br := make(map[string][]ThoughtRecord, len(st.Branches))
	for k, v := range st.Branches {
		cp := make([]ThoughtRecord, len(v))
		copy(cp, v)
		br[k] = cp
	}
	return SessionState{History: hist, Branches: br}
}

// Clear resets the thought chain for sessionID.
func (e *Engine) Clear(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := &SessionState{History: []ThoughtRecord{}, Branches: map[string][]ThoughtRecord{}}
	e.sessions[sessionID] = st
	e.persistLocked(sessionID, st)
}

// Process validates and records one sequentialthinking step and returns JSON output + metadata.
func (e *Engine) Process(sessionID string, input map[string]any) (string, map[string]any, error) {
	if input == nil {
		return "", nil, fmt.Errorf("input is required")
	}
	thought, _ := input["thought"].(string)
	if strings.TrimSpace(thought) == "" {
		return "", nil, fmt.Errorf("invalid thought: must be a non-empty string")
	}
	tn, err := parseIntish(input["thoughtNumber"])
	if err != nil || tn < 1 {
		return "", nil, fmt.Errorf("invalid thoughtNumber: must be >= 1")
	}
	tot, err := parseIntish(input["totalThoughts"])
	if err != nil || tot < 1 {
		return "", nil, fmt.Errorf("invalid totalThoughts: must be >= 1")
	}
	nextNeeded, err := parseBoolish(input["nextThoughtNeeded"])
	if err != nil {
		return "", nil, fmt.Errorf("invalid nextThoughtNeeded: %v", err)
	}
	if tn > tot {
		tot = tn
	}

	rec := ThoughtRecord{
		Thought:           thought,
		ThoughtNumber:     tn,
		TotalThoughts:     tot,
		NextThoughtNeeded: nextNeeded,
		Timestamp:         time.Now().UnixMilli(),
	}
	if v, ok := input["isRevision"]; ok && v != nil {
		if b, berr := parseBoolish(v); berr == nil {
			rec.IsRevision = b
		}
	}
	if v, ok := input["revisesThought"]; ok && v != nil {
		if n, nerr := parseIntish(v); nerr == nil && n >= 1 {
			rec.RevisesThought = n
		}
	}
	if v, ok := input["branchFromThought"]; ok && v != nil {
		if n, nerr := parseIntish(v); nerr == nil && n >= 1 {
			rec.BranchFromThought = n
		}
	}
	if v, ok := input["branchId"].(string); ok {
		rec.BranchID = strings.TrimSpace(v)
	}
	if v, ok := input["needsMoreThoughts"]; ok && v != nil {
		if b, berr := parseBoolish(v); berr == nil {
			rec.NeedsMoreThoughts = b
		}
	}

	e.mu.Lock()
	st := e.getOrLoadLocked(sessionID)
	st.History = append(st.History, rec)
	if rec.BranchFromThought > 0 && rec.BranchID != "" {
		st.Branches[rec.BranchID] = append(st.Branches[rec.BranchID], rec)
	}
	branchNames := make([]string, 0, len(st.Branches))
	for k := range st.Branches {
		branchNames = append(branchNames, k)
	}
	sort.Strings(branchNames)
	histLen := len(st.History)
	e.persistLocked(sessionID, st)
	e.mu.Unlock()

	res := StepResult{
		ThoughtNumber:        rec.ThoughtNumber,
		TotalThoughts:        rec.TotalThoughts,
		NextThoughtNeeded:    rec.NextThoughtNeeded,
		Branches:             branchNames,
		ThoughtHistoryLength: histLen,
	}
	outBytes, _ := json.MarshalIndent(res, "", "  ")
	meta := map[string]any{
		"thoughtNumber":        rec.ThoughtNumber,
		"totalThoughts":        rec.TotalThoughts,
		"nextThoughtNeeded":    rec.NextThoughtNeeded,
		"isRevision":           rec.IsRevision,
		"revisesThought":       rec.RevisesThought,
		"branchFromThought":    rec.BranchFromThought,
		"branchId":             rec.BranchID,
		"thoughtHistoryLength": histLen,
	}
	return string(outBytes), meta, nil
}

// ServeMCPStdio exposes the built-in sequential-thinking engine over stdio JSON-RPC 2.0
// (`dz-harness mcp serve-thinking`) so external clients can connect with zero installs.
func ServeMCPStdio(ctx context.Context, eng *Engine, sessionID string, r io.Reader, w io.Writer) error {
	if eng == nil {
		eng = NewEngine(nil)
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	reply := func(id any, result any, errObj map[string]any) {
		msg := map[string]any{"jsonrpc": "2.0", "id": id}
		if errObj != nil {
			msg["error"] = errObj
		} else {
			msg["result"] = result
		}
		_ = enc.Encode(msg)
	}

	for sc.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			reply(nil, nil, map[string]any{"code": -32700, "message": "Parse error"})
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "dz-harness-sequential-thinking",
					"version": version.Version,
				},
			}, nil)
		case "notifications/initialized":
		case "tools/list":
			sp := Spec()
			reply(req.ID, map[string]any{
				"tools": []map[string]any{{
					"name":        sp.Name,
					"description": sp.Description,
					"inputSchema": sp.Parameters,
				}},
			}, nil)
		case "tools/call":
			name, _ := req.Params["name"].(string)
			if name != "sequentialthinking" {
				reply(req.ID, map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": "unknown tool: " + name}},
				}, nil)
				continue
			}
			args, _ := req.Params["arguments"].(map[string]any)
			out, _, err := eng.Process(sessionID, args)
			if err != nil {
				reply(req.ID, map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				}, nil)
				continue
			}
			reply(req.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": out}},
			}, nil)
		default:
			if req.ID != nil {
				reply(req.ID, nil, map[string]any{"code": -32601, "message": "Method not found: " + req.Method})
			}
		}
	}
	return sc.Err()
}
