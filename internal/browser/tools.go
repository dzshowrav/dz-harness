package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/provider"
)

var toolNames = map[string]bool{
	"browser_navigate":         true,
	"browser_navigate_back":    true,
	"browser_snapshot":         true,
	"browser_click":            true,
	"browser_type":             true,
	"browser_fill_form":        true,
	"browser_select_option":    true,
	"browser_hover":            true,
	"browser_drag":             true,
	"browser_drop":             true,
	"browser_press_key":        true,
	"browser_handle_dialog":    true,
	"browser_file_upload":      true,
	"browser_take_screenshot":  true,
	"browser_tabs":             true,
	"browser_resize":           true,
	"browser_wait_for":         true,
	"browser_find":             true,
	"browser_evaluate":         true,
	"browser_run_code_unsafe":  true,
	"browser_console_messages": true,
	"browser_network_requests": true,
	"browser_network_request":  true,
	"browser_emulate_media":    true,
	"browser_close":            true,
}

// IsBrowserTool reports whether name is one of the 25 built-in Playwright tools.
func IsBrowserTool(name string) bool {
	return toolNames[name]
}

// Specs returns all 25 built-in Playwright MCP tool definitions.
func Specs() []provider.ToolSpec {
	return []provider.ToolSpec{
		{Name: "browser_navigate", Description: "Navigate to a URL", Parameters: map[string]any{"type": "object", "properties": map[string]any{"url": map[string]any{"type": "string"}}, "required": []string{"url"}}},
		{Name: "browser_navigate_back", Description: "Go back to the previous page in browser history", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "browser_snapshot", Description: "Capture DOM/accessibility snapshot with element refs [ref=eN] and optional bounding boxes", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "depth": map[string]any{"type": "number"}, "boxes": map[string]any{"type": "boolean"}, "filename": map[string]any{"type": "string"}}}},
		{Name: "browser_click", Description: "Click an element by ref (e.g. e1) or CSS selector", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "element": map[string]any{"type": "string"}, "button": map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}}, "doubleClick": map[string]any{"type": "boolean"}, "modifiers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}, "required": []string{"target"}}},
		{Name: "browser_type", Description: "Type text into an editable element", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "text": map[string]any{"type": "string"}, "element": map[string]any{"type": "string"}, "slowly": map[string]any{"type": "boolean"}, "submit": map[string]any{"type": "boolean"}}, "required": []string{"target", "text"}}},
		{Name: "browser_fill_form", Description: "Fill multiple form fields (textbox/checkbox/radio/combobox/slider)", Parameters: map[string]any{"type": "object", "properties": map[string]any{"fields": map[string]any{"type": "array"}}, "required": []string{"fields"}}},
		{Name: "browser_select_option", Description: "Select option(s) in a <select> dropdown", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "values": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "element": map[string]any{"type": "string"}}, "required": []string{"target", "values"}}},
		{Name: "browser_hover", Description: "Hover over an element", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "element": map[string]any{"type": "string"}}, "required": []string{"target"}}},
		{Name: "browser_drag", Description: "Drag and drop between two elements", Parameters: map[string]any{"type": "object", "properties": map[string]any{"startTarget": map[string]any{"type": "string"}, "endTarget": map[string]any{"type": "string"}, "startElement": map[string]any{"type": "string"}, "endElement": map[string]any{"type": "string"}}, "required": []string{"startTarget", "endTarget"}}},
		{Name: "browser_drop", Description: "Drop files or data onto an element", Parameters: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}, "paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "data": map[string]any{"type": "object"}, "element": map[string]any{"type": "string"}}, "required": []string{"target"}}},
		{Name: "browser_press_key", Description: "Press a keyboard key (e.g. Enter, ArrowLeft, Escape, a)", Parameters: map[string]any{"type": "object", "properties": map[string]any{"key": map[string]any{"type": "string"}}, "required": []string{"key"}}},
		{Name: "browser_handle_dialog", Description: "Accept or dismiss a JavaScript alert/confirm/prompt dialog", Parameters: map[string]any{"type": "object", "properties": map[string]any{"accept": map[string]any{"type": "boolean"}, "promptText": map[string]any{"type": "string"}}, "required": []string{"accept"}}},
		{Name: "browser_file_upload", Description: "Upload files via DOM file input or intercepted file chooser", Parameters: map[string]any{"type": "object", "properties": map[string]any{"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}}},
		{Name: "browser_take_screenshot", Description: "Capture PNG/JPEG/WebP screenshot of viewport, fullPage, or target element", Parameters: map[string]any{"type": "object", "properties": map[string]any{"scale": map[string]any{"type": "string", "enum": []string{"css", "device"}}, "type": map[string]any{"type": "string", "enum": []string{"png", "jpeg", "webp"}}, "filename": map[string]any{"type": "string"}, "fullPage": map[string]any{"type": "boolean"}, "target": map[string]any{"type": "string"}, "element": map[string]any{"type": "string"}}}},
		{Name: "browser_tabs", Description: "List, create (new), close, or select browser tabs", Parameters: map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string", "enum": []string{"list", "new", "close", "select"}}, "index": map[string]any{"type": "number"}, "url": map[string]any{"type": "string"}, "isolatedContext": map[string]any{"type": "string"}}, "required": []string{"action"}}},
		{Name: "browser_resize", Description: "Resize browser viewport dimensions", Parameters: map[string]any{"type": "object", "properties": map[string]any{"width": map[string]any{"type": "number"}, "height": map[string]any{"type": "number"}}, "required": []string{"width", "height"}}},
		{Name: "browser_wait_for", Description: "Wait for text to appear, disappear, or wait N seconds", Parameters: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}, "textGone": map[string]any{"type": "string"}, "time": map[string]any{"type": "number"}}}},
		{Name: "browser_find", Description: "Search page snapshot for text or /regex/ with surrounding context", Parameters: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}, "regex": map[string]any{"type": "string"}, "maxResults": map[string]any{"type": "number"}, "filename": map[string]any{"type": "string"}}}},
		{Name: "browser_evaluate", Description: "Evaluate a JavaScript function expression in the page context", Parameters: map[string]any{"type": "object", "properties": map[string]any{"function": map[string]any{"type": "string"}, "target": map[string]any{"type": "string"}, "element": map[string]any{"type": "string"}, "filename": map[string]any{"type": "string"}}, "required": []string{"function"}}},
		{Name: "browser_run_code_unsafe", Description: "Execute custom JS orchestration helper against the current CDP page", Parameters: map[string]any{"type": "object", "properties": map[string]any{"code": map[string]any{"type": "string"}, "filename": map[string]any{"type": "string"}}}},
		{Name: "browser_console_messages", Description: "Return captured console messages filtered by level (error/warning/info/debug)", Parameters: map[string]any{"type": "object", "properties": map[string]any{"level": map[string]any{"type": "string", "enum": []string{"error", "warning", "info", "debug"}}, "all": map[string]any{"type": "boolean"}, "filename": map[string]any{"type": "string"}}}},
		{Name: "browser_network_requests", Description: "List captured network requests with 1-based indices", Parameters: map[string]any{"type": "object", "properties": map[string]any{"static": map[string]any{"type": "boolean"}, "all": map[string]any{"type": "boolean"}, "filter": map[string]any{"type": "string"}, "filename": map[string]any{"type": "string"}}}},
		{Name: "browser_network_request", Description: "Inspect headers/body details for a captured network request by 1-based index", Parameters: map[string]any{"type": "object", "properties": map[string]any{"index": map[string]any{"type": "integer", "minimum": 1}, "part": map[string]any{"type": "string"}, "filename": map[string]any{"type": "string"}}, "required": []string{"index"}}},
		{Name: "browser_emulate_media", Description: "Emulate CSS media features (colorScheme, media, reducedMotion, contrast, forcedColors)", Parameters: map[string]any{"type": "object", "properties": map[string]any{"colorScheme": map[string]any{"type": "string"}, "media": map[string]any{"type": "string"}, "reducedMotion": map[string]any{"type": "string"}, "contrast": map[string]any{"type": "string"}, "forcedColors": map[string]any{"type": "string"}}}},
		{Name: "browser_close", Description: "Close the browser and all open tabs", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}},
	}
}

