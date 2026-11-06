package preview

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"testing"
	"time"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/subrender"
	"vidgen-web/internal/subtitles"
	"vidgen-web/internal/timeline"
)

// subDoc: синий фон 360×640, одна реплика из четырёх слов на 4 секунды.
func subDoc(t *testing.T) (*projects.Document, map[string]*store.Asset) {
	t.Helper()
	doc, assets := composeDoc(t)
	if _, _, err := ResolveFontFile(nil); err != nil {
		t.Skip("нет пригодного шрифта")
	}
	doc.Project.Width, doc.Project.Height = 360, 640
	doc.Project.Background = "0000FF"
	doc.Sequences[0].Tracks[0].Clips = nil
	doc.Sequences[0].Tracks[2].Clips = []projects.Clip{{
		ID: "S", Kind: projects.ClipSubtitle, Name: "s", Text: "one two three four",
		Range: timeline.Range{Start: T(0), Dur: T(240000)}, SourceIn: T(0), Speed: "1/1", Opacity: 1, Gain: 1,
		Words: []projects.CueWord{{Text: "one", Start: 0, Dur: 60000}, {Text: "two", Start: 60000, Dur: 60000},
			{Text: "three", Start: 120000, Dur: 60000}, {Text: "four", Start: 180000, Dur: 60000}},
	}}
	return doc, assets
}

func subFrame(t *testing.T, doc *projects.Document, assets map[string]*store.Asset, tick int64) image.Image {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	jpg, warns, err := RenderFrame(ctx, "", doc, &doc.Sequences[0], tick, 360, assets, false, t.TempDir())
	if err != nil {
		t.Fatalf("кадр на %d: %s (warn: %v)", tick, err, warns)
	}
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// count считает точки, подходящие под условие, и их центр по горизонтали.
func count(img image.Image, match func(r, g, b uint32) bool) (n int, meanX float64) {
	bd := img.Bounds()
	var sum int
	for y := bd.Min.Y; y < bd.Max.Y; y++ {
		for x := bd.Min.X; x < bd.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if match(r>>8, g>>8, b>>8) {
				n++
				sum += x
			}
		}
	}
	if n > 0 {
		meanX = float64(sum) / float64(n)
	}
	return
}

func isYellow(r, g, b uint32) bool { return r > 200 && g > 180 && b < 110 }
func isWhite(r, g, b uint32) bool  { return r > 215 && g > 215 && b > 215 }
func isRed(r, g, b uint32) bool    { return r > 180 && g < 90 && b < 90 }

// Звучащее слово подсвечивается, и подсветка идёт по словам вслед за временем.
func TestSubtitleActiveWordMoves(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60,
		Active: &projects.SubActive{Mode: "color", Color: "FFE600"}}
	n1, x1 := count(subFrame(t, doc, assets, 30000), isYellow)
	n4, x4 := count(subFrame(t, doc, assets, 210000), isYellow)
	if n1 < 30 || n4 < 30 {
		t.Fatalf("подсветки нет: первое слово %d точек, четвёртое %d", n1, n4)
	}
	if x4-x1 < 60 {
		t.Fatalf("подсветка не сместилась вправо: %.0f → %.0f", x1, x4)
	}
	// Без выделения жёлтого нет вовсе.
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60}
	if n, _ := count(subFrame(t, doc, assets, 30000), isYellow); n > 5 {
		t.Fatalf("жёлтое без выделения: %d точек", n)
	}
}

// «Слов на экране»: показывается только текущая страница слов.
func TestSubtitleWordsPerScreen(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60}
	all, _ := count(subFrame(t, doc, assets, 30000), isWhite)
	doc.Sequences[0].Subtitle.WordsPerScreen = 1
	one, _ := count(subFrame(t, doc, assets, 30000), isWhite)
	if one == 0 || float64(one) > float64(all)*0.6 {
		t.Fatalf("одно слово должно занимать заметно меньше, чем четыре: %d против %d", one, all)
	}
}

