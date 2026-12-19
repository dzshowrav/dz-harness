package test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "dz-harness")
	cmd := exec.Command("go", "build", "-o", bin, "../cmd/dz-harness")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build dz-harness: %v\n%s", err, out)
	}
	return bin
}

func isolatedEnv(tmp string) []string {
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"DZ_HARNESS_TEST_HOME="+tmp,
		"XDG_DATA_HOME="+filepath.Join(tmp, "data"),
		"XDG_CACHE_HOME="+filepath.Join(tmp, "cache"),
		"XDG_CONFIG_HOME="+filepath.Join(tmp, "config"),
		"XDG_STATE_HOME="+filepath.Join(tmp, "state"),
		"DZ_HARNESS_CONFIG_DIR="+filepath.Join(tmp, "config", "dz-harness"),
		"OPENCODE_PASSWORD=testpass123",
		"OPENCODE_DISABLE_MODELS_FETCH=1",
		"OPENCODE_DISABLE_AUTOUPDATE=1",
	)
	return env
}

func runCLI(bin string, env []string, args ...string) (string, string, int) {
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func TestHelpAndVersionParity(t *testing.T) {
	dzBin := buildBinary(t)
	origBin, err := exec.LookPath("opencode")
	hasOrig := err == nil && os.Getenv("OPENCODE_DIFF_PARITY") == "1"

	cases := [][]string{
		{"--version"},
		{"-v"},
		{"--help"},
		{"-h"},
		{"upgrade", "--help"},
		{"update", "--help"},
		{"uninstall", "--help"},
		{"acp", "--help"},
		{"api", "--help"},
		{"debug", "--help"},
		{"debug", "agents", "--help"},
		{"debug", "config", "--help"},
		{"debug", "heap-dump", "--help"},
		{"debug", "paths", "--help"},
		{"auth", "--help"},
		{"auth", "list", "--help"},
		{"auth", "login", "--help"},
		{"auth", "logout", "--help"},
		{"auth", "export", "--help"},
		{"auth", "import", "--help"},
		{"auth", "switch", "--help"},
		{"login", "--help"},
		{"mcp", "--help"},
		{"mcp", "list", "--help"},
		{"mcp", "add", "--help"},
		{"mcp", "auth", "--help"},
		{"mcp", "logout", "--help"},
		{"plugin", "--help"},
		{"plugin", "list", "--help"},
		{"plugin", "add", "--help"},
		{"plugin", "check", "--help"},
		{"plugin", "update", "--help"},
		{"plugin", "remove", "--help"},
		{"models", "--help"},
		{"stats", "--help"},
		{"mini", "--help"},
		{"run", "--help"},
		{"session", "--help"},
		{"session", "list", "--help"},
		{"session", "delete", "--help"},
		{"session", "export", "--help"},
		{"session", "import", "--help"},
		{"service", "--help"},
		{"service", "start", "--help"},
		{"service", "restart", "--help"},
		{"service", "status", "--help"},
		{"service", "stop", "--help"},
		{"service", "get", "--help"},
		{"service", "set", "--help"},
		{"service", "unset", "--help"},
		{"reload", "--help"},
		{"machine", "--help"},
		{"machine", "add", "--help"},
		{"machine", "list", "--help"},
		{"machine", "remove", "--help"},
		{"machine", "update", "--help"},
		{"pair", "--help"},
		{"serve", "--help"},
	}

	tmp := t.TempDir()
	env := isolatedEnv(tmp)

	for _, args := range cases {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			dzOut, dzErr, dzCode := runCLI(dzBin, env, args...)
			if dzCode != 0 {
				t.Fatalf("dz-harness %v exited %d, stderr: %s", args, dzCode, dzErr)
			}
			if !hasOrig {
				if dzOut == "" {
					t.Fatalf("empty output for %v", args)
				}
				return
			}
			// dz-harness extends `pair` (Cloudflare Tunnel) and `mcp` (built-in agentmemory serve-memory).
			if name == "pair --help" {
				for _, want := range []string{"--remote", "--status", "--stop", "Cloudflare Tunnel"} {
					if !strings.Contains(dzOut, want) {
						t.Fatalf("expected %q in pair --help; got:\n%s", want, dzOut)
					}
				}
				return
			}
			if name == "mcp --help" {
				for _, want := range []string{"list", "add", "auth", "logout", "serve-memory", "serve-thinking", "serve-filesystem", "serve-playwright", "setup-playwright"} {
					if !strings.Contains(dzOut, want) {
						t.Fatalf("expected %q in mcp --help; got:\n%s", want, dzOut)
					}
				}
				return
			}
			origOut, origErr, origCode := runCLI(origBin, env, args...)
			if dzCode != origCode {
				t.Fatalf("exit mismatch for %v: dz=%d orig=%d", args, dzCode, origCode)
			}
			if dzOut != origOut {
				t.Fatalf("stdout mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", args, dzOut, origOut)
			}
			if dzErr != origErr {
				t.Fatalf("stderr mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", args, dzErr, origErr)
			}
		})
	}
}

