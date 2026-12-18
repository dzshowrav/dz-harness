package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/server"
)

const attachFileMaxBytes = 10 * 1024 * 1024

// RunInput captures CLI flags for `opencode run`.
type RunInput struct {
	Endpoint server.Endpoint
	Message  []string
	Continue bool
	Session  string
	Fork     bool
	Worktree string
	HasWT    bool
	Model    string
	Agent    string
	Format   string // "default" or "json"
	Files    []string
	Title    string
	HasTitle bool
	Archived bool
	Thinking bool
	Auto     bool
}

// RunNonInteractive executes `opencode run` against the target server endpoint.
func RunNonInteractive(ctx context.Context, in RunInput) error {
	if in.Fork && !in.Continue && in.Session == "" {
		return errors.New("--fork requires --continue or --session")
	}
	if in.HasWT && (in.Continue || in.Session != "") {
		return errors.New("--worktree starts a new session and cannot be combined with --continue or --session")
	}
	dir, _ := os.Getwd()
	if in.HasWT {
		wtResp, wtErr := in.Endpoint.PostJSON("/api/worktree?directory="+url.QueryEscape(dir), map[string]any{"name": in.Worktree})
		if wtErr != nil {
			return wtErr
		}
		defer wtResp.Body.Close()
		if wtResp.StatusCode >= 400 {
			var errObj struct {
				Error string `json:"error"`
			}
			_ = json.NewDecoder(wtResp.Body).Decode(&errObj)
			if errObj.Error != "" {
				return errors.New(errObj.Error)
			}
			return fmt.Errorf("failed to create worktree: HTTP %d", wtResp.StatusCode)
		}
		var wt db.WorktreeRecord
		if err := json.NewDecoder(wtResp.Body).Decode(&wt); err == nil && wt.Directory != "" {
			dir = wt.Directory
			if in.Format != "json" {
				fmt.Fprintf(os.Stderr, "worktree %s\n", dir)
			}
		}
	}
	argMsg := strings.Join(in.Message, " ")

	var piped string
	if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
		if argMsg == "" {
			b, _ := io.ReadAll(os.Stdin)
			piped = string(b)
		} else {
			ch := make(chan string, 1)
			go func() {
				b, _ := io.ReadAll(os.Stdin)
				ch <- string(b)
			}()
			select {
			case s := <-ch:
				piped = s
			case <-time.After(1 * time.Second):
			}
		}
	}

	fullMsg := argMsg
	if piped != "" {
		if fullMsg == "" {
			fullMsg = piped
		} else {
			fullMsg = fullMsg + "\n" + piped
		}
	}
	if strings.TrimSpace(fullMsg) == "" {
		return errors.New("You must provide a message")
	}

	for _, f := range in.Files {
		fp := f
		if !filepath.IsAbs(fp) {
			fp = filepath.Join(dir, f)
		}
		st, err := os.Stat(fp)
		if err != nil {
			return fmt.Errorf("File not found: %s", f)
		}
		if !st.Mode().IsRegular() || st.Size() > attachFileMaxBytes {
			return fmt.Errorf("Cannot attach a directory, special file, or file larger than 10 MiB: %s", f)
		}
		data, err := os.ReadFile(fp)
		if err != nil {
			return err
		}
		if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
			fullMsg += fmt.Sprintf("\n\n<file name=\"%s\">\n%s\n</file>", filepath.Base(fp), string(data))
		}
	}

	// Resolve or create session.
	var sessionID string
	if in.Continue {
		resp, err := in.Endpoint.Do(http.MethodGet, "/api/session?parentID=null&limit=1&directory="+url.QueryEscape(dir), nil, nil)
		if err != nil {
			return err
		}
		var page struct {
			Data []db.SessionInfo `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&page)
		_ = resp.Body.Close()
		if len(page.Data) > 0 {
			sessionID = page.Data[0].ID
		}
	}
	if sessionID == "" && in.Session != "" {
		resp, err := in.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(in.Session), nil, nil)
		if err == nil {
			if resp.StatusCode == http.StatusOK {
				sessionID = in.Session
			}
			_ = resp.Body.Close()
		}
	}
	if in.Fork && sessionID != "" {
		fResp, fErr := in.Endpoint.PostJSON("/api/session/"+url.PathEscape(sessionID)+"/fork", map[string]any{"title": in.Title})
		if fErr != nil {
			return fErr
		}
		defer fResp.Body.Close()
		if fResp.StatusCode >= 400 {
			return fmt.Errorf("failed to fork session %s: HTTP %d", sessionID, fResp.StatusCode)
		}
		var forked db.SessionInfo
		if err := json.NewDecoder(fResp.Body).Decode(&forked); err != nil {
			return err
		}
		sessionID = forked.ID
	}
	if sessionID == "" {
		var modelRef *db.ModelRef
		if in.Model != "" && strings.Contains(in.Model, "/") {
			parts := strings.SplitN(in.Model, "/", 2)
			idParts := strings.SplitN(parts[1], "#", 2)
			modelRef = &db.ModelRef{ProviderID: parts[0], ID: idParts[0]}
			if len(idParts) == 2 {
				modelRef.Variant = idParts[1]
			}
		}
		title := ""
		if in.HasTitle {
			title = in.Title
			if title == "" {
				if len(fullMsg) > 50 {
					title = fullMsg[:50] + "..."
				} else {
					title = fullMsg
				}
			}
		}
		resp, err := in.Endpoint.PostJSON("/api/session", map[string]any{
			"id":       in.Session,
			"title":    title,
			"agent":    in.Agent,
			"model":    modelRef,
			"archived": in.Archived,
			"location": db.LocationRef{Directory: dir},
		})
		if err != nil {
			return err
		}
		var ses db.SessionInfo
		_ = json.NewDecoder(resp.Body).Decode(&ses)
		_ = resp.Body.Close()
		sessionID = ses.ID
	}

	// Subscribe to SSE before sending prompt.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(in.Endpoint.URL, "/")+"/api/event", nil)
	if err != nil {
		return err
	}
	req.Header = in.Endpoint.Headers()
	sseClient := &http.Client{}
	sseResp, err := sseClient.Do(req)
	if err != nil {
		return err
	}
	defer sseResp.Body.Close()

	// Send prompt.
	msgID := db.NewID("msg")
	pResp, err := in.Endpoint.PostJSON("/api/session/"+url.PathEscape(sessionID)+"/prompt", map[string]any{
		"id":   msgID,
		"text": fullMsg,
	})
	if err != nil {
		return err
	}
	_ = pResp.Body.Close()

	emitJSON := func(typ string, ts int64, data map[string]any) {
		payload := map[string]any{"type": typ, "timestamp": ts, "sessionID": sessionID}
		for k, v := range data {
			payload[k] = v
		}
		b, _ := json.Marshal(payload)
		fmt.Println(string(b))
	}

	scanner := bufio.NewScanner(sseResp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var evt server.Event
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &evt) != nil {
			continue
		}
		sid, _ := evt.Data["sessionID"].(string)
		if sid != sessionID {
			continue
		}
		switch evt.Type {
		case "session.step.started":
			if in.Format == "json" {
				emitJSON("step_start", evt.Created, map[string]any{"part": map[string]any{"type": "step-start"}})
			} else {
				agentName, _ := evt.Data["agent"].(string)
				modelMap, _ := evt.Data["model"].(map[string]any)
				mid, _ := modelMap["id"].(string)
				fmt.Printf("\n> %s · %s\n\n", agentName, mid)
			}
		case "session.reasoning.ended":
			if in.Thinking {
				txt, _ := evt.Data["text"].(string)
				if in.Format == "json" {
					emitJSON("reasoning", evt.Created, map[string]any{"part": map[string]any{"type": "reasoning", "text": txt}})
				} else if strings.TrimSpace(txt) != "" {
					fmt.Printf("Thinking: %s\n", strings.TrimSpace(txt))
				}
			}
		case "session.text.ended":
			txt, _ := evt.Data["text"].(string)
			if in.Format == "json" {
				emitJSON("text", evt.Created, map[string]any{"part": map[string]any{"type": "text", "text": txt}})
			} else if strings.TrimSpace(txt) != "" {
				fmt.Println(strings.TrimSpace(txt))
			}
		case "session.tool.success":
			if in.Format == "json" {
				emitJSON("tool_use", evt.Created, map[string]any{"part": evt.Data})
			} else {
				fmt.Printf("[tool] %v\n", evt.Data["id"])
			}
		case "session.step.ended":
			if in.Format == "json" {
				emitJSON("step_finish", evt.Created, map[string]any{"part": map[string]any{"type": "step-finish", "reason": evt.Data["finish"], "tokens": evt.Data["tokens"]}})
			}
		case "session.execution.succeeded":
			return nil
		case "session.execution.failed":
			errMap, _ := evt.Data["error"].(map[string]any)
			msg, _ := errMap["message"].(string)
			if in.Format == "json" {
				emitJSON("error", evt.Created, map[string]any{"error": errMap})
			}
			return errors.New(msg)
		}
	}
	return scanner.Err()
}
