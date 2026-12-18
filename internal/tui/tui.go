package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/runner"
	"github.com/dzshowrav/dz-harness/internal/server"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// Options configures the interactive TUI or `mini` interface.
type Options struct {
	Endpoint server.Endpoint
	Mini     bool
	Continue bool
	Session  string
	Fork     bool
	Model    string
	Agent    string
	Prompt   string
	Auto     bool
	Demo     bool
}

// Run launches the interactive terminal session loop (supports full TUI and `mini` mode).
func Run(ctx context.Context, opts Options) error {
	if opts.Demo {
		fmt.Printf("\x1b[1;36m%s\x1b[0m · opencode v%s (mini demo)\n", version.Brand, version.Version)
		fmt.Println("Demo session active. Type /exit to quit.")
		return nil
	}

	// If non-interactive prompt passed directly without TTY, run once via runner.
	if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) == 0 && opts.Prompt != "" {
		return runner.RunNonInteractive(ctx, runner.RunInput{
			Endpoint: opts.Endpoint,
			Message:  []string{opts.Prompt},
			Continue: opts.Continue,
			Session:  opts.Session,
			Fork:     opts.Fork,
			Model:    opts.Model,
			Agent:    opts.Agent,
			Format:   "default",
			Auto:     opts.Auto,
		})
	}

	dir, _ := os.Getwd()
	sid := opts.Session
	if sid == "" && opts.Continue {
		resp, err := opts.Endpoint.Do(http.MethodGet, "/api/session?parentID=null&limit=1&directory="+url.QueryEscape(dir), nil, nil)
		if err == nil {
			var page struct {
				Data []db.SessionInfo `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&page)
			_ = resp.Body.Close()
			if len(page.Data) > 0 {
				sid = page.Data[0].ID
			}
		}
	}
	if sid == "" {
		resp, err := opts.Endpoint.PostJSON("/api/session", map[string]any{
			"agent":    opts.Agent,
			"location": db.LocationRef{Directory: dir},
		})
		if err != nil {
			return err
		}
		var ses db.SessionInfo
		_ = json.NewDecoder(resp.Body).Decode(&ses)
		_ = resp.Body.Close()
		sid = ses.ID
	}

	modeLabel := "TUI"
	if opts.Mini {
		modeLabel = "mini"
	}
	fmt.Printf("\x1b[1;36m%s\x1b[0m · opencode v%s (%s) · session %s\n", version.Brand, version.Version, modeLabel, sid)
	fmt.Printf("Connected to %s | dir: %s\n", opts.Endpoint.URL, dir)
	fmt.Println("Commands: /help, /models, /agents, /sessions, /new, /exit")

	if opts.Prompt != "" {
		if err := runner.RunNonInteractive(ctx, runner.RunInput{
			Endpoint: opts.Endpoint,
			Message:  []string{opts.Prompt},
			Session:  sid,
			Model:    opts.Model,
			Agent:    opts.Agent,
			Format:   "default",
			Auto:     opts.Auto,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
	}

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		switch {
		case line == "/exit" || line == "/quit":
			return nil
		case line == "/help":
			fmt.Println("/help      Show commands\n/models    List models\n/agents    List agents\n/sessions  List recent sessions\n/new       Start new session\n/exit      Quit")
		case line == "/models":
			resp, err := opts.Endpoint.Do(http.MethodGet, "/api/model?directory="+url.QueryEscape(dir), nil, nil)
			if err == nil {
				var out struct {
					Data []struct {
						ProviderID string `json:"providerID"`
						ID         string `json:"id"`
					} `json:"data"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&out)
				_ = resp.Body.Close()
				for _, m := range out.Data {
					fmt.Printf("%s/%s\n", m.ProviderID, m.ID)
				}
			}
		case line == "/agents":
			resp, err := opts.Endpoint.Do(http.MethodGet, "/api/agent?directory="+url.QueryEscape(dir), nil, nil)
			if err == nil {
				var out struct {
					Data []struct {
						ID   string `json:"id"`
						Mode string `json:"mode"`
					} `json:"data"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&out)
				_ = resp.Body.Close()
				for _, a := range out.Data {
					fmt.Printf("%-14s (%s)\n", a.ID, a.Mode)
				}
			}
		case line == "/sessions":
			resp, err := opts.Endpoint.Do(http.MethodGet, "/api/session?parentID=null&limit=20", nil, nil)
			if err == nil {
				var out struct {
					Data []db.SessionInfo `json:"data"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&out)
				_ = resp.Body.Close()
				for _, s := range out.Data {
					fmt.Printf("%s  %s\n", s.ID, s.Title)
				}
			}
		case line == "/new":
			resp, err := opts.Endpoint.PostJSON("/api/session", map[string]any{"location": db.LocationRef{Directory: dir}})
			if err == nil {
				var ses db.SessionInfo
				_ = json.NewDecoder(resp.Body).Decode(&ses)
				_ = resp.Body.Close()
				sid = ses.ID
				fmt.Printf("Switched to new session %s\n", sid)
			}
		default:
			if err := runner.RunNonInteractive(ctx, runner.RunInput{
				Endpoint: opts.Endpoint,
				Message:  []string{line},
				Session:  sid,
				Model:    opts.Model,
				Agent:    opts.Agent,
				Format:   "default",
				Auto:     opts.Auto,
			}); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			}
		}
	}
	return scanner.Err()
}