// Плашка под блоком и своя плашка звучащего слова.
func TestSubtitleBoxes(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60,
		Box: &projects.SubBox{Color: "FF0000", Opacity: 1, Radius: 20, PadX: 20, PadY: 12}}
	red, _ := count(subFrame(t, doc, assets, 30000), isRed)
	if red < 2000 {
		t.Fatalf("плашки не видно: красных точек %d", red)
	}
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60,
		Active: &projects.SubActive{Mode: "box", BoxColor: "FF0000", BoxOpacity: 1, BoxRadius: 10}}
	n1, x1 := count(subFrame(t, doc, assets, 30000), isRed)
	n4, x4 := count(subFrame(t, doc, assets, 210000), isRed)
	if n1 < 300 || n4 < 300 || x4-x1 < 60 {
		t.Fatalf("плашка слова: %d точек на %.0f → %d точек на %.0f", n1, x1, n4, x4)
	}
}

// Личная правка слова: свой цвет виден независимо от того, звучит ли оно.
func TestSubtitleWordOverride(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60}
	doc.Sequences[0].Tracks[2].Clips[0].Words[3].Color = "FFE600"
	doc.Sequences[0].Tracks[2].Clips[0].Words[3].Scale = 1.5
	if n, _ := count(subFrame(t, doc, assets, 30000), isYellow); n < 60 {
		t.Fatalf("своего цвета слова не видно: %d точек", n)
	}
}

// Сегмент с подсветкой собирается одним потоком и держит состояния по времени.
func TestSubtitleSegmentStates(t *testing.T) {
	doc, _ := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60, WordsPerScreen: 2,
		Active: &projects.SubActive{Mode: "color", Color: "FFE600", Effect: "pop"}}
	b := &builder{seq: &doc.Sequences[0], W: 360, H: 640, fps: 30}
	cues := []*projects.Clip{&doc.Sequences[0].Tracks[2].Clips[0]}
	states := b.cueStates(cues, doc.Sequences[0].Subtitle, 640.0/1080, 0, 240000)
	if len(states) < 8 {
		t.Fatalf("состояний %d: ждали по ступеням эффекта на каждое слово", len(states))
	}
	for i, s := range states {
		if s.e <= s.s || (i > 0 && s.s != states[i-1].e) {
			t.Fatalf("состояния идут не встык: %+v", states)
		}
		if len(s.state.Words) != 2 {
			t.Fatalf("на экране %d слов, ждали 2", len(s.state.Words))
		}
	}
	if states[0].s != 0 || states[len(states)-1].e != 240000 {
		t.Fatalf("реплика покрыта не целиком: %d..%d", states[0].s, states[len(states)-1].e)
	}
}

// У армянских шрифтов системы нет цифр и пунктуации: знак, которого нет в
// основном шрифте, рисуется запасным, а не пропадает.
func TestSubtitleFallbackFont(t *testing.T) {
	var narrow string // шрифт с армянским, но без цифр
	for _, f := range subtitles.ListFonts() {
		if subtitles.UsableFont(f.Path) && subtitles.Covers(f.Path, "Աա") && !subtitles.Covers(f.Path, "5") {
			narrow = f.Path
			break
		}
	}
	if narrow == "" {
		t.Skip("нет шрифта с армянским без цифр")
	}
	fallback := FallbackFontFile(narrow)
	if fallback == "" || !subtitles.Covers(fallback, "5") {
		t.Skipf("нет запасного шрифта с цифрами (%q)", fallback)
	}
	ink := func(main, fb, text string) int {
		rnd, err := subrender.NewCueRenderer(subrender.CueStyle{
			FontPath: main, FallbackPath: fb, Size: 64, MaxWidth: 900,
			Color: subrender.NRGBA("FFFFFF", "FFFFFF", 1), OutlineColor: subrender.NRGBA("000000", "000000", 1),
		})
		if err != nil {
			t.Fatal(err)
		}
		st := subrender.CueState{Words: []subrender.CueWord{{Text: text}}, Active: -1}
		w, h, err := rnd.Measure(st.Words)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, int(w)+40, int(h)+40))
		if err := rnd.Draw(img, st, float64(img.Bounds().Dx())/2, 20); err != nil {
			t.Fatal(err)
		}
		n := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 128 && img.Pix[i-1] > 200 {
				n++
			}
		}
		return n
	}
	// Эталон — те же цифры самим запасным шрифтом; без запасного вместо цифр
	// рисуются «квадратики» основного.
	with, without, want := ink(narrow, fallback, "555"), ink(narrow, "", "555"), ink(fallback, "", "555")
	if with != want || with == without {
		t.Fatalf("цифры нарисованы не запасным шрифтом: %d точек, эталон %d, без запасного %d", with, want, without)
	}
	if miss, err := subtitles.MissingGlyphsIn("Աա 5", narrow, fallback); err != nil || len(miss) != 0 {
		t.Fatalf("с запасным шрифтом знаков хватает: %q %v", string(miss), err)
	}
	if miss, _ := subtitles.MissingGlyphsIn("Աա 5", narrow, ""); len(miss) != 1 {
		t.Fatalf("без запасного цифры нет: %q", string(miss))
	}
	t.Logf("основной %s, запасной %s", narrow, fallback)
}

