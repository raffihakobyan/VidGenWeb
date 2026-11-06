package subrender

import (
	"image"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"vidgen-web/internal/subtitles"
)

// fontSet — основной шрифт и запасной для знаков, которых в основном нет.
// У армянских шрифтов системы нет цифр и пунктуации, у многих латинских —
// армянского и кириллицы: без запасного такие знаки молча пропадали.
// Запасной читается с диска только при первой нехватке.
type fontSet struct {
	main    *sfnt.Font
	altPath string
	// altBold — утолщение знаков запасного шрифта, px на 1 px кегля. Нужно,
	// когда основной шрифт — настоящий жирный: у запасного жирного начертания
	// обычно нет, и его знаки рядом смотрелись бы тощими.
	altBold float64
	alt     *sfnt.Font
	altDone bool
	buf     sfnt.Buffer
	has     map[rune]bool
	hasAlt  map[rune]bool
}

func newFontSet(path, fallback string, altBold float64) (*fontSet, error) {
	f, err := subtitles.LoadFont(path)
	if err != nil {
		return nil, err
	}
	if fallback == path {
		fallback = ""
	}
	return &fontSet{main: f, altPath: fallback, altBold: altBold,
		has: map[rune]bool{}, hasAlt: map[rune]bool{}}, nil
}

// inMain — есть ли знак в основном шрифте.
func (s *fontSet) inMain(r rune) bool {
	ok, seen := s.has[r]
	if !seen {
		gi, err := s.main.GlyphIndex(&s.buf, r)
		ok = err == nil && gi != 0
		s.has[r] = ok
	}
	return ok
}

// inAlt — есть ли знак в запасном шрифте.
func (s *fontSet) inAlt(r rune) bool {
	ok, seen := s.hasAlt[r]
	if !seen {
		if af := s.altFont(); af != nil {
			gi, err := af.GlyphIndex(&s.buf, r)
			ok = err == nil && gi != 0
		}
		s.hasAlt[r] = ok
	}
	return ok
}

func (s *fontSet) altFont() *sfnt.Font {
	if !s.altDone {
		s.altDone = true
		if s.altPath != "" {
			s.alt, _ = subtitles.LoadFont(s.altPath)
		}
	}
	return s.alt
}

// face — гарнитура кегля size.
func (s *fontSet) face(size float64, hinting font.Hinting) (font.Face, error) {
	opts := &opentype.FaceOptions{Size: size, DPI: 72, Hinting: hinting}
	main, err := opentype.NewFace(s.main, opts)
	if err != nil {
		return nil, err
	}
	return &fallbackFace{set: s, main: main, opts: opts, embolden: s.altBold * size}, nil
}

// fallbackFace — font.Face, который берёт знак из основного шрифта, а если
// его там нет — из запасного. Знак, которого нет нигде (эмодзи: цветные
// шрифты рисовать не умеем), пропускается — без него в кадре стоял пустой
// прямоугольник. Метрики строки — основного.
type fallbackFace struct {
	set      *fontSet
	main     font.Face
	alt      font.Face
	opts     *opentype.FaceOptions
	embolden float64 // радиус утолщения знаков запасного шрифта, px
}

// pick — гарнитура для знака; nil — знака нет ни в одном шрифте.
func (f *fallbackFace) pick(r rune) font.Face {
	if f.set.inMain(r) {
		return f.main
	}
	if !f.set.inAlt(r) {
		return nil
	}
	if f.alt == nil {
		alt, err := opentype.NewFace(f.set.altFont(), f.opts)
		if err != nil {
			return nil
		}
		f.alt = alt
	}
	return f.alt
}

func (f *fallbackFace) Close() error {
	if f.alt != nil {
		_ = f.alt.Close()
	}
	return f.main.Close()
}

func (f *fallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	face := f.pick(r)
	if face == nil {
		return image.Rectangle{}, nil, image.Point{}, 0, false
	}
	dr, mask, maskp, adv, ok := face.Glyph(dot, r)
	if ok && face != f.main && f.embolden >= 0.5 {
		dr, mask, maskp = dilate(dr, mask, maskp, f.embolden)
	}
	return dr, mask, maskp, adv, ok
}

// dilate утолщает знак: каждая точка маски расползается кругом радиуса rad.
func dilate(dr image.Rectangle, mask image.Image, maskp image.Point, rad float64) (image.Rectangle, image.Image, image.Point) {
	n := int(math.Ceil(rad))
	w, h := dr.Dx(), dr.Dy()
	if n <= 0 || w <= 0 || h <= 0 {
		return dr, mask, maskp
	}
	out := image.NewAlpha(image.Rect(0, 0, w+2*n, h+2*n))
	// Смещения круга считаем один раз.
	var offs []image.Point
	lim := (rad + 0.3) * (rad + 0.3)
	for dy := -n; dy <= n; dy++ {
		for dx := -n; dx <= n; dx++ {
			if float64(dx*dx+dy*dy) <= lim {
				offs = append(offs, image.Pt(dx, dy))
			}
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, _, _, a16 := mask.At(maskp.X+x, maskp.Y+y).RGBA()
			a := uint8(a16 >> 8)
			if a == 0 {
				continue
			}
			for _, o := range offs {
				i := out.PixOffset(x+n+o.X, y+n+o.Y)
				if out.Pix[i] < a {
					out.Pix[i] = a
				}
			}
		}
	}
	return dr.Inset(-n), out, image.Point{}
}

func (f *fallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if face := f.pick(r); face != nil {
		return face.GlyphBounds(r)
	}
	return fixed.Rectangle26_6{}, 0, false
}

func (f *fallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if face := f.pick(r); face != nil {
		return face.GlyphAdvance(r)
	}
	return 0, false
}

func (f *fallbackFace) Kern(r0, r1 rune) fixed.Int26_6 {
	if a := f.pick(r0); a != nil && a == f.pick(r1) {
		return a.Kern(r0, r1)
	}
	return 0
}

func (f *fallbackFace) Metrics() font.Metrics { return f.main.Metrics() }
