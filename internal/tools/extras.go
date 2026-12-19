package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dzshowrav/dz-harness/internal/lsp"
	"github.com/dzshowrav/dz-harness/internal/provider"
)

var (
	todoMu    sync.Mutex
	todoStore = map[string][]map[string]any{}
)

// GetTodos returns a copy of stored todos for a workspace/session key.
func GetTodos(key string) []map[string]any {
	todoMu.Lock()
	defer todoMu.Unlock()
	src := todoStore[key]
	out := make([]map[string]any, len(src))
	copy(out, src)
	return out
}

// SetTodos replaces stored todos for a workspace/session key.
func SetTodos(key string, items []map[string]any) {
	todoMu.Lock()
	defer todoMu.Unlock()
	cp := make([]map[string]any, len(items))
	copy(cp, items)
	todoStore[key] = cp
}

func extraSpecs() []provider.ToolSpec {
	return []provider.ToolSpec{
		{
			Name:        "patch",
			Description: "Apply a structured OpenCode patch (*** Begin Patch ... *** End Patch) or unified diff to workspace files.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"patchText": map[string]any{"type": "string", "description": "Full patch text"},
				},
				"required": []string{"patchText"},
			},
		},
		{
			Name:        "websearch",
			Description: "Search the public web for up-to-date information and documentation.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":      map[string]any{"type": "string", "description": "Search query"},
					"numResults": map[string]any{"type": "integer", "description": "Number of results (default 5)"},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "todowrite",
			Description: "Create or update the structured task list for the current workspace session.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"todos": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":       map[string]any{"type": "string"},
								"content":  map[string]any{"type": "string"},
								"status":   map[string]any{"type": "string"},
								"priority": map[string]any{"type": "string"},
							},
						},
					},
				},
				"required": []string{"todos"},
			},
		},
		{
			Name:        "todoread",
			Description: "Read the current structured task list for the workspace session.",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "multiedit",
			Description: "Apply multiple exact string replacements sequentially to a single file.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath": map[string]any{"type": "string", "description": "Path to file"},
					"edits": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"oldString":  map[string]any{"type": "string"},
								"newString":  map[string]any{"type": "string"},
								"replaceAll": map[string]any{"type": "boolean"},
							},
						},
					},
				},
				"required": []string{"filePath", "edits"},
			},
		},
		{
			Name:        "list",
			Description: "List files and directories inside a workspace directory.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":  map[string]any{"type": "string", "description": "Directory path (default workspace root)"},
					"depth": map[string]any{"type": "integer", "description": "Max recursion depth (default 2)"},
				},
			},
		},
		{
			Name:        "lsp",
			Description: "Query the warm Language Server Protocol client for symbols, hover docs, definitions, references, completions, or diagnostics.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "symbols|hover|definition|references|completion|diagnostics"},
					"file":   map[string]any{"type": "string", "description": "File path (required except diagnostics)"},
					"line":   map[string]any{"type": "integer", "description": "1-based line number"},
					"col":    map[string]any{"type": "integer", "description": "1-based column number"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "question",
			Description: "Ask the user clarifying multiple-choice or open questions.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"questions": map[string]any{"type": "array"},
				},
				"required": []string{"questions"},
			},
		},
		{
			Name:        "skill",
			Description: "Load a specialized SKILL.md instruction file by skill name.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Skill identifier"},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "subagent",
			Description: "Launch a focused subagent to perform a subtask in the workspace.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"description":   map[string]any{"type": "string"},
					"prompt":        map[string]any{"type": "string"},
					"subagent_type": map[string]any{"type": "string"},
				},
				"required": []string{"description", "prompt"},
			},
		},
	}
}

func executePatch(baseDir, patchText string, resolvePath func(string) string) (string, map[string]any, error) {
	if strings.TrimSpace(patchText) == "" {
		return "", nil, fmt.Errorf("patchText is required")
	}
	if strings.Contains(patchText, "*** Begin Patch") {
		changed, err := applyStructuredPatch(patchText, resolvePath)
		if err != nil {
			return "", nil, err
		}
		return "Applied patch to: " + strings.Join(changed, ", "), map[string]any{"files": changed}, nil
	}
	cmd := exec.Command("git", "-C", baseDir, "apply", "--whitespace=nowarn", "-")
	cmd.Stdin = strings.NewReader(patchText)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", nil, fmt.Errorf("git apply failed: %v (%s)", err, strings.TrimSpace(out.String()))
	}
	return "Applied unified patch", map[string]any{"output": out.String()}, nil
}