func strArg(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func boolArg(m map[string]any, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func numArg(m map[string]any, k string, def float64) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return def
}

func strSliceArg(m map[string]any, k string) []string {
	arr, _ := m[k].([]any)
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

const jsTargetLookup = `function __dzFind(target) {
  if (!target) return document.body;
  let el = document.querySelector('[data-dz-ref="' + CSS.escape(target) + '"]');
  if (el) return el;
  try { el = document.querySelector(target); } catch(_) {}
  return el;
}`

const jsSnapshotBuilder = `(function(opts) {
  opts = opts || {};
  let idx = 1;
  const maxDepth = opts.depth > 0 ? opts.depth : 14;
  function findRoot(target) {
    if (!target) return document.body;
    return document.querySelector('[data-dz-ref="' + CSS.escape(target) + '"]') || document.querySelector(target) || document.body;
  }
  const root = findRoot(opts.target);
  if (!root) return '- empty document';
  const lines = ['- document "' + (document.title || location.href) + '" [' + location.href + ']'];
  function roleOf(el) {
    const r = el.getAttribute('role');
    if (r) return r;
    const tag = el.tagName.toLowerCase();
    if (tag === 'a' && el.hasAttribute('href')) return 'link';
    if (tag === 'button') return 'button';
    if (tag === 'input') {
      const t = (el.getAttribute('type') || 'text').toLowerCase();
      if (t === 'checkbox') return 'checkbox';
      if (t === 'radio') return 'radio';
      if (t === 'submit' || t === 'button') return 'button';
      return 'textbox';
    }
    if (tag === 'textarea') return 'textbox';
    if (tag === 'select') return 'combobox';
    if (/^h[1-6]$/.test(tag)) return 'heading';
    if (tag === 'img') return 'img';
    if (tag === 'nav' || tag === 'main' || tag === 'header' || tag === 'footer') return tag;
    return '';
  }
  function labelOf(el) {
    return (el.getAttribute('aria-label') || el.getAttribute('alt') || el.getAttribute('placeholder') || el.innerText || el.value || '').replace(/\s+/g, ' ').trim().slice(0, 90);
  }
  function walk(node, depth) {
    if (!node || depth > maxDepth || lines.length > 450) return;
    if (node.nodeType === 1) {
      const style = window.getComputedStyle(node);
      if (style.display === 'none' || style.visibility === 'hidden') return;
      const role = roleOf(node);
      const interactive = role && role !== 'nav' && role !== 'main' && role !== 'header' && role !== 'footer';
      let nextDepth = depth;
      if (interactive) {
        const ref = 'e' + (idx++);
        node.setAttribute('data-dz-ref', ref);
        const lbl = labelOf(node);
        let boxStr = '';
        if (opts.boxes) {
          const rc = node.getBoundingClientRect();
          boxStr = ' [box=' + Math.round(rc.left) + ',' + Math.round(rc.top) + ',' + Math.round(rc.width) + ',' + Math.round(rc.height) + ']';
        }
        lines.push('  '.repeat(depth) + '- ' + role + (lbl ? ' "' + lbl.replace(/"/g, '\\"') + '"' : '') + ' [ref=' + ref + ']' + boxStr);
        nextDepth = depth + 1;
      } else {
        let directTxt = '';
        for (const ch of node.childNodes) {
          if (ch.nodeType === 3) directTxt += ch.textContent;
        }
        directTxt = directTxt.replace(/\s+/g, ' ').trim();
        if (directTxt.length > 0 && directTxt.length <= 160 && ['P', 'SPAN', 'DIV', 'LI', 'TD', 'TH', 'LABEL'].includes(node.tagName)) {
          lines.push('  '.repeat(depth) + '- text "' + directTxt.slice(0, 120).replace(/"/g, '\\"') + '"');
        }
      }
      for (const ch of node.children) walk(ch, nextDepth);
    }
  }
  walk(root, 1);
  return lines.join('\n');
})`

func saveTextIfFilename(workDir, filename, text string) string {
	if strings.TrimSpace(filename) == "" {
		return text
	}
	target := filename
	if !filepath.IsAbs(target) {
		target = filepath.Join(workDir, target)
	}
	_ = os.MkdirAll(filepath.Dir(target), 0o755)
	if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
		return fmt.Sprintf("Failed saving %s: %v\n\n%s", target, err, text)
	}
	return fmt.Sprintf("Saved output to %s (%d bytes)", target, len(text))
}

func keyDef(k string) (key string, code string, vk int) {
	switch k {
	case "Enter":
		return "Enter", "Enter", 13
	case "Tab":
		return "Tab", "Tab", 9
	case "Escape":
		return "Escape", "Escape", 27
	case "Backspace":
		return "Backspace", "Backspace", 8
	case "ArrowUp":
		return "ArrowUp", "ArrowUp", 38
	case "ArrowDown":
		return "ArrowDown", "ArrowDown", 40
	case "ArrowLeft":
		return "ArrowLeft", "ArrowLeft", 37
	case "ArrowRight":
		return "ArrowRight", "ArrowRight", 39
	default:
		return k, k, 0
	}
}

func missingBrowserErr(action string) error {
	return fmt.Errorf("%s requires Chromium. Install automatically with `dz-harness mcp setup-playwright` (or `pkg install x11-repo && pkg install chromium`), or attach via `--cdp-url`", action)
}

// Execute runs any of the 25 Playwright MCP tools on Engine.
func Execute(ctx context.Context, e *Engine, name string, input map[string]any) (string, map[string]any, error) {
	if e == nil {
		e = NewEngine("", "", false)
	}
	if input == nil {
		input = map[string]any{}
	}

	if name == "browser_close" {
		_ = e.Close()
		return "Browser closed.", map[string]any{"closed": true}, nil
	}

	hasCDP, startErr := e.EnsureStarted(ctx)
	if startErr != nil {
		return "", nil, startErr
	}

	// Pure-Go HTTP fallback path when Chromium is not installed.
	if !hasCDP {
		switch name {
		case "browser_navigate":
			out, err := e.httpFallbackNavigate(ctx, strArg(input, "url"))
			return out, map[string]any{"fallback": true}, err
		case "browser_navigate_back":
			e.mu.Lock()
			n := len(e.fbHistory)
			prev := ""
			if n > 0 {
				prev = e.fbHistory[n-1]
				e.fbHistory = e.fbHistory[:n-1]
			}
			e.mu.Unlock()
			if prev == "" {
				return "No history entry to navigate back to.", nil, nil
			}
			out, err := e.httpFallbackNavigate(ctx, prev)
			return out, map[string]any{"fallback": true}, err
		case "browser_snapshot":
			txt := e.httpFallbackSnapshot()
			return saveTextIfFilename(e.workDir, strArg(input, "filename"), txt), map[string]any{"fallback": true}, nil
		case "browser_find":
			txt := findInSnapshot(e.httpFallbackSnapshot(), strArg(input, "text"), strArg(input, "regex"), int(numArg(input, "maxResults", 0)))
			return saveTextIfFilename(e.workDir, strArg(input, "filename"), txt), map[string]any{"fallback": true}, nil
		case "browser_network_requests":
			out := formatNetworkList(e, boolArg(input, "all"), boolArg(input, "static"), strArg(input, "filter"))
			return saveTextIfFilename(e.workDir, strArg(input, "filename"), out), nil, nil
		case "browser_network_request":
			out, err := formatNetworkOne(e, int(numArg(input, "index", 0)), strArg(input, "part"))
			if err != nil {
				return "", nil, err
			}
			return saveTextIfFilename(e.workDir, strArg(input, "filename"), out), nil, nil
		default:
			return "", nil, missingBrowserErr(name)
		}
	}

	switch name {
	case "browser_navigate":
		u := strArg(input, "url")
		e.mu.Lock()
		e.consoleNavIdx = len(e.console)
		e.networkNavIdx = len(e.network)
		e.mu.Unlock()
		if _, err := e.CallCDP(ctx, "Page.navigate", map[string]any{"url": u}); err != nil {
			return "", nil, err
		}
		time.Sleep(500 * time.Millisecond)
		var title, curURL string
		_ = e.Eval(ctx, "document.title", &title)
		_ = e.Eval(ctx, "location.href", &curURL)
		return fmt.Sprintf("Navigated to %s\nTitle: %s", curURL, title), map[string]any{"url": curURL, "title": title}, nil

	case "browser_navigate_back":
		_ = e.Eval(ctx, "history.back(); true", nil)
		time.Sleep(350 * time.Millisecond)
		var curURL string
		_ = e.Eval(ctx, "location.href", &curURL)
		return "Navigated back to " + curURL, map[string]any{"url": curURL}, nil

	case "browser_snapshot":
		opts := map[string]any{
			"target": strArg(input, "target"),
			"depth":  int(numArg(input, "depth", 0)),
			"boxes":  boolArg(input, "boxes"),
		}
		ob, _ := json.Marshal(opts)
		var snap string
		if err := e.Eval(ctx, jsSnapshotBuilder+"("+string(ob)+")", &snap); err != nil {
			return "", nil, err
		}
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), snap), map[string]any{"length": len(snap)}, nil

	case "browser_find":
		var snap string
		if err := e.Eval(ctx, jsSnapshotBuilder+"({})", &snap); err != nil {
			return "", nil, err
		}
		res := findInSnapshot(snap, strArg(input, "text"), strArg(input, "regex"), int(numArg(input, "maxResults", 0)))
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), res), nil, nil

	case "browser_click":
		target := strArg(input, "target")
		btn := strArg(input, "button")
		if btn == "" {
			btn = "left"
		}
		clicks := 1
		if boolArg(input, "doubleClick") {
			clicks = 2
		}
		coords, err := e.elementCenter(ctx, target)
		if err != nil {
			return "", nil, err
		}
		for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
			_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{
				"type": typ, "x": coords.X, "y": coords.Y, "button": btn, "clickCount": clicks,
			})
		}
		return fmt.Sprintf("Clicked %s at (%.0f, %.0f)", target, coords.X, coords.Y), map[string]any{"target": target}, nil

	case "browser_hover":
		target := strArg(input, "target")
		coords, err := e.elementCenter(ctx, target)
		if err != nil {
			return "", nil, err
		}
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": coords.X, "y": coords.Y})
		return fmt.Sprintf("Hovered %s at (%.0f, %.0f)", target, coords.X, coords.Y), nil, nil

	case "browser_drag":
		sT, eT := strArg(input, "startTarget"), strArg(input, "endTarget")
		c1, err := e.elementCenter(ctx, sT)
		if err != nil {
			return "", nil, err
		}
		c2, err := e.elementCenter(ctx, eT)
		if err != nil {
			return "", nil, err
		}
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": c1.X, "y": c1.Y})
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "x": c1.X, "y": c1.Y, "button": "left", "clickCount": 1})
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": c2.X, "y": c2.Y, "button": "left"})
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": c2.X, "y": c2.Y, "button": "left", "clickCount": 1})
		return fmt.Sprintf("Dragged %s to %s", sT, eT), nil, nil

	case "browser_drop":
		target := strArg(input, "target")
		tb, _ := json.Marshal(target)
		db, _ := json.Marshal(input["data"])
		pb, _ := json.Marshal(strSliceArg(input, "paths"))
		expr := fmt.Sprintf(`(() => { %s; const el = __dzFind(%s); if (!el) return false; const dt = new DataTransfer(); const data = %s || {}; for (const k in data) dt.setData(k, data[k]); const paths = %s || []; el.dispatchEvent(new DragEvent('drop', {bubbles:true, cancelable:true, dataTransfer:dt})); return true; })()`, jsTargetLookup, string(tb), string(db), string(pb))
		var ok bool
		if err := e.Eval(ctx, expr, &ok); err != nil || !ok {
			return "", nil, fmt.Errorf("drop target not found: %s", target)
		}
		return "Dispatched drop on " + target, nil, nil

	case "browser_type":
		target, txt := strArg(input, "target"), strArg(input, "text")
		coords, err := e.elementCenter(ctx, target)
		if err != nil {
			return "", nil, err
		}
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "x": coords.X, "y": coords.Y, "button": "left", "clickCount": 1})
		_, _ = e.CallCDP(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": coords.X, "y": coords.Y, "button": "left", "clickCount": 1})
		tb, _ := json.Marshal(target)
		vb, _ := json.Marshal(txt)
		_ = e.Eval(ctx, fmt.Sprintf(`(() => { %s; const el = __dzFind(%s); if (!el) return; el.focus(); if ('value' in el) { el.value = %s; el.dispatchEvent(new Event('input', {bubbles:true})); el.dispatchEvent(new Event('change', {bubbles:true})); } })()`, jsTargetLookup, string(tb), string(vb)), nil)
		if boolArg(input, "submit") {
			k, cd, vk := keyDef("Enter")
			_, _ = e.CallCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": k, "code": cd, "windowsVirtualKeyCode": vk})
			_, _ = e.CallCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k, "code": cd, "windowsVirtualKeyCode": vk})
		}
		return fmt.Sprintf("Typed into %s", target), nil, nil

	case "browser_fill_form":
		fb, _ := json.Marshal(input["fields"])
		expr := fmt.Sprintf(`(() => { %s; const fields = %s || []; for (const f of fields) { const el = __dzFind(f.target); if (!el) throw new Error('missing ' + f.target); if (f.type === 'checkbox' || f.type === 'radio') { el.checked = (String(f.value) === 'true'); } else { el.value = f.value; } el.dispatchEvent(new Event('input', {bubbles:true})); el.dispatchEvent(new Event('change', {bubbles:true})); } return fields.length; })()`, jsTargetLookup, string(fb))
		var cnt int
		if err := e.Eval(ctx, expr, &cnt); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Filled %d form field(s)", cnt), map[string]any{"count": cnt}, nil

	case "browser_select_option":
		target := strArg(input, "target")
		vals := strSliceArg(input, "values")
		tb, _ := json.Marshal(target)
		vb, _ := json.Marshal(vals)
		expr := fmt.Sprintf(`(() => { %s; const el = __dzFind(%s); if (!el) return false; const wanted = new Set(%s); for (const opt of el.options || []) { opt.selected = wanted.has(opt.value) || wanted.has(opt.text); } el.dispatchEvent(new Event('change', {bubbles:true})); return true; })()`, jsTargetLookup, string(tb), string(vb))
		var ok bool
		if err := e.Eval(ctx, expr, &ok); err != nil || !ok {
			return "", nil, fmt.Errorf("select element not found: %s", target)
		}
		return fmt.Sprintf("Selected %v on %s", vals, target), nil, nil

	case "browser_press_key":
		k, cd, vk := keyDef(strArg(input, "key"))
		_, _ = e.CallCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": k, "code": cd, "windowsVirtualKeyCode": vk, "text": func() string {
			if len(k) == 1 {
				return k
			}
			return ""
		}()})
		_, _ = e.CallCDP(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k, "code": cd, "windowsVirtualKeyCode": vk})
		return "Pressed key " + k, nil, nil

	case "browser_handle_dialog":
		accept := boolArg(input, "accept")
		params := map[string]any{"accept": accept}
		if pt := strArg(input, "promptText"); pt != "" {
			params["promptText"] = pt
		}
		_, err := e.CallCDP(ctx, "Page.handleJavaScriptDialog", params)
		e.mu.Lock()
		e.dialogOpen = false
		e.mu.Unlock()
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Dialog handled (accept=%v)", accept), nil, nil

	case "browser_file_upload":
		paths := strSliceArg(input, "paths")
		pb, _ := json.Marshal(paths)
		rawDoc, err := e.CallCDP(ctx, "DOM.getDocument", map[string]any{"depth": 2})
		if err != nil {
			return "", nil, err
		}
		var doc struct {
			Root struct {
				NodeID int `json:"nodeId"`
			} `json:"root"`
		}
		_ = json.Unmarshal(rawDoc, &doc)
		qraw, err := e.CallCDP(ctx, "DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": `input[type="file"]`})
		if err != nil {
			return "", nil, err
		}
		var qres struct {
			NodeID int `json:"nodeId"`
		}
		_ = json.Unmarshal(qraw, &qres)
		if qres.NodeID == 0 {
			return "", nil, fmt.Errorf("no input[type=file] element found on page")
		}
		if _, err := e.CallCDP(ctx, "DOM.setFileInputFiles", map[string]any{"nodeId": qres.NodeID, "files": paths}); err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Attached %s to file input", string(pb)), nil, nil

	case "browser_take_screenshot":
		fmtType := strArg(input, "type")
		fname := strArg(input, "filename")
		if fmtType == "" {
			switch strings.ToLower(filepath.Ext(fname)) {
			case ".jpg", ".jpeg":
				fmtType = "jpeg"
			case ".webp":
				fmtType = "webp"
			default:
				fmtType = "png"
			}
		}
		params := map[string]any{"format": fmtType}
		if boolArg(input, "fullPage") {
			params["captureBeyondViewport"] = true
		}
		raw, err := e.CallCDP(ctx, "Page.captureScreenshot", params)
		if err != nil {
			return "", nil, err
		}
		var shot struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(raw, &shot); err != nil || shot.Data == "" {
			return "", nil, fmt.Errorf("empty screenshot data")
		}
		imgBytes, _ := base64.StdEncoding.DecodeString(shot.Data)
		if fname == "" {
			fname = fmt.Sprintf("page-%d.%s", time.Now().Unix(), fmtType)
		}
		if !filepath.IsAbs(fname) {
			fname = filepath.Join(e.workDir, fname)
		}
		_ = os.MkdirAll(filepath.Dir(fname), 0o755)
		if err := os.WriteFile(fname, imgBytes, 0o644); err != nil {
			return "", nil, err
		}
		mimeType := "image/" + fmtType
		return fmt.Sprintf("Saved screenshot to %s (%d bytes)", fname, len(imgBytes)), map[string]any{
			"path": fname, "mimeType": mimeType, "base64": shot.Data,
		}, nil

	case "browser_tabs":
		act := strArg(input, "action")
		e.mu.Lock()
		dbg := e.debugBaseURL
		curTid := e.targetID
		e.mu.Unlock()
		switch act {
		case "list":
			tabs, err := fetchTargets(dbg)
			if err != nil {
				return "", nil, err
			}
			var lines []string
			for i, t := range tabs {
				mark := " "
				if t.ID == curTid {
					mark = "*"
				}
				lines = append(lines, fmt.Sprintf("%s [%d] %s — %s", mark, i, t.Title, t.URL))
			}
			return strings.Join(lines, "\n"), map[string]any{"tabs": tabs}, nil
		case "new":
			u := strArg(input, "url")
			if u == "" {
				u = "about:blank"
			}
			raw, err := e.CallCDP(ctx, "Target.createTarget", map[string]any{"url": u})
			if err != nil {
				return "", nil, err
			}
			var cr struct {
				TargetID string `json:"targetId"`
			}
			_ = json.Unmarshal(raw, &cr)
			return "Opened tab " + cr.TargetID, map[string]any{"targetId": cr.TargetID}, nil
		case "close":
			tabs, _ := fetchTargets(dbg)
			tid := curTid
			idx := int(numArg(input, "index", -1))
			if idx >= 0 && idx < len(tabs) {
				tid = tabs[idx].ID
			}
			_, err := e.CallCDP(ctx, "Target.closeTarget", map[string]any{"targetId": tid})
			return "Closed tab " + tid, nil, err
		case "select":
			tabs, err := fetchTargets(dbg)
			if err != nil {
				return "", nil, err
			}
			idx := int(numArg(input, "index", 0))
			if idx < 0 || idx >= len(tabs) {
				return "", nil, fmt.Errorf("tab index %d out of range", idx)
			}
			_, _ = e.CallCDP(ctx, "Target.activateTarget", map[string]any{"targetId": tabs[idx].ID})
			rawList, _ := fetchTargetsRaw(dbg)
			for _, t := range rawList {
				if t.ID == tabs[idx].ID && t.WebSocketDebuggerURL != "" {
					_, _ = e.connectTarget(ctx, dbg, t.ID, t.WebSocketDebuggerURL)
					break
				}
			}
			return fmt.Sprintf("Selected tab [%d] %s", idx, tabs[idx].URL), nil, nil
		default:
			return "", nil, fmt.Errorf("unknown browser_tabs action: %s", act)
		}

	case "browser_resize":
		w, h := int(numArg(input, "width", 1280)), int(numArg(input, "height", 720))
		_, err := e.CallCDP(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
			"width": w, "height": h, "deviceScaleFactor": 1, "mobile": false,
		})
		return fmt.Sprintf("Resized viewport to %dx%d", w, h), nil, err

	case "browser_wait_for":
		want := strArg(input, "text")
		gone := strArg(input, "textGone")
		sec := numArg(input, "time", 0)
		if want == "" && gone == "" {
			if sec <= 0 {
				sec = 1
			}
			if sec > 30 {
				sec = 30
			}
			time.Sleep(time.Duration(sec * float64(time.Second)))
			return fmt.Sprintf("Waited %.1fs", sec), nil, nil
		}
		if sec <= 0 || sec > 30 {
			sec = 10
		}
		deadline := time.Now().Add(time.Duration(sec * float64(time.Second)))
		for time.Now().Before(deadline) {
			var bodyTxt string
			_ = e.Eval(ctx, "document.body ? document.body.innerText : ''", &bodyTxt)
			if want != "" && strings.Contains(bodyTxt, want) {
				return "Text appeared: " + want, nil, nil
			}
			if gone != "" && !strings.Contains(bodyTxt, gone) {
				return "Text disappeared: " + gone, nil, nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return "", nil, fmt.Errorf("timed out waiting for condition")

	case "browser_evaluate":
		fn := strArg(input, "function")
		target := strArg(input, "target")
		var expr string
		if target != "" {
			tb, _ := json.Marshal(target)
			expr = fmt.Sprintf(`(() => { %s; return (%s)(__dzFind(%s)); })()`, jsTargetLookup, fn, string(tb))
		} else {
			expr = fmt.Sprintf(`(%s)()`, fn)
		}
		var val any
		if err := e.Eval(ctx, expr, &val); err != nil {
			return "", nil, err
		}
		b, _ := json.MarshalIndent(val, "", "  ")
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), string(b)), nil, nil

	case "browser_run_code_unsafe":
		code := strArg(input, "code")
		if fn := strArg(input, "filename"); fn != "" {
			p := fn
			if !filepath.IsAbs(p) {
				p = filepath.Join(e.workDir, fn)
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return "", nil, err
			}
			code = string(raw)
		}
		var val any
		if err := e.Eval(ctx, fmt.Sprintf(`(async () => { %s })()`, code), &val); err != nil {
			return "", nil, err
		}
		b, _ := json.MarshalIndent(val, "", "  ")
		return string(b), nil, nil

	case "browser_console_messages":
		lvl := strings.ToLower(strArg(input, "level"))
		if lvl == "" {
			lvl = "info"
		}
		rank := map[string]int{"error": 4, "warning": 3, "warn": 3, "info": 2, "debug": 1}
		minRank := rank[lvl]
		e.mu.Lock()
		start := e.consoleNavIdx
		if boolArg(input, "all") {
			start = 0
		}
		var lines []string
		for i := start; i < len(e.console); i++ {
			c := e.console[i]
			if rank[c.Level] >= minRank {
				lines = append(lines, fmt.Sprintf("[%s] %s", c.Level, c.Text))
			}
		}
		e.mu.Unlock()
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), strings.Join(lines, "\n")), nil, nil

	case "browser_network_requests":
		out := formatNetworkList(e, boolArg(input, "all"), boolArg(input, "static"), strArg(input, "filter"))
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), out), nil, nil

	case "browser_network_request":
		out, err := formatNetworkOne(e, int(numArg(input, "index", 0)), strArg(input, "part"))
		if err != nil {
			return "", nil, err
		}
		return saveTextIfFilename(e.workDir, strArg(input, "filename"), out), nil, nil

	case "browser_emulate_media":
		if cs := strArg(input, "colorScheme"); cs != "" || input["colorScheme"] != nil {
			var feats []map[string]any
			if cs != "" {
				feats = append(feats, map[string]any{"name": "prefers-color-scheme", "value": cs})
			}
			if rm := strArg(input, "reducedMotion"); rm != "" {
				feats = append(feats, map[string]any{"name": "prefers-reduced-motion", "value": rm})
			}
			_, _ = e.CallCDP(ctx, "Emulation.setEmulatedMedia", map[string]any{
				"media":    strArg(input, "media"),
				"features": feats,
			})
		} else if med := strArg(input, "media"); med != "" {
			_, _ = e.CallCDP(ctx, "Emulation.setEmulatedMedia", map[string]any{"media": med})
		}
		return "Updated emulated media settings.", nil, nil

	default:
		return "", nil, fmt.Errorf("unknown browser tool: %s", name)
	}
}

