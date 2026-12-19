package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/provider"
)

// Specs returns all built-in tool definitions for LLM calls.
func Specs() []provider.ToolSpec {
	specs := []provider.ToolSpec{
		{
			Name:        "read",
			Description: "Read a file from the local filesystem with line numbers.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath": map[string]any{"type": "string", "description": "Absolute or relative path to file"},
					"offset":   map[string]any{"type": "integer", "description": "1-based start line"},
					"limit":    map[string]any{"type": "integer", "description": "Max lines to read"},
				},
				"required": []string{"filePath"},
			},
		},
		{
			Name:        "write",
			Description: "Write content to a file on the local filesystem, creating parent directories.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath": map[string]any{"type": "string"},
					"content":  map[string]any{"type": "string"},
				},
				"required": []string{"filePath", "content"},
			},
		},
		{
			Name:        "edit",
			Description: "Replace exact text in a file.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filePath":   map[string]any{"type": "string"},
					"oldString":  map[string]any{"type": "string"},
					"newString":  map[string]any{"type": "string"},
					"replaceAll": map[string]any{"type": "boolean"},
				},
				"required": []string{"filePath", "oldString", "newString"},
			},
		},
		{
			Name:        "glob",
			Description: "Find files matching a glob pattern.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pattern": map[string]any{"type": "string"},
					"path":    map[string]any{"type": "string"},
				},
				"required": []string{"pattern"},
			},
		},
		{
			Name:        "grep",
			Description: "Search file contents with a regular expression.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"pattern": map[string]any{"type": "string"},
					"path":    map[string]any{"type": "string"},
				},
				"required": []string{"pattern"},
			},
		},
		{
			Name:        "shell",
			Description: "Execute a shell command in the working directory.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command":     map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"workdir":     map[string]any{"type": "string"},
				},
				"required": []string{"command"},
			},
		},
		{
			Name:        "webfetch",
			Description: "Fetch contents of a URL and return Markdown or raw text.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url":    map[string]any{"type": "string"},
					"format": map[string]any{"type": "string", "description": "Output format: markdown (default), text, or html"},
				},
				"required": []string{"url"},
			},
		},
	}
	return append(specs, extraSpecs()...)
}