func applyStructuredPatch(patchText string, resolvePath func(string) string) ([]string, error) {
	lines := strings.Split(strings.ReplaceAll(patchText, "\r\n", "\n"), "\n")
	var changed []string
	i := 0
	for i < len(lines) {
		line := lines[i]
		switch {
		case strings.HasPrefix(line, "*** Add File: "):
			rel := strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: "))
			fp := resolvePath(rel)
			i++
			var body []string
			for i < len(lines) && !strings.HasPrefix(lines[i], "*** ") {
				l := lines[i]
				if strings.HasPrefix(l, "+") {
					body = append(body, l[1:])
				} else {
					body = append(body, l)
				}
				i++
			}
			if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
				return changed, err
			}
			if err := os.WriteFile(fp, []byte(strings.Join(body, "\n")), 0o644); err != nil {
				return changed, err
			}
			changed = append(changed, rel)
		case strings.HasPrefix(line, "*** Delete File: "):
			rel := strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: "))
			fp := resolvePath(rel)
			if err := os.Remove(fp); err != nil {
				return changed, err
			}
			changed = append(changed, rel)
			i++
		case strings.HasPrefix(line, "*** Update File: "):
			rel := strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: "))
			fp := resolvePath(rel)
			i++
			moveTo := ""
			if i < len(lines) && strings.HasPrefix(lines[i], "*** Move to: ") {
				moveTo = strings.TrimSpace(strings.TrimPrefix(lines[i], "*** Move to: "))
				i++
			}
			var hunkLines []string
			for i < len(lines) && !strings.HasPrefix(lines[i], "*** ") {
				hunkLines = append(hunkLines, lines[i])
				i++
			}
			if err := applyUpdateHunks(fp, hunkLines); err != nil {
				return changed, fmt.Errorf("%s: %w", rel, err)
			}
			if moveTo != "" {
				dst := resolvePath(moveTo)
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				if err := os.Rename(fp, dst); err != nil {
					return changed, err
				}
				changed = append(changed, moveTo)
			} else {
				changed = append(changed, rel)
			}
		default:
			i++
		}
	}
	if len(changed) == 0 {
		return nil, fmt.Errorf("no file operations found in patch")
	}
	return changed, nil
}

