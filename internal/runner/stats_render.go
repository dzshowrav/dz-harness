package runner

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
)

// StatsRenderOptions configures `opencode stats` text rendering.
type StatsRenderOptions struct {
	Label  string
	Scope  string
	Models bool
	Tools  bool
	Cost   bool
	Limit  int
	Color  bool
	Width  int
}

type palette struct {
	primary  string
	activity [4]string
}

func terminalPalette() palette {
	cfgbg := os.Getenv("COLORFGBG")
	if cfgbg != "" {
		parts := strings.Split(cfgbg, ";")
		if bg, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			if bg >= 7 {
				return palette{
					primary:  "38;2;59;125;216",
					activity: [4]string{"38;2;153;169;192", "38;2;122;155;200", "38;2;90;140;208", "38;2;59;125;216"},
				}
			}
			return palette{
				primary:  "38;2;250;178;131",
				activity: [4]string{"38;2;117;99;87", "38;2;161;125;102", "38;2;206;152;116", "38;2;250;178;131"},
			}
		}
	}
	return palette{primary: "36", activity: [4]string{"2;36", "36", "1;36", "1;96"}}
}

// RenderStats formats SessionStatsInfo identically to OpenCode CLI `stats`.
func RenderStats(stats db.SessionStatsInfo, opts StatsRenderOptions) string {
	pal := terminalPalette()
	primary := "1;" + pal.primary
	style := func(v, code string) string {
		if !opts.Color {
			return v
		}
		return "\x1b[" + code + "m" + v + "\x1b[0m"
	}
	metricCount := func(v int64, noun string) string {
		plural := "s"
		if v == 1 {
			plural = ""
		}
		return fmt.Sprintf("%s %s%s", style(formatNumber(float64(v)), primary), noun, plural)
	}

	totalTokens := stats.Tokens.Input + stats.Tokens.Output + stats.Tokens.Reasoning + stats.Tokens.Cache.Read + stats.Tokens.Cache.Write
	terminalTools := stats.Tools.Totals.Succeeded + stats.Tools.Totals.Failed
	toolSummary := "no tool calls"
	if stats.Tools.Mode == "none" {
		toolSummary = "tool stats unavailable"
	} else if terminalTools > 0 {
		rate := float64(stats.Tools.Totals.Succeeded) / float64(terminalTools) * 100.0
		toolSummary = style(formatPercent(rate), primary) + " tool success"
	}

	details := opts.Models || opts.Tools || opts.Cost
	empty := stats.Sessions == 0 && stats.Prompts == 0 && stats.Steps == 0
	heading := fmt.Sprintf("%s %s", style("opencode stats", primary), style("· "+opts.Label+" · "+opts.Scope, "2"))

	var lines []string
	if details {
		lines = []string{style(opts.Label+" · "+opts.Scope, "2")}
	} else if empty {
		lines = []string{
			heading,
			"",
			style("no activity in this range", "2"),
			"",
			style("opencode.ai", "2"),
		}
	} else {
		sessionLine := metricCount(int64(stats.Sessions), "session")
		if stats.Subagents > 0 {
			sessionLine += " · " + metricCount(int64(stats.Subagents), "subagent")
		}
		streakPlural := "s"
		if stats.Streak == 1 {
			streakPlural = ""
		}
		lines = append(lines, heading, "")
		lines = append(lines, renderActivity(stats.Activity, stats.Range.From, stats.Range.To, opts.Color, opts.Width, pal)...)
		lines = append(lines,
			"",
			sessionLine,
			fmt.Sprintf("%s · %s · %s", metricCount(int64(stats.Prompts), "prompt"), metricCount(int64(stats.Steps), "step"), metricCount(totalTokens, "token")),
			fmt.Sprintf("%s · %s · best streak %s day%s", toolSummary, metricCount(int64(stats.ActiveDays), "active day"), style(strconv.Itoa(stats.Streak), primary), streakPlural),
			"",
			style("opencode.ai", "2"),
		)
	}

	if opts.Cost {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, renderCost(stats)...)
	}
	if opts.Models {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, renderModels(stats, opts.Limit, opts.Width)...)
	}
	if opts.Tools {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, renderTools(stats, opts.Limit, opts.Width)...)
	}
	return strings.Join(lines, "\n")
}

