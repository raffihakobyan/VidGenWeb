// Package subrender — рендер текста субтитров/титров в PNG чистым Go.
// Зачем: вжигание средствами ffmpeg требует libass/freetype в его сборке,
// которых нет на всех машинах; PNG-оверлей детерминирован везде (§0.4: проще).
package subrender

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"vidgen-web/internal/subtitles"
)

// Style — стиль текстового блока.
type Style struct {
	FontPath     string
	FallbackPath string // шрифт для знаков, которых нет в основном
	SizePx       int
	Color        string // "RRGGBB"
	OutlineColor string // "RRGGBB"
	OutlinePx    int
	MaxWidth     int
	LineSpacing  float64 // 0 = 1.2
}

// ParseHex разбирает "RRGGBB" (кривое → fallback).
func ParseHex(s, fallback string) color.Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		s = fallback
	}
	var v uint32
	for _, ch := range s {
		var d uint32
		switch {
		case ch >= '0' && ch <= '9':
			d = uint32(ch - '0')
		case ch >= 'a' && ch <= 'f':
			d = uint32(ch-'a') + 10
		case ch >= 'A' && ch <= 'F':
			d = uint32(ch-'A') + 10
		default:
			return ParseHex(fallback, "FFFFFF")
		}
		v = v*16 + d
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// UsableFont — можно ли рисовать этим шрифтом (файл или «файл.ttc#N»).
func UsableFont(ref string) bool { return subtitles.UsableFont(ref) }

// Render рисует многострочный блок по центру. Ширина — MaxWidth.
func Render(text string, st Style) (*image.RGBA, error) {
	if st.SizePx <= 0 {
		st.SizePx = 54
	}
	if st.MaxWidth <= 0 {
		st.MaxWidth = 800
	}
	if st.LineSpacing <= 0 {
		st.LineSpacing = 1.2
	}
	fs, err := newFontSet(st.FontPath, st.FallbackPath, 0)
	if err != nil {
		return nil, fmt.Errorf("шрифт: %w", err)
	}
	face, err := fs.face(float64(st.SizePx), font.HintingNone)
	if err != nil {
		return nil, fmt.Errorf("кегль шрифта: %w", err)
	}
	lines := wrap(face, text, st.MaxWidth)
	m := face.Metrics()
	lineH := m.Height.Ceil()
	if lineH <= 0 {
		lineH = st.SizePx
	}
	lineH = int(float64(lineH) * st.LineSpacing)
	h := lineH*len(lines) + st.OutlinePx*2 + 4
	img := image.NewRGBA(image.Rect(0, 0, st.MaxWidth, h))
	// Контур: 8 смещений.
	or_ := st.OutlinePx
	if or_ < 0 {
		or_ = 0
	}
	offsets := [][2]int{{-or_, 0}, {or_, 0}, {0, -or_}, {0, or_},
		{-or_, -or_}, {or_, -or_}, {-or_, or_}, {or_, or_}}
	draw := func(src color.Color, dx, dy int) {
		d := &font.Drawer{Dst: img, Src: image.NewUniform(src), Face: face}
		for i, ln := range lines {
			w := d.MeasureString(ln).Ceil()
			x := (st.MaxWidth - w) / 2
			y := or_ + 2 + i*lineH + m.Ascent.Ceil()
			d.Dot = fixed.P(x+dx, y+dy)
			d.DrawString(ln)
		}
	}
	if or_ > 0 {
		oc := ParseHex(st.OutlineColor, "000000")
		for _, o := range offsets {
			draw(oc, o[0], o[1])
		}
	}
	draw(ParseHex(st.Color, "FFFFFF"), 0, 0)
	return img, nil
}

// wrap переносит слова по ширине (явные \n сохраняются).
func wrap(face font.Face, text string, maxW int) []string {
	d := &font.Drawer{Face: face}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := ""
		for _, w := range words {
			try := w
			if cur != "" {
				try = cur + " " + w
			}
			if d.MeasureString(try).Ceil() > maxW && cur != "" {
				out = append(out, cur)
				cur = w
			} else {
				cur = try
			}
		}
		out = append(out, cur)
	}
	return out
}

// SavePNG пишет картинку в файл.
func SavePNG(img image.Image, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
