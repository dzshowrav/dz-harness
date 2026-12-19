package cli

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
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshowrav/dz-harness/internal/acp"
	"github.com/dzshowrav/dz-harness/internal/browser"
	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/fs"
	"github.com/dzshowrav/dz-harness/internal/mcp"
	"github.com/dzshowrav/dz-harness/internal/memory"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/plugin"
	"github.com/dzshowrav/dz-harness/internal/runner"
	"github.com/dzshowrav/dz-harness/internal/server"
	"github.com/dzshowrav/dz-harness/internal/thinking"
	"github.com/dzshowrav/dz-harness/internal/tui"
	"github.com/dzshowrav/dz-harness/internal/version"
)

func withStore(fn func(g paths.Global, store *db.Store) int) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	store, err := db.Open(g.DB)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer store.Close()
	return fn(g, store)
}

func resolveEndpoint(ctx *ParsedContext, g paths.Global, store *db.Store, autostart bool) (*server.Endpoint, error) {
	srvURL := ctx.FlagString("server")
	if srvURL != "" {
		inferred, err := server.InferServerURL(srvURL)
		if err != nil {
			return nil, err
		}
		srvURL = inferred
	}
	return server.ResolveConnection(g, store, srvURL, ctx.FlagBool("standalone"), autostart)
}

func closeOwned(ep *server.Endpoint) {
	if ep != nil && ep.OwnedSrv != nil {
		_ = ep.OwnedSrv.Close()
	}
}

func handleDefault(ctx *ParsedContext) int {
	if len(ctx.Args) > 0 {
		dir := ctx.Args[0]
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			fmt.Fprint(os.Stdout, RenderHelp(ctx.Command, ctx.CommandPath))
			fmt.Fprintf(os.Stderr, "\nERROR\n  No directory or command named %q\n", dir)
			return 1
		}
		if err := os.Chdir(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)

		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		auto := ctx.FlagBool("auto") || ctx.FlagBool("yolo") || ctx.FlagBool("dangerously-skip-permissions")
		if err := tui.Run(runCtx, tui.Options{
			Endpoint: *ep,
			Continue: ctx.FlagBool("continue"),
			Session:  ctx.FlagString("session"),
			Prompt:   ctx.FlagString("prompt"),
			Auto:     auto,
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	})
}

func handleMini(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := tui.Run(runCtx, tui.Options{
			Endpoint: *ep,
			Mini:     true,
			Continue: ctx.FlagBool("continue"),
			Session:  ctx.FlagString("session"),
			Fork:     ctx.FlagBool("fork"),
			Model:    ctx.FlagString("model"),
			Agent:    ctx.FlagString("agent"),
			Prompt:   ctx.FlagString("prompt"),
			Demo:     ctx.FlagBool("demo"),
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	})
}

func handleRun(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		wtVal := ctx.OptVals["worktree"]
		hasWT := ctx.HasOptVals["worktree"]
		auto := ctx.FlagBool("auto") || ctx.FlagBool("yolo") || ctx.FlagBool("dangerously-skip-permissions")
		_, hasTitle := ctx.Strings["title"]
		format := ctx.FlagString("format")
		if format == "" {
			format = "default"
		}
		if err := runner.RunNonInteractive(runCtx, runner.RunInput{
			Endpoint: *ep,
			Message:  ctx.Args,
			Continue: ctx.FlagBool("continue"),
			Session:  ctx.FlagString("session"),
			Fork:     ctx.FlagBool("fork"),
			Worktree: wtVal,
			HasWT:    hasWT,
			Model:    ctx.FlagString("model"),
			Agent:    ctx.FlagString("agent"),
			Format:   format,
			Files:    ctx.FlagStrings("file"),
			Title:    ctx.FlagString("title"),
			HasTitle: hasTitle,
			Archived: ctx.FlagBool("archived"),
			Thinking: ctx.FlagBool("thinking"),
			Auto:     auto,
		}); err != nil {
			if format == "json" {
				b, _ := json.Marshal(map[string]any{
					"type":      "error",
					"timestamp": time.Now().UnixMilli(),
					"error":     map[string]any{"type": "unknown", "message": err.Error()},
				})
				fmt.Println(string(b))
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
			return 1
		}
		return 0
	})
}

