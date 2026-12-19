package tools

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/provider"
)

const (
	maxToolInlineBytes = 10 * 1024 * 1024 // 10 MB cap for image/PDF base64 attachment
	maxShellInlineBytes = 48 * 1024       // 48 KB inline cap before spilling full output to disk
	maxShellInlineLines = 1500
)

func detectMediaMIME(fp string, head []byte) (mime string, isImage bool, isPDF bool) {
	ext := strings.ToLower(filepath.Ext(fp))
	switch ext {
	case ".png":
		return "image/png", true, false
	case ".jpg", ".jpeg":
		return "image/jpeg", true, false
	case ".gif":
		return "image/gif", true, false
	case ".webp":
		return "image/webp", true, false
	case ".bmp":
		return "image/bmp", true, false
	case ".pdf":
		return "application/pdf", false, true
	}
	if len(head) >= 8 && bytes.Equal(head[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return "image/png", true, false
	}
	if len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff {
		return "image/jpeg", true, false
	}
	if len(head) >= 6 && (bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))) {
		return "image/gif", true, false
	}
	if len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return "image/webp", true, false
	}
	if len(head) >= 5 && bytes.Equal(head[:5], []byte("%PDF-")) {
		return "application/pdf", false, true
	}
	return "", false, false
}

func isLikelyBinary(data []byte) bool {
	limit := len(data)
	if limit > 2048 {
		limit = 2048
	}
	for i := 0; i < limit; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}

func readMediaOrText(ctx context.Context, fp string, data []byte, offset, limit int) (string, map[string]any, error) {
	mime, isImg, isPDF := detectMediaMIME(fp, data)
	meta := map[string]any{"filePath": fp}

	if isImg {
		if len(data) > maxToolInlineBytes {
			return "", nil, fmt.Errorf("image %s exceeds %d MB inline limit (%d bytes)", fp, maxToolInlineBytes/(1024*1024), len(data))
		}
		meta["mime"] = mime
		meta["bytes"] = len(data)
		meta["images"] = []provider.ImagePart{{Mime: mime, Data: base64.StdEncoding.EncodeToString(data)}}
		return fmt.Sprintf("Loaded image %s (%s, %d bytes) as multimodal attachment.", fp, mime, len(data)), meta, nil
	}

	if isPDF {
		extracted := extractPDFText(ctx, fp, data)
		meta["mime"] = mime
		meta["bytes"] = len(data)
		if len(data) <= 5*1024*1024 {
			meta["images"] = []provider.ImagePart{{Mime: mime, Data: base64.StdEncoding.EncodeToString(data)}}
		}
		if strings.TrimSpace(extracted) == "" {
			return fmt.Sprintf("Loaded PDF %s (%d bytes). No extractable plain text found; attached natively when supported by the model.", fp, len(data)), meta, nil
		}
		sliced, total := sliceLines(extracted, offset, limit)
		meta["lines"] = total
		return fmt.Sprintf("PDF %s (%d bytes, %d extracted lines):\n%s", fp, len(data), total, sliced), meta, nil
	}

	if isLikelyBinary(data) {
		return "", nil, fmt.Errorf("cannot read binary file %s (%d bytes)", fp, len(data))
	}

	sliced, total := sliceLines(string(data), offset, limit)
	meta["lines"] = total
	return sliced, meta, nil
}

func sliceLines(text string, offset, limit int) (string, int) {
	lines := strings.Split(text, "\n")
	if offset < 1 {
		offset = 1
	}
	if limit <= 0 {
		limit = 2000
	}
	start := offset - 1
	if start > len(lines) {
		start = len(lines)
	}
	end := start + limit
	if end > len(lines) {
		end = len(lines)
	}
	var b strings.Builder
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
	}
	return b.String(), len(lines)
}

func extractPDFText(ctx context.Context, fp string, data []byte) string {
	if pdftotext, err := exec.LookPath("pdftotext"); err == nil {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cctx, pdftotext, "-layout", "-nopgbrk", fp, "-")
		if out, err := cmd.Output(); err == nil && len(bytes.TrimSpace(out)) > 0 {
			return string(out)
		}
	}
	// Pure-Go fallback: inspect uncompressed + FlateDecode PDF streams for BT..ET Tj/TJ strings.
	var texts []string
	extractPDFStreams(data, &texts)
	if len(texts) == 0 {
		extractPDFLiteralStrings(data, &texts)
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

var (
	rePDFStream  = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	rePDFTextObj = regexp.MustCompile(`(?s)BT\b(.*?)\bET\b`)
	rePDFLit     = regexp.MustCompile(`\(([^()\\]*(?:\\.[^()\\]*)*)\)`)
)

func extractPDFStreams(data []byte, out *[]string) {
	for _, m := range rePDFStream.FindAllSubmatch(data, -1) {
		raw := m[1]
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			if dec, err := io.ReadAll(io.LimitReader(zr, 4*1024*1024)); err == nil {
				extractPDFLiteralStrings(dec, out)
			}
			_ = zr.Close()
			continue
		}
		extractPDFLiteralStrings(raw, out)
	}
}

