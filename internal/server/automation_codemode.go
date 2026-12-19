package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/memory"
	"github.com/dzshowrav/dz-harness/internal/tools"
)

func (s *Server) startAutomationScheduler() {
	if s.Opts.Store == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.schedStop:
				return
			case now := <-ticker.C:
				s.tickAutomations(now)
			}
		}
	}()
}

func (s *Server) tickAutomations(now time.Time) {
	list, err := s.Opts.Store.ListAutomations()
	if err != nil {
		return
	}
	for _, aut := range list {
		if strings.ToLower(aut.Status) != "active" {
			continue
		}
		var lastRun time.Time
		if raw, ok := s.Opts.Store.GetKV("aut_last_" + aut.ID); ok && raw != "" {
			if ms, err := strconv.ParseInt(raw, 10, 64); err == nil {
				lastRun = time.UnixMilli(ms)
			}
		}
		if matchesAutomationTrigger(aut.Trigger, aut.TZ, now, lastRun) {
			_ = s.Opts.Store.SetKV("aut_last_"+aut.ID, strconv.FormatInt(now.UnixMilli(), 10))
			go func(rec db.AutomationRecord) {
				_, _ = s.runAutomation(context.Background(), rec)
			}(aut)
		}
	}
}

func matchesAutomationTrigger(trigger, tz string, now, lastRun time.Time) bool {
	t := strings.TrimSpace(strings.ToLower(trigger))
	if t == "" {
		return false
	}
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			now = now.In(loc)
		}
	}
	switch t {
	case "@hourly":
		t = "0 * * * *"
	case "@daily":
		t = "0 0 * * *"
	case "@weekly":
		t = "0 0 * * 0"
	}
	if strings.HasPrefix(t, "every ") {
		t = strings.TrimSpace(strings.TrimPrefix(t, "every "))
	}
	if dur, err := time.ParseDuration(t); err == nil && dur > 0 {
		if lastRun.IsZero() {
			return true
		}
		return now.Sub(lastRun) >= dur
	}
	fields := strings.Fields(t)
	if len(fields) != 5 {
		return false
	}
	// Do not re-fire within the same wall-clock minute.
	if !lastRun.IsZero() && lastRun.Truncate(time.Minute).Equal(now.Truncate(time.Minute)) {
		return false
	}
	return matchCronField(fields[0], now.Minute(), 0, 59) &&
		matchCronField(fields[1], now.Hour(), 0, 23) &&
		matchCronField(fields[2], now.Day(), 1, 31) &&
		matchCronField(fields[3], int(now.Month()), 1, 12) &&
		matchCronField(fields[4], int(now.Weekday()), 0, 6)
}

func matchCronField(expr string, val, minV, maxV int) bool {
	for _, part := range strings.Split(expr, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		step := 1
		if slash := strings.Index(part, "/"); slash >= 0 {
			s, err := strconv.Atoi(part[slash+1:])
			if err != nil || s <= 0 {
				continue
			}
			step = s
			part = part[:slash]
		}
		if part == "*" {
			if (val-minV)%step == 0 {
				return true
			}
			continue
		}
		if dash := strings.Index(part, "-"); dash >= 0 {
			lo, err1 := strconv.Atoi(part[:dash])
			hi, err2 := strconv.Atoi(part[dash+1:])
			if err1 == nil && err2 == nil && val >= lo && val <= hi && val <= maxV && val >= minV && (val-lo)%step == 0 {
				return true
			}
			continue
		}
		num, err := strconv.Atoi(part)
		if err == nil && num == val {
			return true
		}
	}
	return false
}

func (s *Server) runAutomation(ctx context.Context, aut db.AutomationRecord) (map[string]any, error) {
	act := strings.TrimSpace(aut.Action)
	if strings.HasPrefix(act, "shell:") {
		cmdStr := strings.TrimSpace(strings.TrimPrefix(act, "shell:"))
		out, meta, err := tools.Execute(ctx, aut.Directory, "shell", map[string]any{"command": cmdStr})
		s.publish(Event{Type: "automation.executed", Location: &db.LocationRef{Directory: aut.Directory}, Data: map[string]any{
			"automationID": aut.ID, "mode": "shell", "output": out, "error": err != nil,
		}})
		return map[string]any{"mode": "shell", "output": out, "meta": meta}, err
	}
	var spec struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Prompt  string `json:"prompt"`
	}
	if strings.HasPrefix(act, "{") && json.Unmarshal([]byte(act), &spec) == nil {
		if spec.Type == "shell" && spec.Command != "" {
			out, meta, err := tools.Execute(ctx, aut.Directory, "shell", map[string]any{"command": spec.Command})
			return map[string]any{"mode": "shell", "output": out, "meta": meta}, err
		}
		if spec.Prompt != "" {
			act = spec.Prompt
		}
	}
	ses, err := s.Opts.Store.CreateSession(db.NewID("ses"), aut.Directory, "Automation: "+aut.Name, "build", nil, nil, false)
	if err != nil {
		return nil, err
	}
	pid := db.NewID("inb")
	go s.runPromptLoopOpts(&ses, pid, act, true, nil)
	return map[string]any{"mode": "session", "sessionID": ses.ID, "promptID": pid}, nil
}

