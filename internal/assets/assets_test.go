package assets

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedAssetsAndThemes(t *testing.T) {
	themes := LoadThemes()
	if len(themes) != 34 {
		t.Fatalf("expected 34 embedded themes, got %d", len(themes))
	}
	names := ThemeNames()
	if len(names) != 34 {
		t.Fatalf("expected 34 theme names, got %d", len(names))
	}
	if _, ok := themes["tokyonight"]; !ok {
		t.Fatalf("expected tokyonight theme in LoadThemes()")
	}
	if _, ok := themes["opencode"]; !ok {
		t.Fatalf("expected opencode theme in LoadThemes()")
	}
	for name, th := range themes {
		if th.Text == "" || th.Primary == "" || th.Bg == th.Text || th.Text == "#000000" {
			t.Fatalf("theme %s has invalid/unreadable colors: %+v", name, th)
		}
	}

	audioEntries, err := fs.ReadDir(Embedded, "audio")
	if err != nil {
		t.Fatalf("read embedded audio dir: %v", err)
	}
	if len(audioEntries) != 5 {
		t.Fatalf("expected 5 embedded audio files, got %d", len(audioEntries))
	}

	queryEntries, err := fs.ReadDir(Embedded, "queries")
	if err != nil {
		t.Fatalf("read embedded queries dir: %v", err)
	}
	if len(queryEntries) != 7 {
		t.Fatalf("expected 7 embedded tree-sitter query files, got %d", len(queryEntries))
	}

	logo, err := LogoSVG()
	if err != nil || !strings.Contains(string(logo), "<svg") {
		t.Fatalf("expected embedded DZ HARNESS logo.svg, err=%v", err)
	}
}
