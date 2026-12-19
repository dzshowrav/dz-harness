package fs

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/provider"
)

var llmExtraNames = map[string]bool{
	"move_file":           true,
	"copy_file":           true,
	"create_directory":    true,
	"get_file_info":       true,
	"directory_tree":      true,
	"append_file":         true,
	"read_multiple_files": true,
}

var allNames = map[string]bool{
	"read_file":                 true,
	"read_text_file":            true,
	"read_media_file":           true,
	"read_multiple_files":       true,
	"write_file":                true,
	"append_file":               true,
	"edit_file":                 true,
	"create_directory":          true,
	"list_directory":            true,
	"list_directory_with_sizes": true,
	"directory_tree":            true,
	"move_file":                 true,
	"copy_file":                 true,
	"search_files":              true,
	"get_file_info":             true,
	"list_allowed_directories":  true,
}

// IsFilesystemTool reports whether name is one of the 16 built-in filesystem tools.
func IsFilesystemTool(name string) bool {
	return allNames[name]
}

// Specs returns all 16 built-in filesystem MCP tool specifications.
func Specs() []provider.ToolSpec {
	return []provider.ToolSpec{
		{
			Name:        "read_file",
			Description: "Read complete contents of a file as text (prefer read_text_file).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
					"head": map[string]any{"type": "integer", "minimum": 0},
					"tail": map[string]any{"type": "integer", "minimum": 0},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "read_text_file",
			Description: "Read text file contents with optional head/tail line slicing.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
					"head": map[string]any{"type": "integer", "minimum": 0},
					"tail": map[string]any{"type": "integer", "minimum": 0},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "read_media_file",
			Description: "Read a binary/media file as base64 with detected MIME type.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "read_multiple_files",
			Description: "Read the contents of multiple files simultaneously inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1},
				},
				"required": []string{"paths"},
			},
		},
		{
			Name:        "write_file",
			Description: "Create or overwrite a file inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
				},
				"required": []string{"path", "content"},
			},
		},
		{
			Name:        "append_file",
			Description: "Append text content to the end of an existing or new file inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
				},
				"required": []string{"path", "content"},
			},
		},
		{
			Name:        "edit_file",
			Description: "Make ordered line-based text edits (supports indentation-flexible line match & dryRun diff).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":   map[string]any{"type": "string"},
					"dryRun": map[string]any{"type": "boolean"},
					"edits": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"oldText": map[string]any{"type": "string"},
								"newText": map[string]any{"type": "string"},
							},
							"required": []string{"oldText", "newText"},
						},
					},
				},
				"required": []string{"path", "edits"},
			},
		},
		{
			Name:        "create_directory",
			Description: "Create a directory (and missing parents) inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "list_directory",
			Description: "List files and directories directly inside path marked [FILE] or [DIR].",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "list_directory_with_sizes",
			Description: "List directory entries with byte sizes sorted by name or size.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":   map[string]any{"type": "string"},
					"sortBy": map[string]any{"type": "string", "enum": []string{"name", "size"}},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "directory_tree",
			Description: "Get a recursive JSON tree view of files and directories with optional depth and excludePatterns.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":            map[string]any{"type": "string"},
					"depth":           map[string]any{"type": "integer", "minimum": 1},
					"excludePatterns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "move_file",
			Description: "Move or rename a file or directory within allowed directories (fails if destination exists).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":      map[string]any{"type": "string"},
					"destination": map[string]any{"type": "string"},
				},
				"required": []string{"source", "destination"},
			},
		},
		{
			Name:        "copy_file",
			Description: "Copy a file inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":      map[string]any{"type": "string"},
					"destination": map[string]any{"type": "string"},
				},
				"required": []string{"source", "destination"},
			},
		},
		{
			Name:        "search_files",
			Description: "Find files and directories matching a glob pattern inside allowed directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":            map[string]any{"type": "string"},
					"pattern":         map[string]any{"type": "string"},
					"excludePatterns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"path", "pattern"},
			},
		},
		{
			Name:        "get_file_info",
			Description: "Get detailed file or directory metadata (size, timestamps, permissions, type).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "list_allowed_directories",
			Description: "Return the directories this filesystem server is allowed to access.",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}
}

// LLMExtraSpecs returns Option A: high-value filesystem tools missing from built-in core tools, avoiding token bloat.
func LLMExtraSpecs() []provider.ToolSpec {
	var out []provider.ToolSpec
	for _, sp := range Specs() {
		if llmExtraNames[sp.Name] {
			out = append(out, sp)
		}
	}
	return out
}