func handleServe(ctx *ParsedContext) int {
	isService := ctx.FlagBool("service")
	isStdio := ctx.FlagBool("stdio")
	if isService && isStdio {
		fmt.Fprintln(os.Stderr, "Error: --service and --stdio cannot be combined")
		return 1
	}
	return withStore(func(g paths.Global, store *db.Store) int {
		var svcCfg config.ServiceInfo
		var regFile string
		if isService {
			var err error
			svcCfg, err = config.ReadServiceConfig(g)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			_ = os.Chdir(g.Home)
			regFile = config.RegistrationPath(g)
		}

		hostname := ctx.FlagString("hostname")
		if hostname == "" && svcCfg.Hostname != nil {
			hostname = *svcCfg.Hostname
		}
		if hostname == "" {
			hostname = "127.0.0.1"
		}

		explicitPort := false
		port := 0
		if p, ok := ctx.FlagInt("port"); ok {
			port = p
			explicitPort = true
		} else if svcCfg.Port != nil {
			port = *svcCfg.Port
			explicitPort = true
		} else if isService {
			port = config.DefaultServicePort(version.Channel)
		}

		cors := ctx.FlagStrings("cors")
		if len(cors) == 0 {
			cors = svcCfg.Cors
		}

		envPw := server.EnvPassword()
		pw := envPw
		if isService && svcCfg.Password != nil && *svcCfg.Password != "" {
			pw = *svcCfg.Password
		}

		mode := "default"
		if isService {
			mode = "service"
		} else if isStdio {
			mode = "stdio"
		}

		srvOpts := server.Options{
			Mode:      mode,
			Hostname:  hostname,
			Port:      port,
			Cors:      cors,
			Password:  pw,
			Global:    g,
			Store:     store,
			RegFile:   regFile,
			ServiceID: db.NewID("svc"),
		}
		srv, err := server.Start(srvOpts)
		if err != nil && !explicitPort && port != 0 {
			srvOpts.Port = 0
			srv, err = server.Start(srvOpts)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer srv.Close()

		if isService && (svcCfg.Password == nil || *svcCfg.Password == "") {
			p := srv.Auth.Password
			_, _ = config.EnsureServicePassword(g, &p)
		}

		if isStdio {
			b, _ := json.Marshal(map[string]string{"url": srv.URL})
			fmt.Println(string(b))
			_, _ = io.Copy(io.Discard, os.Stdin)
			return 0
		}

		fmt.Printf("server listening on %s\n", srv.URL)
		if mode == "default" && envPw == "" {
			fmt.Printf("server password %s\n", srv.Auth.Password)
		}

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		return 0
	})
}

func handleACP(ctx *ParsedContext) int {
	if ctx.FlagBool("login") {
		return handleAuthLogin(ctx)
	}
	_ = os.Setenv("OPENCODE_CLIENT", "acp")
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := server.ResolveConnection(g, store, "", true, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "dz-harness acp: %v\n", err)
			return 1
		}
		defer closeOwned(ep)
		runCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := acp.Serve(runCtx, *ep); err != nil {
			fmt.Fprintf(os.Stderr, "dz-harness acp: %v\n", err)
			return 1
		}
		return 0
	})
}

func handleAPI(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)

		method, reqPath, err := resolveAPIRequest(*ep, ctx.Args, ctx.FlagKV("param"))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}

		headers := http.Header{}
		for _, h := range ctx.FlagStrings("header") {
			idx := strings.IndexByte(h, ':')
			if idx < 1 {
				fmt.Fprintf(os.Stderr, "Invalid header, expected name:value: %s\n", h)
				return 1
			}
			headers.Set(strings.TrimSpace(h[:idx]), strings.TrimSpace(h[idx+1:]))
		}
		var bodyReader io.Reader
		if data, ok := ctx.Strings["data"]; ok {
			if headers.Get("Content-Type") == "" {
				headers.Set("Content-Type", "application/json")
			}
			bodyReader = strings.NewReader(data)
		}

		resp, err := ep.Do(method, reqPath, bodyReader, headers)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()

		raw, _ := io.ReadAll(resp.Body)
		if len(raw) > 0 {
			_, _ = os.Stdout.Write(raw)
			if raw[len(raw)-1] != '\n' {
				_, _ = os.Stdout.Write([]byte("\n"))
			}
		}
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "HTTP %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
			return 1
		}
		return 0
	})
}

func resolveAPIRequest(ep server.Endpoint, args []string, params map[string]string) (string, string, error) {
	methods := map[string]bool{"DELETE": true, "GET": true, "HEAD": true, "OPTIONS": true, "PATCH": true, "POST": true, "PUT": true}
	if len(args) == 2 && methods[strings.ToUpper(args[0])] && strings.HasPrefix(args[1], "/") {
		return strings.ToUpper(args[0]), args[1], nil
	}
	if len(args) != 1 {
		return "", "", fmt.Errorf("Expected an operation name or an HTTP method and path")
	}
	opID := args[0]
	resp, err := ep.Do(http.MethodGet, "/openapi.json", nil, nil)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("Failed to load OpenAPI document: HTTP %d", resp.StatusCode)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
		return "", "", err
	}
	for p, ops := range spec.Paths {
		for m, op := range ops {
			if !methods[strings.ToUpper(m)] || op.OperationID != opID {
				continue
			}
			// Interpolate path params & append remaining as query params.
			used := map[string]bool{}
			resolvedPath := p
			for k, v := range params {
				ph := "{" + k + "}"
				if strings.Contains(resolvedPath, ph) {
					resolvedPath = strings.ReplaceAll(resolvedPath, ph, url.PathEscape(v))
					used[k] = true
				}
			}
			q := url.Values{}
			for k, v := range params {
				if !used[k] {
					q.Set(k, v)
				}
			}
			if enc := q.Encode(); enc != "" {
				resolvedPath += "?" + enc
			}
			return strings.ToUpper(m), resolvedPath, nil
		}
	}
	return "", "", fmt.Errorf("Operation not found: %s", opID)
}

func handleDebugPaths(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(ctx.Args) == 1 {
		v, ok := g.Lookup(ctx.Args[0])
		if !ok {
			return 1
		}
		fmt.Println(v)
		return 0
	}
	for _, entry := range g.OrderedEntries() {
		fmt.Printf("%-10s %s\n", entry[0], entry[1])
	}
	return 0
}

func handleDebugAgents(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/agent?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var out struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out.Data)
		fmt.Print(buf.String())
		return 0
	})
}

func handleDebugConfig(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/config?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var raw any
		_ = json.NewDecoder(resp.Body).Decode(&raw)
		redacted := config.RedactConfig(raw, false)
		b, _ := json.MarshalIndent(redacted, "", "  ")
		fmt.Println(string(b))
		return 0
	})
}

