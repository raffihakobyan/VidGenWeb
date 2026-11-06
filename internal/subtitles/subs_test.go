package subtitles

import (
	"path/filepath"
	"strings"
	"testing"
)

const sampleSRT = `1
00:00:01,000 --> 00:00:02,500
Բարև <i>աշխարհ</i>

2
00:00:03,000 --> 00:00:04,000
Привет
мир
`

func TestParseSRT(t *testing.T) {
	segs, err := Parse("a.srt", sampleSRT)
	if err != nil || len(segs) != 2 {
		t.Fatalf("srt: %v %+v", err, segs)
	}
	if segs[0].StartTicks != 60000 || segs[0].DurTicks != 90000 {
		t.Fatalf("тайминги: %+v", segs[0])
	}
	if segs[0].Text != "Բարև աշխարհ" {
		t.Fatalf("чистка тегов: %q", segs[0].Text)
	}
}

func TestParseVTT(t *testing.T) {
	vtt := "WEBVTT\n\n00:01.000 --> 00:02.500\nHello\n"
	segs, err := Parse("a.vtt", vtt)
	if err != nil || len(segs) != 1 || segs[0].DurTicks != 90000 {
		t.Fatalf("vtt: %v %+v", err, segs)
	}
}

func TestParseASS(t *testing.T) {
	ass := "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\b1}Hi\\Nyou\n"
	segs, err := Parse("a.ass", ass)
	if err != nil || len(segs) != 1 || segs[0].Text != "Hi\nyou" {
		t.Fatalf("ass: %v %+v", err, segs)
	}
}

func TestParseCSV(t *testing.T) {
	segs, err := Parse("a.csv", "1.5,2.0,hello world\n")
	if err != nil || len(segs) != 1 || segs[0].StartTicks != 90000 || segs[0].DurTicks != 120000 {
		t.Fatalf("csv: %v %+v", err, segs)
	}
}

func TestRoundtrip(t *testing.T) {
	segs, _ := Parse("a.srt", sampleSRT)
	back, err := Parse("b.srt", FormatSRT(segs))
	if err != nil || len(back) != 2 || back[1].Text != "Привет\nмир" {
		t.Fatalf("roundtrip: %v %+v", err, back)
	}
	vttBack, err := Parse("b.vtt", FormatVTT(segs))
	if err != nil || len(vttBack) != 2 {
		t.Fatalf("vtt roundtrip: %v", err)
	}
}

func TestFormatASSHasStyle(t *testing.T) {
	segs, _ := Parse("a.srt", sampleSRT)
	ass := FormatASS(segs, ASSStyle{FontName: "Arial", SizePx: 54, Width: 1080, Height: 1920})
	if !strings.Contains(ass, "Style: Default,Arial,") || !strings.Contains(ass, "Dialogue:") {
		t.Fatalf("ass:\n%s", ass)
	}
}

func TestCPS(t *testing.T) {
	if c := CPS("1234567890", 60000); c != 10 {
		t.Fatalf("cps=%g", c)
	}
	segs, _ := Parse("a.srt", sampleSRT)
	parts := SplitByCPS(segs[0], 5)
	if len(parts) < 2 {
		t.Fatalf("не разрезалось: %+v", parts)
	}
	var sum int64
	for _, p := range parts {
		sum += p.DurTicks
	}
	if sum != segs[0].DurTicks || parts[0].StartTicks != segs[0].StartTicks {
		t.Fatalf("время не сошлось: %+v", parts)
	}
}

func TestMissingGlyphsOnSystemFont(t *testing.T) {
	fonts := ListFonts()
	if len(fonts) == 0 {
		t.Skip("шрифтов не нашлось")
	}
	// Ищем шрифт с латиницей.
	var fp string
	for _, f := range fonts {
		if miss, err := MissingGlyphs(f.Path, "Hello"); err == nil && len(miss) == 0 {
			fp = f.Path
			break
		}
	}
	if fp == "" {
		t.Skip("нет шрифта с латиницей")
	}
	// Приватная зона юникода — почти наверняка отсутствует.
	if miss, err := MissingGlyphs(fp, "A\U000F0000"); err != nil || len(miss) != 1 {
		t.Fatalf("глифы: miss=%U err=%v (шрифт %s)", miss, err, fp)
	}
	t.Logf("проверено на %s", fp)
}