func TestEdgeCasesAndCompletionsParity(t *testing.T) {
	dzBin := buildBinary(t)
	origBin, err := exec.LookPath("opencode")
	hasOrig := err == nil && os.Getenv("OPENCODE_DIFF_PARITY") == "1"

	tmpDZ := t.TempDir()
	tmpOrig := t.TempDir()
	envDZ := isolatedEnv(tmpDZ)
	envOrig := isolatedEnv(tmpOrig)

	exactCases := [][]string{
		{"--unknown-flag"},
		{"unknowncmd"},
		{"debug", "paths", "invalid"},
		{"service", "status"},
		{"service", "get"},
		{"service", "get", "port"},
		{"service", "get", "disabled"},
		{"service", "set", "port", "4096"},
		{"service", "get", "port"},
		{"service", "unset", "port"},
		{"stats", "--days", "1", "--all"},
		{"api"},
		{"debug", "heap-dump"},
		{"--completions", "bash"},
		{"--completions", "zsh"},
		{"--completions", "fish"},
		{"--completions", "powershell"},
		{"--completions", "sh"},
		{"--completions", "pwsh"},
	}

	for _, args := range exactCases {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			dzOut, dzErr, dzCode := runCLI(dzBin, envDZ, args...)
			if !hasOrig {
				return
			}
			origOut, origErr, origCode := runCLI(origBin, envOrig, args...)
			if dzCode != origCode {
				t.Fatalf("exit mismatch for %v: dz=%d orig=%d", args, dzCode, origCode)
			}
			if dzOut != origOut {
				t.Fatalf("stdout mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", args, dzOut, origOut)
			}
			if dzErr != origErr {
				t.Fatalf("stderr mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", args, dzErr, origErr)
			}
		})
	}

	// Verify `debug paths` output keys & `uninstall --dry-run --force` structure.
	out, _, code := runCLI(dzBin, envDZ, "debug", "paths")
	if code != 0 || !strings.Contains(out, "home       ") || !strings.Contains(out, "db         ") {
		t.Fatalf("unexpected debug paths output (code %d): %s", code, out)
	}
	uOut, _, uCode := runCLI(dzBin, envDZ, "uninstall", "--dry-run", "--force")
	if uCode != 0 || !strings.Contains(uOut, "Dry run - no changes made") {
		t.Fatalf("unexpected uninstall output (code %d): %s", uCode, uOut)
	}
}