func renderActivity(activity []db.ActivityDay, fromMs, toMs int64, color bool, width int, pal palette) []string {
	type cell struct {
		level int
	}
	ordinal := func(ms int64) int64 {
		t := time.UnixMilli(ms)
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
	}
	from := ordinal(fromMs)
	to := ordinal(toMs - 1)
	mondayOffset := (int(time.Unix(from*86400, 0).UTC().Weekday()) + 6) % 7
	monday := from - int64(mondayOffset)
	total := 0
	if toMs > fromMs {
		total = int((to-monday)/7) + 1
	}
	maxWeeks := width - 4
	if maxWeeks < 1 {
		maxWeeks = 1
	}
	count := total
	if count > 53 {
		count = 53
	}
	if count > maxWeeks {
		count = maxWeeks
	}
	if count < 1 {
		count = 1
	}
	start := monday + int64(max(0, total-count))*7

	values := map[string]int{}
	distinct := map[int]bool{}
	for _, a := range activity {
		values[a.Date] = a.Steps
		if a.Steps > 0 {
			distinct[a.Steps] = true
		}
	}
	levels := make([]int, 0, len(distinct))
	for s := range distinct {
		levels = append(levels, s)
	}
	sortInts(levels)

	weeks := make([][7]cell, count)
	for w := 0; w < count; w++ {
		for d := 0; d < 7; d++ {
			dateOrd := start + int64(w)*7 + int64(d)
			key := time.Unix(dateOrd*86400, 0).UTC().Format("2006-01-02")
			steps := values[key]
			lvl := 0
			if dateOrd < from || dateOrd > to {
				lvl = -1
			} else if steps > 0 && len(levels) > 0 {
				idx := 0
				for i, lv := range levels {
					if lv == steps {
						idx = i
						break
					}
				}
				lvl = int(math.Ceil(float64(idx+1) / float64(len(levels)) * 4.0))
				if lvl < 1 {
					lvl = 1
				}
			}
			weeks[w][d] = cell{level: lvl}
		}
	}

	paint := func(lvl int) string {
		glyphs := []string{"·", "░", "▒", "▓", "█"}
		g := glyphs[lvl]
		if !color {
			return g
		}
		if lvl == 0 {
			return "\x1b[2m" + g + "\x1b[22m"
		}
		return "\x1b[" + pal.activity[lvl-1] + "m" + g + "\x1b[39m"
	}

	header := "activity"
	if count < total {
		header = fmt.Sprintf("activity · last %d weeks", count)
	}
	if color {
		header = "\x1b[1;" + pal.primary + "m" + header + "\x1b[0m"
	}

	out := []string{header, "   "}
	weekdays := []string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"}
	for d, lbl := range weekdays {
		var row strings.Builder
		row.WriteString(lbl + " ")
		for w := 0; w < count; w++ {
			if weeks[w][d].level < 0 {
				row.WriteByte(' ')
			} else {
				row.WriteString(paint(weeks[w][d].level))
			}
		}
		out = append(out, row.String())
		if d < len(weekdays)-1 {
			out = append(out, "")
		}
	}
	out = append(out, "", "   less "+paint(0)+paint(1)+paint(2)+paint(3)+paint(4)+" more")
	return out
}

func renderCost(stats db.SessionStatsInfo) []string {
	input := stats.Tokens.Input + stats.Tokens.Cache.Read + stats.Tokens.Cache.Write
	cached := 0.0
	if input > 0 {
		cached = float64(stats.Tokens.Cache.Read) / float64(input) * 100.0
	}
	row := func(lbl, val string) string {
		return fmt.Sprintf("  %-20s%s", lbl, val)
	}
	return []string{
		"COST & TOKENS",
		row("cost", fmt.Sprintf("$%.2f", stats.Cost)),
		row("input", formatNumber(float64(stats.Tokens.Input))),
		row("output", formatNumber(float64(stats.Tokens.Output))),
		row("reasoning", formatNumber(float64(stats.Tokens.Reasoning))),
		row("cache read", formatNumber(float64(stats.Tokens.Cache.Read))),
		row("cache write", formatNumber(float64(stats.Tokens.Cache.Write))),
		row("cached input", formatPercent(cached)),
	}
}