func extractPDFLiteralStrings(chunk []byte, out *[]string) {
	blocks := rePDFTextObj.FindAllSubmatch(chunk, -1)
	if len(blocks) == 0 {
		return
	}
	for _, b := range blocks {
		var line strings.Builder
		for _, sm := range rePDFLit.FindAllSubmatch(b[1], -1) {
			s := unescapePDFString(string(sm[1]))
			if s != "" {
				line.WriteString(s)
			}
		}
		if t := strings.TrimSpace(line.String()); t != "" {
			*out = append(*out, t)
		}
	}
}

func unescapePDFString(s string) string {
	r := strings.NewReplacer(`\\`, `\`, `\(`, `(`, `\)`, `)`, `\n`, "\n", `\r`, " ", `\t`, "\t")
	return r.Replace(s)
}

func spillShellOutput(out string) (trimmed string, outputFile string, truncated bool) {
	lines := strings.Count(out, "\n") + 1
	if len(out) <= maxShellInlineBytes && lines <= maxShellInlineLines {
		return out, "", false
	}
	dir := filepath.Join(os.TempDir(), "dz-harness", "tool-output")
	_ = os.MkdirAll(dir, 0o755)
	savedPath := filepath.Join(dir, fmt.Sprintf("shell_%d.log", time.Now().UnixNano()))
	if err := os.WriteFile(savedPath, []byte(out), 0o644); err != nil {
		savedPath = ""
	}
	const headBytes = 16 * 1024
	const tailBytes = 16 * 1024
	var head, tail string
	if len(out) > headBytes+tailBytes {
		head = out[:headBytes]
		tail = out[len(out)-tailBytes:]
	} else {
		// Triggered due to line count threshold rather than byte length.
		lineSlice := strings.Split(out, "\n")
		if len(lineSlice) > 400 {
			head = strings.Join(lineSlice[:200], "\n")
			tail = strings.Join(lineSlice[len(lineSlice)-200:], "\n")
		} else {
			return out, "", false
		}
	}
	hint := fmt.Sprintf("\n\n... [%d total bytes, %d lines truncated", len(out), lines)
	if savedPath != "" {
		hint += fmt.Sprintf("; full output saved to %s — use read/grep to inspect", savedPath)
	}
	hint += "] ...\n\n"
	return head + hint + tail, savedPath, true
}

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style|noscript|svg|head)\b[^>]*>.*?</(script|style|noscript|svg|head)>`)
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	rePreBlock    = regexp.MustCompile(`(?is)<pre\b[^>]*>(.*?)</pre>`)
	reCodeInline  = regexp.MustCompile(`(?is)<code\b[^>]*>(.*?)</code>`)
	reHeading     = regexp.MustCompile(`(?is)<h([1-6])\b[^>]*>(.*?)</h[1-6]>`)
	reAnchor      = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`)
	reListItem    = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	reBlockTag    = regexp.MustCompile(`(?is)</?(p|div|section|article|blockquote|tr|table|ul|ol|header|footer|nav|main|hr|br)\b[^>]*>`)
	reStrong      = regexp.MustCompile(`(?is)<(strong|b)\b[^>]*>(.*?)</(strong|b)>`)
	reEm          = regexp.MustCompile(`(?is)<(em|i)\b[^>]*>(.*?)</(em|i)>`)
	reAnyTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiNL     = regexp.MustCompile(`\n{3,}`)
)

func htmlToMarkdown(raw string) string {
	s := reHTMLComment.ReplaceAllString(raw, "")
	s = reScriptStyle.ReplaceAllString(s, "")
	s = rePreBlock.ReplaceAllStringFunc(s, func(m string) string {
		sub := rePreBlock.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		code := html.UnescapeString(reAnyTag.ReplaceAllString(sub[1], ""))
		return "\n```\n" + strings.TrimSpace(code) + "\n```\n"
	})
	s = reCodeInline.ReplaceAllString(s, "`$1`")
	s = reHeading.ReplaceAllStringFunc(s, func(m string) string {
		sub := reHeading.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		level := int(sub[1][0] - '0')
		if level < 1 || level > 6 {
			level = 2
		}
		title := strings.TrimSpace(reAnyTag.ReplaceAllString(sub[2], ""))
		if title == "" {
			return ""
		}
		return "\n" + strings.Repeat("#", level) + " " + title + "\n"
	})
	s = reAnchor.ReplaceAllStringFunc(s, func(m string) string {
		sub := reAnchor.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		href := strings.TrimSpace(sub[1])
		label := strings.TrimSpace(reAnyTag.ReplaceAllString(sub[2], ""))
		if label == "" {
			return href
		}
		if strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "#") {
			return label
		}
		return fmt.Sprintf("[%s](%s)", label, href)
	})
	s = reStrong.ReplaceAllString(s, "**$2**")
	s = reEm.ReplaceAllString(s, "*$2*")
	s = reListItem.ReplaceAllString(s, "\n- $1")
	s = reBlockTag.ReplaceAllString(s, "\n")
	s = reAnyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)

	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		cleaned = append(cleaned, strings.TrimSpace(line))
	}
	out := strings.Join(cleaned, "\n")
	out = reMultiNL.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}
