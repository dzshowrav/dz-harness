package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshowrav/dz-harness/internal/assets"
	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/lsp"
	"github.com/dzshowrav/dz-harness/internal/mcp"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/plugin"
	"github.com/dzshowrav/dz-harness/internal/provider"
	"github.com/dzshowrav/dz-harness/internal/version"
)

func isPathWithinDir(baseDir, target string) bool {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	if realBase, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = realBase
	}
	if realTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
		absTarget = realTarget
	} else {
		return false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..")
}

type shellProc struct {
	ID      string `json:"id"`
	Command string `json:"command"`
	Dir     string `json:"directory"`
	Output  string `json:"output"`
	Exit    int    `json:"exitCode"`
	Done    bool   `json:"done"`
}

type ptySession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Command   string `json:"command"`
	Dir       string `json:"directory"`
	Status    string `json:"status"` // "running", "exited"
	Output    string `json:"output"`
	ExitCode  int    `json:"exitCode"`
	CreatedAt int64  `json:"timeCreated"`
}

var (
	shellMu       sync.Mutex
	shellRegistry = map[string]*shellProc{}
	ptyMu         sync.Mutex
	ptyRegistry   = map[string]*ptySession{}
)

func (s *Server) registerExtendedRoutes(mux *http.ServeMux) {
	serveLogo := func(w http.ResponseWriter, r *http.Request) {
		svg, err := assets.LogoSVG()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(svg)
	}
	mux.HandleFunc("/logo.svg", serveLogo)
	mux.HandleFunc("/favicon.svg", serveLogo)

	// Rich offline Web UI at /
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(webUIHTML(version.Version, s.URL)))
	})

	// Projects
	mux.HandleFunc("/api/project", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Opts.Store.ListProjects()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("/api/project/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/project/")
		var body struct {
			Name *string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		p, err := s.Opts.Store.UpdateProject(id, body.Name)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, p)
	})

	// Custom providers (OpenAI-compatible / Anthropic / Gemini / Ollama)
	mux.HandleFunc("/api/provider/custom", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		switch r.Method {
		case http.MethodGet:
			cfg := config.MergedConfig(s.Opts.Global, dir)
			writeJSON(w, http.StatusOK, config.ListCustomProviders(cfg))
		case http.MethodPost, http.MethodPut:
			var spec config.CustomProviderSpec
			if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			saved, err := config.SaveCustomProvider(s.Opts.Global, spec)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, saved)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
	mux.HandleFunc("/api/provider/custom/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/provider/custom/")
		if r.Method == http.MethodDelete {
			removed, err := config.DeleteCustomProvider(s.Opts.Global, id)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if !removed {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Custom provider not found"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
	})

	// Provider by ID
	mux.HandleFunc("/api/provider/", func(w http.ResponseWriter, r *http.Request) {
		pid := strings.TrimPrefix(r.URL.Path, "/api/provider/")
		dir := requestDirectory(r)
		cfg := s.configWithCredentials(dir)
		var provModels []models.ModelInfo
		for _, m := range models.ActiveModels(cfg) {
			if m.ProviderID == pid {
				provModels = append(provModels, m)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": pid, "name": pid, "models": provModels})
	})

	// Commands & Skills
	mux.HandleFunc("/api/command", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cmds := []map[string]any{}
		cmdDir := filepath.Join(dir, ".opencode", "command")
		if entries, err := os.ReadDir(cmdDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
					raw, _ := os.ReadFile(filepath.Join(cmdDir, e.Name()))
					cmds = append(cmds, map[string]any{
						"name":     strings.TrimSuffix(e.Name(), ".md"),
						"template": string(raw),
					})
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"location": db.LocationRef{Directory: dir}, "data": cmds})
	})

	mux.HandleFunc("/api/skill", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		skills := []map[string]any{}
		for _, base := range []string{filepath.Join(dir, ".opencode", "skill"), filepath.Join(s.Opts.Global.Config, "skill"), filepath.Join(dir, ".claude", "skills")} {
			if entries, err := os.ReadDir(base); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						skillMD := filepath.Join(base, e.Name(), "SKILL.md")
						if data, err := os.ReadFile(skillMD); err == nil {
							skills = append(skills, map[string]any{
								"id":          e.Name(),
								"name":        e.Name(),
								"location":    skillMD,
								"description": strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0],
							})
						}
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"location": db.LocationRef{Directory: dir}, "data": skills})
	})

	// Filesystem find & read & experimental fs
	mux.HandleFunc("/api/fs/find", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		query := strings.ToLower(r.URL.Query().Get("query"))
		var matches []string
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				if query == "" || strings.Contains(strings.ToLower(rel), query) {
					matches = append(matches, rel)
					if len(matches) >= 200 {
						return fs.SkipAll
					}
				}
			}
			return nil
		})
		writeJSON(w, http.StatusOK, matches)
	})

	mux.HandleFunc("/api/fs/read/", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		rel := strings.TrimPrefix(r.URL.Path, "/api/fs/read/")
		target := filepath.Join(dir, filepath.Clean("/"+rel))
		if !isPathWithinDir(dir, target) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "path escapes workspace directory"})
			return
		}
		data, err := os.ReadFile(target)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": target, "content": string(data)})
	})

	mux.HandleFunc("/api/experimental/fs/write", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if err := os.MkdirAll(filepath.Dir(body.Path), 0o755); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if err := os.WriteFile(body.Path, []byte(body.Content), 0o644); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// VCS full endpoints
	mux.HandleFunc("/api/vcs/status", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
		writeJSON(w, http.StatusOK, map[string]any{"status": string(out)})
	})
	mux.HandleFunc("/api/vcs/branch", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out, _ := exec.Command("git", "-C", dir, "branch", "--format=%(refname:short)").Output()
		lines := []string{}
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l != "" {
				lines = append(lines, l)
			}
		}
		writeJSON(w, http.StatusOK, lines)
	})
	mux.HandleFunc("/api/vcs/diff", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out, _ := exec.Command("git", "-C", dir, "diff").Output()
		writeJSON(w, http.StatusOK, map[string]any{"diff": string(out)})
	})
	mux.HandleFunc("/api/vcs/base", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out, _ := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		writeJSON(w, http.StatusOK, map[string]any{"sha": strings.TrimSpace(string(out))})
	})
	mux.HandleFunc("/api/vcs/init", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		err := exec.Command("git", "-C", dir, "init").Run()
		writeJSON(w, http.StatusOK, map[string]any{"ok": err == nil})
	})

	// Worktrees
	mux.HandleFunc("/api/worktree", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		switch r.Method {
		case http.MethodGet:
			pid, _, _, _ := s.Opts.Store.ResolveProjectID(dir)
			list, _ := s.Opts.Store.ListWorktrees(pid)
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			wt, err := s.Opts.Store.CreateGitWorktree(dir, body.Name)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, wt)
		case http.MethodDelete:
			var body struct {
				Directory string `json:"directory"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = s.Opts.Store.RemoveGitWorktree(body.Directory)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		}
	})
	mux.HandleFunc("/api/worktree/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Shell & PTY endpoints
	mux.HandleFunc("/api/shell", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			shellMu.Lock()
			out := make([]*shellProc, 0, len(shellRegistry))
			for _, sp := range shellRegistry {
				out = append(out, sp)
			}
			shellMu.Unlock()
			writeJSON(w, http.StatusOK, out)
		case http.MethodPost:
			var body struct {
				Command string `json:"command"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			dir := requestDirectory(r)
			id := db.NewID("shl")
			cmd := exec.Command("sh", "-c", body.Command)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			exitCode := 0
			if err != nil {
				exitCode = 1
			}
			sp := &shellProc{ID: id, Command: body.Command, Dir: dir, Output: string(out), Exit: exitCode, Done: true}
			shellMu.Lock()
			shellRegistry[id] = sp
			shellMu.Unlock()
			writeJSON(w, http.StatusOK, sp)
		}
	})
	mux.HandleFunc("/api/shell/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/shell/")
		if strings.HasSuffix(rest, "/output") {
			id := strings.TrimSuffix(rest, "/output")
			shellMu.Lock()
			sp, ok := shellRegistry[id]
			shellMu.Unlock()
			if ok {
				writeJSON(w, http.StatusOK, map[string]any{"output": sp.Output, "exitCode": sp.Exit})
				return
			}
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
			return
		}
		if r.Method == http.MethodDelete {
			shellMu.Lock()
			delete(shellRegistry, rest)
			shellMu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		shellMu.Lock()
		sp, ok := shellRegistry[rest]
		shellMu.Unlock()
		if ok {
			writeJSON(w, http.StatusOK, sp)
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
	})

	// Permissions (live interactive request/reply queue + saved SQLite rules)
	mux.HandleFunc("/api/permission/request", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			s.permMu.Lock()
			out := make([]*pendingPermission, 0, len(s.pendingPerms))
			for _, p := range s.pendingPerms {
				out = append(out, p)
			}
			s.permMu.Unlock()
			writeJSON(w, http.StatusOK, out)
		case http.MethodPost:
			var body struct {
				SessionID string         `json:"sessionID"`
				Action    string         `json:"action"`
				Resource  string         `json:"resource"`
				Reason    string         `json:"reason"`
				Metadata  map[string]any `json:"metadata"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			dir := requestDirectory(r)
			pid, _, _, _ := s.Opts.Store.ResolveProjectID(dir)
			req := &pendingPermission{
				ID:        db.NewID("prq"),
				SessionID: body.SessionID,
				ProjectID: pid,
				Action:    body.Action,
				Resource:  body.Resource,
				Reason:    body.Reason,
				Metadata:  body.Metadata,
				Created:   time.Now().UnixMilli(),
				replyCh:   make(chan string, 1),
			}
			s.permMu.Lock()
			s.pendingPerms[req.ID] = req
			s.permMu.Unlock()
			s.publish(Event{
				Type:     "permission.requested",
				Location: &db.LocationRef{Directory: dir},
				Data: map[string]any{
					"id":        req.ID,
					"sessionID": req.SessionID,
					"action":    req.Action,
					"resource":  req.Resource,
					"reason":    req.Reason,
				},
			})
			writeJSON(w, http.StatusOK, req)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
	mux.HandleFunc("/api/permission/reply", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		var body struct {
			ID       string `json:"id"`
			Decision string `json:"decision"` // "once", "always", "deny"
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		s.permMu.Lock()
		req, ok := s.pendingPerms[body.ID]
		if ok {
			delete(s.pendingPerms, body.ID)
		}
		s.permMu.Unlock()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Permission request not found"})
			return
		}
		dec := strings.ToLower(strings.TrimSpace(body.Decision))
		if dec == "" {
			dec = "deny"
		}
		if dec == "always" {
			_, _ = s.Opts.Store.SavePermissionRule(req.ProjectID, req.Action, req.Resource)
		}
		select {
		case req.replyCh <- dec:
		default:
		}
		s.publish(Event{
			Type: "permission.replied",
			Data: map[string]any{"id": req.ID, "sessionID": req.SessionID, "decision": dec},
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": req.ID, "decision": dec})
	})
	mux.HandleFunc("/api/permission/saved", func(w http.ResponseWriter, r *http.Request) {
		list, _ := s.Opts.Store.ListSavedPermissions(r.URL.Query().Get("project"))
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("/api/permission/saved/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/permission/saved/")
		if r.Method == http.MethodDelete {
			_ = s.Opts.Store.DeleteSavedPermission(id)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// MCP add/remove/connect/disconnect/resource/tools
	mux.HandleFunc("/api/mcp/tools", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		out := []mcp.ToolInfo{}
		if mcpMap, ok := cfg["mcp"].(map[string]any); ok {
			for name, entry := range mcpMap {
				mp, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				if en, ok := mp["enabled"].(bool); ok && !en {
					continue
				}
				if list, err := mcp.ListTools(r.Context(), name, mp); err == nil {
					out = append(out, list...)
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"tools": out})
	})
	mux.HandleFunc("/api/mcp/resource", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		out := []map[string]any{}
		if mcpMap, ok := cfg["mcp"].(map[string]any); ok {
			for name, entry := range mcpMap {
				mp, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				if en, ok := mp["enabled"].(bool); ok && !en {
					continue
				}
				list, err := mcp.ListResources(r.Context(), name, mp)
				if err != nil {
					out = append(out, map[string]any{"server": name, "error": err.Error()})
					continue
				}
				for _, res := range list {
					out = append(out, map[string]any{
						"server":      res.Server,
						"uri":         res.URI,
						"name":        res.Name,
						"description": res.Description,
						"mimeType":    res.MimeType,
					})
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("/api/experimental/mcp/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/mcp/")
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		if strings.HasSuffix(rest, "/connect") || strings.HasSuffix(rest, "/disconnect") {
			name := strings.Split(rest, "/")[0]
			if mcpMap, ok := cfg["mcp"].(map[string]any); ok {
				if entry, ok := mcpMap[name].(map[string]any); ok {
					writeJSON(w, http.StatusOK, mcp.ProbeServer(r.Context(), entry))
					return
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "disconnected"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// Experimental flags, config, blobs, secrets, automations, machines, space, websearch, reference, debug/location
	mux.HandleFunc("/api/experimental/flag", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"machines": strings.Contains(os.Getenv("OPENCODE_FLAGS"), "machines")})
	})
	mux.HandleFunc("/api/experimental/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/experimental/blob", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body struct {
				SessionID string `json:"sessionID"`
				Mime      string `json:"mime"`
				Name      string `json:"name"`
				Data      []byte `json:"data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Mime == "" {
				body.Mime = "application/octet-stream"
			}
			rec, err := s.Opts.Store.CreateBlob(body.SessionID, body.Mime, body.Name, body.Data)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		list, _ := s.Opts.Store.ListBlobs()
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("/api/experimental/blob/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/blob/")
		if strings.HasSuffix(rest, "/content") {
			id := strings.TrimSuffix(rest, "/content")
			data, mime, err := s.Opts.Store.GetBlobContent(id)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Blob not found"})
				return
			}
			w.Header().Set("Content-Type", mime)
			_, _ = w.Write(data)
			return
		}
		if r.Method == http.MethodDelete {
			_ = s.Opts.Store.DeleteBlob(rest)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/experimental/secret", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			list, _ := s.Opts.Store.ListSecrets()
			writeJSON(w, http.StatusOK, list)
		case http.MethodPut, http.MethodPost:
			var body struct {
				Name     string `json:"name"`
				Scope    string `json:"scope"`
				ScopeKey string `json:"scopeKey"`
				Value    string `json:"value"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			rec, err := s.Opts.Store.SetSecret(body.Name, body.Scope, body.ScopeKey, body.Value)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
		case http.MethodDelete:
			_ = s.Opts.Store.DeleteSecret(r.URL.Query().Get("name"))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		}
	})

	mux.HandleFunc("/api/experimental/automation", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body db.AutomationRecord
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Directory == "" {
				body.Directory = requestDirectory(r)
			}
			if body.ProjectID == "" {
				body.ProjectID, _, _, _ = s.Opts.Store.ResolveProjectID(body.Directory)
			}
			rec, err := s.Opts.Store.CreateAutomation(body)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		list, _ := s.Opts.Store.ListAutomations()
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("/api/experimental/automation/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/automation/")
		if strings.HasSuffix(rest, "/pause") {
			_ = s.Opts.Store.UpdateAutomationStatus(strings.TrimSuffix(rest, "/pause"), "paused")
			writeJSON(w, http.StatusOK, map[string]any{"status": "paused"})
			return
		}
		if strings.HasSuffix(rest, "/resume") {
			_ = s.Opts.Store.UpdateAutomationStatus(strings.TrimSuffix(rest, "/resume"), "active")
			writeJSON(w, http.StatusOK, map[string]any{"status": "active"})
			return
		}
		if strings.HasSuffix(rest, "/run") {
			id := strings.TrimSuffix(rest, "/run")
			rec, err := s.Opts.Store.GetAutomation(id)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			res, err := s.runAutomation(r.Context(), *rec)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "result": res})
				return
			}
			writeJSON(w, http.StatusOK, res)
			return
		}
		if r.Method == http.MethodGet {
			rec, err := s.Opts.Store.GetAutomation(rest)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		if r.Method == http.MethodPatch {
			var body struct {
				Name    *string `json:"name"`
				Trigger *string `json:"trigger"`
				TZ      *string `json:"tz"`
				Action  *string `json:"action"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			rec, err := s.Opts.Store.UpdateAutomation(rest, body.Name, body.Trigger, body.TZ, body.Action)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		if r.Method == http.MethodDelete {
			_ = s.Opts.Store.DeleteAutomation(rest)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/experimental/machine/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/machine/")
		if r.Method == http.MethodDelete {
			if err := s.Opts.Store.RemoveMachine(rest); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/experimental/space/write", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Space string `json:"space"`
			Key   string `json:"key"`
			Value any    `json:"value"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		rev, _ := s.Opts.Store.SpaceWrite(body.Space, body.Key, body.Value)
		writeJSON(w, http.StatusOK, map[string]any{"revision": rev})
	})
	mux.HandleFunc("/api/experimental/space/sync", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Space string `json:"space"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		data, _ := s.Opts.Store.SpaceSync(body.Space)
		writeJSON(w, http.StatusOK, data)
	})

	mux.HandleFunc("/api/experimental/generate/text", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Prompt     string `json:"prompt"`
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.ProviderID == "" {
			body.ProviderID = "opencode"
		}
		if body.ModelID == "" {
			body.ModelID = "big-pickle"
		}
		dir := requestDirectory(r)
		cfg := s.configWithCredentials(dir)
		res, err := s.llm.Complete(r.Context(), body.ProviderID, body.ModelID, cfg, []provider.Message{{Role: "user", Content: body.Prompt}}, nil, nil)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": res.Text})
	})
	mux.HandleFunc("/api/experimental/generate/image", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Prompt     string `json:"prompt"`
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
			Size       string `json:"size"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cfg := s.configWithCredentials(requestDirectory(r))
		res, err := s.llm.GenerateImage(r.Context(), body.ProviderID, body.ModelID, cfg, body.Prompt, body.Size, filepath.Join(s.Opts.Global.Data, "media"))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("/api/experimental/generate/speech", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text       string `json:"text"`
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
			Voice      string `json:"voice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cfg := s.configWithCredentials(requestDirectory(r))
		audio, fp, err := s.llm.GenerateSpeech(r.Context(), body.ProviderID, body.ModelID, cfg, body.Text, body.Voice, filepath.Join(s.Opts.Global.Data, "media"))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"bytes": len(audio), "filePath": fp})
	})
	mux.HandleFunc("/api/experimental/generate/transcription", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ProviderID string `json:"providerID"`
			ModelID    string `json:"modelID"`
			FilePath   string `json:"filePath"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		raw, err := os.ReadFile(body.FilePath)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cfg := s.configWithCredentials(requestDirectory(r))
		txt, err := s.llm.TranscribeAudio(r.Context(), body.ProviderID, body.ModelID, cfg, body.FilePath, raw)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": txt})
	})
	mux.HandleFunc("/api/experimental/generate/video", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Prompt      string `json:"prompt"`
			ProviderID  string `json:"providerID"`
			ModelID     string `json:"modelID"`
			AspectRatio string `json:"aspectRatio"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cfg := s.configWithCredentials(requestDirectory(r))
		res, err := s.llm.GenerateVideo(r.Context(), body.ProviderID, body.ModelID, cfg, body.Prompt, body.AspectRatio)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/plugin/check", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		writeJSON(w, http.StatusOK, plugin.CheckPackages(cfg))
	})
	mux.HandleFunc("/api/plugin/update", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		var body struct {
			Target string `json:"target"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		res, err := plugin.UpdatePackages(s.Opts.Global, cfg, body.Target)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("/api/plugin/gui", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out := []map[string]any{}
		for _, base := range []string{filepath.Join(dir, ".opencode", "plugin"), filepath.Join(s.Opts.Global.Config, "plugin")} {
			if entries, err := os.ReadDir(base); err == nil {
				for _, e := range entries {
					out = append(out, map[string]any{
						"name": e.Name(),
						"path": filepath.Join(base, e.Name()),
						"dir":  e.IsDir(),
					})
				}
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("/api/reference", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		q := strings.ToLower(r.URL.Query().Get("query"))
		refs := []map[string]any{}
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == "vendor") {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				if q == "" || strings.Contains(strings.ToLower(rel), q) {
					refs = append(refs, map[string]any{"kind": "file", "name": rel, "path": p})
					if len(refs) >= 120 {
						return fs.SkipAll
					}
				}
			}
			return nil
		})
		writeJSON(w, http.StatusOK, refs)
	})
	mux.HandleFunc("/api/lsp", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, lsp.ProbeServers())
	})
	mux.HandleFunc("/api/lsp/active", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"clients": lsp.DefaultManager.Active()})
	})
	mux.HandleFunc("/api/plugin/tools", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		specs := plugin.DiscoverCustomTools(r.Context(), s.Opts.Global.Config, dir)
		writeJSON(w, http.StatusOK, map[string]any{"tools": specs})
	})
	mux.HandleFunc("/api/plugin/hook", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		dir := requestDirectory(r)
		var body struct {
			Event   string         `json:"event"`
			Payload map[string]any `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Event == "" {
			body.Event = "ping"
		}
		results := plugin.RunHook(r.Context(), s.Opts.Global.Config, dir, body.Event, body.Payload)
		writeJSON(w, http.StatusOK, map[string]any{"event": body.Event, "results": results})
	})
	mux.HandleFunc("/api/lsp/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		diags := lsp.DefaultManager.CachedDiagnostics(dir)
		diags = append(diags, lsp.CollectDiagnostics(r.Context(), dir)...)
		if diags == nil {
			diags = []lsp.Diagnostic{}
		}
		writeJSON(w, http.StatusOK, diags)
	})
	resolveLSPFile := func(r *http.Request) (string, string, int, int, bool) {
		dir := requestDirectory(r)
		file := r.URL.Query().Get("file")
		if file == "" {
			return dir, "", 0, 0, false
		}
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		line, col := 1, 1
		if v := r.URL.Query().Get("line"); v != "" {
			_, _ = fmt.Sscanf(v, "%d", &line)
		}
		if v := r.URL.Query().Get("col"); v != "" {
			_, _ = fmt.Sscanf(v, "%d", &col)
		}
		return dir, file, line, col, true
	}
	mux.HandleFunc("/api/lsp/symbols", func(w http.ResponseWriter, r *http.Request) {
		dir, file, _, _, ok := resolveLSPFile(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file query param required"})
			return
		}
		client, err := lsp.DefaultManager.GetOrStart(r.Context(), dir, file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error(), "symbols": []any{}})
			return
		}
		syms, err := client.DocumentSymbols(file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "error": err.Error(), "symbols": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "symbols": syms})
	})
	mux.HandleFunc("/api/lsp/hover", func(w http.ResponseWriter, r *http.Request) {
		dir, file, line, col, ok := resolveLSPFile(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file query param required"})
			return
		}
		client, err := lsp.DefaultManager.GetOrStart(r.Context(), dir, file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error(), "hover": ""})
			return
		}
		txt, err := client.Hover(file, line, col)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "error": err.Error(), "hover": ""})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "hover": txt})
	})
	mux.HandleFunc("/api/lsp/definition", func(w http.ResponseWriter, r *http.Request) {
		dir, file, line, col, ok := resolveLSPFile(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file query param required"})
			return
		}
		client, err := lsp.DefaultManager.GetOrStart(r.Context(), dir, file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error(), "locations": []any{}})
			return
		}
		locs, err := client.Definition(file, line, col)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "error": err.Error(), "locations": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "locations": locs})
	})
	mux.HandleFunc("/api/lsp/references", func(w http.ResponseWriter, r *http.Request) {
		dir, file, line, col, ok := resolveLSPFile(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file query param required"})
			return
		}
		client, err := lsp.DefaultManager.GetOrStart(r.Context(), dir, file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error(), "locations": []any{}})
			return
		}
		locs, err := client.References(file, line, col)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "error": err.Error(), "locations": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "locations": locs})
	})
	mux.HandleFunc("/api/lsp/completion", func(w http.ResponseWriter, r *http.Request) {
		dir, file, line, col, ok := resolveLSPFile(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file query param required"})
			return
		}
		client, err := lsp.DefaultManager.GetOrStart(r.Context(), dir, file)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error(), "items": []any{}})
			return
		}
		items, err := client.Completion(file, line, col)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "error": err.Error(), "items": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"available": true, "warm": true, "items": items})
	})
	mux.HandleFunc("/api/fs/watch", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Streaming unsupported"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		_, _ = w.Write([]byte(": connected\n\n"))
		flusher.Flush()
		watchDirectory(r.Context(), dir, 1200*time.Millisecond, func(ev FileChangeEvent) {
			s.publishFileChange(dir, ev)
			b, _ := json.Marshal(ev)
			_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
			flusher.Flush()
		})
	})
	mux.HandleFunc("/api/debug/location", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []string{requestDirectory(r)})
	})
	mux.HandleFunc("/api/websearch/provider", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []string{"exa", "firecrawl", "tavily", "perplexity"})
	})
	mux.HandleFunc("/api/experimental/migration/v1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"migrated": true})
	})
	mux.HandleFunc("/api/experimental/usage/limits", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		stats, _ := s.Opts.Store.ComputeSessionStats(0, 0, "", "summary")
		limits := []map[string]any{}
		if b, ok := cfg["budget"].(map[string]any); ok {
			if maxUSD, ok := b["maxUSD"].(float64); ok && maxUSD > 0 {
				limits = append(limits, map[string]any{
					"kind":  "cost_usd",
					"used":  stats.Cost,
					"limit": maxUSD,
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"tokens": stats.Tokens,
			"cost":   stats.Cost,
			"limits": limits,
		})
	})
	mux.HandleFunc("/api/pty", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			out := make([]ptySession, 0)
			livePTYMu.Lock()
			for _, lp := range livePTYMap {
				out = append(out, lp.snapshot())
			}
			livePTYMu.Unlock()
			ptyMu.Lock()
			for _, ps := range ptyRegistry {
				out = append(out, *ps)
			}
			ptyMu.Unlock()
			writeJSON(w, http.StatusOK, out)
		case http.MethodPost:
			var body struct {
				Title   string   `json:"title"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
				Cwd     string   `json:"cwd"`
				Cols    int      `json:"cols"`
				Rows    int      `json:"rows"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			dir := body.Cwd
			if dir == "" {
				dir = requestDirectory(r)
			}
			cmdStr := body.Command
			if cmdStr == "" {
				cmdStr = "sh"
			}
			title := body.Title
			if title == "" {
				title = filepath.Base(cmdStr)
			}
			id := db.NewID("pty")
			// Try real /dev/ptmx interactive PTY first (Linux/Android Termux).
			if lp, err := startLivePTY(id, title, cmdStr, body.Args, dir, body.Cols, body.Rows); err == nil {
				isInteractiveShell := body.Command == "" || body.Command == "sh" || body.Command == "bash"
				if !isInteractiveShell && len(body.Args) == 0 {
					select {
					case <-lp.doneCh:
					case <-time.After(1500 * time.Millisecond):
					}
				}
				writeJSON(w, http.StatusOK, lp.snapshot())
				return
			}
			// Fallback to batch exec if /dev/ptmx unavailable.
			ps := &ptySession{
				ID:        id,
				Title:     title,
				Command:   cmdStr,
				Dir:       dir,
				Status:    "exited",
				CreatedAt: time.Now().UnixMilli(),
			}
			if body.Command != "" {
				var cmd *exec.Cmd
				if len(body.Args) > 0 {
					cmd = exec.Command(body.Command, body.Args...)
				} else {
					cmd = exec.Command("sh", "-c", body.Command)
				}
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				ps.Output = string(out)
				if err != nil {
					ps.ExitCode = 1
				}
			} else {
				ps.Status = "running"
			}
			ptyMu.Lock()
			ptyRegistry[ps.ID] = ps
			ptyMu.Unlock()
			writeJSON(w, http.StatusOK, ps)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
	mux.HandleFunc("/api/pty/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/pty/")
		if strings.HasSuffix(rest, "/stream") {
			id := strings.TrimSuffix(rest, "/stream")
			flusher, ok := w.(http.Flusher)
			if !ok {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "Streaming unsupported"})
				return
			}
			livePTYMu.Lock()
			lp, isLive := livePTYMap[id]
			livePTYMu.Unlock()
			if isLive {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-cache")
				snap := lp.snapshot()
				b, _ := json.Marshal(map[string]any{"id": snap.ID, "output": snap.Output, "exitCode": snap.ExitCode, "status": snap.Status})
				_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
				flusher.Flush()
				ch := make(chan []byte, 32)
				lp.mu.Lock()
				lp.subs[ch] = struct{}{}
				lp.mu.Unlock()
				defer func() {
					lp.mu.Lock()
					delete(lp.subs, ch)
					lp.mu.Unlock()
				}()
				for {
					select {
					case <-r.Context().Done():
						return
					case chunk := <-ch:
						cb, _ := json.Marshal(map[string]any{"id": id, "chunk": string(chunk), "status": "running"})
						_, _ = w.Write([]byte("data: " + string(cb) + "\n\n"))
						flusher.Flush()
					case <-lp.doneCh:
						fin := lp.snapshot()
						fb, _ := json.Marshal(map[string]any{"id": fin.ID, "exitCode": fin.ExitCode, "status": fin.Status})
						_, _ = w.Write([]byte("data: " + string(fb) + "\n\n"))
						flusher.Flush()
						return
					}
				}
			}
			ptyMu.Lock()
			ps, ok := ptyRegistry[id]
			ptyMu.Unlock()
			if !ok {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "PTY not found"})
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			b, _ := json.Marshal(map[string]any{"id": ps.ID, "output": ps.Output, "exitCode": ps.ExitCode, "status": ps.Status})
			_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
			flusher.Flush()
			return
		}
		if strings.HasSuffix(rest, "/resize") {
			id := strings.TrimSuffix(rest, "/resize")
			var body struct {
				Cols int `json:"cols"`
				Rows int `json:"rows"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			livePTYMu.Lock()
			lp, isLive := livePTYMap[id]
			livePTYMu.Unlock()
			if isLive {
				if err := lp.resize(body.Cols, body.Rows); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "cols": body.Cols, "rows": body.Rows, "rawPty": isLive})
			return
		}
		id := rest
		livePTYMu.Lock()
		lp, isLive := livePTYMap[id]
		livePTYMu.Unlock()
		if isLive {
			switch r.Method {
			case http.MethodGet:
				writeJSON(w, http.StatusOK, lp.snapshot())
			case http.MethodPost:
				var body struct {
					Input string `json:"input"`
					Raw   bool   `json:"raw"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body.Input != "" {
					if lp.snapshot().Status == "running" {
						data := body.Input
						if !body.Raw && !strings.HasSuffix(data, "\n") {
							data += "\n"
						}
						_ = lp.writeInput(data)
						if !body.Raw {
							time.Sleep(150 * time.Millisecond)
						}
					} else if !body.Raw {
						cmd := exec.Command("sh", "-c", body.Input)
						cmd.Dir = lp.dir
						out, err := cmd.CombinedOutput()
						lp.mu.Lock()
						lp.output = append(lp.output, out...)
						if err != nil {
							lp.exitCode = 1
						} else {
							lp.exitCode = 0
						}
						lp.mu.Unlock()
					}
				}
				writeJSON(w, http.StatusOK, lp.snapshot())
			case http.MethodDelete:
				livePTYMu.Lock()
				delete(livePTYMap, id)
				livePTYMu.Unlock()
				ptyMu.Lock()
				delete(ptyRegistry, id)
				ptyMu.Unlock()
				lp.closePTY()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
			default:
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			}
			return
		}
		switch r.Method {
		case http.MethodGet:
			ptyMu.Lock()
			ps, ok := ptyRegistry[id]
			ptyMu.Unlock()
			if !ok {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "PTY not found"})
				return
			}
			writeJSON(w, http.StatusOK, ps)
		case http.MethodPost:
			var body struct {
				Input string `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			ptyMu.Lock()
			ps, ok := ptyRegistry[id]
			ptyMu.Unlock()
			if !ok {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "PTY not found"})
				return
			}
			if strings.TrimSpace(body.Input) != "" {
				cmd := exec.Command("sh", "-c", body.Input)
				cmd.Dir = ps.Dir
				out, err := cmd.CombinedOutput()
				ptyMu.Lock()
				ps.Output += string(out)
				if err != nil {
					ps.ExitCode = 1
				} else {
					ps.ExitCode = 0
				}
				ptyMu.Unlock()
			}
			writeJSON(w, http.StatusOK, ps)
		case http.MethodDelete:
			ptyMu.Lock()
			delete(ptyRegistry, id)
			ptyMu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
	mux.HandleFunc("/api/experimental/artifacts", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		switch r.Method {
		case http.MethodGet:
			pid := r.URL.Query().Get("projectID")
			sid := r.URL.Query().Get("sessionID")
			list, err := s.Opts.Store.ListArtifacts(pid, sid)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			var body db.ArtifactRecord
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			if body.Directory == "" {
				body.Directory = dir
			}
			if body.ProjectID == "" {
				body.ProjectID, _, _, _ = s.Opts.Store.ResolveProjectID(body.Directory)
			}
			if body.Title == "" {
				body.Title = "Artifact"
			}
			if body.Entry == "" {
				body.Entry = "index.html"
			}
			if body.URL == "" {
				body.URL = s.URL + "/api/experimental/artifacts"
			}
			rec, err := s.Opts.Store.CreateArtifact(body)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
	mux.HandleFunc("/api/experimental/artifacts/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/artifacts/")
		if rest == "providers" {
			writeJSON(w, http.StatusOK, []string{"local"})
			return
		}
		if idx := strings.Index(rest, "/view/"); idx >= 0 {
			artID := rest[:idx]
			rel := filepath.Clean(strings.TrimLeft(rest[idx+len("/view/"):], "/\\"))
			if rel == "." || rel == "" {
				rel = "index.html"
			}
			if strings.HasPrefix(rel, "..") {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "invalid artifact path"})
				return
			}
			artPath := filepath.Join(s.Opts.Global.Data, "artifacts", artID, rel)
			if info, err := os.Stat(artPath); err == nil && !info.IsDir() {
				http.ServeFile(w, r, artPath)
				return
			}
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Artifact file not found"})
			return
		}
		if r.Method == http.MethodGet {
			rec, err := s.Opts.Store.GetArtifact(rest)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Artifact not found"})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		if r.Method == http.MethodPatch {
			var body struct {
				Title    *string `json:"title"`
				Entry    *string `json:"entry"`
				URL      *string `json:"url"`
				Manifest *string `json:"manifest"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			rec, err := s.Opts.Store.UpdateArtifact(rest, body.Title, body.Entry, body.URL, body.Manifest)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
			return
		}
		if r.Method == http.MethodDelete {
			_ = os.RemoveAll(filepath.Join(s.Opts.Global.Data, "artifacts", rest))
			_ = s.Opts.Store.DeleteArtifact(rest)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": rest})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Artifact not found"})
	})
	mux.HandleFunc("/api/experimental/artifacts/providers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []string{"local"})
	})
	mux.HandleFunc("/api/experimental/push", func(w http.ResponseWriter, r *http.Request) {
		const kvKey = "push_subscriptions"
		loadSubs := func() []map[string]any {
			raw, ok := s.Opts.Store.GetKV(kvKey)
			if !ok || raw == "" {
				return []map[string]any{}
			}
			var arr []map[string]any
			if json.Unmarshal([]byte(raw), &arr) != nil {
				return []map[string]any{}
			}
			return arr
		}
		saveSubs := func(arr []map[string]any) error {
			b, _ := json.Marshal(arr)
			return s.Opts.Store.SetKV(kvKey, string(b))
		}
		switch r.Method {
		case http.MethodGet:
			subs := loadSubs()
			writeJSON(w, http.StatusOK, map[string]any{"enabled": len(subs) > 0, "subscriptions": subs})
		case http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			if _, ok := body["id"]; !ok {
				body["id"] = db.NewID("psh")
			}
			subs := append(loadSubs(), body)
			if err := saveSubs(subs); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "subscription": body})
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			subs := loadSubs()
			kept := make([]map[string]any, 0, len(subs))
			for _, sub := range subs {
				if sid, _ := sub["id"].(string); id != "" && sid != id {
					kept = append(kept, sub)
				}
			}
			_ = saveSubs(kept)
			writeJSON(w, http.StatusOK, map[string]any{"enabled": len(kept) > 0, "subscriptions": kept})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	// Add machine POST support on /api/experimental/machine
	_ = time.Now
	_ = hex.EncodeToString
	_ = rand.Read
}