func applyUpdateHunks(fp string, hunkLines []string) error {
	raw, err := os.ReadFile(fp)
	if err != nil {
		return err
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")

	type hunk struct {
		oldLines []string
		newLines []string
	}
	var hunks []hunk
	var cur *hunk
	flush := func() {
		if cur != nil && (len(cur.oldLines) > 0 || len(cur.newLines) > 0) {
			hunks = append(hunks, *cur)
		}
		cur = &hunk{}
	}
	cur = &hunk{}
	for _, l := range hunkLines {
		if strings.HasPrefix(l, "@@") {
			flush()
			continue
		}
		if strings.HasPrefix(l, "+") {
			cur.newLines = append(cur.newLines, l[1:])
		} else if strings.HasPrefix(l, "-") {
			cur.oldLines = append(cur.oldLines, l[1:])
		} else if strings.HasPrefix(l, " ") {
			cur.oldLines = append(cur.oldLines, l[1:])
			cur.newLines = append(cur.newLines, l[1:])
		} else if l == "" {
			cur.oldLines = append(cur.oldLines, "")
			cur.newLines = append(cur.newLines, "")
		}
	}
	flush()

	for _, h := range hunks {
		oldBlock := strings.Join(h.oldLines, "\n")
		newBlock := strings.Join(h.newLines, "\n")
		if oldBlock == "" {
			if !strings.HasSuffix(content, "\n") && content != "" {
				content += "\n"
			}
			content += newBlock
			continue
		}
		idx := strings.Index(content, oldBlock)
		if idx < 0 {
			return fmt.Errorf("hunk context not found:\n%s", oldBlock)
		}
		content = content[:idx] + newBlock + content[idx+len(oldBlock):]
	}
	return os.WriteFile(fp, []byte(content), 0o644)
}

func executeWebSearch(ctx context.Context, query string, num int) (string, map[string]any, error) {
	if strings.TrimSpace(query) == "" {
		return "", nil, fmt.Errorf("query is required")
	}
	if num < 1 {
		num = 5
	}
	client := &http.Client{Timeout: 15 * time.Second}
	if key := os.Getenv("EXA_API_KEY"); key != "" {
		payload, _ := json.Marshal(map[string]any{"query": query, "numResults": num})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.exa.ai/search", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", key)
		if resp, err := client.Do(req); err == nil && resp.StatusCode < 400 {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			return string(body), map[string]any{"provider": "exa"}, nil
		} else if resp != nil {
			_ = resp.Body.Close()
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://html.duckduckgo.com/html/?q="+url.QueryEscape(query), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "dz-harness/2.6.4")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	re := regexp.MustCompile(`<a[^>]+class="result__a"[^>]+href="([^"]+)"[^>]*>(.*?)</a>`)
	matches := re.FindAllStringSubmatch(string(body), num)
	var lines []string
	for idx, m := range matches {
		title := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[2], "")
		lines = append(lines, fmt.Sprintf("%d. %s\n   %s", idx+1, strings.TrimSpace(title), m[1]))
	}
	if len(lines) == 0 {
		return fmt.Sprintf("No parsed results for %q (HTTP %d)", query, resp.StatusCode), map[string]any{"provider": "duckduckgo", "count": 0}, nil
	}
	return strings.Join(lines, "\n"), map[string]any{"provider": "duckduckgo", "count": len(lines)}, nil
}

func executeTodoWrite(baseDir string, rawTodos any) (string, map[string]any, error) {
	arr, ok := rawTodos.([]any)
	if !ok {
		return "", nil, fmt.Errorf("todos array is required")
	}
	items := make([]map[string]any, 0, len(arr))
	for _, r := range arr {
		if m, ok := r.(map[string]any); ok {
			items = append(items, m)
		}
	}
	todoMu.Lock()
	todoStore[baseDir] = items
	todoMu.Unlock()

	var lines []string
	for _, it := range items {
		status, _ := it["status"].(string)
		content, _ := it["content"].(string)
		mark := "[ ]"
		switch status {
		case "completed", "done":
			mark = "[x]"
		case "in_progress":
			mark = "[-]"
		}
		lines = append(lines, fmt.Sprintf("%s %s", mark, content))
	}
	return strings.Join(lines, "\n"), map[string]any{"count": len(items), "todos": items}, nil
}

func executeTodoRead(baseDir string) (string, map[string]any, error) {
	items := GetTodos(baseDir)
	if len(items) == 0 {
		return "No todos recorded.", map[string]any{"count": 0, "todos": items}, nil
	}
	var lines []string
	for _, it := range items {
		status, _ := it["status"].(string)
		content, _ := it["content"].(string)
		mark := "[ ]"
		switch status {
		case "completed", "done":
			mark = "[x]"
		case "in_progress":
			mark = "[-]"
		}
		lines = append(lines, fmt.Sprintf("%s %s", mark, content))
	}
	return strings.Join(lines, "\n"), map[string]any{"count": len(items), "todos": items}, nil
}

func executeMultiEdit(filePath string, rawEdits any) (string, map[string]any, error) {
	arr, ok := rawEdits.([]any)
	if !ok || len(arr) == 0 {
		return "", nil, fmt.Errorf("edits array is required")
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return "", nil, err
	}
	content := string(raw)
	applied := 0
	for i, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		oldStr, _ := m["oldString"].(string)
		if oldStr == "" {
			oldStr, _ = m["old_string"].(string)
		}
		newStr, _ := m["newString"].(string)
		if newStr == "" {
			newStr, _ = m["new_string"].(string)
		}
		repAll, _ := m["replaceAll"].(bool)
		if oldStr == "" || !strings.Contains(content, oldStr) {
			return "", nil, fmt.Errorf("edit #%d oldString not found in %s", i+1, filePath)
		}
		if repAll {
			content = strings.ReplaceAll(content, oldStr, newStr)
		} else {
			content = strings.Replace(content, oldStr, newStr, 1)
		}
		applied++
	}
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("Applied %d edits to %s", applied, filePath), map[string]any{"file": filePath, "applied": applied}, nil
}