// Текст с «<», запятыми, кавычками, пустой строкой и скобками переживает
// экспорт и обратный импорт во всех форматах.
func TestRoundTripKeepsText(t *testing.T) {
	segs := []Segment{
		{StartTicks: 60000, DurTicks: 60000, Text: "если x < 5, то стоп"},
		{StartTicks: 180000, DurTicks: 60000, Text: `он сказал: "да", и ушёл`},
		{StartTicks: 300000, DurTicks: 60000, Text: "Ողջույն։ {важно}"},
	}
	for name, body := range map[string]string{
		"a.srt": FormatSRT(segs), "a.vtt": FormatVTT(segs), "a.csv": FormatCSV(segs),
	} {
		got, err := Parse(name, body)
		if err != nil {
			t.Fatalf("%s: %s", name, err)
		}
		if len(got) != len(segs) {
			t.Fatalf("%s: реплик %d из %d", name, len(got), len(segs))
		}
		for i := range segs {
			if got[i].Text != segs[i].Text {
				t.Errorf("%s: реплика %d: %q, было %q", name, i+1, got[i].Text, segs[i].Text)
			}
		}
	}
	// Пустая строка внутри реплики не обрывает её при обратном чтении.
	two := []Segment{{StartTicks: 0, DurTicks: 60000, Text: "строка один\n\nстрока два"}}
	got, err := Parse("b.srt", FormatSRT(two))
	if err != nil || len(got) != 1 || got[0].Text != "строка один\nстрока два" {
		t.Fatalf("пустая строка: %+v %v", got, err)
	}
	// Тег разметки по-прежнему снимается.
	if got, _ := Parse("c.srt", "1\n00:00:01,000 --> 00:00:02,000\n<i>курсив</i> и <b>жирный</b>\n"); len(got) != 1 || got[0].Text != "курсив и жирный" {
		t.Fatalf("теги: %+v", got)
	}
	// Битая строка тайминга VTT не роняет разбор.
	if _, err := Parse("d.vtt", "WEBVTT\n\n --> 00:02.000\nтекст\n\n00:03.000 --> 00:04.000\nок\n"); err != nil {
		t.Fatalf("битый тайминг: %s", err)
	}
}

// Перекрытия снимаются, реплики с одного момента сливаются, а не теряются.
func TestUntangle(t *testing.T) {
	got := Untangle([]Segment{
		{StartTicks: 0, DurTicks: 240000, Text: "a"},
		{StartTicks: 120000, DurTicks: 240000, Text: "b"},
		{StartTicks: 120000, DurTicks: 120000, Text: "b2"},
		{StartTicks: 600000, DurTicks: 60000, Text: "c"},
	}, 1000)
	if len(got) != 3 || got[0].DurTicks != 120000 || got[1].Text != "b\nb2" || got[2].Text != "c" {
		t.Fatalf("%+v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].StartTicks < got[i-1].StartTicks+got[i-1].DurTicks {
			t.Fatalf("перекрытие осталось: %+v", got)
		}
	}
}

