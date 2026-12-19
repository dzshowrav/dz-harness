package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// RegistrationInfo matches OpenCode's state/service.json file.
type RegistrationInfo struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	URL      string `json:"url"`
	PID      int    `json:"pid"`
	Password string `json:"password"`
}

// Endpoint describes a resolved server connection.
type Endpoint struct {
	URL        string
	Password   string
	Standalone bool
	OwnedSrv   *Server
}

// Headers returns HTTP Authorization headers for this endpoint.
func (e Endpoint) Headers() http.Header {
	h := http.Header{}
	if e.Password != "" {
		cred := base64.StdEncoding.EncodeToString([]byte("opencode:" + e.Password))
		h.Set("Authorization", "Basic "+cred)
	}
	return h
}

// Do executes an HTTP request against this endpoint.
func (e Endpoint) Do(method, reqPath string, body io.Reader, extraHeaders http.Header) (*http.Response, error) {
	u := strings.TrimRight(e.URL, "/") + reqPath
	req, err := http.NewRequest(method, u, body)
	if err != nil {
		return nil, err
	}
	for k, vals := range e.Headers() {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	for k, vals := range extraHeaders {
		for _, v := range vals {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	return client.Do(req)
}

// ReadRegistration reads and validates a service registration file.
func ReadRegistration(file string) (*RegistrationInfo, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var info RegistrationInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// DiscoverService checks whether a healthy registered background service is running.
func DiscoverService(g paths.Global, checkVersion bool) *Endpoint {
	regFile := config.RegistrationPath(g)
	reg, err := ReadRegistration(regFile)
	if err != nil || reg == nil || reg.URL == "" {
		return nil
	}
	if checkVersion && reg.Version != version.Version {
		return nil
	}
	ep := Endpoint{URL: reg.URL, Password: reg.Password}
	resp, err := ep.Do(http.MethodGet, "/api/info", nil, nil)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	return &ep
}

// StopService terminates a registered background service and removes its registration file.
func StopService(g paths.Global) error {
	regFile := config.RegistrationPath(g)
	reg, err := ReadRegistration(regFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if reg.PID > 0 {
		if proc, err := os.FindProcess(reg.PID); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
			for i := 0; i < 20; i++ {
				if err := proc.Signal(syscall.Signal(0)); err != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
	}
	_ = os.Remove(regFile)
	_ = StopTunnel(g)
	return nil
}

// EnsureService discovers or spawns a detached `serve --service` daemon and waits until healthy.
func EnsureService(g paths.Global) (*Endpoint, error) {
	if ep := DiscoverService(g, false); ep != nil {
		return ep, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	svcCfg, _ := config.ReadServiceConfig(g)
	cmd := exec.Command(exe, "serve", "--service")
	cmd.Env = os.Environ()
	for k, v := range config.ProcessEnv(svcCfg.Env) {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("Failed to start server: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ep := DiscoverService(g, false); ep != nil {
			return ep, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, errors.New("Timed out waiting for background server to start")
}

// ResolveConnection resolves the target server (--server, --standalone, or background service).
func ResolveConnection(g paths.Global, store *db.Store, serverFlag string, standalone bool, autostart bool) (*Endpoint, error) {
	if serverFlag != "" && standalone {
		return nil, errors.New("--server and --standalone cannot be combined")
	}
	if serverFlag != "" {
		pw := EnvPassword()
		ep := Endpoint{URL: serverFlag, Password: pw}
		resp, err := ep.Do(http.MethodGet, "/api/info", nil, nil)
		if err != nil {
			return nil, fmt.Errorf("Could not reach server at %s: %w", serverFlag, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			if pw == "" {
				return nil, fmt.Errorf("Server at %s requires a password; set OPENCODE_PASSWORD", serverFlag)
			}
			return nil, fmt.Errorf("Server at %s rejected the password", serverFlag)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("Server at %s did not provide a compatible V2 health response: HTTP %d", serverFlag, resp.StatusCode)
		}
		var info struct {
			Version string `json:"version"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&info)
		if info.Version != "" && info.Version != version.Version {
			fmt.Fprintf(os.Stderr, "Warning: Server at %s has version %s; this client is %s. Continuing anyway.\n", serverFlag, info.Version, version.Version)
		}
		return &ep, nil
	}

	svcCfg, _ := config.ReadServiceConfig(g)
	if standalone || (svcCfg.Disabled != nil && *svcCfg.Disabled) {
		srv, err := Start(Options{
			Mode:     "standalone",
			Hostname: "127.0.0.1",
			Port:     0,
			Password: EnvPassword(),
			Global:   g,
			Store:    store,
		})
		if err != nil {
			return nil, err
		}
		return &Endpoint{URL: srv.URL, Password: srv.Auth.Password, Standalone: true, OwnedSrv: srv}, nil
	}

	if !autostart {
		if ep := DiscoverService(g, false); ep != nil {
			return ep, nil
		}
		srv, err := Start(Options{
			Mode:     "standalone",
			Hostname: "127.0.0.1",
			Port:     0,
			Password: EnvPassword(),
			Global:   g,
			Store:    store,
		})
		if err != nil {
			return nil, err
		}
		return &Endpoint{URL: srv.URL, Password: srv.Auth.Password, Standalone: true, OwnedSrv: srv}, nil
	}

	return EnsureService(g)
}

// EnvPassword reads OPENCODE_PASSWORD or legacy OPENCODE_SERVER_PASSWORD.
func EnvPassword() string {
	if p := os.Getenv("OPENCODE_PASSWORD"); p != "" {
		return p
	}
	return os.Getenv("OPENCODE_SERVER_PASSWORD")
}

// ParseServerURL validates strict http(s) URL without credentials, query, or fragment.
func ParseServerURL(val string) (string, error) {
	u, err := url.Parse(val)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
		return "", errors.New("Expected an HTTP(S) server URL without credentials, query parameters, or a fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// InferServerURL normalizes a --server value, defaulting loopback to http:// and remote hosts to https://.
func InferServerURL(val string) (string, error) {
	if strings.Contains(val, "://") {
		u, err := url.Parse(val)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", errors.New("Expected an http(s) server URL or a host such as example.com")
		}
		return val, nil
	}
	u, err := url.Parse("http://" + val)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("Expected an http(s) server URL or a host such as example.com")
	}
	scheme := "https"
	if IsLoopback(u.Hostname()) {
		scheme = "http"
	}
	return scheme + "://" + val, nil
}

// IsLoopback reports whether hostname is a loopback address.
func IsLoopback(host string) bool {
	norm := strings.TrimSuffix(host, ".")
	if norm == "localhost" || strings.HasSuffix(norm, ".localhost") || norm == "::1" || norm == "[::1]" {
		return true
	}
	ip := net.ParseIP(strings.Trim(norm, "[]"))
	return ip != nil && ip.IsLoopback()
}

// PostJSON helper for CLI -> Server calls.
func (e Endpoint) PostJSON(reqPath string, payload any) (*http.Response, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	h := http.Header{"Content-Type": []string{"application/json"}}
	return e.Do(http.MethodPost, reqPath, bytes.NewReader(b), h)
}
