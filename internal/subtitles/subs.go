// Package subtitles — субтитры (§8): парсинг/форматирование SRT/VTT/ASS/CSV,
// разбивка по символам в секунду. Время — базовые тики.
package subtitles

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Base — тиков в секунде (совпадает с timeline.BaseTimescale).
const Base = 60000

// Segment — реплика.
type Segment struct {
	StartTicks int64
	DurTicks   int64
	Text       string // строки через \n
	Approx     bool   // тайминги приблизительные (§8)
	// Words — слова реплики с таймингами от её начала (если их дал
	// распознаватель): для подсветки звучащего слова.
	Words []SegWord
}

// SegWord — слово реплики: текст и время от начала реплики (базовые тики).
type SegWord struct {
	Text       string
	StartTicks int64
	DurTicks   int64
}

// Parse разбирает субтитры по расширению: srt|vtt|ass|ssa|csv.
func Parse(name, data string) ([]Segment, error) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".srt"):
		return parseSRT(data)
	case strings.HasSuffix(lower, ".vtt"):
		return parseVTT(data)
	case strings.HasSuffix(lower, ".ass") || strings.HasSuffix(lower, ".ssa"):
		return parseASS(data)
	case strings.HasSuffix(lower, ".csv"):
		return parseCSV(data)
	default:
		return nil, fmt.Errorf("неизвестный формат %q: нужны srt, vtt, ass или csv", name)
	}
}

// blocks режет текст на блоки пустыми строками.
func blocks(data string) []string {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	var out []string
	for _, b := range strings.Split(data, "\n\n") {
		if b = strings.TrimSpace(b); b != "" {
			out = append(out, b)
		}
	}
	return out
}

// parseTS понимает "01:02:03,456" / "01:02:03.456" / "02:03.456".
func parseTS(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("время %q", s)
	}
	var h, m int64
	var sec float64
	var err error
	if len(parts) == 3 {
		if h, err = strconv.ParseInt(parts[0], 10, 64); err != nil {
			return 0, fmt.Errorf("время %q", s)
		}
		parts = parts[1:]
	}
	if m, err = strconv.ParseInt(parts[0], 10, 64); err != nil {
		return 0, fmt.Errorf("время %q", s)
	}
	if sec, err = strconv.ParseFloat(parts[1], 64); err != nil {
		return 0, fmt.Errorf("время %q", s)
	}
	return int64((float64(h*3600+m*60)+sec)*Base + 0.5), nil
}

func parseSRT(data string) ([]Segment, error) {
	var out []Segment
	for _, b := range blocks(data) {
		lines := strings.SplitN(b, "\n", 3)
		if len(lines) < 3 {
			continue
		}
		se := strings.Split(lines[1], "-->")
		if len(se) != 2 {
			continue
		}
		start, err1 := parseTS(se[0])
		end, err2 := parseTS(se[1])
		if err1 != nil || err2 != nil || end <= start {
			continue
		}
		out = append(out, Segment{StartTicks: start, DurTicks: end - start,
			Text: cleanText(lines[2])})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в SRT не нашлось реплик")
	}
	return out, nil
}

func parseVTT(data string) ([]Segment, error) {
	data = strings.TrimSpace(data)
	if !strings.HasPrefix(data, "WEBVTT") {
		return nil, fmt.Errorf("VTT должен начинаться с WEBVTT")
	}
	var out []Segment
	for _, b := range blocks(data) {
		if strings.HasPrefix(b, "WEBVTT") || strings.HasPrefix(b, "NOTE") {
			continue
		}
		lines := strings.Split(b, "\n")
		// Первая строка может быть идентификатором — ищем стрелку.
		tsIdx := -1
		for i, l := range lines {
			if strings.Contains(l, "-->") {
				tsIdx = i
				break
			}
		}
		if tsIdx < 0 || tsIdx+1 >= len(lines) {
			continue
		}
		ts := strings.Split(lines[tsIdx], "-->")
		if len(ts) != 2 {
			continue
		}
		sf, ef := strings.Fields(ts[0]), strings.Fields(ts[1])
		if len(sf) == 0 || len(ef) == 0 {
			continue // « --> 00:02.000»: половины тайминга нет
		}
		startStr := sf[0]
		endStr := ef[0]
		start, err1 := parseTS(startStr)
		end, err2 := parseTS(endStr)
		if err1 != nil || err2 != nil || end <= start {
			continue
		}
		out = append(out, Segment{StartTicks: start, DurTicks: end - start,
			Text: cleanText(strings.Join(lines[tsIdx+1:], "\n"))})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в VTT не нашлось реплик")
	}
	return out, nil
}

