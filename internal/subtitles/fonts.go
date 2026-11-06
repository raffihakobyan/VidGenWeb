package subtitles

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font/sfnt"
)

// Font — шрифт системы. Path — ссылка на начертание: путь файла, а для
// коллекции (.ttc) — «путь#номер» (см. SplitFontRef). Bold — жирное
// начертание того же семейства, если оно в системе есть.
type Font struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Bold string `json:"bold,omitempty"`
}

var (
	fontsMu   sync.Mutex
	fontsList []Font
	fontsAt   time.Time
)

// ListFonts перечисляет шрифты: сначала fc-list, иначе — обход известных
// папок. Список держится минуту: fc-list и разбор сотен файлов — дорого,
// а спрашивают его на каждый отрезок превью.
func ListFonts() []Font {
	fontsMu.Lock()
	defer fontsMu.Unlock()
	if fontsList != nil && time.Since(fontsAt) < time.Minute {
		return fontsList
	}
	fonts := viaFontconfig()
	if len(fonts) == 0 {
		fonts = viaDirs()
	}
	fontsList, fontsAt = fonts, time.Now()
	return fonts
}

// BoldOf — жирное начертание семейства, которому принадлежит ref ("" — нет).
func BoldOf(ref string) string {
	if ref == "" {
		return ""
	}
	for _, f := range ListFonts() {
		if f.Path == ref {
			return f.Bold
		}
	}
	return ""
}

// SplitFontRef разбирает ссылку на начертание: «файл.ttc#2» — третье
// начертание коллекции, путь без «#N» — первое (и единственное в TTF/OTF).
func SplitFontRef(ref string) (path string, index int) {
	i := strings.LastIndexByte(ref, '#')
	if i < 0 {
		return ref, 0
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil || n < 0 {
		return ref, 0
	}
	return ref[:i], n
}

func fontRef(path string, index int) string {
	if index <= 0 {
		return path
	}
	return path + "#" + strconv.Itoa(index)
}

// LoadFont читает начертание целиком — для рисования.
func LoadFont(ref string) (*sfnt.Font, error) {
	path, idx := SplitFontRef(ref)
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	coll, err := sfnt.ParseCollection(raw)
	if err != nil {
		return nil, err
	}
	return faceOf(coll, idx)
}

// openFont разбирает начертание, не читая файл целиком (коллекции бывают
// по сотне мегабайт). Шрифт годен, пока открыт файл.
func openFont(ref string) (*sfnt.Font, *os.File, error) {
	path, idx := SplitFontRef(ref)
	fh, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	coll, err := sfnt.ParseCollectionReaderAt(fh)
	if err == nil {
		var f *sfnt.Font
		if f, err = faceOf(coll, idx); err == nil {
			return f, fh, nil
		}
	}
	fh.Close()
	return nil, nil, err
}

func faceOf(coll *sfnt.Collection, idx int) (*sfnt.Font, error) {
	if idx >= coll.NumFonts() {
		return nil, fmt.Errorf("в файле нет начертания №%d", idx)
	}
	return coll.Font(idx)
}

// fontProbe — запомненный ответ «годится ли файл»; size и mtime ловят замену.
type fontProbe struct {
	size  int64
	mtime time.Time
	ok    bool
}

var probes sync.Map // ссылка → fontProbe

// UsableFont — можно ли рисовать этим начертанием. Ответ запоминается:
// список шрифтов и автоподбор спрашивают про одни и те же сотни файлов.
func UsableFont(ref string) bool {
	path, _ := SplitFontRef(ref)
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	if v, hit := probes.Load(ref); hit {
		if p := v.(fontProbe); p.size == fi.Size() && p.mtime.Equal(fi.ModTime()) {
			return p.ok
		}
	}
	ok := false
	if _, fh, err := openFont(ref); err == nil {
		fh.Close()
		ok = true
	}
	probes.Store(ref, fontProbe{size: fi.Size(), mtime: fi.ModTime(), ok: ok})
	return ok
}

// MissingGlyphsIn — руны текста, которых нет ни в одном из шрифтов (основной
// и запасные; пустые ссылки пропускаются). Ошибка — только если не открылся
// первый шрифт.
func MissingGlyphsIn(text string, refs ...string) ([]rune, error) {
	var missing []rune
	first := true
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		if first {
			miss, err := MissingGlyphs(ref, text)
			if err != nil {
				return nil, err
			}
			missing, first = miss, false
			continue
		}
		if len(missing) == 0 {
			break
		}
		if miss, err := MissingGlyphs(ref, string(missing)); err == nil {
			missing = miss
		}
	}
	return missing, nil
}

var covers sync.Map // ссылка + образец → bool

// Covers — есть ли в шрифте все знаки образца. Ответ запоминается: образцов
// два-три, а шрифтов сотни.
func Covers(ref, sample string) bool {
	key := ref + "\x00" + sample
	if v, hit := covers.Load(key); hit {
		return v.(bool)
	}
	miss, err := MissingGlyphs(ref, sample)
	ok := err == nil && len(miss) == 0
	covers.Store(key, ok)
	return ok
}

func viaFontconfig() []Font {
	out, err := exec.Command("fc-list", "--format", "%{family}|%{style}|%{index}|%{file}\n").Output()
	if err != nil {
		return nil
	}
	return parseFontconfig(string(out), UsableFont)
}

// fcFace — одна строка fc-list.
type fcFace struct {
	ref      string
	style    string
	instance bool // именованный вариант вариативного шрифта
}