func executeList(dir string, maxDepth int) (string, map[string]any, error) {
	if maxDepth <= 0 {
		maxDepth = 2
	}
	if maxDepth > 5 {
		maxDepth = 5
	}
	var lines []string
	var walk func(cur string, depth int)
	walk = func(cur string, depth int) {
		if depth > maxDepth || len(lines) >= 250 {
			return
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return
		}
		indent := strings.Repeat("  ", depth)
		for _, e := range entries {
			name := e.Name()
			if name == ".git" || name == "node_modules" || name == ".cache" {
				continue
			}
			if e.IsDir() {
				lines = append(lines, indent+name+"/")
				walk(filepath.Join(cur, name), depth+1)
			} else {
				lines = append(lines, indent+name)
			}
			if len(lines) >= 250 {
				return
			}
		}
	}
	walk(dir, 0)
	if len(lines) == 0 {
		return "(empty directory)", map[string]any{"count": 0}, nil
	}
	return strings.Join(lines, "\n"), map[string]any{"count": len(lines)}, nil
}

func executeLSP(ctx context.Context, baseDir, action, file string, line, col int, resolvePath func(string) string) (string, map[string]any, error) {
	act := strings.ToLower(strings.TrimSpace(action))
	if act == "diagnostics" {
		diags := lsp.DefaultManager.CachedDiagnostics(baseDir)
		diags = append(diags, lsp.CollectDiagnostics(ctx, baseDir)...)
		if len(diags) == 0 {
			return "No diagnostics reported.", map[string]any{"count": 0}, nil
		}
		var out []string
		for _, d := range diags {
			out = append(out, fmt.Sprintf("[%s] %s %s:%d — %s", d.Source, d.Severity, d.File, d.Line, d.Message))
		}
		return strings.Join(out, "\n"), map[string]any{"count": len(diags)}, nil
	}
	if strings.TrimSpace(file) == "" {
		return "", nil, fmt.Errorf("file is required for lsp action %q", action)
	}
	fp := resolvePath(file)
	client, err := lsp.DefaultManager.GetOrStart(ctx, baseDir, fp)
	if err != nil {
		return "", nil, err
	}
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	switch act {
	case "symbols", "documentsymbol":
		syms, err := client.DocumentSymbols(fp)
		if err != nil {
			return "", nil, err
		}
		b, _ := json.MarshalIndent(syms, "", "  ")
		return string(b), map[string]any{"count": len(syms)}, nil
	case "hover":
		txt, err := client.Hover(fp, line, col)
		return txt, map[string]any{"action": "hover"}, err
	case "definition":
		locs, err := client.Definition(fp, line, col)
		b, _ := json.MarshalIndent(locs, "", "  ")
		return string(b), map[string]any{"count": len(locs)}, err
	case "references":
		locs, err := client.References(fp, line, col)
		b, _ := json.MarshalIndent(locs, "", "  ")
		return string(b), map[string]any{"count": len(locs)}, err
	case "completion":
		items, err := client.Completion(fp, line, col)
		b, _ := json.MarshalIndent(items, "", "  ")
		return string(b), map[string]any{"count": len(items)}, err
	default:
		return "", nil, fmt.Errorf("unsupported lsp action %q", action)
	}
}

func executeQuestion(rawQuestions any) (string, map[string]any, error) {
	b, _ := json.MarshalIndent(rawQuestions, "", "  ")
	return "Questions queued:\n" + string(b), map[string]any{"questions": rawQuestions}, nil
}

func executeSkill(baseDir, name string) (string, map[string]any, error) {
	if strings.TrimSpace(name) == "" {
		return "", nil, fmt.Errorf("skill name is required")
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(baseDir, ".opencode", "skills", name, "SKILL.md"),
		filepath.Join(baseDir, ".claude", "skills", name, "SKILL.md"),
		filepath.Join(home, ".config", "opencode", "skills", name, "SKILL.md"),
		filepath.Join(home, ".gemini", "config", "skills", name, "SKILL.md"),
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			return string(data), map[string]any{"path": p}, nil
		}
	}
	return "", nil, fmt.Errorf("skill not found: %s", name)
}

func executeSubagent(ctx context.Context, baseDir, agent, prompt string) (string, map[string]any, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", nil, fmt.Errorf("prompt is required")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	args := []string{"run"}
	if agent != "" {
		args = append(args, "--agent", agent)
	}
	args = append(args, prompt)
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, args...)
	cmd.Dir = baseDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), map[string]any{"agent": agent}, err
	}
	return out.String(), map[string]any{"agent": agent}, nil
}