func strVal(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func intVal(m map[string]any, k string, def int) int {
	switch v := m[k].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return def
}

func strSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func matchesExclude(relPath string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	slashRel := filepath.ToSlash(relPath)
	parts := strings.Split(slashRel, "/")
	for _, pat := range patterns {
		pat = filepath.ToSlash(strings.TrimSuffix(pat, "/**"))
		if !strings.Contains(pat, "*") {
			for _, seg := range parts {
				if seg == pat {
					return true
				}
			}
			if slashRel == pat {
				return true
			}
			continue
		}
		if ok, _ := filepath.Match(pat, slashRel); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, filepath.Base(slashRel)); ok {
			return true
		}
	}
	return false
}

func matchGlob(relPath, pattern string) bool {
	slashRel := filepath.ToSlash(relPath)
	pat := filepath.ToSlash(strings.TrimSpace(pattern))
	if pat == "" || pat == "*" || pat == "**/*" {
		return true
	}
	if strings.HasPrefix(pat, "**/") {
		sub := strings.TrimPrefix(pat, "**/")
		if ok, _ := filepath.Match(sub, filepath.Base(slashRel)); ok {
			return true
		}
		if ok, _ := filepath.Match(sub, slashRel); ok {
			return true
		}
	}
	if ok, _ := filepath.Match(pat, slashRel); ok {
		return true
	}
	if !strings.Contains(pat, "/") && !strings.Contains(slashRel, "/") {
		if ok, _ := filepath.Match(pat, slashRel); ok {
			return true
		}
	}
	return false
}

func readTextSlice(path string, head, tail int) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	txt := string(raw)
	if head > 0 && tail > 0 {
		return "", fmt.Errorf("cannot specify both head and tail parameters simultaneously")
	}
	if head > 0 {
		lines := strings.Split(txt, "\n")
		if head < len(lines) {
			lines = lines[:head]
		}
		return strings.Join(lines, "\n"), nil
	}
	if tail > 0 {
		lines := strings.Split(txt, "\n")
		if tail < len(lines) {
			lines = lines[len(lines)-tail:]
		}
		return strings.Join(lines, "\n"), nil
	}
	return txt, nil
}

type treeNode struct {
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Children []*treeNode `json:"children,omitempty"`
}

func buildTree(root, cur string, curDepth, maxDepth int, excludes []string) ([]*treeNode, error) {
	entries, err := os.ReadDir(cur)
	if err != nil {
		return nil, err
	}
	nodes := make([]*treeNode, 0, len(entries))
	for _, e := range entries {
		full := filepath.Join(cur, e.Name())
		rel, _ := filepath.Rel(root, full)
		if matchesExclude(rel, excludes) {
			continue
		}
		if e.IsDir() {
			n := &treeNode{Name: e.Name(), Type: "directory"}
			if maxDepth == 0 || curDepth < maxDepth {
				ch, err := buildTree(root, full, curDepth+1, maxDepth, excludes)
				if err == nil {
					if ch == nil {
						ch = []*treeNode{}
					}
					n.Children = ch
				}
			}
			nodes = append(nodes, n)
		} else {
			nodes = append(nodes, &treeNode{Name: e.Name(), Type: "file"})
		}
	}
	return nodes, nil
}