// Execute runs a built-in tool call inside baseDir and returns (output, metadata, error).
func Execute(ctx context.Context, baseDir, name string, input map[string]any) (string, map[string]any, error) {
	resolvePath := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(baseDir, p)
	}
	strArg := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := input[k].(string); ok {
				return v
			}
		}
		return ""
	}
	intArg := func(k string, def int) int {
		if v, ok := input[k].(float64); ok {
			return int(v)
		}
		return def
	}

	switch name {
	case "read":
		fp := resolvePath(strArg("filePath", "file_path", "path"))
		data, err := os.ReadFile(fp)
		if err != nil {
			return "", nil, err
		}
		return readMediaOrText(ctx, fp, data, intArg("offset", 1), intArg("limit", 2000))

	case "write":
		fp := resolvePath(strArg("filePath", "file_path", "path"))
		content := strArg("content")
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			return "", nil, err
		}
		if err := os.WriteFile(fp, []byte(content), 0o644); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Wrote %d bytes to %s", len(content), fp), map[string]any{"filePath": fp}, nil

	case "edit":
		fp := resolvePath(strArg("filePath", "file_path", "path"))
		oldStr := strArg("oldString", "old_string")
		newStr := strArg("newString", "new_string")
		replaceAll, _ := input["replaceAll"].(bool)
		raw, err := os.ReadFile(fp)
		if err != nil {
			return "", nil, err
		}
		text := string(raw)
		if !strings.Contains(text, oldStr) {
			return "", nil, fmt.Errorf("oldString not found in %s", fp)
		}
		if !replaceAll && strings.Count(text, oldStr) > 1 {
			return "", nil, fmt.Errorf("oldString matches multiple locations in %s", fp)
		}
		var updated string
		if replaceAll {
			updated = strings.ReplaceAll(text, oldStr, newStr)
		} else {
			updated = strings.Replace(text, oldStr, newStr, 1)
		}
		if err := os.WriteFile(fp, []byte(updated), 0o644); err != nil {
			return "", nil, err
		}
		return "Edit applied successfully.", map[string]any{"filePath": fp}, nil

	case "glob":
		pat := strArg("pattern")
		root := baseDir
		if p := strArg("path"); p != "" {
			root = resolvePath(p)
		}
		var matches []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				if d != nil && d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			ok, _ := filepath.Match(pat, rel)
			if !ok {
				ok, _ = filepath.Match(pat, filepath.Base(p))
			}
			if ok {
				matches = append(matches, p)
				if len(matches) >= 200 {
					return io.EOF
				}
			}
			return nil
		})
		sort.Strings(matches)
		return strings.Join(matches, "\n"), map[string]any{"count": len(matches)}, nil

	case "grep":
		pat := strArg("pattern")
		re, err := regexp.Compile(pat)
		if err != nil {
			return "", nil, err
		}
		root := baseDir
		if p := strArg("path"); p != "" {
			root = resolvePath(p)
		}
		var hits []string
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				if d != nil && d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() > 1024*1024 {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil || bytes.IndexByte(data, 0) >= 0 {
				return nil
			}
			lines := strings.Split(string(data), "\n")
			for i, l := range lines {
				if re.MatchString(l) {
					hits = append(hits, fmt.Sprintf("%s:%d:%s", p, i+1, l))
					if len(hits) >= 200 {
						return io.EOF
					}
				}
			}
			return nil
		})
		return strings.Join(hits, "\n"), map[string]any{"count": len(hits)}, nil

	case "shell", "bash":
		cmdStr := strArg("command")
		workdir := baseDir
		if wd := strArg("workdir"); wd != "" {
			workdir = resolvePath(wd)
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		sh := os.Getenv("SHELL")
		if sh == "" {
			sh = "sh"
		}
		cmd := exec.CommandContext(cctx, sh, "-c", cmdStr)
		cmd.Dir = workdir
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		err := cmd.Run()
		out := buf.String()
		var outFile string
		var truncated bool
		out, outFile, truncated = spillShellOutput(out)
		exitCode := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = 1
			}
		}
		meta := map[string]any{"exit": exitCode}
		if truncated {
			meta["truncated"] = true
			if outFile != "" {
				meta["outputFile"] = outFile
			}
		}
		if err != nil {
			return out, meta, fmt.Errorf("command exited with %d: %s", exitCode, out)
		}
		return out, meta, nil

	case "webfetch":
		target := strArg("url")
		format := strings.ToLower(strings.TrimSpace(strArg("format")))
		if format == "" {
			format = "markdown"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return "", nil, err
		}
		req.Header.Set("User-Agent", "dz-harness/2.6.4")
		req.Header.Set("Accept", "text/markdown, text/html;q=0.9, application/json;q=0.8, */*;q=0.7")
		client := &http.Client{Timeout: 30 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return "", nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		if err != nil {
			return "", nil, err
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		text := string(body)
		looksHTML := strings.Contains(ct, "html") || strings.Contains(strings.ToLower(text[:min(len(text), 256)]), "<html") || strings.Contains(strings.ToLower(text[:min(len(text), 256)]), "<!doctype html")
		if looksHTML && format != "html" {
			text = htmlToMarkdown(text)
		}
		if len(text) > 128*1024 {
			text = text[:128*1024] + "\n... (truncated)"
		}
		return text, map[string]any{"status": resp.StatusCode, "contentType": ct, "format": format}, nil

	case "patch", "apply_patch":
		return executePatch(baseDir, strArg("patchText", "patch"), resolvePath)

	case "websearch":
		return executeWebSearch(ctx, strArg("query"), intArg("numResults", 5))

	case "todowrite":
		return executeTodoWrite(baseDir, input["todos"])

	case "todoread":
		return executeTodoRead(baseDir)

	case "multiedit":
		return executeMultiEdit(resolvePath(strArg("filePath", "file_path", "path")), input["edits"])

	case "list", "ls":
		target := baseDir
		if p := strArg("path", "dir"); p != "" {
			target = resolvePath(p)
		}
		return executeList(target, intArg("depth", 2))

	case "lsp":
		return executeLSP(ctx, baseDir, strArg("action"), strArg("file", "filePath", "path"), intArg("line", 1), intArg("col", 1), resolvePath)

	case "question":
		return executeQuestion(input["questions"])

	case "skill":
		return executeSkill(baseDir, strArg("name"))

	case "subagent", "task":
		return executeSubagent(ctx, baseDir, strArg("subagent_type", "agent"), strArg("prompt"))

	default:
		b, _ := json.Marshal(input)
		return "", nil, fmt.Errorf("unknown tool %s with input %s", name, string(b))
	}
}
