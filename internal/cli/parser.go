package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/version"
)

// ParsedContext holds parsed flags, positional args, and command path.
type ParsedContext struct {
	Command     *CommandSpec
	CommandPath []string
	Bools       map[string]bool
	SetBools    map[string]bool // tracks explicit --flag vs --no-flag
	Strings     map[string]string
	StringLists map[string][]string
	Ints        map[string]int
	HasInts     map[string]bool
	KeyValues   map[string]map[string]string
	OptVals     map[string]string
	HasOptVals  map[string]bool
	Args        []string
	DoubleDash  []string
}

func newParsedContext(cmd *CommandSpec, path []string) *ParsedContext {
	return &ParsedContext{
		Command:     cmd,
		CommandPath: path,
		Bools:       map[string]bool{},
		SetBools:    map[string]bool{},
		Strings:     map[string]string{},
		StringLists: map[string][]string{},
		Ints:        map[string]int{},
		HasInts:     map[string]bool{},
		KeyValues:   map[string]map[string]string{},
		OptVals:     map[string]string{},
		HasOptVals:  map[string]bool{},
	}
}

func (p *ParsedContext) FlagBool(name string) bool       { return p.Bools[name] }
func (p *ParsedContext) FlagString(name string) string   { return p.Strings[name] }
func (p *ParsedContext) FlagStrings(name string) []string { return p.StringLists[name] }
func (p *ParsedContext) FlagInt(name string) (int, bool) { v, ok := p.Ints[name]; return v, p.HasInts[name] && ok }
func (p *ParsedContext) FlagKV(name string) map[string]string {
	return p.KeyValues[name]
}

