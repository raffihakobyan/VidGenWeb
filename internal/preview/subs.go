package preview

// Субтитры в кадре: состояния реплик (какие слова на экране, какое звучит)
// рисуются в PNG и идут в ffmpeg одним потоком на дорожку — список картинок
// с длительностями (concat). Один поток — один overlay, сколько бы слов и
// состояний ни было; пауза между репликами — прозрачный кадр.

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/subrender"
	"vidgen-web/internal/subtitles"
)

// subState — состояние на отрезке [s, e) (тики секвенции).
type subState struct {
	s, e  int64
	state subrender.CueState
	empty bool
}

// Длительности ступеней эффектов (базовые тики): 45 мс и 50 мс.
const (
	popStepTicks  = 2700
	liftStepTicks = 3000
)

// subtitleOverlays вжигает реплики окна [from, to).
func (b *builder) subtitleOverlays(cur string, from, to int64) (string, error) {
	var tracks [][]*projects.Clip
	for i := range b.seq.Tracks {
		tr := &b.seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle || tr.Muted {
			continue
		}
		var cues []*projects.Clip
		for ci := range tr.Clips {
			c := &tr.Clips[ci]
			if c.Kind != projects.ClipSubtitle && c.Kind != projects.ClipText {
				continue
			}
			s := bt(c.Range.Start)
			if s+bt(c.Range.Dur) <= from || s >= to || strings.TrimSpace(c.Text) == "" {
				continue
			}
			cues = append(cues, c)
		}
		if len(cues) > 0 {
			sort.Slice(cues, func(i, j int) bool { return bt(cues[i].Range.Start) < bt(cues[j].Range.Start) })
			tracks = append(tracks, cues)
		}
	}
	if len(tracks) == 0 {
		return cur, nil
	}
	fontFile, err := b.resolveFontPath()
	if err != nil {
		b.warn("субтитры пропущены: %s", err)
		return cur, nil
	}
	st := b.seq.Subtitle
	if st == nil {
		st = &projects.SubStyle{}
	}
	k := float64(b.H) / 1080 // размеры стиля заданы при высоте кадра 1080
	rnd, err := subrender.NewCueRenderer(cueStyle(st, b.W, k, fontFile))
	if err != nil {
		return cur, err
	}
	for ti, cues := range tracks {
		states := b.cueStates(cues, st, k, from, to)
		if len(states) == 0 {
			continue
		}
		next, err := b.subtitleStream(cur, rnd, st, k, states, from, to, ti)
		if err != nil {
			return cur, err
		}
		cur = next
	}
	return cur, nil
}

// cueStyle переводит стиль проекта в пиксели выхода.
func cueStyle(st *projects.SubStyle, W int, k float64, fontFile string) subrender.CueStyle {
	size, outline := 54.0, float64(st.OutlinePx())
	if st.SizePx > 0 {
		size = float64(st.SizePx)
	}
	cs := subrender.CueStyle{
		FontPath: fontFile, FallbackPath: FallbackFontFile(fontFile),
		Size:         math.Max(size*k, 10),
		Color:        subrender.NRGBA(st.Color, "FFFFFF", 1),
		OutlineColor: subrender.NRGBA(st.OutlineColor, "000000", 1),
		Outline:      outline * k,
		MaxWidth:     float64(W) * 0.9,
		Uppercase:    st.Uppercase,
	}
	if st.Bold {
		// Настоящее жирное начертание семейства; нет его — утолщаем обычное.
		if bold := subtitles.BoldOf(fontFile); bold != "" {
			cs.FontPath = bold
			cs.FallbackBold = math.Max(size*k/40, 1)
		} else {
			cs.Bold = math.Max(size*k/32, 1)
		}
	}
	if bx := st.Box; bx != nil && bx.Opacity > 0 {
		cs.Box = &subrender.Box{Color: subrender.NRGBA(bx.Color, "000000", bx.Opacity),
			Radius: float64(bx.Radius) * k, PadX: float64(bx.PadX) * k, PadY: float64(bx.PadY) * k}
		cs.MaxWidth -= 2 * cs.Box.PadX
	}
	if a := st.Active; a != nil {
		// Цвет слова — только при выделении: «цветом» без выбранного цвета
		// красит жёлтым (его и показывает панель), «плашкой» — если цвет
		// текста задан; без выделения остаётся один эффект.
		if a.Mode == "color" || a.Mode == "box" && a.Color != "" {
			c := subrender.NRGBA(a.Color, "FFE600", 1)
			cs.ActiveColor = &c
		}
		if a.Mode == "box" {
			op := a.BoxOpacity
			if op <= 0 {
				op = 1
			}
			cs.ActiveBox = &subrender.Box{Color: subrender.NRGBA(a.BoxColor, "FFE600", op),
				Radius: float64(a.BoxRadius) * k, PadX: size * k * 0.18, PadY: size * k * 0.06}
		}
	}
	return cs
}