// Execute runs any of the 16 built-in filesystem tools inside sandbox.
func Execute(sb *Sandbox, name string, input map[string]any) (string, map[string]any, error) {
	if sb == nil {
		sb = NewSandbox()
	}
	if input == nil {
		input = map[string]any{}
	}

	switch name {
	case "list_allowed_directories":
		return "Allowed directories:\n" + strings.Join(sb.AllowedDirs, "\n"), map[string]any{"directories": sb.AllowedDirs}, nil

	case "read_file", "read_text_file":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		out, err := readTextSlice(p, intVal(input, "head", 0), intVal(input, "tail", 0))
		return out, map[string]any{"path": p}, err

	case "read_media_file":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", nil, err
		}
		mt := mime.TypeByExtension(filepath.Ext(p))
		if mt == "" {
			mt = "application/octet-stream"
		}
		res := map[string]any{
			"path":     p,
			"mimeType": mt,
			"bytes":    len(raw),
			"data":     base64.StdEncoding.EncodeToString(raw),
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), map[string]any{"path": p, "mimeType": mt}, nil

	case "read_multiple_files":
		paths := strSlice(input["paths"])
		if len(paths) == 0 {
			return "", nil, fmt.Errorf("paths array is required")
		}
		var parts []string
		for _, rp := range paths {
			p, err := sb.ResolvePath(rp, true)
			if err != nil {
				parts = append(parts, fmt.Sprintf("%s: Error - %v", rp, err))
				continue
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				parts = append(parts, fmt.Sprintf("%s: Error - %v", rp, err))
				continue
			}
			parts = append(parts, fmt.Sprintf("%s:\n%s", rp, string(raw)))
		}
		return strings.Join(parts, "\n---\n"), map[string]any{"count": len(paths)}, nil

	case "write_file":
		p, err := sb.ResolvePath(strVal(input, "path"), false)
		if err != nil {
			return "", nil, err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", nil, err
		}
		content := strVal(input, "content")
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return "", nil, err
		}
		return "Successfully wrote to " + p, map[string]any{"path": p, "bytes": len(content)}, nil

	case "append_file":
		p, err := sb.ResolvePath(strVal(input, "path"), false)
		if err != nil {
			return "", nil, err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", nil, err
		}
		content := strVal(input, "content")
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return "", nil, err
		}
		_, werr := f.WriteString(content)
		cerr := f.Close()
		if werr != nil {
			return "", nil, werr
		}
		if cerr != nil {
			return "", nil, cerr
		}
		return fmt.Sprintf("Appended %d bytes to %s", len(content), p), map[string]any{"path": p, "bytes": len(content)}, nil

	case "edit_file":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", nil, err
		}
		orig := strings.ReplaceAll(string(raw), "\r\n", "\n")
		cur := orig
		editsArr, _ := input["edits"].([]any)
		if len(editsArr) == 0 {
			return "", nil, fmt.Errorf("edits array is required")
		}
		var diffLines []string
		diffLines = append(diffLines, "--- "+p, "+++ "+p)
		for idx, it := range editsArr {
			em, ok := it.(map[string]any)
			if !ok {
				continue
			}
			oldT := strings.ReplaceAll(strVal(em, "oldText"), "\r\n", "\n")
			newT := strings.ReplaceAll(strVal(em, "newText"), "\r\n", "\n")
			if strings.Contains(cur, oldT) {
				cur = strings.Replace(cur, oldT, newT, 1)
			} else {
				// Indentation-trimmed line run match
				matched := false
				fileLines := strings.Split(cur, "\n")
				oldLines := strings.Split(oldT, "\n")
				for i := 0; i+len(oldLines) <= len(fileLines); i++ {
					okRun := true
					for j := 0; j < len(oldLines); j++ {
						if strings.TrimSpace(fileLines[i+j]) != strings.TrimSpace(oldLines[j]) {
							okRun = false
							break
						}
					}
					if okRun {
						indent := fileLines[i][:len(fileLines[i])-len(strings.TrimLeft(fileLines[i], " \t"))]
						newLines := strings.Split(newT, "\n")
						for j := range newLines {
							if strings.TrimSpace(newLines[j]) != "" {
								newLines[j] = indent + strings.TrimLeft(newLines[j], " \t")
							}
						}
						replaced := append([]string{}, fileLines[:i]...)
						replaced = append(replaced, newLines...)
						replaced = append(replaced, fileLines[i+len(oldLines):]...)
						cur = strings.Join(replaced, "\n")
						matched = true
						break
					}
				}
				if !matched {
					return "", nil, fmt.Errorf("edit #%d oldText not found in %s", idx+1, p)
				}
			}
			for _, ln := range strings.Split(oldT, "\n") {
				diffLines = append(diffLines, "-"+ln)
			}
			for _, ln := range strings.Split(newT, "\n") {
				diffLines = append(diffLines, "+"+ln)
			}
		}
		dryRun, _ := input["dryRun"].(bool)
		if !dryRun {
			if err := os.WriteFile(p, []byte(cur), 0o644); err != nil {
				return "", nil, err
			}
		}
		return strings.Join(diffLines, "\n"), map[string]any{"path": p, "dryRun": dryRun}, nil

	case "create_directory":
		p, err := sb.ResolvePath(strVal(input, "path"), false)
		if err != nil {
			return "", nil, err
		}
		if err := os.MkdirAll(p, 0o755); err != nil {
			return "", nil, err
		}
		return "Successfully created directory " + p, map[string]any{"path": p}, nil

	case "list_directory":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return "", nil, err
		}
		lines := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				lines = append(lines, "[DIR] "+e.Name())
			} else {
				lines = append(lines, "[FILE] "+e.Name())
			}
		}
		return strings.Join(lines, "\n"), map[string]any{"path": p, "count": len(lines)}, nil

	case "list_directory_with_sizes":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return "", nil, err
		}
		type row struct {
			name  string
			isDir bool
			size  int64
		}
		rows := make([]row, 0, len(entries))
		var totalSize int64
		var files, dirs int
		for _, e := range entries {
			var sz int64
			if !e.IsDir() {
				if info, err := e.Info(); err == nil {
					sz = info.Size()
				}
				totalSize += sz
				files++
			} else {
				dirs++
			}
			rows = append(rows, row{name: e.Name(), isDir: e.IsDir(), size: sz})
		}
		if strVal(input, "sortBy") == "size" {
			sort.Slice(rows, func(i, j int) bool {
				if rows[i].size == rows[j].size {
					return rows[i].name < rows[j].name
				}
				return rows[i].size > rows[j].size
			})
		} else {
			sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
		}
		var lines []string
		for _, r := range rows {
			if r.isDir {
				lines = append(lines, fmt.Sprintf("[DIR]  %s", r.name))
			} else {
				lines = append(lines, fmt.Sprintf("[FILE] %-32s %10d B", r.name, r.size))
			}
		}
		lines = append(lines, fmt.Sprintf("\nTotal: %d files, %d directories (%d B)", files, dirs, totalSize))
		return strings.Join(lines, "\n"), map[string]any{"files": files, "directories": dirs, "bytes": totalSize}, nil

	case "directory_tree":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		depth := intVal(input, "depth", 0)
		excludes := strSlice(input["excludePatterns"])
		nodes, err := buildTree(p, p, 1, depth, excludes)
		if err != nil {
			return "", nil, err
		}
		b, _ := json.MarshalIndent(nodes, "", "  ")
		return string(b), map[string]any{"path": p}, nil

	case "move_file":
		src, err := sb.ResolvePath(strVal(input, "source"), true)
		if err != nil {
			return "", nil, err
		}
		dst, err := sb.ResolvePath(strVal(input, "destination"), false)
		if err != nil {
			return "", nil, err
		}
		if _, err := os.Stat(dst); err == nil {
			return "", nil, fmt.Errorf("destination already exists: %s", dst)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", nil, err
		}
		if err := os.Rename(src, dst); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Successfully moved %s to %s", src, dst), map[string]any{"source": src, "destination": dst}, nil

	case "copy_file":
		src, err := sb.ResolvePath(strVal(input, "source"), true)
		if err != nil {
			return "", nil, err
		}
		dst, err := sb.ResolvePath(strVal(input, "destination"), false)
		if err != nil {
			return "", nil, err
		}
		inF, err := os.Open(src)
		if err != nil {
			return "", nil, err
		}
		defer inF.Close()
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", nil, err
		}
		outF, err := os.Create(dst)
		if err != nil {
			return "", nil, err
		}
		n, cerr := io.Copy(outF, inF)
		closeErr := outF.Close()
		if cerr != nil {
			return "", nil, cerr
		}
		if closeErr != nil {
			return "", nil, closeErr
		}
		return fmt.Sprintf("Successfully copied %s to %s (%d bytes)", src, dst, n), map[string]any{"source": src, "destination": dst, "bytes": n}, nil

	case "search_files":
		root, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		pat := strVal(input, "pattern")
		excludes := strSlice(input["excludePatterns"])
		var matches []string
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
			if werr != nil || p == root {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			if matchesExclude(rel, excludes) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if matchGlob(rel, pat) {
				matches = append(matches, p)
			}
			if len(matches) >= 500 {
				return filepath.SkipAll
			}
			return nil
		})
		if len(matches) == 0 {
			return "No matching files found", map[string]any{"count": 0}, nil
		}
		return strings.Join(matches, "\n"), map[string]any{"count": len(matches)}, nil

	case "get_file_info":
		p, err := sb.ResolvePath(strVal(input, "path"), true)
		if err != nil {
			return "", nil, err
		}
		st, err := os.Stat(p)
		if err != nil {
			return "", nil, err
		}
		typ := "file"
		if st.IsDir() {
			typ = "directory"
		}
		info := map[string]any{
			"path":        p,
			"size":        st.Size(),
			"type":        typ,
			"isDirectory": st.IsDir(),
			"isFile":      !st.IsDir(),
			"modified":    st.ModTime().UTC().Format(time.RFC3339),
			"permissions": fmt.Sprintf("%04o", st.Mode().Perm()),
		}
		b, _ := json.MarshalIndent(info, "", "  ")
		return string(b), info, nil

	default:
		return "", nil, fmt.Errorf("unknown filesystem tool: %s", name)
	}
}