func (s *Server) executeCodeMode(ctx context.Context, ses *db.SessionInfo, code string, timeoutMs int) (string, map[string]any, error) {
	if strings.TrimSpace(code) == "" {
		return "", nil, fmt.Errorf("code is required")
	}
	runtimeBin, err := exec.LookPath("bun")
	runtimeArgs := []string{"run", "-"}
	if err != nil {
		runtimeBin, err = exec.LookPath("node")
		runtimeArgs = []string{"--input-type=module", "-"}
	}
	if err != nil {
		return "", nil, fmt.Errorf("codemode requires bun or node in PATH")
	}
	if timeoutMs <= 0 || timeoutMs > 60000 {
		timeoutMs = 15000
	}

	tokBytes := make([]byte, 16)
	_, _ = rand.Read(tokBytes)
	token := hex.EncodeToString(tokBytes)

	bridgeMux := http.NewServeMux()
	bridgeMux.HandleFunc("/call", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Bridge-Token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Tool  string         `json:"tool"`
			Input map[string]any `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var out string
		var toolErr error
		if memory.IsMemoryTool(req.Tool) {
			out, _, toolErr = memory.Execute(s.Opts.Store, ses.ProjectID, req.Tool, req.Input)
		} else if isServerAgentTool(req.Tool) && req.Tool != "codemode" {
			out, _, toolErr = s.executeServerAgentTool(ctx, ses, req.Tool, req.Input, db.NewID("cm"))
		} else {
			out, _, toolErr = tools.Execute(ctx, ses.Location.Directory, req.Tool, req.Input)
		}
		w.Header().Set("Content-Type", "application/json")
		respObj := map[string]any{"output": out}
		if toolErr != nil {
			respObj["error"] = toolErr.Error()
		}
		_ = json.NewEncoder(w).Encode(respObj)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	bridgeSrv := &http.Server{Handler: bridgeMux}
	go func() { _ = bridgeSrv.Serve(ln) }()
	defer bridgeSrv.Close()

	bridgeURL := "http://" + ln.Addr().String() + "/call"
	codeJSON, _ := json.Marshal(code)
	wrapper := fmt.Sprintf(`
const logs = [];
const origLog = console.log;
console.log = (...args) => logs.push(args.map(a => typeof a === 'string' ? a : JSON.stringify(a)).join(' '));
const tools = new Proxy({}, {
  get(_target, name) {
    return async (input = {}) => {
      const res = await fetch(%q, {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Bridge-Token": %q },
        body: JSON.stringify({ tool: String(name), input }),
      });
      const data = await res.json();
      if (data.error) throw new Error(data.error);
      return data.output;
    };
  }
});
const fn = new (Object.getPrototypeOf(async function(){}).constructor)("tools", "console", %s);
try {
  const result = await fn(tools, console);
  process.stdout.write(JSON.stringify({ ok: true, logs, result }));
} catch (err) {
  process.stdout.write(JSON.stringify({ ok: false, logs, error: err && err.message ? err.message : String(err) }));
  process.exitCode = 1;
}
`, bridgeURL, token, string(codeJSON))

	cctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(cctx, runtimeBin, runtimeArgs...)
	cmd.Dir = ses.Location.Directory
	cmd.Stdin = strings.NewReader(wrapper)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	// Record execution in codemode_repl_session table cleanly.
	now := time.Now().UnixMilli()
	_, _ = s.Opts.Store.SQL.Exec(`INSERT OR REPLACE INTO codemode_repl_session (session_id, status, tool_count, error, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?)`,
		ses.ID, map[bool]string{true: "error", false: "completed"}[runErr != nil], 1, stderr.String(), now, now)

	rawOut := strings.TrimSpace(stdout.String())
	if runErr != nil && rawOut == "" {
		return "", nil, fmt.Errorf("codemode failed: %w: %s", runErr, strings.TrimSpace(stderr.String()))
	}
	if rawOut == "" {
		rawOut = strings.TrimSpace(stderr.String())
	}
	return rawOut, map[string]any{"runtime": runtimeBin, "sessionID": ses.ID}, runErr
}
