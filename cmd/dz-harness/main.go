package main

import (
	"os"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/cli"
)

func init() {
	// Keep requests to the local service off any proxy.
	seen := map[string]bool{}
	var entries []string
	add := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			p := strings.TrimSpace(part)
			if p != "" && !seen[p] {
				seen[p] = true
				entries = append(entries, p)
			}
		}
	}
	add(os.Getenv("NO_PROXY"))
	add(os.Getenv("no_proxy"))
	add("127.0.0.1,localhost,::1")
	merged := strings.Join(entries, ",")
	_ = os.Setenv("NO_PROXY", merged)
	_ = os.Setenv("no_proxy", merged)
	_ = os.Unsetenv("OSC7577_TOKEN")
}

func main() {
	root := cli.BuildRootSpec()
	code := cli.Execute(root, os.Args[1:])
	os.Exit(code)
}