// parseFontconfig собирает по одной записи на семейство — с обычным
// начертанием. fc-list отдаёт начертания в произвольном порядке, и «первый
// попавшийся» файл бывал жирным или курсивом: субтитры выходили не тем
// шрифтом, что выбран в списке.
func parseFontconfig(out string, usable func(string) bool) []Font {
	faces := map[string][]fcFace{}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, "|", 4)
		if len(parts) != 4 {
			continue
		}
		name := strings.TrimSpace(strings.Split(parts[0], ",")[0])
		path := strings.TrimSpace(parts[3])
		if name == "" || path == "" {
			continue
		}
		// Номер у fontconfig: младшие 16 бит — начертание в файле, старшие —
		// именованный вариант вариативного шрифта (его мы не умеем: рисуется
		// исходный).
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
		faces[name] = append(faces[name], fcFace{
			ref:      fontRef(path, idx&0xFFFF),
			style:    strings.ToLower(strings.TrimSpace(strings.Split(parts[1], ",")[0])),
			instance: idx>>16 != 0,
		})
	}
	fonts := make([]Font, 0, len(faces))
	for name, list := range faces {
		f := Font{Name: name, Path: pickFace(list, styleRank, usable)}
		if bold := pickFace(list, boldRank, usable); bold != f.Path && usable(bold) {
			f.Bold = bold
		}
		fonts = append(fonts, f)
	}
	sort.Slice(fonts, func(i, j int) bool { return fonts[i].Name < fonts[j].Name })
	return fonts
}

// pickFace — лучшее по rank начертание из пригодных; если пригодных нет —
// просто лучшее (семейство остаётся в списке с пометкой «не годится»).
// rank < 0 — начертание не подходит вовсе.
func pickFace(list []fcFace, rank func(fcFace) int, usable func(string) bool) string {
	type cand struct {
		ref string
		r   int
	}
	var cs []cand
	for _, f := range list {
		if r := rank(f); r >= 0 {
			cs = append(cs, cand{f.ref, r})
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].r != cs[j].r {
			return cs[i].r < cs[j].r
		}
		return cs[i].ref < cs[j].ref
	})
	for _, c := range cs {
		if usable(c.ref) {
			return c.ref
		}
	}
	if len(cs) > 0 {
		return cs[0].ref
	}
	return ""
}

func slanted(st string) bool {
	return strings.Contains(st, "italic") || strings.Contains(st, "oblique")
}

func squeezed(st string) bool {
	return strings.Contains(st, "condensed") || strings.Contains(st, "narrow") ||
		strings.Contains(st, "compressed") || strings.Contains(st, "extended")
}

// styleRank — насколько начертание далеко от обычного (0 — обычное).
func styleRank(f fcFace) int {
	st := f.style
	r := 2
	switch {
	case st == "regular" || st == "roman" || st == "book" || st == "normal" || st == "plain" || st == "":
		r = 0
	case strings.Contains(st, "medium"):
		r = 1
	case strings.Contains(st, "semi") || strings.Contains(st, "demi"):
		r = 3
	case strings.Contains(st, "light") || strings.Contains(st, "thin"):
		r = 4
	case strings.Contains(st, "bold") || strings.Contains(st, "heavy") || strings.Contains(st, "black"):
		r = 5
	}
	if squeezed(st) {
		r += 6
	}
	if slanted(st) {
		r += 12
	}
	return r
}

// boldRank — годится ли начертание как «жирное» семейства: Bold, за ним
// полужирное, за ним самые тяжёлые. Курсив, узкие и варианты вариативных
// шрифтов не годятся.
func boldRank(f fcFace) int {
	st := f.style
	if f.instance || slanted(st) || squeezed(st) {
		return -1
	}
	switch {
	case st == "bold":
		return 0
	case strings.Contains(st, "semi") || strings.Contains(st, "demi"):
		return 1
	case strings.Contains(st, "bold") || st == "heavy" || st == "black":
		return 2
	}
	return -1
}

func viaDirs() []Font {
	home, _ := os.UserHomeDir()
	dirs := []string{
		"/System/Library/Fonts",
		"/Library/Fonts",
		filepath.Join(home, "Library/Fonts"),
		"/usr/share/fonts",
		filepath.Join(home, ".fonts"),
		`C:\Windows\Fonts`,
	}
	seen := map[string]bool{}
	var fonts []Font
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".ttf" && ext != ".otf" {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ext)
			if seen[name] {
				continue
			}
			seen[name] = true
			fonts = append(fonts, Font{Name: name, Path: filepath.Join(d, e.Name())})
		}
	}
	sort.Slice(fonts, func(i, j int) bool { return fonts[i].Name < fonts[j].Name })
	return fonts
}

// FamilyName читает семейство шрифта из его таблицы имён.
func FamilyName(ref string) (string, error) {
	f, fh, err := openFont(ref)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	var buf sfnt.Buffer
	name, err := f.Name(&buf, sfnt.NameIDFamily)
	if err != nil {
		return "", err
	}
	if name = strings.TrimSpace(name); name == "" {
		return "", fmt.Errorf("семейство не нашлось")
	}
	return name, nil
}

// MissingGlyphs возвращает руны текста, которых нет в шрифте (§8: проверка
// глифов). Пустой список — всё покрыто. Пропускает пробелы и переносы.
// Смотрит тем же разборщиком, каким текст рисуется: «есть глиф» значит
// «нарисуется».
func MissingGlyphs(ref, text string) ([]rune, error) {
	f, fh, err := openFont(ref)
	if err != nil {
		return nil, fmt.Errorf("прочитать шрифт: %w", err)
	}
	defer fh.Close()
	var buf sfnt.Buffer
	seen := map[rune]bool{}
	var missing []rune
	for _, r := range text {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || seen[r] {
			continue
		}
		seen[r] = true
		if gi, err := f.GlyphIndex(&buf, r); err != nil || gi == 0 {
			missing = append(missing, r)
		}
	}
	return missing, nil
}
