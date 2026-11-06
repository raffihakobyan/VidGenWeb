package subrender

// Рендер реплики по словам: плашка под блоком, выделение звучащего слова
// (цветом или своей плашкой), эффекты слова (крупнее, сдвиг) и личные правки
// отдельных слов. Раскладка считается по базовому размеру — блок не «дышит»,
// когда звучащее слово увеличивается.

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Box — плашка: цвет с прозрачностью, скругление и поля (px).
type Box struct {
	Color      color.NRGBA
	Radius     float64
	PadX, PadY float64
}

// CueStyle — стиль реплики. Все размеры — в пикселях выхода.
type CueStyle struct {
	FontPath     string
	FallbackPath string  // шрифт для знаков, которых нет в основном ("" — без запасного)
	FallbackBold float64 // утолщение знаков запасного шрифта, px (основной — настоящий жирный)
	Size         float64
	Color        color.NRGBA
	OutlineColor color.NRGBA
	Outline      float64
	Bold         float64 // утолщение начертания, px (0 — нет)
	MaxWidth     float64
	LineSpacing  float64 // 0 = 1.25
	Uppercase    bool
	Box          *Box         // плашка под блоком
	ActiveColor  *color.NRGBA // цвет звучащего слова
	ActiveBox    *Box         // плашка звучащего слова
}

// CueWord — слово реплики с личными правками.
type CueWord struct {
	Text   string
	Break  bool         // слово начинает новую строку (перенос из текста)
	Scale  float64      // множитель размера, 0 = 1
	Dx, Dy float64      // сдвиг, px
	Color  *color.NRGBA // свой цвет
}

// CueState — что на экране в данный момент.
type CueState struct {
	Words       []CueWord
	Active      int     // индекс звучащего слова, -1 — нет
	ActiveScale float64 // множитель размера звучащего, 0 = 1
	ActiveDy    float64 // сдвиг звучащего по вертикали, px
}

// Key — отпечаток состояния: одинаковые состояния рисуются один раз.
func (s CueState) Key() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%.3f|%.1f", s.Active, s.ActiveScale, s.ActiveDy)
	for _, w := range s.Words {
		c := ""
		if w.Color != nil {
			c = fmt.Sprintf("%02x%02x%02x", w.Color.R, w.Color.G, w.Color.B)
		}
		fmt.Fprintf(&b, "\x00%s|%v|%.3f|%.1f|%.1f|%s", w.Text, w.Break, w.Scale, w.Dx, w.Dy, c)
	}
	return b.String()
}

// CueRenderer рисует состояния одной реплики/дорожки одним стилем.
type CueRenderer struct {
	st      CueStyle
	font    *fontSet
	faces   map[int]font.Face
	sprites map[string]*sprite
	// spriteBytes — сколько памяти занято запомненными спрайтами.
	spriteBytes int
}

// spriteBudget — потолок памяти под запомненные спрайты слов.
const spriteBudget = 48 << 20

// sprite — готовое слово с контуром; origin — левый край на базовой линии.
type sprite struct {
	img             *image.RGBA
	ox, oy          int // положение origin внутри картинки
	adv             int // ширина слова
	ascent, descent int
}

// NewCueRenderer готовит шрифт.
func NewCueRenderer(st CueStyle) (*CueRenderer, error) {
	if st.Size < 8 {
		st.Size = 8
	}
	f, err := newFontSet(st.FontPath, st.FallbackPath, st.FallbackBold/st.Size)
	if err != nil {
		return nil, fmt.Errorf("шрифт: %w", err)
	}
	if st.LineSpacing <= 0 {
		st.LineSpacing = 1.25
	}
	if st.MaxWidth <= 0 {
		st.MaxWidth = 800
	}
	return &CueRenderer{st: st, font: f, faces: map[int]font.Face{}, sprites: map[string]*sprite{}}, nil
}

// face — гарнитура нужного кегля (сетка в четверть пикселя).
func (r *CueRenderer) face(size float64) (font.Face, error) {
	q := int(size*4 + 0.5)
	if q < 16 {
		q = 16
	}
	if f, ok := r.faces[q]; ok {
		return f, nil
	}
	f, err := r.font.face(float64(q)/4, font.HintingNone)
	if err != nil {
		return nil, fmt.Errorf("кегль шрифта: %w", err)
	}
	r.faces[q] = f
	return f, nil
}

func (r *CueRenderer) text(w CueWord) string {
	if r.st.Uppercase {
		return strings.ToUpper(w.Text)
	}
	return w.Text
}

func wordScale(w CueWord) float64 {
	if w.Scale > 0 {
		return w.Scale
	}
	return 1
}

// placed — слово после раскладки: левый край и базовая линия относительно блока.
type placed struct {
	x, base float64
	w       float64 // ширина по базовому (личному) размеру
	line    int
}

type layout struct {
	words  []placed
	w, h   float64
	lineH  []float64
	lineY  []float64 // верх строки
	ascent float64
}