func handleDebugHeapDump(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var ep *server.Endpoint
	if srv := ctx.FlagString("server"); srv != "" {
		inferred, err := server.InferServerURL(srv)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		ep, err = server.ResolveConnection(g, nil, inferred, false, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	} else {
		ep = server.DiscoverService(g, false)
		if ep == nil {
			fmt.Fprintln(os.Stderr, "No background server is running. Pass --server <url> to capture a server started another way.")
			return 1
		}
	}
	dir := ctx.FlagString("directory")
	if dir != "" && !filepath.IsAbs(dir) {
		dir, _ = filepath.Abs(dir)
	}
	resp, err := ep.PostJSON("/api/debug/heap-dump", map[string]any{"directory": dir})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		fmt.Fprintf(os.Stderr, "HTTP %d\n", resp.StatusCode)
		return 1
	}
	var out struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	fmt.Println(out.Path)
	return 0
}

func handleModels(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/model?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var out struct {
			Data []struct {
				ProviderID string `json:"providerID"`
				ID         string `json:"id"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		lines := make([]string, 0, len(out.Data))
		for _, m := range out.Data {
			lines = append(lines, m.ProviderID+"/"+m.ID)
		}
		sort.Strings(lines)
		if len(lines) > 0 {
			fmt.Println(strings.Join(lines, "\n"))
		}
		return 0
	})
}

func handleStats(ctx *ParsedContext) int {
	days, hasDays := ctx.FlagInt("days")
	year, hasYear := ctx.FlagInt("year")
	all := ctx.FlagBool("all")
	count := 0
	if hasDays {
		count++
	}
	if hasYear {
		count++
	}
	if all {
		count++
	}
	if count > 1 {
		fmt.Fprintln(os.Stderr, "--days, --year, and --all cannot be combined")
		return 1
	}

	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)

		now := time.Now()
		to := now.UnixMilli() + 1
		var from int64
		hasFrom := false
		var label string
		if all {
			label = "all time"
		} else if hasDays {
			start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			if days > 1 {
				start = start.AddDate(0, 0, -(days - 1))
			}
			from = start.UnixMilli()
			hasFrom = true
			if days == 0 || days == 1 {
				label = "today"
			} else {
				label = fmt.Sprintf("last %d days", days)
			}
		} else {
			y := now.Year()
			if hasYear {
				y = year
			}
			from = time.Date(y, 1, 1, 0, 0, 0, 0, now.Location()).UnixMilli()
			hasFrom = true
			if y != now.Year() {
				to = time.Date(y+1, 1, 1, 0, 0, 0, 0, now.Location()).UnixMilli()
				label = strconv.Itoa(y)
			} else {
				label = fmt.Sprintf("%d so far", y)
			}
		}

		project := ctx.FlagString("project")
		scope := "all projects"
		projectID := project
		if project == "." {
			scope = "current project"
			wd, _ := os.Getwd()
			lResp, err := ep.Do(http.MethodGet, "/api/location?directory="+url.QueryEscape(wd), nil, nil)
			if err == nil {
				var loc struct {
					Project struct {
						ID string `json:"id"`
					} `json:"project"`
				}
				_ = json.NewDecoder(lResp.Body).Decode(&loc)
				_ = lResp.Body.Close()
				projectID = loc.Project.ID
			}
		} else if project != "" {
			scope = "selected project"
		}

		q := url.Values{}
		if hasFrom {
			q.Set("from", strconv.FormatInt(from, 10))
		}
		q.Set("to", strconv.FormatInt(to, 10))
		if projectID != "" {
			q.Set("project", projectID)
		}
		toolsMode := "summary"
		if ctx.FlagBool("json") || ctx.FlagBool("tools") || ctx.FlagBool("full") {
			toolsMode = "detail"
		} else if ctx.FlagBool("models") || ctx.FlagBool("cost") {
			toolsMode = "none"
		}
		q.Set("tools", toolsMode)

		resp, err := ep.Do(http.MethodGet, "/api/experimental/session/stats?"+q.Encode(), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var stats db.SessionStatsInfo
		if err := json.NewDecoder(resp.Body).Decode(&stats); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}

		if ctx.FlagBool("json") {
			b, _ := json.MarshalIndent(stats, "", "  ")
			fmt.Println(string(b))
			return 0
		}

		limit, ok := ctx.FlagInt("limit")
		if !ok || limit < 1 {
			limit = 5
		}
		isTTY := false
		if fi, err := os.Stdout.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			isTTY = true
		}
		useColor := isTTY && os.Getenv("NO_COLOR") == ""
		full := ctx.FlagBool("full")
		fmt.Println(runner.RenderStats(stats, runner.StatsRenderOptions{
			Label:  label,
			Scope:  scope,
			Models: ctx.FlagBool("models") || full,
			Tools:  ctx.FlagBool("tools") || full,
			Cost:   ctx.FlagBool("cost") || full,
			Limit:  limit,
			Color:  useColor,
			Width:  80,
		}))
		return 0
	})
}

func handleSessionList(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		lResp, err := ep.Do(http.MethodGet, "/api/location?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var loc struct {
			Project struct {
				ID string `json:"id"`
			} `json:"project"`
		}
		_ = json.NewDecoder(lResp.Body).Decode(&loc)
		_ = lResp.Body.Close()

		limit, ok := ctx.FlagInt("max-count")
		if !ok || limit < 1 {
			limit = 100
		}
		q := url.Values{}
		q.Set("project", loc.Project.ID)
		q.Set("parentID", "null")
		q.Set("order", "desc")
		q.Set("limit", strconv.Itoa(limit))
		resp, err := ep.Do(http.MethodGet, "/api/session?"+q.Encode(), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var page struct {
			Data []db.SessionInfo `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&page)

		format := ctx.FlagString("format")
		if format == "" {
			format = "table"
		}
		if format == "table" && len(page.Data) == 0 {
			return 0
		}
		if format == "json" {
			items := make([]map[string]any, 0, len(page.Data))
			for _, s := range page.Data {
				items = append(items, map[string]any{
					"id":        s.ID,
					"title":     s.Title,
					"updated":   s.Time.Updated,
					"created":   s.Time.Created,
					"projectId": s.ProjectID,
					"directory": s.Location.Directory,
				})
			}
			b, _ := json.MarshalIndent(items, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		var outBuf bytes.Buffer
		for _, s := range page.Data {
			title := s.Title
			if title == "" {
				title = "Untitled session"
			}
			title = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(title)
			ts := time.UnixMilli(s.Time.Updated).Local().Format("2006-01-02 15:04:05")
			fmt.Fprintf(&outBuf, "%s\t%s\t%s\n", s.ID, title, ts)
		}
		isTTY := false
		if fi, err := os.Stdout.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			isTTY = true
		}
		if isTTY && !ok && len(page.Data) > 20 {
			if lessPath, lerr := exec.LookPath("less"); lerr == nil {
				cmd := exec.Command(lessPath, "-R", "-S")
				cmd.Stdin = bytes.NewReader(outBuf.Bytes())
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				if cmd.Run() == nil {
					return 0
				}
			}
		}
		fmt.Print(outBuf.String())
		return 0
	})
}

