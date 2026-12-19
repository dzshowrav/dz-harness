package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshowrav/dz-harness/internal/agent"
	"github.com/dzshowrav/dz-harness/internal/browser"
	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/fs"
	"github.com/dzshowrav/dz-harness/internal/lsp"
	"github.com/dzshowrav/dz-harness/internal/mcp"
	"github.com/dzshowrav/dz-harness/internal/memory"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/plugin"
	"github.com/dzshowrav/dz-harness/internal/provider"
	"github.com/dzshowrav/dz-harness/internal/snapshot"
	"github.com/dzshowrav/dz-harness/internal/thinking"
	"github.com/dzshowrav/dz-harness/internal/tools"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// Event represents an SSE event emitted on /api/event.
type Event struct {
	ID       string            `json:"id"`
	Type     string            `json:"type"`
	Created  int64             `json:"created"`
	Location *db.LocationRef   `json:"location,omitempty"`
	Data     map[string]any    `json:"data"`
}

// Options configures the HTTP API server.
type Options struct {
	Mode     string // "default", "service", "stdio"
	Hostname string
	Port     int
	Cors     []string
	Password string
	Global   paths.Global
	Store    *db.Store
	RegFile  string
	ServiceID string
}

// pendingPermission tracks an interactive permission prompt awaiting client reply.
type pendingPermission struct {
	ID        string         `json:"id"`
	SessionID string         `json:"sessionID,omitempty"`
	ProjectID string         `json:"projectID,omitempty"`
	Action    string         `json:"action"`
	Resource  string         `json:"resource"`
	Reason    string         `json:"reason,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Created   int64          `json:"timeCreated"`
	replyCh   chan string    `json:"-"`
}

// Server hosts OpenCode's v2 HTTP API and session execution engine.
type Server struct {
	Opts     Options
	Auth     AuthConfig
	URL      string
	listener net.Listener
	httpSrv  *http.Server
	llm        *provider.Client
	seqThink   *thinking.Engine
	browserMu  sync.Mutex
	browserEng *browser.Engine

	mu           sync.RWMutex
	subs         map[chan Event]struct{}
	active       map[string]context.CancelFunc
	pairing      map[string]int64
	machines     map[string]int64
	permMu       sync.Mutex
	pendingPerms map[string]*pendingPermission
	pendingForms map[string][]map[string]any
	questionChs  map[string]chan string
	schedOnce    sync.Once
	schedStop    chan struct{}
}

// Start creates and starts listening on the HTTP v2 API server.
func Start(opts Options) (*Server, error) {
	if opts.Hostname == "" {
		opts.Hostname = "127.0.0.1"
	}
	if opts.Password == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		opts.Password = base64.RawURLEncoding.EncodeToString(b)
	}
	addr := net.JoinHostPort(opts.Hostname, strconv.Itoa(opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	boundAddr := ln.Addr().String()
	srvURL := "http://" + boundAddr
	if strings.HasPrefix(opts.Hostname, "0.0.0.0") {
		_, p, _ := net.SplitHostPort(boundAddr)
		srvURL = "http://127.0.0.1:" + p
	}

	s := &Server{
		Opts:     opts,
		Auth:     AuthConfig{Username: "opencode", Password: opts.Password},
		URL:      srvURL,
		listener: ln,
		llm:          provider.NewClient(),
		seqThink:     thinking.NewEngine(opts.Store),
		subs:         map[chan Event]struct{}{},
		active:       map[string]context.CancelFunc{},
		pairing:      map[string]int64{},
		machines:     map[string]int64{},
		pendingPerms: map[string]*pendingPermission{},
		pendingForms: map[string][]map[string]any{},
		questionChs:  map[string]chan string{},
		schedStop:    make(chan struct{}),
	}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	s.httpSrv = &http.Server{Handler: s.middleware(mux)}

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	s.startAutomationScheduler()

	if opts.RegFile != "" {
		if err := s.writeRegistration(); err != nil {
			_ = s.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close shuts down the server, warm LSP clients, live PTY sessions, browser engine, and removes owned registration.
func (s *Server) Close() error {
	s.schedOnce.Do(func() {
		if s.schedStop != nil {
			close(s.schedStop)
		}
	})
	s.browserMu.Lock()
	bEng := s.browserEng
	s.browserEng = nil
	s.browserMu.Unlock()
	if bEng != nil {
		_ = bEng.Close()
	}
	lsp.DefaultManager.CloseAll()
	livePTYMu.Lock()
	ptys := make([]*livePTY, 0, len(livePTYMap))
	for k, lp := range livePTYMap {
		ptys = append(ptys, lp)
		delete(livePTYMap, k)
	}
	livePTYMu.Unlock()
	for _, lp := range ptys {
		lp.closePTY()
	}
	if s.Opts.RegFile != "" {
		if reg, err := ReadRegistration(s.Opts.RegFile); err == nil && reg != nil && reg.ID == s.Opts.ServiceID {
			_ = os.Remove(s.Opts.RegFile)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) writeRegistration() error {
	if err := os.MkdirAll(filepath.Dir(s.Opts.RegFile), 0o755); err != nil {
		return err
	}
	reg := RegistrationInfo{
		ID:       s.Opts.ServiceID,
		Version:  version.Version,
		URL:      s.URL,
		PID:      os.Getpid(),
		Password: s.Opts.Password,
	}
	b, _ := json.Marshal(reg)
	tmp := s.Opts.RegFile + "." + s.Opts.ServiceID + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Opts.RegFile)
}

func (s *Server) publish(evt Event) {
	if evt.ID == "" {
		evt.ID = db.NewID("evt")
	}
	if evt.Created == 0 {
		evt.Created = time.Now().UnixMilli()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for ch := range s.subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			for _, allowed := range s.Opts.Cors {
				if allowed == origin || allowed == "*" {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Opencode-Directory")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					break
				}
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path != "/" && r.URL.Path != "/logo.svg" && r.URL.Path != "/favicon.svg" && !strings.HasPrefix(r.URL.Path, "/auth/connect/") {
			if !s.Auth.Authorized(r) {
				w.Header().Set("WWW-Authenticate", `Basic realm="DZ HARNESS"`)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Unauthorized"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func requestDirectory(r *http.Request) string {
	if d := r.URL.Query().Get("directory"); d != "" {
		return d
	}
	if h := r.Header.Get("x-opencode-directory"); h != "" {
		if dec, err := url.QueryUnescape(h); err == nil {
			return dec
		}
		return h
	}
	wd, _ := os.Getwd()
	return wd
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	s.registerExtendedRoutes(mux)
	s.registerMemoryRoutes(mux)

	mux.HandleFunc("/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(OpenAPISpec(s.URL))
	})

	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		hn, _ := os.Hostname()
		writeJSON(w, http.StatusOK, map[string]any{
			"version":      version.Version,
			"pid":          os.Getpid(),
			"hostname":     hn,
			"urls":         []string{s.URL},
			"paths":        map[string]string{"tmp": s.Opts.Global.Tmp},
			"capabilities": map[string]bool{"persistentPty": true},
		})
	})

	mux.HandleFunc("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		code := hex.EncodeToString(b)
		expiresIn := int64(300)
		s.mu.Lock()
		s.pairing[code] = time.Now().Unix() + expiresIn
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"code": code, "expires_in": expiresIn})
	})

	mux.HandleFunc("/auth/connect/", func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.URL.Path, "/auth/connect/")
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/#pair="+url.QueryEscape(code), http.StatusFound)
			return
		}
		s.mu.Lock()
		exp, ok := s.pairing[code]
		if ok {
			delete(s.pairing, code)
		}
		s.mu.Unlock()
		if !ok || time.Now().Unix() > exp {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Pairing link expired or already used"})
			return
		}
		tok := s.Auth.IssueSessionToken(time.Now())
		writeJSON(w, http.StatusOK, map[string]any{"token": tok})
	})

	mux.HandleFunc("/api/event", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		ch := make(chan Event, 64)
		s.mu.Lock()
		s.subs[ch] = struct{}{}
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.subs, ch)
			s.mu.Unlock()
		}()

		// Send initial connected heartbeat event so clients waiting on first stream item unblock immediately.
		initEvt := Event{ID: db.NewID("evt"), Type: "server.connected", Created: time.Now().UnixMilli(), Data: map[string]any{}}
		b, _ := json.Marshal(initEvt)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case evt := <-ch:
				eb, _ := json.Marshal(evt)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", eb)
				flusher.Flush()
			case <-ticker.C:
				_, _ = fmt.Fprintf(w, ": heartbeat\n\n")
				flusher.Flush()
			}
		}
	})

	mux.HandleFunc("/api/location", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid, worktree, vcs, _ := s.Opts.Store.ResolveProjectID(dir)
		writeJSON(w, http.StatusOK, map[string]any{
			"directory": dir,
			"worktree":  worktree,
			"project": map[string]any{
				"id":       pid,
				"worktree": worktree,
				"vcs":      vcs,
				"name":     filepath.Base(worktree),
			},
		})
	})

	mux.HandleFunc("/api/location/reload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		writeJSON(w, http.StatusOK, config.DiscoverConfigEntries(s.Opts.Global, dir))
	})

	mux.HandleFunc("/api/config/shell", func(w http.ResponseWriter, r *http.Request) {
		sh := os.Getenv("SHELL")
		if sh == "" {
			sh = "sh"
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": []string{sh}})
	})

	mux.HandleFunc("/api/agent", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		writeJSON(w, http.StatusOK, map[string]any{
			"location": db.LocationRef{Directory: dir},
			"data":     agent.BuiltinAgents(dir, s.Opts.Global.Home),
		})
	})

	mux.HandleFunc("/api/agent/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/agent/")
		dir := requestDirectory(r)
		for _, a := range agent.BuiltinAgents(dir, s.Opts.Global.Home) {
			if a.ID == id {
				writeJSON(w, http.StatusOK, a)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Agent not found"})
	})

	mux.HandleFunc("/api/model", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := s.configWithCredentials(dir)
		writeJSON(w, http.StatusOK, map[string]any{
			"location": db.LocationRef{Directory: dir},
			"data":     models.ActiveModels(cfg),
		})
	})

	mux.HandleFunc("/api/model/default", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := s.configWithCredentials(dir)
		if m, ok := cfg["model"].(string); ok && strings.Contains(m, "/") {
			parts := strings.SplitN(m, "/", 2)
			writeJSON(w, http.StatusOK, db.ModelRef{ProviderID: parts[0], ID: parts[1]})
			return
		}
		list := models.ActiveModels(cfg)
		if len(list) > 0 {
			writeJSON(w, http.StatusOK, db.ModelRef{ProviderID: list[0].ProviderID, ID: list[0].ID})
			return
		}
		writeJSON(w, http.StatusOK, db.ModelRef{ProviderID: "opencode", ID: "big-pickle"})
	})

	mux.HandleFunc("/api/provider", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := s.configWithCredentials(dir)
		list := models.ActiveModels(cfg)
		seen := map[string]bool{}
		provs := []map[string]any{}
		for _, m := range list {
			if !seen[m.ProviderID] {
				seen[m.ProviderID] = true
				provs = append(provs, map[string]any{"id": m.ProviderID, "name": m.ProviderID})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"location": db.LocationRef{Directory: dir}, "data": provs})
	})

	mux.HandleFunc("/api/integration", func(w http.ResponseWriter, r *http.Request) {
		type connEntry struct {
			Type   string `json:"type"`
			Name   string `json:"name,omitempty"`
			ID     string `json:"id,omitempty"`
			Label  string `json:"label,omitempty"`
			Active bool   `json:"active,omitempty"`
		}
		type integEntry struct {
			ID          string      `json:"id"`
			Name        string      `json:"name"`
			Category    string      `json:"category,omitempty"`
			Env         []string    `json:"env,omitempty"`
			BaseURL     string      `json:"baseURL,omitempty"`
			Custom      bool        `json:"custom,omitempty"`
			Connections []connEntry `json:"connections"`
		}
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		creds, _ := s.Opts.Store.ListCredentials()
		byInteg := map[string][]connEntry{}
		for _, c := range creds {
			byInteg[c.IntegrationID] = append(byInteg[c.IntegrationID], connEntry{
				Type:   "credential",
				ID:     c.ID,
				Label:  c.Label,
				Active: c.Active,
			})
		}
		out := []integEntry{}
		seen := map[string]int{}
		for _, cp := range config.ListCustomProviders(cfg) {
			conns := append([]connEntry{}, byInteg[cp.ID]...)
			if cp.BaseURL != "" {
				lbl := cp.BaseURL
				if cp.HasKey {
					lbl += " (key set)"
				}
				conns = append(conns, connEntry{Type: "config", Name: cp.BaseURL, Label: lbl, Active: true})
			}
			entry := integEntry{
				ID:          cp.ID,
				Name:        cp.Name,
				Category:    "Custom",
				BaseURL:     cp.BaseURL,
				Custom:      true,
				Connections: conns,
			}
			seen[cp.ID] = len(out)
			out = append(out, entry)
		}
		for _, ki := range models.AllIntegrations() {
			if idx, exists := seen[ki.ID]; exists {
				if len(out[idx].Env) == 0 {
					out[idx].Env = ki.EnvVars
				}
				continue
			}
			conns := append([]connEntry{}, byInteg[ki.ID]...)
			for _, envName := range ki.EnvVars {
				if os.Getenv(envName) != "" {
					conns = append(conns, connEntry{Type: "env", Name: envName})
				}
			}
			out = append(out, integEntry{
				ID:          ki.ID,
				Name:        ki.Name,
				Category:    ki.Category,
				Env:         ki.EnvVars,
				Connections: conns,
			})
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("/api/integration/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/integration/")
		parts := strings.Split(rest, "/")
		id := parts[0]
		if len(parts) >= 3 && parts[1] == "connect" && parts[2] == "key" && r.Method == http.MethodPost {
			var body struct {
				Key   string `json:"key"`
				Label string `json:"label"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Label == "" {
				body.Label = id
			}
			rec := db.CredentialRecord{
				ID:            db.NewID("crd"),
				IntegrationID: id,
				Label:         body.Label,
				Value:         map[string]any{"type": "api", "key": body.Key},
				Active:        true,
			}
			created, _, err := s.Opts.Store.CreateCredential(rec)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			_ = s.Opts.Store.ActivateCredential(created.ID)
			writeJSON(w, http.StatusOK, created)
			return
		}
		for _, ki := range models.AllIntegrations() {
			if ki.ID == id {
				writeJSON(w, http.StatusOK, map[string]any{"id": ki.ID, "name": ki.Name, "category": ki.Category, "env": ki.EnvVars})
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Integration not found"})
	})

	mux.HandleFunc("/api/credential", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			list, err := s.Opts.Store.ListCredentials()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			var rec db.CredentialRecord
			if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			created, conflict, err := s.Opts.Store.CreateCredential(rec)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if conflict {
				writeJSON(w, http.StatusConflict, map[string]any{"error": "Credential already exists"})
				return
			}
			writeJSON(w, http.StatusOK, created)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/credential/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/credential/")
		if strings.HasSuffix(rest, "/activate") && r.Method == http.MethodPost {
			id := strings.TrimSuffix(rest, "/activate")
			if err := s.Opts.Store.ActivateCredential(id); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		if r.Method == http.MethodDelete {
			if err := s.Opts.Store.DeleteCredential(rest); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
	})

	mux.HandleFunc("/api/mcp", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		entries := []mcp.ServerEntry{
			{
				Name:   "agentmemory",
				Type:   "builtin",
				Status: mcp.ServerStatus{Status: "connected"},
			},
			{
				Name:   "sequential-thinking",
				Type:   "builtin",
				Status: mcp.ServerStatus{Status: "connected"},
			},
			{
				Name:   "filesystem",
				Type:   "builtin",
				Status: mcp.ServerStatus{Status: "connected"},
			},
			{
				Name:   "playwright",
				Type:   "builtin",
				Status: mcp.ServerStatus{Status: "connected"},
			},
		}
		entries = append(entries, mcp.ListFromConfig(cfg)...)
		writeJSON(w, http.StatusOK, map[string]any{
			"location": db.LocationRef{Directory: dir},
			"data":     entries,
		})
	})

	mux.HandleFunc("/api/browser", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		eng := s.getBrowserEngine(dir, cfg)
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, eng.Status())
		case http.MethodPost:
			var body struct {
				Action string `json:"action"` // "setup", "close"
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Action {
			case "setup":
				var logBuf strings.Builder
				err := browser.InstallChromium(r.Context(), &logBuf)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error(), "log": logBuf.String()})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": eng.Status(), "log": logBuf.String()})
			case "close":
				_ = eng.Close()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": eng.Status()})
			default:
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown action"})
			}
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/thinking", func(w http.ResponseWriter, r *http.Request) {
		sid := r.URL.Query().Get("sessionID")
		if sid == "" {
			sid = "default"
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, s.seqThink.State(sid))
		case http.MethodDelete:
			s.seqThink.Clear(sid)
			writeJSON(w, http.StatusOK, map[string]any{"cleared": true, "sessionID": sid})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/plugin", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		writeJSON(w, http.StatusOK, map[string]any{
			"location": db.LocationRef{Directory: dir},
			"data":     plugin.ListPlugins(cfg, dir),
		})
	})

	mux.HandleFunc("/api/debug/heap-dump", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		var body struct {
			Directory string `json:"directory"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		dir := body.Directory
		if dir == "" {
			dir = s.Opts.Global.Log
		}
		_ = os.MkdirAll(dir, 0o755)
		ts := time.Now().UTC().Format("2006-01-02T150405Z")
		outPath := filepath.Join(dir, fmt.Sprintf("heap-%d-%s.heapsnapshot", os.Getpid(), ts))
		f, err := os.Create(outPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		_ = pprof.WriteHeapProfile(f)
		_ = f.Close()
		writeJSON(w, http.StatusOK, map[string]any{"path": outPath})
	})

	mux.HandleFunc("/api/experimental/session/stats", func(w http.ResponseWriter, r *http.Request) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		project := r.URL.Query().Get("project")
		toolsMode := r.URL.Query().Get("tools")
		stats, err := s.Opts.Store.ComputeSessionStats(from, to, project, toolsMode)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, stats)
	})

	mux.HandleFunc("/api/experimental/session/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		var payload struct {
			Info     db.SessionInfo      `json:"info"`
			Messages []db.SessionMessage `json:"messages"`
			Location db.LocationRef      `json:"location"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		imp, conflict, err := s.Opts.Store.ImportSession(db.SessionExport{Info: payload.Info, Messages: payload.Messages}, payload.Location.Directory)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if conflict {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "Session already exists"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": imp})
	})

	mux.HandleFunc("/api/experimental/session/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/experimental/session/")
		if strings.HasSuffix(rest, "/export") {
			sid := strings.TrimSuffix(rest, "/export")
			sanitize := r.URL.Query().Get("sanitize") == "true"
			exp, err := s.Opts.Store.ExportSession(sid, sanitize)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if exp == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			writeJSON(w, http.StatusOK, exp)
			return
		}
		if strings.HasSuffix(rest, "/wait") {
			writeJSON(w, http.StatusOK, map[string]any{"idle": true})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
	})

	mux.HandleFunc("/api/experimental/job", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			list, err := s.Opts.Store.ListJobs(r.URL.Query().Get("sessionID"))
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			var body db.JobRecord
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			rec, err := s.Opts.Store.CreateJob(body)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, rec)
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			_ = s.Opts.Store.DeleteJob(id)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/experimental/machine", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		cfg := config.MergedConfig(s.Opts.Global, dir)
		exp, _ := cfg["experimental"].(map[string]any)
		enabled := false
		if exp != nil {
			enabled, _ = exp["machines"].(bool)
		}
		if strings.Contains(os.Getenv("OPENCODE_FLAGS"), "machines") {
			enabled = true
		}
		if !enabled {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "Machines are experimental and disabled on this server. Turn them on with OPENCODE_FLAGS=machines or experimental.machines: true in your config.",
			})
			return
		}
		if r.Method == http.MethodPost {
			var body struct {
				Name    string `json:"name"`
				Replace bool   `json:"replace"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			kb := make([]byte, 16)
			_, _ = rand.Read(kb)
			key := hex.EncodeToString(kb)
			rec, err := s.Opts.Store.AddMachine(body.Name, key)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"machine": rec,
				"join":    s.URL + "/api/experimental/machine/link?token=" + key,
			})
			return
		}
		list, err := s.Opts.Store.ListMachines()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	})

	mux.HandleFunc("/api/session", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			dir := r.URL.Query().Get("directory")
			proj := r.URL.Query().Get("project")
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			parentQ := r.URL.Query().Get("parentID")
			topLevel := parentQ == "null"
			list, err := s.Opts.Store.ListSessions(proj, dir, topLevel, limit)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if parentQ != "" && parentQ != "null" {
				filtered := make([]db.SessionInfo, 0)
				for _, ses := range list {
					if ses.ParentID != nil && *ses.ParentID == parentQ {
						filtered = append(filtered, ses)
					}
				}
				list = filtered
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": list, "cursor": map[string]any{"next": nil}})
		case http.MethodPost:
			var body struct {
				ID       string          `json:"id"`
				Title    string          `json:"title"`
				Agent    string          `json:"agent"`
				Model    *db.ModelRef    `json:"model"`
				ParentID *string         `json:"parentID"`
				Archived bool            `json:"archived"`
				Location *db.LocationRef `json:"location"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			dir := requestDirectory(r)
			if body.Location != nil && body.Location.Directory != "" {
				dir = body.Location.Directory
			}
			ses, err := s.Opts.Store.CreateSession(body.ID, dir, body.Title, body.Agent, body.Model, body.ParentID, body.Archived)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, ses)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/session/active", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		active := map[string]bool{}
		for id := range s.active {
			active[id] = true
		}
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, active)
	})

	mux.HandleFunc("/api/session/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/session/")
		parts := strings.Split(rest, "/")
		sid := parts[0]
		if sid == "" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
			return
		}
		if len(parts) == 1 {
			switch r.Method {
			case http.MethodGet:
				ses, err := s.Opts.Store.GetSession(sid)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
				if ses == nil {
					writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
					return
				}
				writeJSON(w, http.StatusOK, ses)
			case http.MethodPatch:
				var body struct {
					Title    *string      `json:"title"`
					Archived *bool        `json:"archived"`
					Agent    *string      `json:"agent"`
					Model    *db.ModelRef `json:"model"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if err := s.Opts.Store.UpdateSession(sid, body.Title, body.Archived, body.Agent, body.Model); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
				ses, _ := s.Opts.Store.GetSession(sid)
				writeJSON(w, http.StatusOK, ses)
			case http.MethodDelete:
				if err := s.Opts.Store.DeleteSession(sid); err != nil {
					writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			}
			return
		}

		sub := parts[1]
		switch sub {
		case "message":
			msgs, err := s.Opts.Store.ListMessages(sid, r.URL.Query().Get("order") == "desc", 200)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": msgs, "cursor": map[string]any{"next": nil}})
		case "agent":
			var body struct {
				Agent string `json:"agent"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = s.Opts.Store.UpdateSession(sid, nil, nil, &body.Agent, nil)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case "model":
			var body struct {
				Model db.ModelRef `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = s.Opts.Store.UpdateSession(sid, nil, nil, nil, &body.Model)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case "interrupt":
			s.mu.RLock()
			cancel, ok := s.active[sid]
			s.mu.RUnlock()
			if ok {
				cancel()
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case "prompt":
			var body struct {
				ID     string               `json:"id"`
				Text   string               `json:"text"`
				Agent  string               `json:"agent"`
				Model  *db.ModelRef         `json:"model"`
				Auto   *bool                `json:"auto"`
				Images []provider.ImagePart `json:"images"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			msgID := body.ID
			if msgID == "" {
				msgID = db.NewID("msg")
			}
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			if body.Model != nil && body.Model.ProviderID != "" && body.Model.ID != "" {
				ses.Model = body.Model
				_ = s.Opts.Store.UpdateSession(sid, nil, nil, nil, body.Model)
			}
			if body.Agent != "" && body.Agent != ses.Agent {
				ses.Agent = body.Agent
				_ = s.Opts.Store.UpdateSession(sid, nil, nil, &body.Agent, nil)
			}
			// Auto-generate a concise session title from the first user message when untitled.
			// Optimistic title applies immediately; LLM refines it asynchronously when available.
			if strings.TrimSpace(ses.Title) == "" || strings.HasPrefix(ses.Title, "New session") {
				if autoTitle := deriveSessionTitle(body.Text); autoTitle != "" {
					ses.Title = autoTitle
					_ = s.Opts.Store.UpdateSession(sid, &autoTitle, nil, nil, nil)
					s.publish(Event{Type: "session.updated", Location: &db.LocationRef{Directory: ses.Location.Directory}, Data: map[string]any{"sessionID": sid, "title": autoTitle}})
					sesCopy := *ses
					go s.generateLLMTitle(&sesCopy, body.Text, autoTitle)
				}
			}
			autoApprove := true
			if body.Auto != nil {
				autoApprove = *body.Auto
			}
			_ = s.Opts.Store.AppendMessage(db.SessionMessage{
				ID:        msgID,
				SessionID: sid,
				Type:      "user",
				Text:      body.Text,
				Content:   []db.SessionPart{{Type: "text", Text: body.Text}},
			})
			created := time.Now().UnixMilli()
			go s.runPromptLoopOpts(ses, msgID, body.Text, autoApprove, body.Images)
			writeJSON(w, http.StatusOK, map[string]any{
				"id":   msgID,
				"time": map[string]any{"created": created},
			})
		case "fork":
			var body struct {
				Title string `json:"title"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			forked, err := s.Opts.Store.ForkSession(sid, body.Title)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, forked)
		case "diff":
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			out, gitErr := exec.Command("git", "-C", ses.Location.Directory, "diff").Output()
			diffStr := string(out)
			if strings.TrimSpace(diffStr) == "" || gitErr != nil {
				if stack := s.loadSnapStack("snap_undo_" + sid); len(stack) > 0 {
					if _, snapDiff, _, err := snapshot.Diff(s.Opts.Global.Data, ses.ProjectID, ses.Location.Directory, stack[0].PreHash); err == nil && strings.TrimSpace(snapDiff) != "" {
						diffStr = snapDiff
					}
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{"diff": diffStr})
		case "revert":
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			switch r.Method {
			case http.MethodPost:
				var filesReverted []string
				if snap, ok := s.popSnapStack("snap_undo_" + sid); ok && snap.PreHash != "" {
					curHash, _ := snapshot.Track(s.Opts.Global.Data, ses.ProjectID, snap.WorkDir)
					if restored, err := snapshot.Restore(s.Opts.Global.Data, ses.ProjectID, snap.WorkDir, snap.PreHash); err == nil {
						filesReverted = restored
					}
					if curHash == "" {
						curHash = snap.PostHash
					}
					s.pushSnapStack("snap_redo_"+sid, turnSnapEntry{PreHash: snap.PreHash, PostHash: curHash, WorkDir: snap.WorkDir})
				}
				reverted, remaining, err := s.Opts.Store.RevertSessionLastTurn(sid)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"reverted": reverted, "messages": remaining, "filesReverted": filesReverted})
			case http.MethodDelete:
				var filesRestored []string
				if snap, ok := s.popSnapStack("snap_redo_" + sid); ok && snap.PostHash != "" {
					if restored, err := snapshot.Restore(s.Opts.Global.Data, ses.ProjectID, snap.WorkDir, snap.PostHash); err == nil {
						filesRestored = restored
					}
					s.pushSnapStack("snap_undo_"+sid, snap)
				}
				restored, all, err := s.Opts.Store.UnrevertSession(sid)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"restored": restored, "messages": all, "filesRestored": filesRestored})
			default:
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			}
		case "todo":
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			if r.Method == http.MethodPut || r.Method == http.MethodPost {
				var body struct {
					Todos []map[string]any `json:"todos"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
					return
				}
				s.savePersistedTodos(ses.Location.Directory, body.Todos)
				s.publish(Event{Type: "todo.updated", Location: &db.LocationRef{Directory: ses.Location.Directory}, Data: map[string]any{"sessionID": sid, "todos": body.Todos}})
				writeJSON(w, http.StatusOK, map[string]any{"todos": body.Todos})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"todos": s.loadPersistedTodos(ses.Location.Directory)})
		case "shell":
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			var body struct {
				Command string `json:"command"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			out, err := exec.Command("sh", "-c", body.Command).CombinedOutput()
			writeJSON(w, http.StatusOK, map[string]any{"output": string(out), "error": err != nil})
		case "compact", "context":
			ses, err := s.Opts.Store.GetSession(sid)
			if err != nil || ses == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Session not found"})
				return
			}
			msgs, _ := s.Opts.Store.ListMessages(sid, false, 200)
			if r.Method == http.MethodPost || sub == "compact" {
				summary, usedLLM := s.compactSession(r.Context(), ses, msgs)
				_ = s.Opts.Store.AppendMessage(db.SessionMessage{
					ID:        db.NewID("msg"),
					SessionID: sid,
					Type:      "compaction",
					Text:      summary,
					Content:   []db.SessionPart{{Type: "text", Text: summary}},
				})
				s.publish(Event{
					Type:     "session.compacted",
					Location: &db.LocationRef{Directory: ses.Location.Directory},
					Data:     map[string]any{"sessionID": sid, "summary": summary, "messages": len(msgs), "llm": usedLLM},
				})
				writeJSON(w, http.StatusOK, map[string]any{"messages": len(msgs), "summary": summary, "llm": usedLLM})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"messages": len(msgs)})
		case "permission":
			s.permMu.Lock()
			out := []*pendingPermission{}
			for _, p := range s.pendingPerms {
				if p.SessionID == sid {
					out = append(out, p)
				}
			}
			s.permMu.Unlock()
			writeJSON(w, http.StatusOK, out)
		case "form":
			if r.Method == http.MethodPost {
				var body struct {
					ID     string `json:"id"`
					Answer string `json:"answer"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				s.permMu.Lock()
				s.pendingForms[sid] = nil
				ch, ok := s.questionChs[sid+":"+body.ID]
				if !ok {
					// Fallback: resolve any pending question for this session
					for k, c := range s.questionChs {
						if strings.HasPrefix(k, sid+":") {
							ch = c
							delete(s.questionChs, k)
							ok = true
							break
						}
					}
				} else {
					delete(s.questionChs, sid+":"+body.ID)
				}
				s.permMu.Unlock()
				if ok && ch != nil {
					select {
					case ch <- body.Answer:
					default:
					}
				}
				s.publish(Event{Type: "question.replied", Data: map[string]any{"sessionID": sid, "id": body.ID, "answer": body.Answer}})
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": body.ID, "answer": body.Answer})
				return
			}
			s.permMu.Lock()
			forms := s.pendingForms[sid]
			if forms == nil {
				forms = []map[string]any{}
			}
			s.permMu.Unlock()
			writeJSON(w, http.StatusOK, forms)
		case "inbox":
			switch r.Method {
			case http.MethodPost:
				var body struct {
					Type     string `json:"type"`
					Payload  string `json:"payload"`
					Delivery string `json:"delivery"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				rec, err := s.Opts.Store.EnqueueInbox(db.InboxRecord{
					SessionID: sid, Type: body.Type, Payload: body.Payload, Delivery: body.Delivery,
				})
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, rec)
			case http.MethodDelete:
				_ = s.Opts.Store.DeleteInbox(sid, r.URL.Query().Get("id"))
				writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			default:
				list, _ := s.Opts.Store.ListInbox(sid)
				writeJSON(w, http.StatusOK, list)
			}
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
		}
	})

	// Basic FS & VCS endpoints for API parity.
	mux.HandleFunc("/api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		entries, err := os.ReadDir(dir)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		items := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			items = append(items, map[string]any{
				"name": e.Name(),
				"path": filepath.Join(dir, e.Name()),
				"type": map[bool]string{true: "directory", false: "file"}[e.IsDir()],
			})
		}
		writeJSON(w, http.StatusOK, items)
	})

	mux.HandleFunc("/api/vcs", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		out, err := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"branch": nil})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"branch": strings.TrimSpace(string(out))})
	})

	mux.HandleFunc("/api/form", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"location": db.LocationRef{Directory: requestDirectory(r)}, "data": []any{}})
	})
}

func (s *Server) getBrowserEngine(workDir string, cfg map[string]any) *browser.Engine {
	s.browserMu.Lock()
	defer s.browserMu.Unlock()
	if s.browserEng == nil {
		autoInstall := false
		if v, ok := cfg["autoInstallBrowser"].(bool); ok {
			autoInstall = v
		} else if cliCfg, _, err := config.LoadCLIConfig(s.Opts.Global); err == nil {
			if v, ok := cliCfg["autoInstallBrowser"].(bool); ok {
				autoInstall = v
			}
		}
		cdpURL, _ := cfg["cdpUrl"].(string)
		s.browserEng = browser.NewEngine(workDir, cdpURL, autoInstall)
	}
	return s.browserEng
}

func (s *Server) requestToolPermission(ctx context.Context, ses *db.SessionInfo, action, resource string) bool {
	pid, _, _, _ := s.Opts.Store.ResolveProjectID(ses.Location.Directory)
	if s.Opts.Store.HasPermissionRule(pid, action, resource) {
		return true
	}
	req := &pendingPermission{
		ID:        db.NewID("prq"),
		SessionID: ses.ID,
		ProjectID: pid,
		Action:    action,
		Resource:  resource,
		Reason:    "Tool execution requested by agent",
		Created:   time.Now().UnixMilli(),
		replyCh:   make(chan string, 1),
	}
	s.permMu.Lock()
	s.pendingPerms[req.ID] = req
	s.permMu.Unlock()
	s.publish(Event{
		Type:     "permission.requested",
		Location: &db.LocationRef{Directory: ses.Location.Directory},
		Data: map[string]any{
			"id":        req.ID,
			"sessionID": ses.ID,
			"action":    action,
			"resource":  resource,
			"reason":    req.Reason,
		},
	})
	select {
	case dec := <-req.replyCh:
		return dec == "once" || dec == "always"
	case <-ctx.Done():
		s.permMu.Lock()
		delete(s.pendingPerms, req.ID)
		s.permMu.Unlock()
		return false
	case <-time.After(2 * time.Minute):
		s.permMu.Lock()
		delete(s.pendingPerms, req.ID)
		s.permMu.Unlock()
		return false
	}
}

func deriveSessionTitle(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	if nl := strings.IndexAny(s, "\r\n"); nl >= 0 {
		s = strings.TrimSpace(s[:nl])
	}
	words := strings.Fields(s)
	if len(words) > 7 {
		words = words[:7]
	}
	title := strings.Join(words, " ")
	if len(title) > 56 {
		title = title[:53] + "..."
	}
	return title
}

func sanitizeLLMTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if nl := strings.IndexAny(s, "\r\n"); nl >= 0 {
		s = strings.TrimSpace(s[:nl])
	}
	s = strings.Trim(s, "\"'`*# ")
	s = strings.TrimSuffix(s, ".")
	if len(s) > 56 {
		s = strings.TrimSpace(s[:53]) + "..."
	}
	return s
}

func truncateForHook(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func (s *Server) generateLLMTitle(ses *db.SessionInfo, userText, optimisticTitle string) {
	if s.llm == nil || ses == nil || strings.TrimSpace(userText) == "" {
		return
	}
	if len(userText) > 800 {
		userText = userText[:800]
	}
	cfg := s.configWithCredentials(ses.Location.Directory)
	pid, mid := s.resolveSessionModel(ses, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	res, err := s.llm.Complete(ctx, pid, mid, cfg, []provider.Message{
		{Role: "system", Content: "Generate a concise 3-6 word session title for the user's coding request. Output ONLY the plain title, no quotes, no markdown, no trailing period."},
		{Role: "user", Content: userText},
	}, nil, nil)
	if err != nil {
		return
	}
	refined := sanitizeLLMTitle(res.Text)
	if refined == "" || refined == optimisticTitle {
		return
	}
	// Do not overwrite if user manually renamed the session in the meantime.
	cur, err := s.Opts.Store.GetSession(ses.ID)
	if err != nil || cur == nil || cur.Title != optimisticTitle {
		return
	}
	_ = s.Opts.Store.UpdateSession(ses.ID, &refined, nil, nil, nil)
	s.publish(Event{
		Type:     "session.updated",
		Location: &db.LocationRef{Directory: ses.Location.Directory},
		Data:     map[string]any{"sessionID": ses.ID, "title": refined, "llmTitle": true},
	})
}

func (s *Server) subscriberCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subs)
}

func (s *Server) waitForQuestionAnswer(ctx context.Context, ses *db.SessionInfo, callID string, qs any) (string, bool) {
	if s.subscriberCount() == 0 {
		return "", false
	}
	key := ses.ID + ":" + callID
	ch := make(chan string, 1)
	s.permMu.Lock()
	s.pendingForms[ses.ID] = []map[string]any{{"id": callID, "questions": qs}}
	s.questionChs[key] = ch
	s.permMu.Unlock()
	s.publish(Event{
		Type:     "question.requested",
		Location: &db.LocationRef{Directory: ses.Location.Directory},
		Data:     map[string]any{"sessionID": ses.ID, "id": callID, "questions": qs},
	})
	defer func() {
		s.permMu.Lock()
		delete(s.questionChs, key)
		s.permMu.Unlock()
	}()
	select {
	case ans := <-ch:
		return ans, true
	case <-ctx.Done():
		return "", false
	case <-time.After(2 * time.Minute):
		return "", false
	}
}

func (s *Server) compactSession(ctx context.Context, ses *db.SessionInfo, msgs []db.SessionMessage) (string, bool) {
	var transcript strings.Builder
	userCount, asstCount, toolCount := 0, 0, 0
	var topics []string
	for _, m := range msgs {
		switch m.Type {
		case "user":
			userCount++
			t := strings.TrimSpace(m.Text)
			if t != "" {
				if len(topics) < 6 {
					topics = append(topics, deriveSessionTitle(t))
				}
				transcript.WriteString("User: " + t + "\n")
			}
		case "assistant":
			asstCount++
			if t := strings.TrimSpace(m.Text); t != "" {
				if len(t) > 600 {
					t = t[:600] + "..."
				}
				transcript.WriteString("Assistant: " + t + "\n")
			}
			for _, p := range m.Content {
				if p.Type == "tool" {
					toolCount++
				}
			}
		case "compaction":
			transcript.WriteString("Previous summary: " + m.Text + "\n")
		}
	}
	if transcript.Len() > 0 && s.llm != nil {
		cfg := s.configWithCredentials(ses.Location.Directory)
		pid, mid := s.resolveSessionModel(ses, cfg)
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		res, err := s.llm.Complete(cctx, pid, mid, cfg, []provider.Message{
			{Role: "system", Content: "Summarize this coding session concisely (bullet points: goals, files touched, decisions, next steps)."},
			{Role: "user", Content: transcript.String()},
		}, nil, nil)
		cancel()
		if err == nil && strings.TrimSpace(res.Text) != "" {
			return strings.TrimSpace(res.Text), true
		}
	}
	summary := fmt.Sprintf("Compacted %d user, %d assistant, %d tool turns.", userCount, asstCount, toolCount)
	if len(topics) > 0 {
		summary += " Topics: " + strings.Join(topics, " · ")
	}
	return summary, false
}

func (s *Server) loadPersistedTodos(dir string) []map[string]any {
	items := tools.GetTodos(dir)
	if len(items) > 0 {
		return items
	}
	if raw, ok := s.Opts.Store.GetKV("todos:" + dir); ok && raw != "" {
		var parsed []map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil && len(parsed) > 0 {
			tools.SetTodos(dir, parsed)
			return parsed
		}
	}
	return []map[string]any{}
}

func (s *Server) savePersistedTodos(dir string, items []map[string]any) {
	tools.SetTodos(dir, items)
	if b, err := json.Marshal(items); err == nil {
		_ = s.Opts.Store.SetKV("todos:"+dir, string(b))
	}
}

func estimateMessagesTokens(msgs []provider.Message) int {
	total := 0
	for _, m := range msgs {
		total += len(m.Content)/4 + 8
		for _, tc := range m.ToolCalls {
			jb, _ := json.Marshal(tc.Input)
			total += len(jb)/4 + 12
		}
	}
	return total
}

func lookupModelContext(providerID, modelID string) int {
	for _, m := range models.ActiveModels(nil) {
		if m.ProviderID == providerID && m.ID == modelID {
			return m.Context
		}
	}
	return 0
}

func (s *Server) resolveSessionModel(ses *db.SessionInfo, cfg map[string]any) (providerID, modelID string) {
	cliCfg, _, cliErr := config.LoadCLIConfig(s.Opts.Global)
	if ses != nil && ses.Model != nil && ses.Model.ProviderID != "" {
		return ses.Model.ProviderID, ses.Model.ID
	}
	if m, ok := cfg["model"].(string); ok && strings.Contains(m, "/") {
		parts := strings.SplitN(m, "/", 2)
		return parts[0], parts[1]
	}
	if cliErr == nil {
		if m, ok := cliCfg["model"].(string); ok && strings.Contains(m, "/") {
			parts := strings.SplitN(m, "/", 2)
			return parts[0], parts[1]
		}
	}
	// Prefer a connected/configured custom or credentialed provider over the rate-limited public gateway.
	if provs, ok := cfg["provider"].(map[string]any); ok {
		for pid, raw := range provs {
			pm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if mods, ok := pm["models"].(map[string]any); ok {
				for mid := range mods {
					if pid != "opencode" {
						return pid, mid
					}
				}
			}
		}
	}
	return "opencode", "big-pickle"
}

func (s *Server) executeChildSubagent(ctx context.Context, parent *db.SessionInfo, agentName, desc, prompt string) (string, map[string]any, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", nil, fmt.Errorf("prompt is required")
	}
	if agentName == "" {
		agentName = "explore"
	}
	title := strings.TrimSpace(desc)
	if title == "" {
		title = deriveSessionTitle(prompt)
	}
	pid := parent.ID
	child, err := s.Opts.Store.CreateSession("", parent.Location.Directory, title, agentName, parent.Model, &pid, false)
	if err != nil {
		return "", nil, err
	}
	s.publish(Event{
		Type:     "session.updated",
		Location: &db.LocationRef{Directory: parent.Location.Directory},
		Data:     map[string]any{"sessionID": child.ID, "parentID": pid, "title": child.Title, "agent": agentName},
	})
	_ = s.Opts.Store.AppendMessage(db.SessionMessage{
		ID:        db.NewID("msg"),
		SessionID: child.ID,
		Type:      "user",
		Text:      prompt,
		Content:   []db.SessionPart{{Type: "text", Text: prompt}},
	})
	s.runPromptLoopOpts(&child, db.NewID("msg"), prompt, true, nil)
	msgs, _ := s.Opts.Store.ListMessages(child.ID, false, 40)
	var lastText string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type == "assistant" && strings.TrimSpace(msgs[i].Text) != "" {
			lastText = msgs[i].Text
			break
		}
		if msgs[i].Type == "idle" && msgs[i].Outcome == "failed" {
			return "", map[string]any{"sessionID": child.ID, "agent": agentName}, fmt.Errorf("subagent failed: %v", msgs[i].Error)
		}
	}
	if lastText == "" {
		lastText = "(subagent completed with no text output)"
	}
	return lastText, map[string]any{"sessionID": child.ID, "parentID": pid, "agent": agentName}, nil
}

func (s *Server) runPromptLoop(ses *db.SessionInfo, promptID, userText string) {
	s.runPromptLoopOpts(ses, promptID, userText, true, nil)
}

func (s *Server) runPromptLoopOpts(ses *db.SessionInfo, promptID, userText string, autoApprove bool, images []provider.ImagePart) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.active[ses.ID] = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.active, ses.ID)
		s.mu.Unlock()
		cancel()
	}()

	loc := &db.LocationRef{Directory: ses.Location.Directory}
	preSnapHash, _ := snapshot.Track(s.Opts.Global.Data, ses.ProjectID, ses.Location.Directory)
	if preSnapHash != "" {
		defer func() {
			postSnapHash, _ := snapshot.Track(s.Opts.Global.Data, ses.ProjectID, ses.Location.Directory)
			s.pushSnapStack("snap_undo_"+ses.ID, turnSnapEntry{
				PreHash:  preSnapHash,
				PostHash: postSnapHash,
				WorkDir:  ses.Location.Directory,
			})
			_ = s.Opts.Store.SetKV("snap_redo_"+ses.ID, "[]")
		}()
	}
	s.publish(Event{Type: "session.inbox.delivered", Location: loc, Data: map[string]any{"sessionID": ses.ID, "inboxID": promptID}})
	s.publish(Event{Type: "session.execution.started", Location: loc, Data: map[string]any{"sessionID": ses.ID}})
	// Synchronous prompt.before plugin hooks (rewrite text, inject system note, or block execution).
	extraSystem := ""
	if pdir := plugin.RunPromptBefore(ctx, s.Opts.Global.Config, ses.Location.Directory, ses.ID, userText); pdir.Block {
		s.publish(Event{
			Type:     "session.execution.failed",
			Location: loc,
			Data: map[string]any{
				"sessionID": ses.ID,
				"error":     map[string]any{"type": "plugin", "message": pdir.Reason},
			},
		})
		_ = s.Opts.Store.AppendMessage(db.SessionMessage{
			ID:        db.NewID("msg"),
			SessionID: ses.ID,
			Type:      "idle",
			Outcome:   "failed",
			Error:     map[string]any{"type": "plugin", "message": pdir.Reason},
		})
		return
	} else {
		userText = pdir.Text
		extraSystem = pdir.System
	}
	go plugin.RunHook(ctx, s.Opts.Global.Config, ses.Location.Directory, "prompt.started", map[string]any{"sessionID": ses.ID, "text": userText})

	cfg := s.configWithCredentials(ses.Location.Directory)
	providerID, modelID := s.resolveSessionModel(ses, cfg)
	cliCfg, _, cliErr := config.LoadCLIConfig(s.Opts.Global)
	// Hydrate persisted todos from SQLite so todoread/todowrite survive restarts.
	_ = s.loadPersistedTodos(ses.Location.Directory)
	variant := ""
	if ses.Model != nil && ses.Model.Variant != "" {
		variant = ses.Model.Variant
	} else if cliErr == nil {
		if v, ok := cliCfg["variant"].(string); ok && v != "" {
			variant = v
		}
	}
	if variant == "" {
		if v, ok := cfg["variant"].(string); ok && v != "" {
			variant = v
		}
	}
	if variant != "" && variant != "default" {
		cfg["variant"] = variant
	}
	thinkingEnabled := true
	if cliErr == nil {
		if tv, ok := cliCfg["thinking"].(bool); ok {
			thinkingEnabled = tv
		}
	}
	cfg["thinking"] = thinkingEnabled
	agentName := ses.Agent
	if agentName == "" {
		agentName = "build"
	}

	msgs := []provider.Message{}
	for _, a := range agent.BuiltinAgents(ses.Location.Directory, s.Opts.Global.Home) {
		if a.ID == agentName && a.System != "" {
			msgs = append(msgs, provider.Message{Role: "system", Content: a.System})
			break
		}
	}
	history, _ := s.Opts.Store.ListMessages(ses.ID, false, 100)
	// Start replay from the latest compaction boundary if one exists.
	startIdx := 0
	for i, h := range history {
		if h.Type == "compaction" && strings.TrimSpace(h.Text) != "" {
			startIdx = i
		}
	}
	for i := startIdx; i < len(history); i++ {
		h := history[i]
		switch h.Type {
		case "compaction":
			msgs = append(msgs, provider.Message{Role: "system", Content: "Previous session summary:\n" + h.Text})
		case "user":
			msgs = append(msgs, provider.Message{Role: "user", Content: h.Text})
		case "assistant":
			var tcs []provider.ToolCall
			var toolMsgs []provider.Message
			for _, p := range h.Content {
				if p.Type == "tool" && p.ID != "" && p.Name != "" {
					inp, _ := p.State["input"].(map[string]any)
					if inp == nil {
						inp = map[string]any{}
					}
					sig, _ := p.State["thoughtSignature"].(string)
					tcs = append(tcs, provider.ToolCall{ID: p.ID, Name: p.Name, Input: inp, ThoughtSignature: sig})
					outStr, _ := p.State["output"].(string)
					toolMsgs = append(toolMsgs, provider.Message{Role: "tool", ToolCallID: p.ID, Name: p.Name, Content: outStr})
				}
			}
			if h.Text != "" || len(tcs) > 0 {
				msgs = append(msgs, provider.Message{Role: "assistant", Content: h.Text, ToolCalls: tcs})
				msgs = append(msgs, toolMsgs...)
			}
		}
	}
	if extraSystem != "" {
		msgs = append(msgs, provider.Message{Role: "system", Content: extraSystem})
	}
	// Auto-recall relevant persistent memories (built-in agentmemory, enabled by default unless cli.json sets autoMemory: false).
	autoMem := true
	if cliErr == nil {
		if v, ok := cliCfg["autoMemory"].(bool); ok {
			autoMem = v
		}
	}
	if autoMem && ses.ParentID == nil {
		if memCtx := memory.FormatRecallContext(s.Opts.Store, ses.ProjectID, userText, 5); memCtx != "" {
			msgs = append(msgs, provider.Message{Role: "system", Content: memCtx})
		}
	}
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != "user" {
		msgs = append(msgs, provider.Message{Role: "user", Content: userText, Images: images})
	} else {
		msgs[len(msgs)-1].Content = userText
		if len(images) > 0 {
			msgs[len(msgs)-1].Images = images
		}
	}

	// Auto-compact history before overflowing model context window (85% threshold).
	if ctxWin := lookupModelContext(providerID, modelID); ctxWin >= 16000 && len(history) > 4 {
		if estimateMessagesTokens(msgs) > int(float64(ctxWin)*0.85) {
			summary, usedLLM := s.compactSession(ctx, ses, history)
			_ = s.Opts.Store.AppendMessage(db.SessionMessage{
				ID:        db.NewID("msg"),
				SessionID: ses.ID,
				Type:      "compaction",
				Text:      summary,
				Content:   []db.SessionPart{{Type: "text", Text: summary}},
			})
			s.publish(Event{
				Type:     "session.compacted",
				Location: loc,
				Data:     map[string]any{"sessionID": ses.ID, "summary": summary, "auto": true, "llm": usedLLM},
			})
			msgs = append(msgs[:1], provider.Message{Role: "system", Content: "Previous session summary:\n" + summary}, provider.Message{Role: "user", Content: userText, Images: images})
		}
	}

	toolSpecs := append(tools.Specs(), tools.ServerAgentSpecs()...)
	toolSpecs = append(toolSpecs, memory.Specs()...)
	toolSpecs = append(toolSpecs, thinking.Spec())
	toolSpecs = append(toolSpecs, fs.LLMExtraSpecs()...)
	toolSpecs = append(toolSpecs, browser.Specs()...)
	fsSandbox := fs.NewSandbox(ses.Location.Directory)
	bEng := s.getBrowserEngine(ses.Location.Directory, cfg)
	customTools := map[string]plugin.CustomToolSpec{}
	for _, ct := range plugin.DiscoverCustomTools(ctx, s.Opts.Global.Config, ses.Location.Directory) {
		customTools[ct.Name] = ct
		toolSpecs = append(toolSpecs, provider.ToolSpec{
			Name:        ct.Name,
			Description: ct.Description,
			Parameters:  ct.Schema,
		})
	}
	type mcpBinding struct {
		server string
		tool   string
		entry  map[string]any
	}
	mcpTools := map[string]mcpBinding{}
	if mcpMap, ok := cfg["mcp"].(map[string]any); ok {
		for sname, rawEntry := range mcpMap {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			if en, ok := entry["enabled"].(bool); ok && !en {
				continue
			}
			mctx, mcancel := context.WithTimeout(ctx, 3*time.Second)
			listed, merr := mcp.ListTools(mctx, sname, entry)
			mcancel()
			if merr != nil {
				continue
			}
			for _, mt := range listed {
				alias := "mcp__" + sname + "__" + mt.Name
				mcpTools[alias] = mcpBinding{server: sname, tool: mt.Name, entry: entry}
				toolSpecs = append(toolSpecs, provider.ToolSpec{
					Name:        alias,
					Description: mt.Description,
					Parameters:  mt.InputSchema,
				})
			}
		}
	}
	const maxSteps = 12
	for step := 0; step < maxSteps; step++ {
		asstID := db.NewID("msg")
		s.publish(Event{
			Type:     "session.step.started",
			Location: loc,
			Data: map[string]any{
				"sessionID":          ses.ID,
				"assistantMessageID": asstID,
				"agent":              agentName,
				"model":              map[string]any{"providerID": providerID, "id": modelID, "variant": variant},
			},
		})

		s.publish(Event{
			Type:     "session.text.started",
			Location: loc,
			Data:     map[string]any{"sessionID": ses.ID, "assistantMessageID": asstID, "ordinal": 0},
		})

		stepStart := time.Now()
		var streamedChars int64
		var textSent, reasonSent bool
		onDelta := func(kind, delta string) {
			if delta == "" {
				return
			}
			streamedChars += int64(len(delta))
			elapsedMs := time.Since(stepStart).Milliseconds()
			tps := 0.0
			if elapsedMs > 0 {
				tps = (float64(streamedChars) / 4.0) / (float64(elapsedMs) / 1000.0)
			}
			if kind == "reasoning" {
				reasonSent = true
				s.publish(Event{
					Type:     "session.reasoning.delta",
					Location: loc,
					Data: map[string]any{
						"sessionID":          ses.ID,
						"assistantMessageID": asstID,
						"ordinal":            0,
						"delta":              delta,
						"elapsedMs":          elapsedMs,
						"tps":                tps,
					},
				})
				return
			}
			textSent = true
			s.publish(Event{
				Type:     "session.text.delta",
				Location: loc,
				Data: map[string]any{
					"sessionID":          ses.ID,
					"assistantMessageID": asstID,
					"ordinal":            0,
					"delta":              delta,
					"elapsedMs":          elapsedMs,
					"tps":                tps,
				},
			})
		}

		res, err := s.llm.Complete(ctx, providerID, modelID, cfg, msgs, toolSpecs, onDelta)
		stepElapsedMs := time.Since(stepStart).Milliseconds()
		stepTPS := 0.0
		if stepElapsedMs > 0 {
			tokEst := float64(res.OutputTokens)
			if tokEst <= 0 {
				tokEst = float64(len(res.Text)+len(res.Reasoning)) / 4.0
			}
			stepTPS = tokEst / (float64(stepElapsedMs) / 1000.0)
		}
		if err != nil {
			s.publish(Event{
				Type:     "session.execution.failed",
				Location: loc,
				Data: map[string]any{
					"sessionID": ses.ID,
					"error":     map[string]any{"type": "provider", "message": err.Error()},
				},
			})
			_ = s.Opts.Store.AppendMessage(db.SessionMessage{
				ID:        db.NewID("msg"),
				SessionID: ses.ID,
				Type:      "idle",
				Outcome:   "failed",
				Error:     map[string]any{"type": "provider", "message": err.Error()},
			})
			return
		}

		if res.Reasoning != "" {
			s.publish(Event{
				Type:     "session.reasoning.ended",
				Location: loc,
				Data:     map[string]any{"sessionID": ses.ID, "assistantMessageID": asstID, "ordinal": 0, "text": res.Reasoning, "streamed": reasonSent},
			})
		}
		if res.Text != "" {
			s.publish(Event{
				Type:     "session.text.ended",
				Location: loc,
				Data:     map[string]any{"sessionID": ses.ID, "assistantMessageID": asstID, "ordinal": 0, "text": res.Text, "streamed": textSent},
			})
		}

		parts := []db.SessionPart{}
		if res.Reasoning != "" {
			parts = append(parts, db.SessionPart{Type: "reasoning", Text: res.Reasoning})
		}
		if res.Text != "" {
			parts = append(parts, db.SessionPart{Type: "text", Text: res.Text})
		}
		// Append assistant turn ONCE before tool outputs (fixes HTTP 400 on multi-tool calls).
		if len(res.ToolCalls) > 0 {
			msgs = append(msgs, provider.Message{Role: "assistant", Content: res.Text, ToolCalls: res.ToolCalls})
		}
		for _, tc := range res.ToolCalls {
			s.publish(Event{
				Type:     "session.tool.called",
				Location: loc,
				Data: map[string]any{
					"sessionID":          ses.ID,
					"assistantMessageID": asstID,
					"id":                 tc.ID,
					"name":               tc.Name,
					"input":              tc.Input,
					"executed":           false,
				},
			})
			var out string
			var meta map[string]any
			var toolErr error
			needsPerm := !autoApprove && (tc.Name == "shell" || tc.Name == "write" || tc.Name == "edit" || tc.Name == "patch" ||
				tc.Name == "multiedit" || tc.Name == "append_file" || tc.Name == "move_file" || tc.Name == "copy_file" ||
				tc.Name == "write_file" || tc.Name == "edit_file" || tc.Name == "browser_run_code_unsafe" ||
				tc.Name == "browser_evaluate" || tc.Name == "browser_file_upload")
			if needsPerm {
				resLabel, _ := json.Marshal(tc.Input)
				if !s.requestToolPermission(ctx, ses, tc.Name, string(resLabel)) {
					toolErr = fmt.Errorf("permission denied by user for %s", tc.Name)
				}
			}
			if toolErr == nil {
				td := plugin.RunToolBefore(ctx, s.Opts.Global.Config, ses.Location.Directory, ses.ID, tc.Name, tc.Input)
				if td.Block {
					toolErr = fmt.Errorf("blocked by plugin: %s", td.Reason)
				} else {
					if td.Modified {
						tc.Input = td.Input
					}
					t0 := time.Now()
					if tc.Name == "sequentialthinking" {
						out, meta, toolErr = s.seqThink.Process(ses.ID, tc.Input)
					} else if isServerAgentTool(tc.Name) {
						out, meta, toolErr = s.executeServerAgentTool(ctx, ses, tc.Name, tc.Input, tc.ID)
						if toolErr == nil && (tc.Name == "cd" || tc.Name == "workspace") {
							fsSandbox = fs.NewSandbox(ses.Location.Directory)
						}
					} else if browser.IsBrowserTool(tc.Name) {
						out, meta, toolErr = browser.Execute(ctx, bEng, tc.Name, tc.Input)
					} else if fs.IsFilesystemTool(tc.Name) {
						out, meta, toolErr = fs.Execute(fsSandbox, tc.Name, tc.Input)
					} else if memory.IsMemoryTool(tc.Name) {
						out, meta, toolErr = memory.Execute(s.Opts.Store, ses.ProjectID, tc.Name, tc.Input)
					} else if ct, isCustom := customTools[tc.Name]; isCustom {
						out, toolErr = plugin.ExecuteCustomTool(ctx, ct, ses.Location.Directory, tc.Input)
					} else if mb, isMCP := mcpTools[tc.Name]; isMCP {
						out, toolErr = mcp.CallTool(ctx, mb.entry, mb.tool, tc.Input)
					} else if (tc.Name == "subagent" || tc.Name == "task") && ses.ParentID == nil {
						ag, _ := tc.Input["subagent_type"].(string)
						if ag == "" {
							ag, _ = tc.Input["agent"].(string)
						}
						desc, _ := tc.Input["description"].(string)
						pr, _ := tc.Input["prompt"].(string)
						out, meta, toolErr = s.executeChildSubagent(ctx, ses, ag, desc, pr)
					} else {
						out, meta, toolErr = tools.Execute(ctx, ses.Location.Directory, tc.Name, tc.Input)
					}
					durMs := time.Since(t0).Milliseconds()
					go plugin.RunHook(ctx, s.Opts.Global.Config, ses.Location.Directory, "tool.after", map[string]any{
						"sessionID":  ses.ID,
						"name":       tc.Name,
						"error":      toolErr != nil,
						"durationMs": durMs,
						"output":     truncateForHook(out, 1000),
					})
				}
			}
			if toolErr == nil && tc.Name == "todowrite" {
				if todos, ok := meta["todos"].([]map[string]any); ok {
					s.savePersistedTodos(ses.Location.Directory, todos)
					s.publish(Event{
						Type:     "todo.updated",
						Location: loc,
						Data:     map[string]any{"sessionID": ses.ID, "todos": todos},
					})
				} else if todosAny, ok := meta["todos"]; ok {
					s.publish(Event{
						Type:     "todo.updated",
						Location: loc,
						Data:     map[string]any{"sessionID": ses.ID, "todos": todosAny},
					})
				}
			}
			if toolErr == nil && tc.Name == "question" {
				if qs, ok := meta["questions"]; ok {
					if ans, answered := s.waitForQuestionAnswer(ctx, ses, tc.ID, qs); answered {
						out = "User answered: " + ans
						if meta == nil {
							meta = map[string]any{}
						}
						meta["answer"] = ans
					}
				}
			}
			if toolErr != nil {
				s.publish(Event{
					Type:     "session.tool.failed",
					Location: loc,
					Data: map[string]any{
						"sessionID":          ses.ID,
						"assistantMessageID": asstID,
						"id":                 tc.ID,
						"executed":           true,
						"error":              map[string]any{"message": toolErr.Error()},
						"metadata":           meta,
					},
				})
				out = "Error: " + toolErr.Error()
			} else {
				s.publish(Event{
					Type:     "session.tool.success",
					Location: loc,
					Data: map[string]any{
						"sessionID":          ses.ID,
						"assistantMessageID": asstID,
						"id":                 tc.ID,
						"executed":           true,
						"content":            out,
						"metadata":           meta,
					},
				})
			}
			toolState := map[string]any{
				"status": map[bool]string{true: "error", false: "completed"}[toolErr != nil],
				"input":  tc.Input,
				"output": out,
			}
			if tc.ThoughtSignature != "" {
				toolState["thoughtSignature"] = tc.ThoughtSignature
			}
			parts = append(parts, db.SessionPart{
				Type:  "tool",
				ID:    tc.ID,
				Name:  tc.Name,
				State: toolState,
			})
			var toolImgs []provider.ImagePart
			if toolErr == nil && meta != nil {
				if imgs, ok := meta["images"].([]provider.ImagePart); ok && len(imgs) > 0 {
					toolImgs = imgs
				}
			}
			msgs = append(msgs, provider.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Name, Content: out, Images: toolImgs})
		}

		toks := &db.TokenUsage{Input: res.InputTokens, Output: res.OutputTokens}
		stepCost := models.EstimateCost(providerID, modelID, res.InputTokens, res.OutputTokens)
		_ = s.Opts.Store.AppendMessage(db.SessionMessage{
			ID:        asstID,
			SessionID: ses.ID,
			Type:      "assistant",
			Text:      res.Text,
			Content:   parts,
			Agent:     agentName,
			Model:     &db.ModelRef{ProviderID: providerID, ID: modelID, Variant: variant},
			Finish:    res.FinishReason,
			Cost:      stepCost,
			Tokens:    toks,
		})
		s.publish(Event{
			Type:     "session.step.ended",
			Location: loc,
			Data: map[string]any{
				"sessionID":          ses.ID,
				"assistantMessageID": asstID,
				"finish":             res.FinishReason,
				"cost":               stepCost,
				"tokens":             toks,
				"elapsedMs":          stepElapsedMs,
				"tps":                stepTPS,
			},
		})
		if len(res.ToolCalls) == 0 {
			break
		}
	}

	_ = s.Opts.Store.AppendMessage(db.SessionMessage{
		ID:        db.NewID("msg"),
		SessionID: ses.ID,
		Type:      "idle",
		Outcome:   "succeeded",
	})
	s.publish(Event{Type: "session.execution.succeeded", Location: loc, Data: map[string]any{"sessionID": ses.ID}})
}

