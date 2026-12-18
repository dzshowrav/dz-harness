package assets

import (
	"embed"
	"encoding/json"
	"sort"
)

//go:embed audio/*.mp3 queries/*.scm themes.json logo.svg
var Embedded embed.FS

// LogoSVG returns the embedded DZ HARNESS brand SVG logo.
func LogoSVG() ([]byte, error) {
	return Embedded.ReadFile("logo.svg")
}

// ThemeDef represents an extracted DZ HARNESS theme color palette.
type ThemeDef struct {
	Bg           string `json:"bg"`
	BgPanel      string `json:"bgPanel"`
	BgElement    string `json:"bgElement"`
	Border       string `json:"border"`
	BorderActive string `json:"borderActive"`
	Text         string `json:"text"`
	TextMuted    string `json:"textMuted"`
	Primary      string `json:"primary"`
	Secondary    string `json:"secondary"`
	Accent       string `json:"accent"`
	Success      string `json:"success"`
	Warning      string `json:"warning"`
	Error        string `json:"error"`
}

// LoadThemes returns all 34 built-in DZ HARNESS themes.
func LoadThemes() map[string]ThemeDef {
	raw, err := Embedded.ReadFile("themes.json")
	if err != nil {
		return map[string]ThemeDef{}
	}
	var out map[string]ThemeDef
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]ThemeDef{}
	}
	return out
}

// ThemeNames returns sorted built-in theme names.
func ThemeNames() []string {
	t := LoadThemes()
	names := make([]string, 0, len(t))
	for k := range t {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