// Execute parses argv against root and runs help, version, completions, or the target handler.
func Execute(root *CommandSpec, argv []string) int {
	// Walk subcommands starting from root; flags can appear anywhere before/after subcommands.
	cmd := root
	path := []string{root.Name}

	// First pass: resolve command chain while leaving flags intact.
	// Note: stop subcommand descent when encountering `--` or a flag consuming a value.
	var remaining []string
	allFlagsFor := func(c *CommandSpec) []FlagSpec {
		var out []FlagSpec
		out = append(out, c.Flags...)
		out = append(out, StandardGlobalFlags()...)
		if c.Parent != nil {
			out = append(out, serverFlagSpecs(c.HasStandalone, c.HasServer)...)
		}
		return out
	}
	findFlag := func(specs []FlagSpec, token string) (*FlagSpec, bool, string, bool) {
		// Returns (spec, isShort, inlineVal, hasInlineVal)
		if strings.HasPrefix(token, "--") {
			raw := token[2:]
			name := raw
			val := ""
			hasVal := false
			if eq := strings.IndexByte(raw, '='); eq >= 0 {
				name = raw[:eq]
				val = raw[eq+1:]
				hasVal = true
			}
			for i := range specs {
				if specs[i].Name == name {
					return &specs[i], false, val, hasVal
				}
			}
			if strings.HasPrefix(name, "no-") && !hasVal {
				posName := strings.TrimPrefix(name, "no-")
				for i := range specs {
					if specs[i].Name == posName && specs[i].Kind == FlagBool {
						return &specs[i], false, "false", true
					}
				}
			}
			return nil, false, "", false
		}
		if strings.HasPrefix(token, "-") && len(token) == 2 {
			alias := token[1:]
			for i := range specs {
				if specs[i].Alias == alias {
					return &specs[i], true, "", false
				}
			}
		}
		return nil, false, "", false
	}

	i := 0
	inDoubleDash := false
	for i < len(argv) {
		tok := argv[i]
		if inDoubleDash {
			remaining = append(remaining, tok)
			i++
			continue
		}
		if tok == "--" {
			inDoubleDash = true
			remaining = append(remaining, tok)
			i++
			continue
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			specs := allFlagsFor(cmd)
			f, _, _, hasInline := findFlag(specs, tok)
			remaining = append(remaining, tok)
			i++
			if f != nil && f.Kind != FlagBool && f.Kind != FlagOptionalValue && !hasInline && i < len(argv) {
				remaining = append(remaining, argv[i])
				i++
			}
			continue
		}
		// Candidate subcommand?
		matched := false
		for _, sub := range cmd.Subcommands {
			if sub.Name == tok {
				cmd = sub
				path = append(path, sub.Name)
				matched = true
				break
			}
			for _, al := range sub.Aliases {
				if al == tok {
					cmd = sub
					path = append(path, sub.Name)
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			remaining = append(remaining, tok)
		}
		i++
	}

	specs := allFlagsFor(cmd)
	ctx := newParsedContext(cmd, path)
	// Apply flag defaults.
	for _, f := range specs {
		if f.Default != "" {
			if f.Kind == FlagInt {
				if iv, err := ParseIntFlag(f, f.Default); err == nil {
					ctx.Ints[f.Name] = iv
				}
			} else {
				ctx.Strings[f.Name] = f.Default
			}
		}
	}

	showHelp := false
	showVersion := false
	var compShell string
	hasComp := false

	failHelp := func(msg string) int {
		fmt.Fprint(os.Stdout, RenderHelp(cmd, path))
		fmt.Fprintf(os.Stderr, "\nERROR\n  %s\n", msg)
		return 1
	}

	i = 0
	inDoubleDash = false
	for i < len(remaining) {
		tok := remaining[i]
		if inDoubleDash {
			ctx.DoubleDash = append(ctx.DoubleDash, tok)
			ctx.Args = append(ctx.Args, tok)
			i++
			continue
		}
		if tok == "--" {
			inDoubleDash = true
			i++
			continue
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			f, _, inlineVal, hasInline := findFlag(specs, tok)
			if f == nil {
				return failHelp(fmt.Sprintf("Unrecognized flag: %s in command %s", tok, cmd.Name))
			}
			switch f.Name {
			case "help":
				showHelp = true
				i++
				continue
			case "version":
				showVersion = true
				i++
				continue
			}
			if f.Kind == FlagBool {
				val := true
				if hasInline && inlineVal == "false" {
					val = false
				}
				ctx.Bools[f.Name] = val
				ctx.SetBools[f.Name] = true
				i++
				continue
			}
			if f.Kind == FlagOptionalValue {
				ctx.HasOptVals[f.Name] = true
				if hasInline {
					ctx.OptVals[f.Name] = inlineVal
				} else {
					ctx.OptVals[f.Name] = ""
				}
				i++
				continue
			}
			val := inlineVal
			if !hasInline {
				if i+1 >= len(remaining) {
					return failHelp(fmt.Sprintf("Missing value for flag --%s", f.Name))
				}
				i++
				val = remaining[i]
			}
			if f.Name == "completions" {
				hasComp = true
				compShell = val
			}
			if f.Validate != nil {
				if err := f.Validate(val); err != nil {
					return failHelp(err.Error())
				}
			}
			switch f.Kind {
			case FlagChoice:
				valid := false
				for _, ch := range f.Choices {
					if ch == val {
						valid = true
						break
					}
				}
				if !valid {
					quoted := make([]string, len(f.Choices))
					for idx, ch := range f.Choices {
						quoted[idx] = fmt.Sprintf("%q", ch)
					}
					return failHelp(fmt.Sprintf("Invalid value for flag --%s: %q. Expected: %s", f.Name, val, strings.Join(quoted, " | ")))
				}
				ctx.Strings[f.Name] = val
			case FlagInt:
				iv, err := ParseIntFlag(*f, val)
				if err != nil {
					return failHelp(fmt.Sprintf("Invalid integer for flag --%s: %q", f.Name, val))
				}
				ctx.Ints[f.Name] = iv
				ctx.HasInts[f.Name] = true
			case FlagKeyValue:
				eq := strings.IndexByte(val, '=')
				if eq < 1 {
					return failHelp(fmt.Sprintf("Invalid key=value for flag --%s: %q", f.Name, val))
				}
				if ctx.KeyValues[f.Name] == nil {
					ctx.KeyValues[f.Name] = map[string]string{}
				}
				ctx.KeyValues[f.Name][val[:eq]] = val[eq+1:]
			default:
				if f.Repeatable {
					ctx.StringLists[f.Name] = append(ctx.StringLists[f.Name], val)
				} else {
					ctx.Strings[f.Name] = val
				}
			}
			i++
			continue
		}
		ctx.Args = append(ctx.Args, tok)
		i++
	}

	if showHelp {
		fmt.Print(RenderHelp(cmd, path))
		return 0
	}
	if showVersion {
		fmt.Printf("%s v%s\n", version.CLIName(), version.Version)
		return 0
	}
	if hasComp {
		script, err := PrintCompletions(compShell)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		fmt.Print(script)
		return 0
	}

	// If command has no handler (parent command like `debug`, `auth`, `mcp`, `plugin`, `session`, `service`, `machine`), print help.
	if cmd.Handler == nil {
		if len(ctx.Args) > 0 {
			return failHelp(fmt.Sprintf("Unknown subcommand %q for command %s", ctx.Args[0], cmd.Name))
		}
		fmt.Print(RenderHelp(cmd, path))
		return 0
	}

	// Validate positional arguments.
	if errMsg := validateArgs(cmd, ctx.Args); errMsg != "" {
		return failHelp(errMsg)
	}

	return cmd.Handler(ctx)
}

func validateArgs(cmd *CommandSpec, args []string) string {
	reqCount := 0
	hasVariadic := false
	for _, a := range cmd.Args {
		if a.Variadic {
			hasVariadic = true
			if a.Min > 0 {
				reqCount += a.Min
			}
		} else if !a.Optional {
			reqCount++
		}
	}
	if len(args) < reqCount {
		missing := cmd.Args[min(len(args), len(cmd.Args)-1)]
		return fmt.Sprintf("Missing required argument: %s", missing.Name)
	}
	if !hasVariadic && len(args) > len(cmd.Args) {
		return fmt.Sprintf("Unexpected extra argument: %s", args[len(cmd.Args)])
	}
	for idx, a := range cmd.Args {
		if idx >= len(args) {
			break
		}
		if a.Kind == ArgChoice {
			ok := false
			for _, ch := range a.Choices {
				if ch == args[idx] {
					ok = true
					break
				}
			}
			if !ok {
				quoted := make([]string, len(a.Choices))
				for j, ch := range a.Choices {
					quoted[j] = fmt.Sprintf("%q", ch)
				}
				return fmt.Sprintf("Invalid value for argument <%s>: %q. Expected: %s", a.Name, args[idx], strings.Join(quoted, " | "))
			}
		}
	}
	return ""
}

// RenderHelp formats command help matching effect/cli byte-for-byte.
func RenderHelp(cmd *CommandSpec, path []string) string {
	var b strings.Builder

	if cmd.Description != "" {
		b.WriteString("DESCRIPTION\n")
		b.WriteString("  " + cmd.Description + "\n\n")
	}

	b.WriteString("USAGE\n")
	usage := strings.Join(path, " ")
	if len(cmd.Subcommands) > 0 {
		usage += " <subcommand>"
	}
	usage += " [flags]"
	for _, a := range cmd.Args {
		tok := "<" + a.Name
		if a.Variadic {
			tok += "..."
		}
		tok += ">"
		if a.Optional {
			tok = "[" + tok + "]"
		}
		usage += " " + tok
	}
	b.WriteString("  " + usage + "\n")

	// ARGUMENTS
	if len(cmd.Args) > 0 {
		b.WriteString("\nARGUMENTS\n")
		type row struct{ label, desc string }
		rows := make([]row, 0, len(cmd.Args))
		maxW := 0
		for _, a := range cmd.Args {
			lbl := a.Name
			if a.Variadic {
				lbl += "..."
			}
			typ := "string"
			if a.Kind == ArgChoice {
				typ = "choice"
			}
			lbl += " " + typ
			if len(lbl) > maxW {
				maxW = len(lbl)
			}
			rows = append(rows, row{lbl, a.Description})
		}
		padCol := maxW + 4
		if maxW >= 30 {
			padCol = maxW + 1
		}
		for _, r := range rows {
			b.WriteString("  " + padRight(r.label, padCol) + r.desc + "\n")
		}
	}

	// FLAGS
	var visibleFlags []FlagSpec
	for _, f := range cmd.Flags {
		if !f.Hidden {
			visibleFlags = append(visibleFlags, f)
		}
	}
	if len(visibleFlags) > 0 {
		b.WriteString("\nFLAGS\n")
		renderFlagRows(&b, visibleFlags)
	}

	// GLOBAL FLAGS
	gFlags := StandardGlobalFlags()
	if cmd.Parent != nil {
		gFlags = append(gFlags, serverFlagSpecs(cmd.HasStandalone, cmd.HasServer)...)
	}
	b.WriteString("\nGLOBAL FLAGS\n")
	renderFlagRows(&b, gFlags)

	// SUBCOMMANDS
	var visibleSubs []*CommandSpec
	for _, s := range cmd.Subcommands {
		if !s.Hidden {
			visibleSubs = append(visibleSubs, s)
		}
	}
	if len(visibleSubs) > 0 {
		b.WriteString("\nSUBCOMMANDS\n")
		type row struct{ label, desc string }
		rows := make([]row, 0, len(visibleSubs))
		maxW := 0
		for _, s := range visibleSubs {
			lbl := s.Name
			if len(s.Aliases) > 0 {
				lbl += ", " + s.Aliases[0]
			}
			if len(lbl) > maxW {
				maxW = len(lbl)
			}
			rows = append(rows, row{lbl, s.Description})
		}
		padCol := maxW + 4
		for _, r := range rows {
			b.WriteString("  " + padRight(r.label, padCol) + r.desc + "\n")
		}
	}

	return b.String()
}

func formatFlagLabel(f FlagSpec) string {
	lbl := "--" + f.Name
	if f.Alias != "" {
		lbl += ", -" + f.Alias
	}
	switch f.Kind {
	case FlagString:
		lbl += " string"
	case FlagInt:
		lbl += " integer"
	case FlagKeyValue:
		lbl += " key=value"
	case FlagOptionalValue:
		mv := f.Metavar
		if mv == "" {
			mv = "value"
		}
		lbl += " [=" + mv + "]"
	case FlagChoice:
		if f.Metavar != "" {
			lbl += " " + f.Metavar
		} else {
			lbl += " choice"
		}
	}
	return lbl
}

func renderFlagRows(b *strings.Builder, flags []FlagSpec) {
	type row struct{ label, desc string }
	rows := make([]row, 0, len(flags))
	maxW := 0
	for _, f := range flags {
		lbl := formatFlagLabel(f)
		if len(lbl) > maxW {
			maxW = len(lbl)
		}
		rows = append(rows, row{lbl, f.Description})
	}
	padCol := maxW + 4
	for _, r := range rows {
		if r.desc == "" {
			b.WriteString("  " + padRight(r.label, padCol) + "\n")
		} else {
			b.WriteString("  " + padRight(r.label, padCol) + r.desc + "\n")
		}
	}
}

func padRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