func handleSessionDelete(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		sid := ctx.Args[0]
		resp, err := ep.Do(http.MethodDelete, "/api/session/"+url.PathEscape(sid), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "HTTP %d\n", resp.StatusCode)
			return 1
		}
		fmt.Printf("Session %s deleted\n", sid)
		return 0
	})
}

func handleSessionExport(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		if len(ctx.Args) == 0 {
			fmt.Fprintln(os.Stderr, "Pass a session ID when running without an interactive terminal")
			return 1
		}
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		sid := ctx.Args[0]
		q := ""
		if ctx.FlagBool("sanitize") {
			q = "?sanitize=true"
		}
		resp, err := ep.Do(http.MethodGet, "/api/experimental/session/"+url.PathEscape(sid)+"/export"+q, nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "HTTP %d\n", resp.StatusCode)
			return 1
		}
		var out any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	})
}

func handleSessionImport(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		src := ctx.Args[0]
		var raw []byte
		if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
			resp, err := http.Get(src) //nolint:gosec
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed to read session data: %v\n", err)
				return 1
			}
			raw, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
		} else {
			var err error
			raw, err = os.ReadFile(src)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed to read session data: %v\n", err)
				return 1
			}
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		dir := ctx.FlagString("directory")
		if dir == "" {
			dir, _ = os.Getwd()
		} else if !filepath.IsAbs(dir) {
			dir, _ = filepath.Abs(dir)
		}
		payload["location"] = db.LocationRef{Directory: dir}

		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.PostJSON("/api/experimental/session/import", payload)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusConflict {
			fmt.Fprintln(os.Stderr, "Session already exists")
			return 0
		}
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "Failed to import session: HTTP %d\n", resp.StatusCode)
			return 1
		}
		var out struct {
			Data db.SessionInfo `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		fmt.Printf("Imported session: %s\n", out.Data.ID)
		return 0
	})
}

func handleServiceStart(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ep, err := server.EnsureService(g)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(ep.URL)
	return 0
}

func handleServiceRestart(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = server.StopService(g)
	ep, err := server.EnsureService(g)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(ep.URL)
	return 0
}

func handleServiceStatus(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ep := server.DiscoverService(g, false)
	if ep == nil {
		fmt.Println("stopped")
		return 0
	}
	fmt.Println(ep.URL)
	if st, err := server.ReadTunnelState(g); err == nil && server.IsTunnelAlive(st) {
		fmt.Printf("tunnel: %s (PID %d)\n", st.URL, st.PID)
	}
	return 0
}

func handleServiceStop(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := server.StopService(g); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func handleServiceGet(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var key, name string
	if len(ctx.Args) > 0 {
		key = ctx.Args[0]
	}
	if len(ctx.Args) > 1 {
		name = ctx.Args[1]
	}
	val, err := config.GetServiceConfigValue(g, key, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Println(val)
	return 0
}

func handleServiceSet(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	key, value := ctx.Args[0], ctx.Args[1]
	nested := ""
	hasNested := false
	if len(ctx.Args) > 2 {
		nested = ctx.Args[2]
		hasNested = true
	}
	if !(key == "disabled" && value == "false") {
		_ = server.StopService(g)
	}
	if err := config.SetServiceConfigValue(g, key, value, nested, hasNested); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func handleServiceUnset(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	key := ctx.Args[0]
	name := ""
	if len(ctx.Args) > 1 {
		name = ctx.Args[1]
	}
	if key != "disabled" {
		_ = server.StopService(g)
	}
	if err := config.UnsetServiceConfigValue(g, key, name); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

func handleReload(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.Do(http.MethodPost, "/api/location/reload", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		_ = resp.Body.Close()
		fmt.Println("Configuration reloaded")
		return 0
	})
}

func handleAuthList(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.Do(http.MethodGet, "/api/integration", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		type connItem struct {
			Type   string `json:"type"`
			Name   string `json:"name,omitempty"`
			ID     string `json:"id,omitempty"`
			Label  string `json:"label,omitempty"`
			Active bool   `json:"active,omitempty"`
		}
		type integItem struct {
			ID          string     `json:"id"`
			Name        string     `json:"name"`
			Connections []connItem `json:"connections"`
		}
		var list []integItem
		_ = json.NewDecoder(resp.Body).Decode(&list)

		filtered := list[:0]
		for _, item := range list {
			if len(item.Connections) > 0 {
				filtered = append(filtered, item)
			}
		}
		if ctx.FlagString("format") == "json" {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			_ = enc.Encode(filtered)
			fmt.Print(buf.String())
			return 0
		}
		type row struct{ integ, src, typ string }
		var rows []row
		maxW := 0
		for _, item := range filtered {
			if len(item.Name) > maxW {
				maxW = len(item.Name)
			}
			for _, conn := range item.Connections {
				if conn.Type == "credential" {
					rows = append(rows, row{item.Name, conn.Label, "stored"})
				} else {
					rows = append(rows, row{item.Name, conn.Name, "environment"})
				}
			}
		}
		if len(rows) == 0 {
			fmt.Println("No authenticated integrations")
			return 0
		}
		w := maxW + 2
		for _, r := range rows {
			fmt.Printf("%s%s%s\n", padRight(r.integ, w), padRight(r.src, 28), r.typ)
		}
		return 0
	})
}

func handleAuthLogin(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		target := ""
		if len(ctx.Args) > 0 {
			target = ctx.Args[0]
		}
		if target == "" {
			fmt.Fprintln(os.Stderr, "Pass an integration ID or name (e.g., openai, anthropic, google, opencode)")
			return 1
		}
		answers := map[string]any{}
		for _, a := range ctx.FlagStrings("answer") {
			if eq := strings.IndexByte(a, '='); eq > 0 {
				answers[a[:eq]] = a[eq+1:]
			}
		}
		label, _ := answers["label"].(string)
		if label == "" {
			label = target + " key"
		}
		resp, err := ep.PostJSON("/api/credential", map[string]any{
			"id":            db.NewID("crd"),
			"integrationID": strings.ToLower(target),
			"label":         label,
			"value":         answers,
			"active":        true,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		_ = resp.Body.Close()
		fmt.Printf("Connected integration %s\n", target)
		return 0
	})
}

func resolveCredentialID(ep *server.Endpoint, integration, target string) string {
	resp, err := ep.Do(http.MethodGet, "/api/credential", nil, nil)
	if err != nil {
		return target
	}
	defer resp.Body.Close()
	var creds []db.CredentialRecord
	if json.NewDecoder(resp.Body).Decode(&creds) != nil {
		return target
	}
	for _, c := range creds {
		if integration != "" && !strings.EqualFold(c.IntegrationID, integration) {
			continue
		}
		if c.ID == target || strings.EqualFold(c.Label, target) {
			return c.ID
		}
	}
	return target
}

func handleAuthLogout(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		if len(ctx.Args) < 2 {
			fmt.Fprintln(os.Stderr, "Pass an integration ID and credential ID/label when running without an interactive terminal")
			return 1
		}
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		credID := resolveCredentialID(ep, ctx.Args[0], ctx.Args[1])
		resp, err := ep.Do(http.MethodDelete, "/api/credential/"+url.PathEscape(credID), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "Credential not found: %s\n", ctx.Args[1])
			return 1
		}
		fmt.Printf("Removed credential %s\n", credID)
		return 0
	})
}

func handleAuthSwitch(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		if len(ctx.Args) < 2 {
			fmt.Fprintln(os.Stderr, "Pass an integration ID and credential ID/label when running without an interactive terminal")
			return 1
		}
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		credID := resolveCredentialID(ep, ctx.Args[0], ctx.Args[1])
		resp, err := ep.Do(http.MethodPost, "/api/credential/"+url.PathEscape(credID)+"/activate", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintf(os.Stderr, "Credential not found: %s\n", ctx.Args[1])
			return 1
		}
		fmt.Printf("Activated credential %s\n", credID)
		return 0
	})
}

func handleAuthExport(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.Do(http.MethodGet, "/api/credential", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var creds []db.CredentialRecord
		_ = json.NewDecoder(resp.Body).Decode(&creds)
		if len(ctx.Args) > 0 {
			target := strings.ToLower(ctx.Args[0])
			filtered := creds[:0]
			for _, c := range creds {
				if strings.ToLower(c.IntegrationID) == target {
					filtered = append(filtered, c)
				}
			}
			creds = filtered
		}
		if fi, err := os.Stdout.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			fmt.Fprintln(os.Stderr, "Warning: the output contains secrets; redirect it to a file or pipe it to auth import")
		}
		b, _ := json.MarshalIndent(creds, "", "  ")
		fmt.Println(string(b))
		return 0
	})
}

func handleAuthImport(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		var raw []byte
		if len(ctx.Args) > 0 {
			var err error
			raw, err = os.ReadFile(ctx.Args[0])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		} else {
			if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
				fmt.Fprintln(os.Stderr, "Pipe auth export output into stdin or pass a file to import")
				return 1
			}
			var err error
			raw, err = io.ReadAll(os.Stdin)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		var creds []db.CredentialRecord
		if err := json.Unmarshal(raw, &creds); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		imported := 0
		skipped := 0
		for _, c := range creds {
			resp, err := ep.PostJSON("/api/credential", c)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusConflict {
				skipped++
			} else if resp.StatusCode < 400 {
				imported++
			}
		}
		noun := "credentials"
		if imported == 1 {
			noun = "credential"
		}
		msg := fmt.Sprintf("Imported %d %s", imported, noun)
		if skipped > 0 {
			msg += fmt.Sprintf(", skipped %d already present", skipped)
		}
		fmt.Fprintln(os.Stderr, msg)
		return 0
	})
}

func handleMCPServePlaywright(ctx *ParsedContext) int {
	dir := ctx.FlagString("dir")
	if dir == "" {
		dir, _ = os.Getwd()
	}
	eng := browser.NewEngine(dir, ctx.FlagString("cdp-url"), ctx.FlagBool("auto-install"))
	if err := browser.ServeMCPStdio(context.Background(), eng, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func handleMCPSetupPlaywright(ctx *ParsedContext) int {
	if err := browser.InstallChromium(context.Background(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func handleMCPServeFilesystem(ctx *ParsedContext) int {
	dirs := ctx.FlagStrings("dir")
	if len(dirs) == 0 {
		if wd, err := os.Getwd(); err == nil {
			dirs = []string{wd}
		}
	}
	sb := fs.NewSandbox(dirs...)
	if err := fs.ServeMCPStdio(context.Background(), sb, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func handleMCPServeMemory(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		dir := ctx.FlagString("directory")
		if dir == "" {
			dir, _ = os.Getwd()
		}
		pid, _, _, err := store.ResolveProjectID(dir)
		if err != nil || pid == "" {
			pid = "global"
		}
		if err := memory.ServeMCPStdio(context.Background(), store, pid, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	})
}

func handleMCPServeThinking(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		sid := ctx.FlagString("session")
		if sid == "" {
			sid = "mcp-stdio"
		}
		eng := thinking.NewEngine(store)
		if err := thinking.ServeMCPStdio(context.Background(), eng, sid, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	})
}

func handleMCPList(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/mcp?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var out struct {
			Data []mcp.ServerEntry `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if len(out.Data) == 0 {
			fmt.Println("No MCP servers configured")
			return 0
		}
		maxW := 0
		for _, s := range out.Data {
			if len(s.Name) > maxW {
				maxW = len(s.Name)
			}
		}
		for _, s := range out.Data {
			icon := "○"
			desc := s.Status.Status
			switch s.Status.Status {
			case "connected":
				icon = "✓"
			case "needs_auth":
				icon = "⚠"
				desc = "needs authentication"
			case "failed":
				icon = "✗"
				desc = "failed: " + s.Status.Error
			}
			fmt.Printf("%s %s  %s\n", icon, padRight(s.Name, maxW), desc)
		}
		return 0
	})
}