// Знак, которого нет ни в одном шрифте (эмодзи — цветные шрифты рисовать не
// умеем), пропускается, а не рисуется пустым прямоугольником.
func TestSubtitleUnknownGlyphSkipped(t *testing.T) {
	main, _, err := ResolveFontFile(nil)
	if err != nil {
		t.Skip(err)
	}
	const fire = "\U0001F525"
	if miss, _ := subtitles.MissingGlyphsIn(fire, main, FallbackFontFile(main)); len(miss) == 0 {
		t.Skip("в шрифте нашёлся эмодзи")
	}
	rnd, err := subrender.NewCueRenderer(subrender.CueStyle{
		FontPath: main, FallbackPath: FallbackFontFile(main), Size: 64, MaxWidth: 900,
		Color: subrender.NRGBA("FFFFFF", "FFFFFF", 1), OutlineColor: subrender.NRGBA("000000", "000000", 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	width := func(text string) float64 {
		w, _, err := rnd.Measure([]subrender.CueWord{{Text: text}})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if plain, with := width("OK"), width("OK"+fire); with != plain {
		t.Fatalf("неизвестный знак занял место: %.1f против %.1f", with, plain)
	}
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	if err := rnd.Draw(img, subrender.CueState{Words: []subrender.CueWord{{Text: fire}}, Active: -1}, 150, 20); err != nil {
		t.Fatal(err)
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			t.Fatal("вместо неизвестного знака что-то нарисовано")
		}
	}
}

// Контур 0 — «без контура», а не умолчание; незаданный — 2 px.
func TestSubtitleOutlineZero(t *testing.T) {
	zero := 0
	if got := cueStyle(&projects.SubStyle{Outline: &zero}, 1080, 1, "x").Outline; got != 0 {
		t.Errorf("контур 0 → %.1f", got)
	}
	if got := cueStyle(&projects.SubStyle{}, 1080, 1, "x").Outline; got != 2 {
		t.Errorf("контур по умолчанию → %.1f", got)
	}
}

// Цвет звучащего слова согласован с режимом: «цветом» без выбранного цвета —
// жёлтый, без выделения — никакого (остаётся один эффект).
func TestSubtitleActiveColorFollowsMode(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60, Active: &projects.SubActive{Mode: "color"}}
	if n, _ := count(subFrame(t, doc, assets, 30000), isYellow); n < 50 {
		t.Errorf("режим «цветом» без цвета: жёлтых точек %d", n)
	}
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60,
		Active: &projects.SubActive{Color: "FFE600", Effect: "zoom"}}
	if n, _ := count(subFrame(t, doc, assets, 30000), isYellow); n > 0 {
		t.Errorf("без выделения слово покрашено: жёлтых точек %d", n)
	}
}

// Временная папка может быть относительной (-data ./x): список кадров
// субтитров ссылается на картинки по имени, а не по пути от текущей папки.
func TestSubtitleRelativeTmpDir(t *testing.T) {
	doc, assets := subDoc(t)
	doc.Sequences[0].Subtitle = &projects.SubStyle{SizePx: 60}
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("rel/frame-1", 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, _, err := RenderFrame(ctx, "", doc, &doc.Sequences[0], 30000, 360, assets, false, "rel/frame-1"); err != nil {
		t.Fatalf("кадр с относительной временной папкой: %s", err)
	}
}