func renderModels(stats db.SessionStatsInfo, limit, width int) []string {
	if len(stats.Models) == 0 {
		return []string{"MODELS", "  no model usage"}
	}
	n := min(limit, len(stats.Models))
	lines := []string{"MODELS", tableRow("model", "tokens", "steps", "cost")}
	for _, m := range stats.Models[:n] {
		tot := m.Tokens.Input + m.Tokens.Output + m.Tokens.Reasoning + m.Tokens.Cache.Read + m.Tokens.Cache.Write
		name := m.Model.ProviderID + "/" + m.Model.ID
		if m.Model.Variant != "" {
			name += "#" + m.Model.Variant
		}
		lines = append(lines, tableRow(name, formatNumber(float64(tot)), formatNumber(float64(m.Steps)), fmt.Sprintf("$%.2f", m.Cost)))
	}
	if more := len(stats.Models) - n; more > 0 {
		lines = append(lines, "", fmt.Sprintf("+%d more model%s", more, plural(more)))
	}
	return lines
}

func renderTools(stats db.SessionStatsInfo, limit, width int) []string {
	if stats.Tools.Mode != "detail" {
		return []string{"TOOL RELIABILITY", "  tool details unavailable"}
	}
	if len(stats.Tools.Usage) == 0 {
		return []string{"TOOL RELIABILITY", "  no tool calls"}
	}
	n := min(limit, len(stats.Tools.Usage))
	lines := []string{"TOOL RELIABILITY", tableRow("tool", "calls", "error", "p50")}
	for _, t := range stats.Tools.Usage[:n] {
		term := t.Succeeded + t.Failed
		errPct := "-"
		if term > 0 {
			errPct = formatPercent(float64(t.Failed) / float64(term) * 100.0)
		}
		p50 := "-"
		if t.DurationP50 != nil {
			p50 = formatDuration(*t.DurationP50)
		}
		lines = append(lines, tableRow(t.Name, formatNumber(float64(t.Calls)), errPct, p50))
	}
	lines = append(lines, "", fmt.Sprintf("%s finished calls · %s unfinished",
		formatNumber(float64(stats.Tools.Totals.Succeeded+stats.Tools.Totals.Failed)),
		formatNumber(float64(stats.Tools.Totals.Unfinished)),
	))
	return lines
}

func tableRow(a, b, c, d string) string {
	if len(a) > 34 {
		a = a[:33] + "…"
	}
	return fmt.Sprintf("%-34s%10s%12s%12s", a, b, c, d)
}

func formatNumber(v float64) string {
	if v >= 1_000_000_000 {
		return trimDecimal(v/1_000_000_000) + "b"
	}
	if v >= 1_000_000 {
		return trimDecimal(v/1_000_000) + "m"
	}
	if v >= 1_000 {
		return trimDecimal(v/1_000) + "k"
	}
	return strconv.FormatInt(int64(math.Round(v)), 10)
}

func trimDecimal(v float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0")
}

func formatPercent(v float64) string {
	if v >= 10 {
		return fmt.Sprintf("%.1f%%", v)
	}
	return fmt.Sprintf("%.2f%%", v)
}

func formatDuration(ms float64) string {
	if ms < 1000 {
		return fmt.Sprintf("%d", int64(math.Round(ms))) + "ms"
	}
	return trimDecimal(ms/1000) + "s"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func sortInts(a []int) {
	for i := 0; i < len(a); i++ {
		for j := i + 1; j < len(a); j++ {
			if a[j] < a[i] {
				a[i], a[j] = a[j], a[i]
			}
		}
	}
}