// ReadBodyString reads up to 4MB of an HTTP body cleanly.
func ReadBodyString(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 4*1024*1024))
	return string(b)
}

func (s *Server) configWithCredentials(dir string) map[string]any {
	cfg := config.MergedConfig(s.Opts.Global, dir)
	if cfg == nil {
		cfg = map[string]any{}
	}
	creds, err := s.Opts.Store.ListCredentials()
	if err != nil || len(creds) == 0 {
		return cfg
	}
	provs, ok := cfg["provider"].(map[string]any)
	if !ok || provs == nil {
		provs = map[string]any{}
		cfg["provider"] = provs
	}
	// Prefer active credentials; fallback to first matching credential per integration.
	picked := map[string]db.CredentialRecord{}
	for _, c := range creds {
		if _, exists := picked[c.IntegrationID]; !exists || c.Active {
			picked[c.IntegrationID] = c
		}
	}
	for integID, c := range picked {
		if strings.HasPrefix(integID, "mcp:") {
			continue
		}
		var key string
		for _, k := range []string{"key", "apiKey", "token", "access_token"} {
			if v, ok := c.Value[k].(string); ok && v != "" {
				key = v
				break
			}
		}
		if key == "" {
			continue
		}
		pm, _ := provs[integID].(map[string]any)
		if pm == nil {
			pm = map[string]any{}
			provs[integID] = pm
		}
		opts, _ := pm["options"].(map[string]any)
		if opts == nil {
			opts = map[string]any{}
			pm["options"] = opts
		}
		if _, hasKey := opts["apiKey"]; !hasKey {
			opts["apiKey"] = key
		}
	}
	return cfg
}

type turnSnapEntry struct {
	PreHash  string `json:"preHash"`
	PostHash string `json:"postHash"`
	WorkDir  string `json:"workDir"`
}

func (s *Server) loadSnapStack(kvKey string) []turnSnapEntry {
	raw, ok := s.Opts.Store.GetKV(kvKey)
	if !ok || raw == "" {
		return nil
	}
	var stack []turnSnapEntry
	_ = json.Unmarshal([]byte(raw), &stack)
	return stack
}

func (s *Server) pushSnapStack(kvKey string, entry turnSnapEntry) {
	stack := s.loadSnapStack(kvKey)
	stack = append(stack, entry)
	if len(stack) > 40 {
		stack = stack[len(stack)-40:]
	}
	b, _ := json.Marshal(stack)
	_ = s.Opts.Store.SetKV(kvKey, string(b))
}

func (s *Server) popSnapStack(kvKey string) (turnSnapEntry, bool) {
	stack := s.loadSnapStack(kvKey)
	if len(stack) == 0 {
		return turnSnapEntry{}, false
	}
	top := stack[len(stack)-1]
	b, _ := json.Marshal(stack[:len(stack)-1])
	_ = s.Opts.Store.SetKV(kvKey, string(b))
	return top, true
}