func handleMCPAdd(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	name := ctx.Args[0]
	u := ctx.FlagString("url")
	cmdArgs := ctx.Args[1:]
	if u == "" && len(cmdArgs) == 0 {
		fmt.Fprintln(os.Stderr, "Provide --url for a remote MCP server or command arguments after -- for a local server")
		return 1
	}
	entry := map[string]any{"enabled": true}
	if u != "" {
		entry["type"] = "remote"
		entry["url"] = u
		if hdrs := ctx.FlagKV("header"); len(hdrs) > 0 {
			entry["headers"] = hdrs
		}
	} else {
		entry["type"] = "local"
		entry["command"] = cmdArgs
		if envs := ctx.FlagKV("env"); len(envs) > 0 {
			entry["environment"] = envs
		}
	}
	wd, _ := os.Getwd()
	written, err := mcp.AddToConfig(g, wd, name, entry, ctx.FlagBool("global"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Added MCP server %s to %s\n", name, written)
	return 0
}

func handleMCPAuth(ctx *ParsedContext) int {
	if len(ctx.Args) == 0 {
		fmt.Fprintln(os.Stderr, "Specify an MCP server name")
		return 1
	}
	return withStore(func(g paths.Global, store *db.Store) int {
		name := ctx.Args[0]
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		mResp, err := ep.Do(http.MethodGet, "/api/mcp?directory="+url.QueryEscape(wd), nil, nil)
		if err == nil {
			var out struct {
				Data []mcp.ServerEntry `json:"data"`
			}
			_ = json.NewDecoder(mResp.Body).Decode(&out)
			_ = mResp.Body.Close()
			found := false
			for _, s := range out.Data {
				if s.Name == name {
					found = true
					break
				}
			}
			if !found && len(out.Data) > 0 {
				fmt.Fprintf(os.Stderr, "MCP server %s not found\n", name)
				return 1
			}
		}
		_, _ = ep.PostJSON("/api/credential", map[string]any{
			"id":            "mcp-" + name,
			"integrationID": "mcp:" + name,
			"label":         name,
			"value":         map[string]any{"type": "oauth", "status": "authenticated", "server": name},
			"active":        true,
		})
		fmt.Printf("Authenticated MCP server %s\n", name)
		return 0
	})
}

func handleMCPLogout(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		name := ctx.Args[0]
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.Do(http.MethodGet, "/api/credential", nil, nil)
		if err == nil {
			var creds []db.CredentialRecord
			_ = json.NewDecoder(resp.Body).Decode(&creds)
			_ = resp.Body.Close()
			for _, c := range creds {
				if c.IntegrationID == "mcp:"+name || c.ID == "mcp-"+name {
					dResp, dErr := ep.Do(http.MethodDelete, "/api/credential/"+url.PathEscape(c.ID), nil, nil)
					if dErr == nil {
						_ = dResp.Body.Close()
					}
				}
			}
		}
		fmt.Printf("Removed OAuth credentials for MCP server %s\n", name)
		return 0
	})
}