// cueStates раскладывает реплики дорожки в состояния на [from, to).
func (b *builder) cueStates(cues []*projects.Clip, st *projects.SubStyle, k float64, from, to int64) []subState {
	size := 54.0
	if st.SizePx > 0 {
		size = float64(st.SizePx)
	}
	size *= k
	mode, effect, scale := "", "", 1.2
	if a := st.Active; a != nil {
		mode, effect = a.Mode, a.Effect
		if a.Scale > 0 {
			scale = a.Scale
		}
	}
	activeOn := mode != "" || effect != ""
	per := st.WordsPerScreen
	var out []subState
	add := func(s, e int64, cs subrender.CueState) {
		s, e = max(s, from), min(e, to)
		if e <= s {
			return
		}
		// Реплики одной дорожки не перекрываются, но на всякий случай
		// состояние не заходит на предыдущее.
		if n := len(out); n > 0 && s < out[n-1].e {
			s = out[n-1].e
			if e <= s {
				return
			}
		}
		out = append(out, subState{s: s, e: e, state: cs})
	}
	for _, c := range cues {
		cs, dur := bt(c.Range.Start), bt(c.Range.Dur)
		words := cueWords(c, b.W, b.H)
		if len(words) == 0 {
			continue
		}
		timed := projects.CueWordsOf(c)
		if !activeOn && per <= 0 {
			add(cs, cs+dur, subrender.CueState{Words: words, Active: -1})
			continue
		}
		for i := range words {
			ws := max(timed[i].Start, 0)
			if i == 0 {
				ws = 0 // первое слово — с начала реплики
			}
			we := dur
			if i+1 < len(words) {
				we = min(max(timed[i+1].Start, ws), dur)
			}
			if we <= ws {
				continue
			}
			lo, hi := 0, len(words)
			if per > 0 {
				lo = i / per * per
				hi = min(lo+per, len(words))
			}
			page := append([]subrender.CueWord(nil), words[lo:hi]...)
			page[0].Break = false
			base := subrender.CueState{Words: page, Active: -1}
			if !activeOn {
				add(cs+ws, cs+we, base)
				continue
			}
			base.Active = i - lo
			// Ступени эффекта в начале слова, затем ровное состояние.
			at := ws
			step := func(length int64, sc, dy float64) {
				if end := min(at+length, we); end > at {
					s := base
					s.ActiveScale, s.ActiveDy = sc, dy
					add(cs+at, cs+end, s)
					at = end
				}
			}
			switch effect {
			case "pop":
				for _, f := range []float64{1.6, 1.0, 0.4} {
					step(popStepTicks, 1+(scale-1)*f, 0)
				}
				step(we-at, 1, 0)
			case "zoom":
				step(popStepTicks, 1+(scale-1)*0.5, 0)
				step(we-at, scale, 0)
			case "lift":
				step(liftStepTicks, 1, -size*0.09)
				step(we-at, 1, -size*0.18)
			default:
				step(we-at, 1, 0)
			}
		}
	}
	// Склеить соседние одинаковые состояния.
	merged := out[:0]
	for _, s := range out {
		if n := len(merged); n > 0 && merged[n-1].e == s.s && merged[n-1].state.Key() == s.state.Key() {
			merged[n-1].e = s.e
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// cueWords — слова реплики для рендера: разрывы строк из текста, личные правки.
func cueWords(c *projects.Clip, W, H int) []subrender.CueWord {
	timed := projects.CueWordsOf(c)
	out := make([]subrender.CueWord, 0, len(timed))
	i := 0
	for li, ln := range strings.Split(c.Text, "\n") {
		for wi := range strings.Fields(ln) {
			if i >= len(timed) {
				break
			}
			w := timed[i]
			cw := subrender.CueWord{Text: w.Text, Break: li > 0 && wi == 0,
				Scale: w.Scale, Dx: w.Dx * float64(W), Dy: w.Dy * float64(H)}
			if w.Color != "" {
				col := subrender.NRGBA(w.Color, "FFFFFF", 1)
				cw.Color = &col
			}
			out = append(out, cw)
			i++
		}
	}
	return out
}

// subtitleStream рисует состояния дорожки и накладывает их одним потоком.
func (b *builder) subtitleStream(cur string, rnd *subrender.CueRenderer, st *projects.SubStyle,
	k float64, states []subState, from, to int64, track int) (string, error) {
	// Полоса кадра, в которой живут субтитры: по высоте самого большого блока
	// с запасом на эффекты и сдвиги слов. PNG полосы в разы меньше полного кадра.
	maxH, extra := 0.0, 0.0
	size := 54.0
	if st.SizePx > 0 {
		size = float64(st.SizePx)
	}
	size *= k
	for _, s := range states {
		_, h, err := rnd.Measure(s.state.Words)
		if err != nil {
			return cur, err
		}
		maxH = math.Max(maxH, h)
		for _, w := range s.state.Words {
			extra = math.Max(extra, math.Abs(w.Dy)+size*math.Max(w.Scale, 1))
		}
	}
	extra = math.Max(extra, size*1.2)
	bandH := int(math.Min(float64(b.H), math.Ceil(maxH+2*extra)))
	bandH += bandH % 2
	margin := 60.0
	if st.MarginV > 0 {
		margin = float64(st.MarginV)
	}
	margin *= k
	cx := float64(b.W) / 2
	if st.PosX != nil {
		cx = *st.PosX * float64(b.W)
	}
	// Якорь блока в кадре: центр по posY либо нижний край над отступом.
	blockTop := func(h float64) float64 {
		if st.PosY != nil {
			return *st.PosY*float64(b.H) - h/2
		}
		return float64(b.H) - margin - h
	}
	bandTop := int(math.Round(blockTop(maxH) - extra))
	bandTop = max(0, min(bandTop, b.H-bandH))

	dir := filepath.Join(b.spec.TmpDir, fmt.Sprintf("subs%d", track))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return cur, err
	}
	rect := image.Rect(0, 0, b.W, bandH)
	if err := subrender.SavePNGFast(image.NewRGBA(rect), filepath.Join(dir, "empty.png")); err != nil {
		return cur, err
	}
	// В списке — только имена: картинки лежат рядом со списком, а concat
	// разрешает относительные пути от его папки. С путём «как есть» рендер
	// падал, когда папка данных задана относительно (-data ./x).
	files := map[string]string{}
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	entry := func(name string, ticks int64) {
		fmt.Fprintf(&list, "file '%s'\nduration %s\n", name, sec(ticks))
	}
	// Рисуем по очереди (у рендера общий запас слов), а сжимаем в PNG
	// параллельно: сжатие — большая часть работы.
	type job struct {
		img  *image.RGBA
		path string
	}
	workers := runtime.NumCPU()
	jobs := make(chan job, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if err := subrender.SavePNGFast(j.img, j.path); err != nil {
					select {
					case errs <- err:
					default:
					}
				}
			}
		}()
	}
	finish := func() error {
		close(jobs)
		wg.Wait()
		select {
		case err := <-errs:
			return err
		default:
			return nil
		}
	}
	const emptyName = "empty.png"
	at := from
	last := emptyName
	for _, s := range states {
		if s.s > at {
			entry(emptyName, s.s-at)
		}
		key := s.state.Key()
		name, ok := files[key]
		if !ok {
			img := image.NewRGBA(rect)
			_, h, err := rnd.Measure(s.state.Words)
			if err == nil {
				err = rnd.Draw(img, s.state, cx, blockTop(h)-float64(bandTop))
			}
			if err != nil {
				_ = finish()
				return cur, fmt.Errorf("реплика: %w", err)
			}
			name = fmt.Sprintf("s%d.png", len(files))
			jobs <- job{img, filepath.Join(dir, name)}
			files[key] = name
		}
		entry(name, s.e-s.s)
		at, last = s.e, name
	}
	if err := finish(); err != nil {
		return cur, err
	}
	if to > at {
		entry(emptyName, to-at)
		last = emptyName
	}
	// Последний файл повторяется: его длительность concat иначе не учитывает.
	fmt.Fprintf(&list, "file '%s'\n", last)
	listPath := filepath.Join(dir, "list.ffconcat")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		return cur, err
	}
	idx := b.addInput([]string{"-f", "concat", "-safe", "0"}, listPath)
	lbl, next := b.label("s"), b.label("ov")
	b.filters = append(b.filters,
		fmt.Sprintf("[%d:v]fps=%d,format=yuva420p[%s]", idx, b.fps, lbl),
		fmt.Sprintf("[%s][%s]overlay=x=0:y=%d:eof_action=pass[%s]", cur, lbl, bandTop, next))
	return next, nil
}
