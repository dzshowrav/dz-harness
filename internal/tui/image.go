package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/provider"
	_ "golang.org/x/image/webp"
)

func detectImageMIME(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

// imageMeta captures decoded image dimensions and file size for TUI preview captions.
type imageMeta struct {
	Name   string
	Mime   string
	Width  int
	Height int
	Bytes  int
}

func formatBytesShort(n int) string {
	if n >= 1024*1024 {
		return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
	}
	if n >= 1024 {
		return fmt.Sprintf("%dKB", n/1024)
	}
	return fmt.Sprintf("%dB", n)
}

// loadImageAttachment reads a PNG/JPEG/GIF/WebP file, returns a provider ImagePart (base64), and a compact half-block preview.
func loadImageAttachment(path string) (*provider.ImagePart, string, error) {
	part, preview, _, err := loadImageAttachmentMeta(path, 24, 12)
	return part, preview, err
}

func loadImageAttachmentMeta(path string, maxCols, maxPxRows int) (*provider.ImagePart, string, imageMeta, error) {
	mime := detectImageMIME(path)
	if mime == "" {
		return nil, "", imageMeta{}, fmt.Errorf("not an image file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", imageMeta{}, err
	}
	if len(raw) > 8*1024*1024 {
		return nil, "", imageMeta{}, fmt.Errorf("image exceeds 8MB limit")
	}
	meta := imageMeta{
		Name:  filepath.Base(path),
		Mime:  mime,
		Bytes: len(raw),
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
		meta.Width = cfg.Width
		meta.Height = cfg.Height
	}
	part := &provider.ImagePart{
		Mime: mime,
		Data: base64.StdEncoding.EncodeToString(raw),
		Name: meta.Name,
	}
	preview := renderImageHalfBlocks(raw, maxCols, maxPxRows)
	return part, preview, meta, nil
}

// renderDraftImageStrip builds a compact pre-send thumbnail preview for the first attached image.
func renderDraftImageStrip(attachments []string, maxW int, pal Palette) []string {
	for _, p := range attachments {
		if detectImageMIME(p) == "" {
			continue
		}
		_, preview, meta, err := loadImageAttachmentMeta(p, 16, 8)
		if err != nil || preview == "" {
			continue
		}
		thumbLines := strings.Split(preview, "\n")
		dims := ""
		if meta.Width > 0 && meta.Height > 0 {
			dims = fmt.Sprintf("%dx%d · ", meta.Width, meta.Height)
		}
		capLine := lipgloss.NewStyle().Foreground(pal.TextMuted).Background(pal.BgElement).
			Render(fmt.Sprintf("🖼 %s  %s%s  (/attach clear)", truncateStr(meta.Name, maxInt(10, maxW-34)), dims, formatBytesShort(meta.Bytes)))
		out := make([]string, 0, len(thumbLines)+1)
		out = append(out, capLine)
		for _, tl := range thumbLines {
			out = append(out, tl)
		}
		return out
	}
	return nil
}

// renderImageHalfBlocks decodes PNG/JPEG/GIF/WebP using pure Go and renders a truecolor Unicode half-block thumbnail.
func renderImageHalfBlocks(raw []byte, maxCols, maxPxRows int) string {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || maxCols < 4 || maxPxRows < 2 {
		return ""
	}
	cols := minInt(maxCols, srcW)
	pxRows := int(float64(srcH) * float64(cols) / float64(srcW))
	if pxRows > maxPxRows {
		pxRows = maxPxRows
		cols = maxInt(2, int(float64(srcW)*float64(pxRows)/float64(srcH)))
	}
	if pxRows%2 != 0 {
		pxRows++
	}
	sampleHex := func(x, y int) lipgloss.Color {
		sx := b.Min.X + (x*srcW)/cols
		sy := b.Min.Y + (y*srcH)/pxRows
		r, g, bl, _ := img.At(sx, sy).RGBA()
		return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, bl>>8))
	}
	var rows []string
	for y := 0; y+1 < pxRows; y += 2 {
		var line strings.Builder
		for x := 0; x < cols; x++ {
			top := sampleHex(x, y)
			bot := sampleHex(x, y+1)
			line.WriteString(lipgloss.NewStyle().Foreground(top).Background(bot).Render("▀"))
		}
		rows = append(rows, line.String())
	}
	return strings.Join(rows, "\n")
}