func parseASS(data string) ([]Segment, error) {
	var out []Segment
	inEvents := false
	for _, line := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inEvents = strings.EqualFold(line, "[Events]")
			continue
		}
		if !inEvents || !strings.HasPrefix(line, "Dialogue:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "Dialogue:"))
		// Layer, Start, End, Style, Name, ML, MR, MV, Effect, Text
		parts := strings.SplitN(rest, ",", 10)
		if len(parts) < 10 {
			continue
		}
		start, err1 := parseASS_TS(parts[1])
		end, err2 := parseASS_TS(parts[2])
		if err1 != nil || err2 != nil || end <= start {
			continue
		}
		text := strings.ReplaceAll(parts[9], "\\N", "\n")
		text = stripASSOverrides(text)
		out = append(out, Segment{StartTicks: start, DurTicks: end - start, Text: cleanText(text)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в ASS не нашлось диалогов")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartTicks < out[j].StartTicks })
	return out, nil
}

// parseASS_TS: "0:00:01.23" (сантисекунды).
func parseASS_TS(s string) (int64, error) {
	return parseTS(strings.TrimSpace(s))
}

// stripASSOverrides вырезает {\...} вставки.
func stripASSOverrides(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func parseCSV(data string) ([]Segment, error) {
	// Формат: start_sec,dur_sec,text (без заголовка; текст — остаток строки).
	var out []Segment
	for _, line := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ",", 3)
		if len(parts) < 3 {
			continue
		}
		// Текст в кавычках (так пишет Excel и наш экспорт): снять их и
		// вернуть удвоенные кавычки. В CSV разметки нет — текст не чистим.
		if t := strings.TrimSpace(parts[2]); len(t) >= 2 && strings.HasPrefix(t, `"`) && strings.HasSuffix(t, `"`) {
			parts[2] = strings.ReplaceAll(t[1:len(t)-1], `""`, `"`)
		}
		startF, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		durF, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil || durF <= 0 {
			continue
		}
		out = append(out, Segment{
			StartTicks: int64(startF*Base + 0.5),
			DurTicks:   int64(durF*Base + 0.5),
			Text:       strings.TrimSpace(parts[2]),
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в CSV не нашлось строк вида start_sec,dur_sec,text")
	}
	return out, nil
}

// reTag — настоящий тег разметки: <i>, </b>, <font color=…>, <c.voice>,
// метка времени VTT <00:01.000>. Просто «<» в тексте («x < 5») — не тег:
// раньше всё от «<» до «>» или до конца реплики молча выбрасывалось.
var reTag = regexp.MustCompile(`</?[A-Za-z][^<>]*>|<\d{1,2}:\d{2}[:.\d]*>`)

// cleanText чистит разметку: <i>...</i>, &amp; и т.п. — в plain text.
func cleanText(s string) string {
	var b strings.Builder
	b.WriteString(reTag.ReplaceAllString(s, ""))
	t := b.String()
	t = strings.ReplaceAll(t, "&amp;", "&")
	t = strings.ReplaceAll(t, "&lt;", "<")
	t = strings.ReplaceAll(t, "&gt;", ">")
	lines := strings.Split(t, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// --- форматирование ---

func fmtSRT_TS(t int64) string {
	if t < 0 {
		t = 0
	}
	ms := t * 1000 / Base
	h, ms := ms/3600000, ms%3600000
	m, ms := ms/60000, ms%60000
	s, ms := ms/1000, ms%1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func fmtVTT_TS(t int64) string {
	s := fmtSRT_TS(t)
	return s[:len(s)-4] + "." + s[len(s)-3:]
}

func fmtASS_TS(t int64) string {
	if t < 0 {
		t = 0
	}
	cs := t * 100 / Base
	h, cs := cs/360000, cs%360000
	m, cs := cs/6000, cs%6000
	s, cs := cs/100, cs%100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, cs)
}

// cueLines убирает пустые строки внутри реплики: в SRT и VTT пустая строка
// — конец реплики, и при обратном импорте хвост текста терялся.
func cueLines(text string) string {
	var out []string
	for _, ln := range strings.Split(text, "\n") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// FormatSRT собирает SRT.
func FormatSRT(segs []Segment) string {
	var b strings.Builder
	for i, s := range segs {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n",
			i+1, fmtSRT_TS(s.StartTicks), fmtSRT_TS(s.StartTicks+s.DurTicks), cueLines(s.Text))
	}
	return b.String()
}

// FormatVTT собирает VTT.
func FormatVTT(segs []Segment) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, s := range segs {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n",
			fmtVTT_TS(s.StartTicks), fmtVTT_TS(s.StartTicks+s.DurTicks), cueLines(s.Text))
	}
	return b.String()
}

// ASSStyle — стиль для ASS-экспорта (§8: стиль только в ASS).
type ASSStyle struct {
	FontName     string
	SizePx       int
	Color        string // "RRGGBB"
	Outline      int
	OutlineColor string // "RRGGBB"
	MarginV      int
	Width        int
	Height       int

	// Оформление «как в кадре» — насколько его умеет ASS.
	Uppercase      bool
	Bold           bool
	PosX, PosY     *float64 // центр блока, доли кадра
	WordsPerScreen int
	BoxColor       string  // плашка под блоком ("" — нет)
	BoxOpacity     float64 // 0..1
	BoxPad         int
	ActiveColor    string  // цвет звучащего слова ("" — без выделения)
	ActiveScale    float64 // звучащее слово крупнее (0/1 — нет)
}

// assColor переводит "RRGGBB" в "&HAABBGGRR" (непрозрачный).
func assColor(rgb string) string { return assColorA(rgb, 1) }

// assColorA — то же с непрозрачностью 0..1 (в ASS альфа обратная: 00 — плотный).
func assColorA(rgb string, opacity float64) string {
	rgb = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(rgb), "#"))
	if len(rgb) != 6 {
		rgb = "FFFFFF"
	}
	if opacity < 0 {
		opacity = 0
	}
	if opacity > 1 {
		opacity = 1
	}
	return fmt.Sprintf("&H%02X%s%s%s", int((1-opacity)*255+0.5), rgb[4:6], rgb[2:4], rgb[0:2])
}

// FormatASS собирает ASS со стилем. Выделение звучащего слова и «слов на
// экране» передаются строкой Dialogue на каждое слово (так же, как состояния
// в кадре): караоке-теги ASS закрашивают слова накопительно и для подсветки
// одного слова не годятся. Плашка слова и анимация эффектов в ASS не переносятся.
func FormatASS(segs []Segment, st ASSStyle) string {
	if st.FontName == "" {
		st.FontName = "Arial"
	}
	if st.SizePx <= 0 {
		st.SizePx = 54
	}
	k := 1.0
	if st.Height > 0 {
		k = float64(st.Height) / 1080
	}
	px := func(v int) int { return int(float64(v)*k + 0.5) }
	marginV := st.MarginV
	if marginV <= 0 {
		marginV = 60
	}
	bold, border, outline, outlineColor := 0, 1, st.Outline, assColor(st.OutlineColor)
	if st.OutlineColor == "" {
		outlineColor = assColor("000000")
	}
	if st.Bold {
		bold = -1
	}
	if st.BoxColor != "" && st.BoxOpacity > 0 {
		// BorderStyle 3 — непрозрачная плашка цвета контура, её поля — Outline.
		border, outline, outlineColor = 3, max(px(st.BoxPad)/2, 1), assColorA(st.BoxColor, st.BoxOpacity)
	}
	align := 2
	if st.PosY != nil {
		align = 5
	}
	var b strings.Builder
	fmt.Fprintf(&b, `[Script Info]
ScriptType: v4.00+
PlayResX: %d
PlayResY: %d
WrapStyle: 0
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,%s,%d,%s,&H000019FF,%s,&H80000000,%d,0,0,0,100,100,0,0,%d,%d,0,%d,20,20,%d,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`, st.Width, st.Height, st.FontName, px(st.SizePx), assColor(st.Color),
		outlineColor, bold, border, outline, align, px(marginV))
	// Положение блока, если его двигали.
	pos := ""
	if st.PosX != nil || st.PosY != nil {
		x := float64(st.Width) / 2
		if st.PosX != nil {
			x = *st.PosX * float64(st.Width)
		}
		y := float64(st.Height - px(marginV))
		if st.PosY != nil {
			y = *st.PosY * float64(st.Height)
		}
		pos = fmt.Sprintf(`{\an%d\pos(%d,%d)}`, align, int(x+0.5), int(y+0.5))
	}
	esc := strings.NewReplacer("{", `\{`, "}", `\}`, "\n", `\N`)
	plain := func(text string) string {
		if st.Uppercase {
			text = strings.ToUpper(text)
		}
		// «{…}» в ASS — блок команд: скобки в тексте реплики экранируем.
		return esc.Replace(text)
	}
	line := func(start, end int64, text string) {
		if end > start {
			fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s%s\n", fmtASS_TS(start), fmtASS_TS(end), pos, text)
		}
	}
	active := st.ActiveColor != "" || st.ActiveScale > 1
	for _, s := range segs {
		if len(s.Words) == 0 || (!active && st.WordsPerScreen <= 0) {
			line(s.StartTicks, s.StartTicks+s.DurTicks, plain(s.Text))
			continue
		}
		for i := range s.Words {
			from := max(s.Words[i].StartTicks, 0)
			if i == 0 {
				from = 0
			}
			to := s.DurTicks
			if i+1 < len(s.Words) {
				to = min(max(s.Words[i+1].StartTicks, from), s.DurTicks)
			}
			lo, hi := 0, len(s.Words)
			if n := st.WordsPerScreen; n > 0 {
				lo = i / n * n
				hi = min(lo+n, len(s.Words))
			}
			parts := make([]string, 0, hi-lo)
			for j := lo; j < hi; j++ {
				w := plain(s.Words[j].Text)
				if j == i && active {
					tag := ""
					if st.ActiveColor != "" {
						tag += `\c` + strings.TrimPrefix(assColor(st.ActiveColor), "&H00")
						tag = strings.Replace(tag, `\c`, `\c&H`, 1) + "&"
					}
					if st.ActiveScale > 1 {
						pct := int(st.ActiveScale*100 + 0.5)
						tag += fmt.Sprintf(`\fscx%d\fscy%d`, pct, pct)
					}
					w = "{" + tag + "}" + w + `{\r}`
				}
				parts = append(parts, w)
			}
			line(s.StartTicks+from, s.StartTicks+to, strings.Join(parts, " "))
		}
	}
	return b.String()
}

// FormatCSV собирает CSV: start_sec,dur_sec,text.
func FormatCSV(segs []Segment) string {
	var b strings.Builder
	for _, s := range segs {
		// Текст — всегда в кавычках: запятая в реплике иначе ломает колонки.
		text := strings.ReplaceAll(strings.ReplaceAll(s.Text, "\n", " "), `"`, `""`)
		fmt.Fprintf(&b, "%.3f,%.3f,\"%s\"\n",
			float64(s.StartTicks)/Base, float64(s.DurTicks)/Base, text)
	}
	return b.String()
}

// --- CPS ---

// CPS считает символы в секунду (без пробелов) — для проверки читаемости.
func CPS(text string, durTicks int64) float64 {
	if durTicks <= 0 {
		return 0
	}
	n := 0
	for _, r := range text {
		if r != ' ' && r != '\n' && r != '\t' {
			n++
		}
	}
	return float64(n) / (float64(durTicks) / Base)
}

// SplitByCPS режет реплику по словам, чтобы каждая часть влезала в maxCPS.
// Время делится пропорционально длине. Части помечаются Approx.
func SplitByCPS(s Segment, maxCPS int) []Segment {
	if maxCPS <= 0 || CPS(s.Text, s.DurTicks) <= float64(maxCPS) {
		return []Segment{s}
	}
	words := strings.Fields(s.Text)
	if len(words) < 2 {
		return []Segment{s}
	}
	// Жадная упаковка слов в строки-части.
	type part struct {
		text string
		n    int // символов без пробелов
	}
	var parts []part
	cur := part{}
	for _, w := range words {
		wn := len([]rune(w))
		if cur.n > 0 && float64(cur.n+wn)/(float64(s.DurTicks)/Base) > float64(maxCPS) {
			parts = append(parts, cur)
			cur = part{}
		}
		if cur.text != "" {
			cur.text += " "
		}
		cur.text += w
		cur.n += wn
	}
	if cur.n > 0 {
		parts = append(parts, cur)
	}
	if len(parts) < 2 {
		return []Segment{s}
	}
	total := 0
	for _, p := range parts {
		total += p.n
	}
	out := make([]Segment, 0, len(parts))
	start := s.StartTicks
	for i, p := range parts {
		var dur int64
		if i == len(parts)-1 {
			dur = s.StartTicks + s.DurTicks - start
		} else {
			dur = s.DurTicks * int64(p.n) / int64(total)
		}
		out = append(out, Segment{StartTicks: start, DurTicks: dur, Text: p.text})
		start += dur
	}
	return out
}
