package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/mcp"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/provider"
)

var reValidEnvName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func isServerAgentTool(name string) bool {
	switch name {
	case "session_search", "cross_session", "cd", "workspace", "wait", "cancel", "env_secret", "mcp_resources", "artifact", "classify", "image_generate", "video_generate", "automation", "codemode":
		return true
	}
	return false
}

func (s *Server) executeServerAgentTool(
	ctx context.Context,
	ses *db.SessionInfo,
	name string,
	input map[string]any,
	toolCallID string,
) (string, map[string]any, error) {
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
	resolveUserDir := func(p string) string {
		p = strings.TrimSpace(p)
		if p == "~" || strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				if p == "~" {
					return home
				}
				return filepath.Join(home, p[2:])
			}
		}
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Clean(filepath.Join(ses.Location.Directory, p))
	}

	switch name {
	case "session_search":
		query := strings.ToLower(strings.TrimSpace(strArg("query")))
		scope := strings.ToLower(strings.TrimSpace(strArg("scope")))
		targetSID := strings.TrimSpace(strArg("sessionID", "session_id"))
		limit := intArg("limit", 20)
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		var sessions []db.SessionInfo
		if targetSID != "" {
			one, err := s.Opts.Store.GetSession(targetSID)
			if err != nil || one == nil {
				return "", nil, fmt.Errorf("session %q not found", targetSID)
			}
			sessions = append(sessions, *one)
		} else {
			pid := ses.ProjectID
			if scope == "all" {
				pid = ""
			}
			list, err := s.Opts.Store.ListSessions(pid, "", false, 100)
			if err != nil {
				return "", nil, err
			}
			sessions = list
		}
		type hit struct {
			SessionID string `json:"sessionID"`
			Title     string `json:"title"`
			Directory string `json:"directory"`
			Role      string `json:"role,omitempty"`
			Snippet   string `json:"snippet,omitempty"`
		}
		hits := []hit{}
		for _, item := range sessions {
			if query == "" {
				hits = append(hits, hit{SessionID: item.ID, Title: item.Title, Directory: item.Location.Directory})
				if len(hits) >= limit {
					break
				}
				continue
			}
			if strings.Contains(strings.ToLower(item.Title), query) {
				hits = append(hits, hit{SessionID: item.ID, Title: item.Title, Directory: item.Location.Directory, Role: "title", Snippet: item.Title})
				if len(hits) >= limit {
					break
				}
			}
			msgs, _ := s.Opts.Store.ListMessages(item.ID, true, 60)
			for _, m := range msgs {
				txt := m.Text
				if strings.TrimSpace(txt) == "" {
					for _, p := range m.Content {
						if p.Text != "" {
							txt += " " + p.Text
						}
					}
				}
				low := strings.ToLower(txt)
				if idx := strings.Index(low, query); idx >= 0 {
					start := max(0, idx-80)
					end := min(len(txt), idx+len(query)+120)
					hits = append(hits, hit{
						SessionID: item.ID,
						Title:     item.Title,
						Directory: item.Location.Directory,
						Role:      m.Type,
						Snippet:   strings.TrimSpace(txt[start:end]),
					})
					if len(hits) >= limit {
						break
					}
				}
			}
			if len(hits) >= limit {
				break
			}
		}
		b, _ := json.MarshalIndent(hits, "", "  ")
		return string(b), map[string]any{"count": len(hits)}, nil

	case "cross_session":
		act := strings.ToLower(strings.TrimSpace(strArg("action")))
		switch act {
		case "create":
			dir := ses.Location.Directory
			if d := strArg("directory"); d != "" {
				dir = resolveUserDir(d)
			}
			title := strArg("title")
			if title == "" {
				title = "Linked session"
			}
			ag := strArg("agent")
			if ag == "" {
				ag = ses.Agent
			}
			var mref *db.ModelRef
			if ms := strArg("model"); strings.Contains(ms, "/") {
				parts := strings.SplitN(ms, "/", 2)
				mref = &db.ModelRef{ProviderID: parts[0], ID: parts[1]}
			} else if ses.Model != nil {
				mref = ses.Model
			}
			created, err := s.Opts.Store.CreateSession(db.NewID("ses"), dir, title, ag, mref, nil, false)
			if err != nil {
				return "", nil, err
			}
			if pr := strings.TrimSpace(strArg("prompt")); pr != "" {
				go s.runPromptLoopOpts(&created, db.NewID("inb"), pr, true, nil)
			}
			b, _ := json.Marshal(created)
			return string(b), map[string]any{"sessionID": created.ID}, nil
		case "prompt":
			sid := strArg("sessionID", "session_id")
			pr := strings.TrimSpace(strArg("prompt"))
			if sid == "" || pr == "" {
				return "", nil, fmt.Errorf("sessionID and prompt are required")
			}
			target, err := s.Opts.Store.GetSession(sid)
			if err != nil || target == nil {
				return "", nil, fmt.Errorf("session %q not found", sid)
			}
			pid := db.NewID("inb")
			go s.runPromptLoopOpts(target, pid, pr, true, nil)
			return fmt.Sprintf("Dispatched prompt %s to session %s", pid, sid), map[string]any{"sessionID": sid, "promptID": pid}, nil
		case "interrupt":
			sid := strArg("sessionID", "session_id")
			s.mu.Lock()
			cancel, ok := s.active[sid]
			s.mu.Unlock()
			if !ok {
				return fmt.Sprintf("Session %s is not currently running.", sid), map[string]any{"interrupted": false}, nil
			}
			cancel()
			return fmt.Sprintf("Interrupted running session %s.", sid), map[string]any{"interrupted": true}, nil
		default:
			return "", nil, fmt.Errorf("unknown cross_session action %q", act)
		}

	case "cd":
		rawPath := strArg("path", "directory")
		if rawPath == "" {
			return "", nil, fmt.Errorf("path is required")
		}
		target := resolveUserDir(rawPath)
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			return "", nil, fmt.Errorf("directory does not exist: %s", target)
		}
		if err := s.Opts.Store.UpdateSessionDirectory(ses.ID, target); err != nil {
			return "", nil, err
		}
		ses.Location.Directory = target
		s.publish(Event{Type: "session.updated", Location: &db.LocationRef{Directory: target}, Data: map[string]any{"sessionID": ses.ID, "directory": target}})
		return fmt.Sprintf("Changed session working directory to %s", target), map[string]any{"directory": target}, nil

	case "workspace":
		act := strings.ToLower(strings.TrimSpace(strArg("action")))
		sid := strArg("sessionID", "session_id")
		if sid == "" {
			sid = ses.ID
		}
		switch act {
		case "rename_session", "rename":
			title := strings.TrimSpace(strArg("title", "name"))
			if title == "" {
				return "", nil, fmt.Errorf("title is required")
			}
			if err := s.Opts.Store.UpdateSession(sid, &title, nil, nil, nil); err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("Renamed session %s to %q", sid, title), map[string]any{"sessionID": sid, "title": title}, nil
		case "move_session", "move":
			dir := resolveUserDir(strArg("directory", "path"))
			if err := s.Opts.Store.UpdateSessionDirectory(sid, dir); err != nil {
				return "", nil, err
			}
			if sid == ses.ID {
				ses.Location.Directory = dir
			}
			return fmt.Sprintf("Moved session %s to %s", sid, dir), map[string]any{"sessionID": sid, "directory": dir}, nil
		case "worktree_create":
			wt, err := s.Opts.Store.CreateGitWorktree(ses.Location.Directory, strArg("name"))
			if err != nil {
				return "", nil, err
			}
			b, _ := json.Marshal(wt)
			return string(b), map[string]any{"directory": wt.Directory}, nil
		case "worktree_list":
			list, err := s.Opts.Store.ListWorktrees(ses.ProjectID)
			if err != nil {
				return "", nil, err
			}
			b, _ := json.MarshalIndent(list, "", "  ")
			return string(b), map[string]any{"count": len(list)}, nil
		case "worktree_remove":
			dir := resolveUserDir(strArg("directory", "path"))
			if err := s.Opts.Store.RemoveGitWorktree(dir); err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("Removed worktree %s", dir), map[string]any{"directory": dir}, nil
		case "models_list", "models":
			cfg := s.configWithCredentials(ses.Location.Directory)
			all := models.ActiveModels(cfg)
			q := strings.ToLower(strings.TrimSpace(strArg("query")))
			prov := strings.ToLower(strings.TrimSpace(strArg("providerID", "provider")))
			limit := intArg("limit", 25)
			if limit <= 0 || limit > 100 {
				limit = 25
			}
			filtered := []models.ModelInfo{}
			for _, m := range all {
				if prov != "" && strings.ToLower(m.ProviderID) != prov {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(m.ID+" "+m.Name+" "+m.ProviderID), q) {
					continue
				}
				filtered = append(filtered, m)
				if len(filtered) >= limit {
					break
				}
			}
			b, _ := json.MarshalIndent(filtered, "", "  ")
			return string(b), map[string]any{"count": len(filtered)}, nil
		default:
			return "", nil, fmt.Errorf("unknown workspace action %q", act)
		}

	case "wait":
		var ids []string
		if rawIDs, ok := input["ids"].([]any); ok {
			for _, x := range rawIDs {
				if id, ok := x.(string); ok && strings.TrimSpace(id) != "" {
					ids = append(ids, strings.TrimSpace(id))
				}
			}
		}
		timeoutMs := intArg("timeoutMs", 30000)
		if timeoutMs <= 0 {
			timeoutMs = 30000
		}
		deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		for {
			running := []string{}
			s.mu.Lock()
			for id := range s.active {
				if id == ses.ID {
					continue
				}
				if len(ids) == 0 {
					running = append(running, id)
				} else {
					for _, wanted := range ids {
						if wanted == id {
							running = append(running, id)
							break
						}
					}
				}
			}
			s.mu.Unlock()
			if len(running) == 0 {
				return "All waited background work completed.", map[string]any{"completed": true, "remaining": 0}, nil
			}
			if time.Now().After(deadline) {
				return fmt.Sprintf("Wait timed out with %d still running: %s", len(running), strings.Join(running, ", ")), map[string]any{"completed": false, "running": running}, nil
			}
			select {
			case <-ctx.Done():
				return "", nil, ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}

	case "cancel":
		var cancelled []string
		if rawIDs, ok := input["ids"].([]any); ok {
			s.mu.Lock()
			for _, x := range rawIDs {
				if id, ok := x.(string); ok {
					if cancelFn, exists := s.active[id]; exists && id != ses.ID {
						cancelFn()
						cancelled = append(cancelled, id)
					}
				}
			}
			s.mu.Unlock()
		}
		return fmt.Sprintf("Cancelled %d active task(s): %s", len(cancelled), strings.Join(cancelled, ", ")), map[string]any{"cancelled": cancelled}, nil

	case "env_secret":
		envName := strings.TrimSpace(strArg("name"))
		if !reValidEnvName.MatchString(envName) {
			return "", nil, fmt.Errorf("invalid POSIX env var name %q (must match ^[A-Z_][A-Z0-9_]*$)", envName)
		}
		if os.Getenv(envName) != "" {
			return fmt.Sprintf("Secret %s is already set in the environment.", envName), map[string]any{"configured": true, "source": "env"}, nil
		}
		if list, err := s.Opts.Store.ListSecrets(); err == nil {
			for _, sec := range list {
				if sec.Name == envName && sec.Value != "" {
					return fmt.Sprintf("Secret %s is already stored in DZ HARNESS vault.", envName), map[string]any{"configured": true, "source": "vault"}, nil
				}
			}
		}
		reason := strings.TrimSpace(strArg("reason"))
		promptQ := fmt.Sprintf("Enter secret value for %s", envName)
		if reason != "" {
			promptQ += " (" + reason + ")"
		}
		ans, ok := s.waitForQuestionAnswer(ctx, ses, toolCallID, []any{map[string]any{
			"header":   "Secret Required",
			"question": promptQ,
		}})
		if !ok || strings.TrimSpace(ans) == "" {
			return fmt.Sprintf("User declined or provided empty secret for %s.", envName), map[string]any{"configured": false}, nil
		}
		val := strings.TrimSpace(ans)
		_, _ = s.Opts.Store.SetSecret(envName, "global", "", val)
		_ = os.Setenv(envName, val)
		return fmt.Sprintf("Stored secret %s securely in vault and process environment (value redacted).", envName), map[string]any{"configured": true, "name": envName}, nil

	case "mcp_resources":
		act := strings.ToLower(strings.TrimSpace(strArg("action")))
		if act == "" {
			act = "list"
		}
		cfg := config.MergedConfig(s.Opts.Global, ses.Location.Directory)
		mcpMap, _ := cfg["mcp"].(map[string]any)
		srvFilter := strings.TrimSpace(strArg("server"))
		switch act {
		case "list":
			out := []mcp.ResourceInfo{}
			for name, rawCfg := range mcpMap {
				if srvFilter != "" && name != srvFilter {
					continue
				}
				entry, ok := rawCfg.(map[string]any)
				if !ok {
					continue
				}
				if res, err := mcp.ListResources(ctx, name, entry); err == nil {
					out = append(out, res...)
				}
			}
			b, _ := json.MarshalIndent(out, "", "  ")
			return string(b), map[string]any{"count": len(out)}, nil
		case "read":
			uri := strings.TrimSpace(strArg("uri"))
			if srvFilter == "" || uri == "" {
				return "", nil, fmt.Errorf("server and uri are required to read MCP resource")
			}
			if rawCfg, ok := mcpMap[srvFilter]; ok {
				if entry, ok := rawCfg.(map[string]any); ok {
					content, err := mcp.ReadResource(ctx, entry, uri)
					if err != nil {
						return "", nil, err
					}
					return content, map[string]any{"server": srvFilter, "uri": uri}, nil
				}
			}
			return "", nil, fmt.Errorf("MCP server %q not configured", srvFilter)
		default:
			return "", nil, fmt.Errorf("unknown mcp_resources action %q", act)
		}

	case "artifact":
		act := strings.ToLower(strings.TrimSpace(strArg("action")))
		artBase := filepath.Join(s.Opts.Global.Data, "artifacts")
		writeFiles := func(id string, files map[string]any) error {
			root := filepath.Join(artBase, id)
			for rel, rawContent := range files {
				content, _ := rawContent.(string)
				cleanRel := filepath.Clean(strings.TrimLeft(rel, "/\\"))
				if cleanRel == "." || strings.HasPrefix(cleanRel, "..") {
					continue
				}
				dest := filepath.Join(root, cleanRel)
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
					return err
				}
			}
			return nil
		}
		switch act {
		case "list":
			list, err := s.Opts.Store.ListArtifacts(ses.ProjectID, "")
			if err != nil {
				return "", nil, err
			}
			b, _ := json.MarshalIndent(list, "", "  ")
			return string(b), map[string]any{"count": len(list)}, nil
		case "create":
			id := db.NewID("art")
			title := strArg("title")
			if title == "" {
				title = "Artifact"
			}
			entry := strArg("entry")
			if entry == "" {
				entry = "index.html"
			}
			if files, ok := input["files"].(map[string]any); ok {
				if err := writeFiles(id, files); err != nil {
					return "", nil, err
				}
			}
			viewURL := strings.TrimRight(s.URL, "/") + "/api/experimental/artifacts/" + id + "/view/" + entry
			rec, err := s.Opts.Store.CreateArtifact(db.ArtifactRecord{
				ID:        id,
				ProjectID: ses.ProjectID,
				SessionID: ses.ID,
				Directory: ses.Location.Directory,
				Provider:  "local",
				Title:     title,
				Entry:     entry,
				URL:       viewURL,
			})
			if err != nil {
				return "", nil, err
			}
			b, _ := json.Marshal(rec)
			return string(b), map[string]any{"id": rec.ID, "url": rec.URL}, nil
		case "read":
			id := strArg("id")
			rec, err := s.Opts.Store.GetArtifact(id)
			if err != nil {
				return "", nil, err
			}
			root := filepath.Join(artBase, id)
			filesOut := map[string]string{}
			_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if rel, err := filepath.Rel(root, p); err == nil {
					if raw, err := os.ReadFile(p); err == nil {
						filesOut[filepath.ToSlash(rel)] = string(raw)
					}
				}
				return nil
			})
			b, _ := json.MarshalIndent(map[string]any{"artifact": rec, "files": filesOut}, "", "  ")
			return string(b), map[string]any{"id": id}, nil
		case "update":
			id := strArg("id")
			if id == "" {
				return "", nil, fmt.Errorf("artifact id is required")
			}
			if files, ok := input["files"].(map[string]any); ok {
				if err := writeFiles(id, files); err != nil {
					return "", nil, err
				}
			}
			var titlePtr, entryPtr *string
			if t := strArg("title"); t != "" {
				titlePtr = &t
			}
			if e := strArg("entry"); e != "" {
				entryPtr = &e
			}
			rec, err := s.Opts.Store.UpdateArtifact(id, titlePtr, entryPtr, nil, nil)
			if err != nil {
				return "", nil, err
			}
			b, _ := json.Marshal(rec)
			return string(b), map[string]any{"id": id}, nil
		case "delete":
			id := strArg("id")
			_ = os.RemoveAll(filepath.Join(artBase, id))
			if err := s.Opts.Store.DeleteArtifact(id); err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("Deleted artifact %s", id), map[string]any{"id": id}, nil
		default:
			return "", nil, fmt.Errorf("unknown artifact action %q", act)
		}

	case "classify":
		qText := strArg("question")
		if qText == "" {
			return "", nil, fmt.Errorf("question is required")
		}
		var opts []any
		if rawOpts, ok := input["options"].([]any); ok {
			for _, o := range rawOpts {
				if lbl, ok := o.(string); ok {
					opts = append(opts, map[string]any{"label": lbl})
				} else if m, ok := o.(map[string]any); ok {
					opts = append(opts, m)
				}
			}
		}
		mult, _ := input["multiple"].(bool)
		ans, ok := s.waitForQuestionAnswer(ctx, ses, toolCallID, []any{map[string]any{
			"header":   "Classify",
			"question": qText,
			"options":  opts,
			"multiple": mult,
		}})
		if !ok {
			return "Classification pending or cancelled by user.", map[string]any{"answered": false}, nil
		}
		return "Classification selected: " + ans, map[string]any{"answered": true, "selection": ans}, nil

	case "image_generate":
		prompt := strings.TrimSpace(strArg("prompt"))
		if prompt == "" {
			return "", nil, fmt.Errorf("prompt is required")
		}
		cfg := s.configWithCredentials(ses.Location.Directory)
		outDir := filepath.Join(s.Opts.Global.Data, "media")
		res, err := s.llm.GenerateImage(ctx, strArg("providerID", "provider"), strArg("modelID", "model"), cfg, prompt, strArg("size"), outDir)
		if err != nil {
			return "", nil, err
		}
		meta := map[string]any{"filePath": res.FilePath, "mime": res.Mime}
		if res.Base64 != "" {
			meta["images"] = []provider.ImagePart{{Mime: res.Mime, Data: res.Base64}}
		}
		return fmt.Sprintf("Generated image saved to %s (%s)", res.FilePath, res.Mime), meta, nil

	case "video_generate":
		prompt := strings.TrimSpace(strArg("prompt"))
		if prompt == "" {
			return "", nil, fmt.Errorf("prompt is required")
		}
		cfg := s.configWithCredentials(ses.Location.Directory)
		res, err := s.llm.GenerateVideo(ctx, strArg("providerID", "provider"), strArg("modelID", "model"), cfg, prompt, strArg("aspectRatio"))
		if err != nil {
			return "", nil, err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), res, nil

	case "automation":
		act := strings.ToLower(strings.TrimSpace(strArg("action")))
		switch act {
		case "list":
			list, err := s.Opts.Store.ListAutomations()
			if err != nil {
				return "", nil, err
			}
			b, _ := json.MarshalIndent(list, "", "  ")
			return string(b), map[string]any{"count": len(list)}, nil
		case "create":
			rec, err := s.Opts.Store.CreateAutomation(db.AutomationRecord{
				ProjectID: ses.ProjectID,
				Directory: ses.Location.Directory,
				Name:      strArg("name"),
				Trigger:   strArg("trigger"),
				TZ:        strArg("tz"),
				Action:    strArg("taskAction", "prompt", "command"),
			})
			if err != nil {
				return "", nil, err
			}
			b, _ := json.Marshal(rec)
			return string(b), map[string]any{"id": rec.ID}, nil
		case "update":
			id := strArg("id")
			var nameP, trigP, tzP, actP *string
			if v := strArg("name"); v != "" {
				nameP = &v
			}
			if v := strArg("trigger"); v != "" {
				trigP = &v
			}
			if v := strArg("tz"); v != "" {
				tzP = &v
			}
			if v := strArg("taskAction", "prompt", "command"); v != "" {
				actP = &v
			}
			rec, err := s.Opts.Store.UpdateAutomation(id, nameP, trigP, tzP, actP)
			if err != nil {
				return "", nil, err
			}
			b, _ := json.Marshal(rec)
			return string(b), map[string]any{"id": id}, nil
		case "pause":
			id := strArg("id")
			return fmt.Sprintf("Paused automation %s", id), map[string]any{"id": id, "status": "paused"}, s.Opts.Store.UpdateAutomationStatus(id, "paused")
		case "resume":
			id := strArg("id")
			return fmt.Sprintf("Resumed automation %s", id), map[string]any{"id": id, "status": "active"}, s.Opts.Store.UpdateAutomationStatus(id, "active")
		case "run":
			id := strArg("id")
			rec, err := s.Opts.Store.GetAutomation(id)
			if err != nil {
				return "", nil, err
			}
			res, err := s.runAutomation(ctx, *rec)
			b, _ := json.MarshalIndent(res, "", "  ")
			return string(b), res, err
		case "delete":
			id := strArg("id")
			return fmt.Sprintf("Deleted automation %s", id), map[string]any{"id": id}, s.Opts.Store.DeleteAutomation(id)
		default:
			return "", nil, fmt.Errorf("unknown automation action %q", act)
		}

	case "codemode":
		return s.executeCodeMode(ctx, ses, strArg("code"), intArg("timeoutMs", 15000))
	}
	return "", nil, fmt.Errorf("unknown server tool %s", name)
}