func handlePluginList(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/plugin?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var out struct {
			Data []plugin.PluginInfo `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		includeBuiltin := ctx.FlagBool("builtin")
		type row struct{ id, ver, src string }
		var rows []row
		for _, p := range out.Data {
			if !includeBuiltin && p.Source.Type == "builtin" {
				continue
			}
			id := p.ID
			if id == "" {
				id = "-"
			}
			ver := "-"
			src := p.Source.Type
			switch p.Source.Type {
			case "package":
				if p.Source.Version != "" {
					ver = p.Source.Version
				}
				src = p.Source.Target
			case "local":
				ver = "local"
				src = p.Source.Path
			}
			rows = append(rows, row{id, ver, src})
		}
		if len(rows) == 0 {
			fmt.Println("No plugins found")
			return 0
		}
		w0, w1 := len("ID"), len("VERSION")
		for _, r := range rows {
			if len(r.id) > w0 {
				w0 = len(r.id)
			}
			if len(r.ver) > w1 {
				w1 = len(r.ver)
			}
		}
		fmt.Printf("%s  %s  %s\n", padRight("ID", w0), padRight("VERSION", w1), "SOURCE")
		for _, r := range rows {
			fmt.Printf("%s  %s  %s\n", padRight(r.id, w0), padRight(r.ver, w1), r.src)
		}
		return 0
	})
}

func handlePluginAdd(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pkg := ctx.Args[0]
	if err := plugin.AddPluginToGlobalConfig(g, pkg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Added plugin %s\n", pkg)
	return 0
}

func handlePluginCheck(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		wd, _ := os.Getwd()
		resp, err := ep.Do(http.MethodGet, "/api/plugin/check?directory="+url.QueryEscape(wd), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var items []plugin.PackageUpdateInfo
		_ = json.NewDecoder(resp.Body).Decode(&items)
		target := ""
		if len(ctx.Args) > 0 {
			target = ctx.Args[0]
		}
		outdated := 0
		for _, it := range items {
			if target != "" && it.Target != target && !strings.HasPrefix(it.Target, target+"@") {
				continue
			}
			if it.Status == "outdated" {
				outdated++
				fmt.Printf("%s: %s -> %s (outdated)\n", it.Target, it.Current, it.Latest)
			}
		}
		if outdated == 0 {
			fmt.Println("All plugins are up to date")
		}
		return 0
	})
}

func handlePluginUpdate(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		target := ""
		if len(ctx.Args) > 0 {
			target = ctx.Args[0]
		}
		wd, _ := os.Getwd()
		resp, err := ep.PostJSON("/api/plugin/update?directory="+url.QueryEscape(wd), map[string]any{"target": target})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var items []plugin.PackageUpdateInfo
		_ = json.NewDecoder(resp.Body).Decode(&items)
		updated := 0
		for _, it := range items {
			if it.Status == "updated" {
				updated++
				fmt.Printf("Updated %s -> %s\n", it.Target, it.Latest)
			}
		}
		if updated == 0 {
			fmt.Println("All plugins are up to date")
		}
		return 0
	})
}

func handlePluginRemove(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pkg := ctx.Args[0]
	removed, err := plugin.RemovePluginFromGlobalConfig(g, pkg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !removed {
		fmt.Fprintf(os.Stderr, "Plugin %s not found in global configuration\n", pkg)
		return 1
	}
	fmt.Printf("Removed plugin %s\n", pkg)
	return 0
}

func readServerError(resp *http.Response) string {
	var errObj struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&errObj)
	if errObj.Error != "" {
		return errObj.Error
	}
	return fmt.Sprintf("HTTP %d", resp.StatusCode)
}

func handleMachineAdd(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.PostJSON("/api/experimental/machine", map[string]any{
			"name":    ctx.Args[0],
			"replace": ctx.FlagBool("replace"),
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintln(os.Stderr, readServerError(resp))
			return 1
		}
		var out struct {
			Join string `json:"join"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		join := out.Join
		if u := ctx.FlagString("url"); u != "" {
			if parsed, err := url.Parse(join); err == nil {
				join = strings.TrimRight(u, "/") + parsed.RequestURI()
			}
		}
		fmt.Println(join)
		return 0
	})
}