// lay раскладывает слова по строкам: перенос по ширине и по явным разрывам.
func (r *CueRenderer) lay(words []CueWord) (*layout, error) {
	base, err := r.face(r.st.Size)
	if err != nil {
		return nil, err
	}
	m := base.Metrics()
	space := float64(font.MeasureString(base, " ")) / 64
	asc := float64(m.Ascent) / 64
	lineBase := (asc + float64(m.Descent)/64) * r.st.LineSpacing
	lo := &layout{ascent: asc}
	type line struct {
		idx   []int
		w     float64
		scale float64
	}
	var lines []line
	cur := line{scale: 1}
	widths := make([]float64, len(words))
	for i, w := range words {
		f, err := r.face(r.st.Size * wordScale(w))
		if err != nil {
			return nil, err
		}
		widths[i] = float64(font.MeasureString(f, r.text(w))) / 64
		add := widths[i]
		if len(cur.idx) > 0 {
			add += space
		}
		if len(cur.idx) > 0 && (w.Break || cur.w+add > r.st.MaxWidth) {
			lines = append(lines, cur)
			cur = line{scale: 1}
			add = widths[i]
		}
		cur.idx = append(cur.idx, i)
		cur.w += add
		cur.scale = math.Max(cur.scale, wordScale(w))
	}
	if len(cur.idx) > 0 {
		lines = append(lines, cur)
	}
	for _, ln := range lines {
		lo.w = math.Max(lo.w, ln.w)
	}
	lo.words = make([]placed, len(words))
	y := 0.0
	for li, ln := range lines {
		lh := lineBase * ln.scale
		lo.lineY = append(lo.lineY, y)
		lo.lineH = append(lo.lineH, lh)
		x := (lo.w - ln.w) / 2
		// Базовая линия — так, чтобы текст базового размера стоял по центру строки.
		baseline := y + (lh-lineBase)/2 + (lineBase-(asc+float64(m.Descent)/64))/2 + asc
		for _, i := range ln.idx {
			lo.words[i] = placed{x: x, base: baseline, w: widths[i], line: li}
			x += widths[i] + space
		}
		y += lh
	}
	lo.h = y
	return lo, nil
}

// Measure — размер блока вместе с плашкой (без запаса на эффекты).
func (r *CueRenderer) Measure(words []CueWord) (float64, float64, error) {
	lo, err := r.lay(words)
	if err != nil {
		return 0, 0, err
	}
	px, py := 0.0, 0.0
	if r.st.Box != nil {
		px, py = r.st.Box.PadX, r.st.Box.PadY
	}
	return lo.w + 2*px, lo.h + 2*py, nil
}

// Draw рисует состояние: блок по центру cx, верхний край (с плашкой) — top.
func (r *CueRenderer) Draw(dst *image.RGBA, s CueState, cx, top float64) error {
	if len(s.Words) == 0 {
		return nil
	}
	lo, err := r.lay(s.Words)
	if err != nil {
		return err
	}
	px, py := 0.0, 0.0
	if b := r.st.Box; b != nil {
		px, py = b.PadX, b.PadY
		fillRoundRect(dst, cx-lo.w/2-px, top, cx+lo.w/2+px, top+lo.h+2*py, b.Radius, b.Color)
	}
	x0, y0 := cx-lo.w/2, top+py
	order := make([]int, 0, len(s.Words))
	for i := range s.Words {
		if i != s.Active {
			order = append(order, i)
		}
	}
	if s.Active >= 0 && s.Active < len(s.Words) {
		order = append(order, s.Active) // звучащее — поверх соседей
	}
	for _, i := range order {
		w, p := s.Words[i], lo.words[i]
		scale, dy := wordScale(w), w.Dy
		fill := r.st.Color
		active := i == s.Active
		if active {
			if s.ActiveScale > 0 {
				scale *= s.ActiveScale
			}
			dy += s.ActiveDy
			if r.st.ActiveColor != nil {
				fill = *r.st.ActiveColor
			}
		}
		if w.Color != nil {
			fill = *w.Color
		}
		sp, err := r.sprite(r.text(w), r.st.Size*scale, fill)
		if err != nil {
			return err
		}
		// Слово масштабируется вокруг своего центра: соседи не сдвигаются.
		wcx := x0 + p.x + p.w/2 + w.Dx
		mid := y0 + p.base - (lo.ascent-descentOf(lo, r))/2 + dy
		left := wcx - float64(sp.adv)/2
		baseline := mid + float64(sp.ascent-sp.descent)/2
		if active && r.st.ActiveBox != nil {
			b := r.st.ActiveBox
			fillRoundRect(dst, left-b.PadX, baseline-float64(sp.ascent)-b.PadY,
				left+float64(sp.adv)+b.PadX, baseline+float64(sp.descent)+b.PadY, b.Radius, b.Color)
		}
		at := image.Pt(int(math.Round(left))-sp.ox, int(math.Round(baseline))-sp.oy)
		draw.Draw(dst, sp.img.Bounds().Add(at), sp.img, image.Point{}, draw.Over)
	}
	return nil
}

