package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/db"
)

func (s *Server) memoryProjectID(dir string) string {
	pid, _, _, err := s.Opts.Store.ResolveProjectID(dir)
	if err != nil || pid == "" {
		return "global"
	}
	return pid
}

func (s *Server) registerMemoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/memory", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		switch r.Method {
		case http.MethodGet:
			scope := r.URL.Query().Get("scope")
			if scope == "" {
				scope = "all"
			}
			var tags []string
			if t := strings.TrimSpace(r.URL.Query().Get("tags")); t != "" {
				for _, p := range strings.Split(t, ",") {
					if tp := strings.TrimSpace(p); tp != "" {
						tags = append(tags, tp)
					}
				}
			}
			limit := 50
			if l := r.URL.Query().Get("limit"); l != "" {
				if n, err := strconv.Atoi(l); err == nil && n > 0 {
					limit = n
				}
			}
			items, err := s.Opts.Store.MemoryList(pid, scope, tags, limit)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"projectId": pid, "memories": items, "count": len(items)})
		case http.MethodPost:
			var body struct {
				Content  string         `json:"content"`
				Tags     []string       `json:"tags"`
				Scope    string         `json:"scope"`
				Metadata map[string]any `json:"metadata"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			e, err := s.Opts.Store.MemoryStore(pid, body.Scope, body.Content, body.Tags, body.Metadata)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			s.publish(Event{Type: "memory.updated", Location: &db.LocationRef{Directory: dir}, Data: map[string]any{"action": "store", "id": e.ID}})
			writeJSON(w, http.StatusOK, e)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/memory/query", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		var body struct {
			Query string   `json:"query"`
			Tags  []string `json:"tags"`
			Scope string   `json:"scope"`
			K     int      `json:"k"`
		}
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		} else {
			body.Query = r.URL.Query().Get("q")
			body.Scope = r.URL.Query().Get("scope")
			if k, err := strconv.Atoi(r.URL.Query().Get("k")); err == nil {
				body.K = k
			}
		}
		hits, err := s.Opts.Store.MemoryQuery(pid, body.Scope, body.Query, body.Tags, body.K)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"projectId": pid, "results": hits, "count": len(hits)})
	})

	mux.HandleFunc("/api/memory/stats", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		st, err := s.Opts.Store.MemoryStats(pid)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("/api/memory/link", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		var body struct {
			SourceID string `json:"sourceId"`
			TargetID string `json:"targetId"`
			LinkType string `json:"linkType"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		link, err := s.Opts.Store.MemoryLink(body.SourceID, body.TargetID, body.LinkType)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, link)
	})

	mux.HandleFunc("/api/memory/batch", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		switch r.Method {
		case http.MethodPost:
			var body struct {
				Scope    string           `json:"scope"`
				Memories []db.MemoryEntry `json:"memories"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			created, err := s.Opts.Store.MemoryBatchStore(pid, body.Scope, body.Memories)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"stored": created, "count": len(created)})
		case http.MethodDelete:
			var body struct {
				IDs []string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			n, err := s.Opts.Store.MemoryBatchDelete(body.IDs)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})

	mux.HandleFunc("/api/memory/cleanup", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		n, err := s.Opts.Store.MemoryCleanup(pid)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": n})
	})

	mux.HandleFunc("/api/memory/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		scope := r.URL.Query().Get("scope")
		if scope == "" {
			scope = "project"
		}
		n, err := s.Opts.Store.MemoryClear(pid, scope)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": n, "scope": scope})
	})

	mux.HandleFunc("/api/memory/export", func(w http.ResponseWriter, r *http.Request) {
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		scope := r.URL.Query().Get("scope")
		if scope == "" {
			scope = "all"
		}
		bundle, err := s.Opts.Store.MemoryExport(pid, scope)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, bundle)
	})

	mux.HandleFunc("/api/memory/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
			return
		}
		dir := requestDirectory(r)
		pid := s.memoryProjectID(dir)
		var bundle db.MemoryExportBundle
		if err := json.NewDecoder(r.Body).Decode(&bundle); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		mCnt, lCnt, err := s.Opts.Store.MemoryImport(pid, bundle)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"importedMemories": mCnt, "importedLinks": lCnt})
	})

	mux.HandleFunc("/api/memory/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/memory/")
		if rest == "" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found"})
			return
		}
		if strings.HasSuffix(rest, "/links") {
			id := strings.TrimSuffix(rest, "/links")
			links, err := s.Opts.Store.MemoryGetLinks(id)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"links": links, "count": len(links)})
			return
		}
		id := rest
		switch r.Method {
		case http.MethodGet:
			e, err := s.Opts.Store.MemoryGet(id)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if e == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "Memory not found"})
				return
			}
			writeJSON(w, http.StatusOK, e)
		case http.MethodPatch, http.MethodPut:
			var body struct {
				Content  *string        `json:"content"`
				Tags     []string       `json:"tags"`
				Metadata map[string]any `json:"metadata"`
			}
			raw := map[string]any{}
			dec := json.NewDecoder(r.Body)
			if err := dec.Decode(&raw); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			jb, _ := json.Marshal(raw)
			_ = json.Unmarshal(jb, &body)
			_, hasTags := raw["tags"]
			e, err := s.Opts.Store.MemoryUpdate(id, body.Content, body.Tags, hasTags, body.Metadata)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, e)
		case http.MethodDelete:
			if err := s.Opts.Store.MemoryDelete(id); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "Method not allowed"})
		}
	})
}