func TestServerAndRoundtripIntegration(t *testing.T) {
	dzBin := buildBinary(t)
	tmp := t.TempDir()
	env := isolatedEnv(tmp)

	srvCmd := exec.Command(dzBin, "serve", "--port", "0", "--hostname", "127.0.0.1")
	srvCmd.Env = env
	stdout, err := srvCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := srvCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = srvCmd.Process.Kill()
		_ = srvCmd.Wait()
	}()

	buf := make([]byte, 4096)
	srvURL := ""
	deadline := time.Now().Add(10 * time.Second)
	var acc string
	for time.Now().Before(deadline) {
		n, _ := stdout.Read(buf)
		if n > 0 {
			acc += string(buf[:n])
			for _, line := range strings.Split(acc, "\n") {
				if strings.HasPrefix(line, "server listening on ") {
					srvURL = strings.TrimSpace(strings.TrimPrefix(line, "server listening on "))
					break
				}
			}
		}
		if srvURL != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if srvURL == "" {
		t.Fatalf("server failed to print listening URL, got: %q", acc)
	}

	// 1. Test `api server.info`
	out, errOut, code := runCLI(dzBin, env, "api", "--server", srvURL, "server.info")
	if code != 0 {
		t.Fatalf("api server.info failed: %d %s", code, errOut)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil || info["version"] != "2.6.4" {
		t.Fatalf("unexpected server.info JSON: %s", out)
	}

	// 2. Test `models`, `debug agents`, `debug config`, `plugin list --builtin`, `mcp list`, `auth list`, `stats --json`
	if mOut, _, mCode := runCLI(dzBin, env, "models", "--server", srvURL); mCode != 0 || !strings.Contains(mOut, "opencode/big-pickle") {
		t.Fatalf("models failed (%d): %s", mCode, mOut)
	}
	if aOut, _, aCode := runCLI(dzBin, env, "debug", "agents", "--server", srvURL); aCode != 0 || !strings.Contains(aOut, `"id": "build"`) {
		t.Fatalf("debug agents failed (%d): %s", aCode, aOut)
	}
	if pOut, _, pCode := runCLI(dzBin, env, "plugin", "list", "--server", srvURL, "--builtin"); pCode != 0 || !strings.Contains(pOut, "opencode.provider.opencode") {
		t.Fatalf("plugin list --builtin failed (%d): %s", pCode, pOut)
	}
	if sOut, _, sCode := runCLI(dzBin, env, "stats", "--server", srvURL, "--json"); sCode != 0 || !strings.Contains(sOut, `"sessions": 0`) {
		t.Fatalf("stats --json failed (%d): %s", sCode, sOut)
	}

	// 3. Test session import -> list -> export -> delete roundtrip
	sesFile := filepath.Join(tmp, "sample-session.json")
	sampleSes := `{"info":{"id":"ses_test001","projectID":"proj1","slug":"test001","location":{"directory":"` + tmp + `"},"title":"Parity Test","version":"2.6.4","cost":0,"tokens":{"input":0,"output":0,"reasoning":0,"cache":{"read":0,"write":0}},"time":{"created":1700000000000,"updated":1700000000000}},"messages":[{"id":"msg_001","sessionID":"ses_test001","type":"user","seq":1,"text":"hello","content":[{"type":"text","text":"hello"}],"time":{"created":1700000000000,"updated":1700000000000}}]}`
	if err := os.WriteFile(sesFile, []byte(sampleSes), 0o644); err != nil {
		t.Fatal(err)
	}
	if iOut, iErr, iCode := runCLI(dzBin, env, "session", "import", "--server", srvURL, "--directory", tmp, sesFile); iCode != 0 || !strings.Contains(iOut, "Imported session: ses_test001") {
		t.Fatalf("session import failed (%d): out=%s err=%s", iCode, iOut, iErr)
	}
	if eOut, _, eCode := runCLI(dzBin, env, "session", "export", "--server", srvURL, "ses_test001"); eCode != 0 || !strings.Contains(eOut, `"ses_test001"`) {
		t.Fatalf("session export failed (%d): %s", eCode, eOut)
	}
	if dOut, _, dCode := runCLI(dzBin, env, "session", "delete", "--server", srvURL, "ses_test001"); dCode != 0 || !strings.Contains(dOut, "Session ses_test001 deleted") {
		t.Fatalf("session delete failed (%d): %s", dCode, dOut)
	}
}

func TestDifferentialLiveServerCommands(t *testing.T) {
	origBin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skip("original opencode binary not found in PATH; skipping live server differential test")
	}
	dzBin := buildBinary(t)

	startSrv := func(bin string, env []string) (*exec.Cmd, string) {
		cmd := exec.Command(bin, "serve", "--port", "0", "--hostname", "127.0.0.1")
		cmd.Env = env
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 4096)
		deadline := time.Now().Add(15 * time.Second)
		var acc string
		for time.Now().Before(deadline) {
			n, _ := stdout.Read(buf)
			if n > 0 {
				acc += string(buf[:n])
				for _, line := range strings.Split(acc, "\n") {
					if strings.HasPrefix(line, "server listening on ") {
						return cmd, strings.TrimSpace(strings.TrimPrefix(line, "server listening on "))
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = cmd.Process.Kill()
		t.Fatalf("%s serve failed to print URL, got: %q", bin, acc)
		return nil, ""
	}

	tmpOrig := t.TempDir()
	tmpDZ := t.TempDir()
	envOrig := isolatedEnv(tmpOrig)
	envDZ := isolatedEnv(tmpDZ)

	origCmd, origURL := startSrv(origBin, envOrig)
	defer func() { _ = origCmd.Process.Kill(); _ = origCmd.Wait() }()
	dzCmd, dzURL := startSrv(dzBin, envDZ)
	defer func() { _ = dzCmd.Process.Kill(); _ = dzCmd.Wait() }()

	// Compare commands whose outputs are deterministic across isolated environments.
	cases := [][]string{
		{"debug", "agents"},
		{"auth", "list"},
		{"auth", "list", "--format", "json"},
		{"auth", "export"},
		{"mcp", "list"},
		{"plugin", "list"},
		{"plugin", "list", "--builtin"},
		{"models"},
		{"stats"},
		{"session", "list"},
		{"session", "list", "--format", "json"},
		{"reload"},
		{"machine", "list"},
	}

	for _, baseArgs := range cases {
		t.Run(strings.Join(baseArgs, "_"), func(t *testing.T) {
			origArgs := append(append([]string{}, baseArgs...), "--server", origURL)
			dzArgs := append(append([]string{}, baseArgs...), "--server", dzURL)
			origOut, origErr, origCode := runCLI(origBin, envOrig, origArgs...)
			dzOut, dzErr, dzCode := runCLI(dzBin, envDZ, dzArgs...)
			origOut = strings.ReplaceAll(origOut, tmpOrig, "$TEST_HOME")
			dzOut = strings.ReplaceAll(dzOut, tmpDZ, "$TEST_HOME")
			if origCode != dzCode {
				t.Fatalf("exit mismatch for %v: dz=%d orig=%d\ndzErr=%s\norigErr=%s", baseArgs, dzCode, origCode, dzErr, origErr)
			}
			// dz-harness includes built-in permanent agentmemory MCP server.
			if len(baseArgs) == 2 && baseArgs[0] == "mcp" && baseArgs[1] == "list" {
				if !strings.Contains(dzOut, "agentmemory") || !strings.Contains(dzOut, "connected") {
					t.Fatalf("expected built-in agentmemory connected in mcp list; got:\n%s", dzOut)
				}
				return
			}
			if origOut != dzOut {
				t.Fatalf("stdout mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", baseArgs, dzOut, origOut)
			}
			if origErr != dzErr {
				t.Fatalf("stderr mismatch for %v:\n--- DZ ---\n%s\n--- ORIG ---\n%s", baseArgs, dzErr, origErr)
			}
		})
	}
}