type point struct{ X, Y float64 }

func (e *Engine) elementCenter(ctx context.Context, target string) (point, error) {
	tb, _ := json.Marshal(target)
	expr := fmt.Sprintf(`(() => { %s; const el = __dzFind(%s); if (!el) return null; el.scrollIntoView({block:'center', inline:'center'}); const r = el.getBoundingClientRect(); return {X: r.left + r.width/2, Y: r.top + r.height/2}; })()`, jsTargetLookup, string(tb))
	var pt *point
	if err := e.Eval(ctx, expr, &pt); err != nil || pt == nil {
		return point{}, fmt.Errorf("element not found: %s", target)
	}
	return *pt, nil
}

func findInSnapshot(snap, text, regexStr string, maxRes int) string {
	lines := strings.Split(snap, "\n")
	var re *regexp.Regexp
	if regexStr != "" {
		pat := regexStr
		if strings.HasPrefix(pat, "/") && strings.LastIndex(pat, "/") > 0 {
			last := strings.LastIndex(pat, "/")
			flags := pat[last+1:]
			pat = pat[1:last]
			if strings.Contains(flags, "i") {
				pat = "(?i)" + pat
			}
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			return "Invalid regex: " + err.Error()
		}
	}
	tl := strings.ToLower(text)
	var hits []string
	for i, ln := range lines {
		matched := false
		if re != nil {
			matched = re.MatchString(ln)
		} else if tl != "" {
			matched = strings.Contains(strings.ToLower(ln), tl)
		}
		if matched {
			from := max(0, i-1)
			to := min(len(lines), i+2)
			hits = append(hits, strings.Join(lines[from:to], "\n"))
			if maxRes > 0 && len(hits) >= maxRes {
				break
			}
		}
	}
	if len(hits) == 0 {
		return "No matching snapshot entries."
	}
	return strings.Join(hits, "\n---\n")
}

