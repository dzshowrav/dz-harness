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

// loadImageAttachment reads an image file, returns a provider ImagePart (base64), and a compact half-block preview.
func loadImageAttachment(path string) (*provider.ImagePart, string, error) {
	mime := detectImageMIME(path)
	if mime == "" {
		return nil, "", fmt.Errorf("not an image file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	if len(raw) > 8*1024*1024 {
		return nil, "", fmt.Errorf("image exceeds 8MB limit")
	}
	part := &provider.ImagePart{
		Mime: mime,
		Data: base64.StdEncoding.EncodeToString(raw),
		Name: filepath.Base(path),
	}
	preview := renderImageHalfBlocks(raw, 24, 12)
	return part, preview, nil
}

// renderImageHalfBlocks decodes PNG/JPEG/GIF using Go stdlib and renders a truecolor Unicode half-block thumbnail.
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