func descentOf(lo *layout, r *CueRenderer) float64 {
	f, err := r.face(r.st.Size)
	if err != nil {
		return 0
	}
	return float64(f.Metrics().Descent) / 64
}

// sprite рисует слово с контуром (и утолщением) один раз и запоминает.
func (r *CueRenderer) sprite(text string, size float64, fill color.NRGBA) (*sprite, error) {
	key := fmt.Sprintf("%s\x00%d\x00%02x%02x%02x%02x", text, int(size*4+0.5), fill.R, fill.G, fill.B, fill.A)
	if sp, ok := r.sprites[key]; ok {
		return sp, nil
	}
	f, err := r.face(size)
	if err != nil {
		return nil, err
	}
	m := f.Metrics()
	k := size / r.st.Size // контур и утолщение растут вместе со словом
	outline, bold := r.st.Outline*k, r.st.Bold*k
	pad := int(math.Ceil(outline+bold)) + 3
	adv := font.MeasureString(f, text).Ceil()
	asc, desc := m.Ascent.Ceil(), m.Descent.Ceil()
	// Запас по ширине: наклонные и широкие знаки выходят за advance.
	side := pad + int(size/3)
	bounds := image.Rect(0, 0, adv+2*side, asc+desc+2*pad)
	mask := image.NewAlpha(bounds)
	d := &font.Drawer{Dst: mask, Src: image.Opaque, Face: f, Dot: fixed.P(side, pad+asc)}
	d.DrawString(text)
	img := image.NewRGBA(bounds)
	if outline+bold > 0 {
		dist := distField(mask)
		if outline > 0 {
			paintNear(img, dist, r.st.OutlineColor, outline+bold)
		}
		paintNear(img, dist, fill, bold)
	}
	draw.DrawMask(img, bounds, image.NewUniform(fill), image.Point{}, mask, image.Point{}, draw.Over)
	sp := &sprite{img: img, ox: side, oy: pad + asc, adv: adv, ascent: asc, descent: desc}
	// Запас ограничен: на длинной дорожке слова не повторяются, а каждая
	// ступень эффекта — свой спрайт; без потолка час речи занимал гигабайты.
	// Соседние состояния рисуют одни и те же слова, так что сброс дёшев.
	if r.spriteBytes += len(img.Pix); r.spriteBytes > spriteBudget {
		r.sprites = map[string]*sprite{}
		r.spriteBytes = len(img.Pix)
	}
	r.sprites[key] = sp
	return sp, nil
}

// fillRoundRect заливает скруглённый прямоугольник со сглаживанием краёв.
func fillRoundRect(dst *image.RGBA, x0, y0, x1, y1, radius float64, c color.NRGBA) {
	if c.A == 0 || x1 <= x0 || y1 <= y0 {
		return
	}
	hw, hh := (x1-x0)/2, (y1-y0)/2
	radius = math.Max(0, math.Min(radius, math.Min(hw, hh)))
	cx, cy := x0+hw, y0+hh
	b := image.Rect(int(math.Floor(x0))-1, int(math.Floor(y0))-1, int(math.Ceil(x1))+1, int(math.Ceil(y1))+1).Intersect(dst.Bounds())
	sa := float64(c.A) / 255
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			qx := math.Abs(float64(x)+0.5-cx) - (hw - radius)
			qy := math.Abs(float64(y)+0.5-cy) - (hh - radius)
			dist := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - radius
			cov := 0.5 - dist
			if cov <= 0 {
				continue
			}
			if cov > 1 {
				cov = 1
			}
			a := sa * cov
			i := dst.PixOffset(x, y)
			p := dst.Pix[i : i+4 : i+4]
			// Источник поверх приёмника (приёмник — с предумноженной альфой).
			p[0] = uint8(float64(c.R)*a + float64(p[0])*(1-a) + 0.5)
			p[1] = uint8(float64(c.G)*a + float64(p[1])*(1-a) + 0.5)
			p[2] = uint8(float64(c.B)*a + float64(p[2])*(1-a) + 0.5)
			p[3] = uint8(255*a + float64(p[3])*(1-a) + 0.5)
		}
	}
}

// NRGBA разбирает "RRGGBB" с прозрачностью 0..1 (кривое → fallback).
func NRGBA(hex, fallback string, opacity float64) color.NRGBA {
	r, g, b, _ := ParseHex(hex, fallback).RGBA()
	if opacity < 0 {
		opacity = 0
	}
	if opacity > 1 {
		opacity = 1
	}
	return color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(opacity*255 + 0.5)}
}

// SavePNGFast пишет картинку быстро (скорость важнее размера: файлы временные).
func SavePNGFast(img image.Image, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// Через буфер: кодировщик пишет мелкими кусками, и без него треть времени
	// уходила на системные вызовы.
	w := bufio.NewWriterSize(f, 256<<10)
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(w, img); err != nil {
		return err
	}
	return w.Flush()
}