// ASS несёт оформление: заглавные, положение, плашку, «слов на экране» и
// выделение звучащего слова (строка Dialogue на каждое слово).
func TestFormatASSLook(t *testing.T) {
	y := 0.7
	segs := []Segment{{StartTicks: 0, DurTicks: 180000, Text: "раз два три", Words: []SegWord{
		{Text: "раз", StartTicks: 0, DurTicks: 60000}, {Text: "два", StartTicks: 60000, DurTicks: 60000},
		{Text: "три", StartTicks: 120000, DurTicks: 60000}}}}
	out := FormatASS(segs, ASSStyle{Width: 1080, Height: 1920, SizePx: 60, Uppercase: true, Bold: true,
		PosY: &y, WordsPerScreen: 2, BoxColor: "000000", BoxOpacity: 0.5, BoxPad: 12,
		ActiveColor: "FFE600", ActiveScale: 1.2})
	for _, want := range []string{
		`{\an5\pos(540,1344)}`,                     // центр по X, 70% высоты
		`{\c&H00E6FF&\fscx120\fscy120}РАЗ{\r} ДВА`, // первое слово выделено, на экране два слова
		`РАЗ {\c&H00E6FF&\fscx120\fscy120}ДВА{\r}`,
		`{\c&H00E6FF&\fscx120\fscy120}ТРИ{\r}`, // вторая «страница»
		",-1,0,0,0,100,100,0,0,3,",             // жирный + плашка (BorderStyle 3)
	} {
		if !strings.Contains(out, want) {
			t.Errorf("в ASS нет %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "Dialogue:"); n != 3 {
		t.Errorf("строк Dialogue %d, ждали 3", n)
	}
	// Без оформления — по-прежнему одна строка на реплику.
	if n := strings.Count(FormatASS(segs, ASSStyle{Width: 1080, Height: 1920}), "Dialogue:"); n != 1 {
		t.Errorf("простой экспорт: строк Dialogue %d", n)
	}
}

// Из начертаний семейства в список идёт обычное, жирное — отдельной ссылкой;
// курсив, узкие и варианты вариативных шрифтов жирным не считаются.
func TestParseFontconfigPicksRegular(t *testing.T) {
	out := strings.Join([]string{
		"Demo|Bold Italic,Жирный курсив|0|/f/Demo-BoldItalic.ttf",
		"Demo|Bold,Жирный|0|/f/Demo-Bold.ttf",
		"Demo|Condensed Bold|0|/f/Demo-CondBold.ttf",
		"Demo,Demo Regular|Regular,Обычный|0|/f/Demo.ttf",
		"Coll|Heavy,Regular|3|/f/Coll.ttc",
		"Coll|Italic|1|/f/Coll.ttc",
		"Coll|Regular|2|/f/Coll.ttc",
		"Coll|Demi Bold|4|/f/Coll.ttc",
		"Var|Regular|0|/f/Var.ttf",
		"Var|Bold|65536|/f/Var.ttf",
		"Broken|Regular|0|/f/Broken.ttf",
		"Broken|Medium|0|/f/Broken-Medium.ttf",
		"мусор без полей",
	}, "\n")
	all := func(string) bool { return true }
	got := map[string]Font{}
	for _, f := range parseFontconfig(out, all) {
		got[f.Name] = f
	}
	want := map[string]Font{
		"Demo":   {Name: "Demo", Path: "/f/Demo.ttf", Bold: "/f/Demo-Bold.ttf"},
		"Coll":   {Name: "Coll", Path: "/f/Coll.ttc#2", Bold: "/f/Coll.ttc#4"},
		"Var":    {Name: "Var", Path: "/f/Var.ttf"},
		"Broken": {Name: "Broken", Path: "/f/Broken.ttf"},
	}
	if len(got) != len(want) {
		t.Fatalf("семейств %d, ждали %d: %+v", len(got), len(want), got)
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: %+v, ждали %+v", name, got[name], w)
		}
	}
	// Обычное начертание не разбирается — берём ближайшее пригодное.
	usable := func(ref string) bool { return ref != "/f/Broken.ttf" }
	for _, f := range parseFontconfig(out, usable) {
		if f.Name == "Broken" && f.Path != "/f/Broken-Medium.ttf" {
			t.Errorf("Broken: %+v", f)
		}
	}
}

func TestSplitFontRef(t *testing.T) {
	for ref, want := range map[string]struct {
		path string
		idx  int
	}{
		"/f/A.ttf":       {"/f/A.ttf", 0},
		"/f/A.ttc#3":     {"/f/A.ttc", 3},
		"/f/My #1 Font":  {"/f/My #1 Font", 0},
		"/f/A.ttc#-1":    {"/f/A.ttc#-1", 0},
		"/f/A.ttc#":      {"/f/A.ttc#", 0},
		"/f/#5/Font.ttf": {"/f/#5/Font.ttf", 0},
	} {
		if p, i := SplitFontRef(ref); p != want.path || i != want.idx {
			t.Errorf("%q → %q, %d", ref, p, i)
		}
	}
}

// Коллекции (.ttc) — половина системных шрифтов; раньше они все считались
// непригодными.
func TestCollectionFontLoads(t *testing.T) {
	for _, f := range ListFonts() {
		path, _ := SplitFontRef(f.Path)
		if !strings.EqualFold(filepath.Ext(path), ".ttc") || !UsableFont(f.Path) {
			continue
		}
		font, err := LoadFont(f.Path)
		if err != nil || font.NumGlyphs() == 0 {
			t.Fatalf("%s (%s): %v", f.Name, f.Path, err)
		}
		if fam, err := FamilyName(f.Path); err != nil || fam == "" {
			t.Fatalf("%s: семейство %q, %v", f.Name, fam, err)
		}
		if _, err := MissingGlyphs(f.Path, "Aa"); err != nil {
			t.Fatalf("%s: глифы: %v", f.Name, err)
		}
		t.Logf("проверено на %s (%s)", f.Name, f.Path)
		return
	}
	t.Skip("коллекций шрифтов в системе нет")
}