func formatNetworkList(e *Engine, all, includeStatic bool, filter string) string {
	var re *regexp.Regexp
	if filter != "" {
		re, _ = regexp.Compile(filter)
	}
	e.mu.Lock()
	start := e.networkNavIdx
	if all {
		start = 0
	}
	var lines []string
	for i := start; i < len(e.network); i++ {
		n := e.network[i]
		if !includeStatic && (n.Resource == "Image" || n.Resource == "Stylesheet" || n.Resource == "Font") && n.Status < 400 {
			continue
		}
		if re != nil && !re.MatchString(n.URL) {
			continue
		}
		lines = append(lines, fmt.Sprintf("[%d] %s %s -> %d (%s)", n.Index, n.Method, n.URL, n.Status, n.Resource))
	}
	e.mu.Unlock()
	if len(lines) == 0 {
		return "No network requests recorded."
	}
	return strings.Join(lines, "\n")
}

func formatNetworkOne(e *Engine, index int, part string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, n := range e.network {
		if n.Index == index {
			switch part {
			case "request-headers":
				b, _ := json.MarshalIndent(n.ReqHeaders, "", "  ")
				return string(b), nil
			case "request-body":
				return n.ReqBody, nil
			case "response-headers":
				b, _ := json.MarshalIndent(n.ResHeaders, "", "  ")
				return string(b), nil
			default:
				b, _ := json.MarshalIndent(n, "", "  ")
				return string(b), nil
			}
		}
	}
	return "", fmt.Errorf("network request #%d not found", index)
}