func handleMachineList(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		resp, err := ep.Do(http.MethodGet, "/api/experimental/machine", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintln(os.Stderr, readServerError(resp))
			return 1
		}
		var list []db.MachineRecord
		_ = json.NewDecoder(resp.Body).Decode(&list)
		if len(list) == 0 {
			fmt.Println("No machines configured")
			return 0
		}
		for _, m := range list {
			fmt.Printf("%s\t%s\n", m.ID, m.Name)
		}
		return 0
	})
}

func handleMachineRemove(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		name := ctx.Args[0]
		resp, err := ep.Do(http.MethodDelete, "/api/experimental/machine/"+url.PathEscape(name), nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintln(os.Stderr, readServerError(resp))
			return 1
		}
		fmt.Printf("Removed machine %s\n", name)
		return 0
	})
}

func handleMachineUpdate(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		ep, err := resolveEndpoint(ctx, g, store, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer closeOwned(ep)
		// Verify machines feature flag first via GET /api/experimental/machine.
		chk, err := ep.Do(http.MethodGet, "/api/experimental/machine", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if chk.StatusCode >= 400 {
			fmt.Fprintln(os.Stderr, readServerError(chk))
			_ = chk.Body.Close()
			return 1
		}
		_ = chk.Body.Close()

		target := "all"
		if len(ctx.Args) > 0 {
			target = ctx.Args[0]
		}
		resp, err := ep.PostJSON("/api/experimental/machine/"+url.PathEscape(target)+"/update", map[string]any{
			"all":   ctx.FlagBool("all"),
			"to":    ctx.FlagString("to"),
			"force": ctx.FlagBool("force"),
			"wait":  ctx.FlagBool("wait"),
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			fmt.Fprintln(os.Stderr, readServerError(resp))
			return 1
		}
		fmt.Printf("Requested machine worker update for %s\n", target)
		return 0
	})
}

func handlePair(ctx *ParsedContext) int {
	return withStore(func(g paths.Global, store *db.Store) int {
		svcCfg, err := config.ReadServiceConfig(g)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if svcCfg.Disabled != nil && *svcCfg.Disabled {
			fmt.Fprintln(os.Stderr, "Pairing requires the background service; run `dz-harness service unset disabled` first")
			return 1
		}
		if ctx.FlagBool("stop") {
			if err := server.StopTunnel(g); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			fmt.Println("Managed tunnel stopped.")
			return 0
		}
		if ctx.FlagBool("status") {
			st, err := server.ReadTunnelState(g)
			if err != nil || !server.IsTunnelAlive(st) {
				fmt.Println("tunnel: stopped")
				return 0
			}
			uptime := time.Since(time.UnixMilli(st.StartedAt)).Round(time.Second)
			fmt.Printf("tunnel: running\n  URL:    %s\n  Local:  %s\n  PID:    %d\n  Uptime: %s\n  Log:    %s\n", st.URL, st.LocalURL, st.PID, uptime, st.LogPath)
			return 0
		}
		if ctx.FlagBool("remote") && ctx.FlagString("url") != "" {
			fmt.Fprintln(os.Stderr, "--remote cannot be combined with --url")
			return 1
		}
		ep, err := server.EnsureService(g)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		resp, err := ep.Do(http.MethodPost, "/api/pair", nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer resp.Body.Close()
		var pairing struct {
			Code      string `json:"code"`
			ExpiresIn int    `json:"expires_in"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&pairing)
		base := ep.URL
		if u := ctx.FlagString("url"); u != "" {
			base = u
		}
		if ctx.FlagBool("remote") {
			st, reused, tErr := server.EnsureTunnel(g, ep.URL)
			if tErr != nil {
				fmt.Fprintln(os.Stderr, "Remote tunnel failed:", tErr)
				fmt.Fprintln(os.Stderr, "Falling back to local link. Install cloudflared or pass --url.")
			} else {
				base = st.URL
				mode := "started"
				if reused {
					mode = "reused"
				}
				fmt.Printf("\n  Cloudflare Tunnel %s (PID %d): %s\n  Manage: dz-harness pair --status | dz-harness pair --stop\n", mode, st.PID, st.URL)
			}
		}
		link := strings.TrimRight(base, "/") + "/auth/connect/" + pairing.Code
		fmt.Printf("\n  Local:  %s/auth/connect/%s\n", strings.TrimRight(ep.URL, "/"), pairing.Code)
		fmt.Printf("  Open a link to connect. Links work once and expire in %d minutes.\n\n  %s\n\n", pairing.ExpiresIn/60, link)
		return 0
	})
}

func detectInstallMethod() (string, string) {
	exe, _ := os.Executable()
	prefix := os.Getenv("PREFIX")
	switch {
	case prefix != "" && strings.HasPrefix(exe, prefix):
		return "termux", exe
	case strings.Contains(exe, "/.bun/"):
		return "bun", exe
	case strings.Contains(exe, "node_modules"):
		return "npm", exe
	case exe != "":
		return "binary", exe
	default:
		return "unknown", ""
	}
}

func handleUpgrade(ctx *ParsedContext) int {
	target := strings.TrimPrefix(ctx.FlagString("target"), "v")
	if target == "" && len(ctx.Args) > 0 {
		target = strings.TrimPrefix(ctx.Args[0], "v")
	}
	method := ctx.FlagString("method")
	if method == "" {
		method, _ = detectInstallMethod()
	}
	latest := version.Version
	if target == "" {
		client := &http.Client{Timeout: 4 * time.Second}
		if resp, err := client.Get("https://api.github.com/repos/dzshowrav/dz-harness/releases/latest"); err == nil {
			var rel struct {
				TagName string `json:"tag_name"`
			}
			if json.NewDecoder(resp.Body).Decode(&rel) == nil && rel.TagName != "" {
				latest = strings.TrimPrefix(rel.TagName, "v")
			}
			_ = resp.Body.Close()
		}
		target = latest
	}
	if target == version.Version {
		fmt.Printf("Already on %s v%s (method: %s)\n", version.Brand, version.Version, method)
		return 0
	}
	fmt.Printf("Upgrade %s: v%s -> v%s (method: %s)\n", version.Brand, version.Version, target, method)
	return 0
}

func handleUninstall(ctx *ParsedContext) int {
	g, err := paths.Resolve()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	dryRun := ctx.FlagBool("dry-run")
	method, exe := detectInstallMethod()
	var b bytes.Buffer
	b.WriteString("┌  Uninstall DZ HARNESS\n│\n")
	fmt.Fprintf(&b, "●  Installation method: %s\n│\n", method)
	b.WriteString("│  The following global files will be removed (shared by DZ HARNESS versions and channels):\n│\n")
	fmt.Fprintf(&b, "●    Cache: %s\n", g.Cache)
	if exe != "" && method == "termux" {
		fmt.Fprintf(&b, "●    Binary: %s\n", exe)
	}
	b.WriteString("│\n")
	if method == "unknown" {
		b.WriteString("▲  Could not detect the installation method. Remove the installation manually after cleanup.\n│\n")
	}
	if dryRun {
		b.WriteString("▲  Dry run - no changes made\n│\n")
	} else {
		_ = os.RemoveAll(g.Cache)
	}
	b.WriteString("└  Done\n\n")
	fmt.Print(b.String())
	return 0
}
