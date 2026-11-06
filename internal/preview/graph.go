package preview

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"vidgen-web/internal/fx"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/subrender"
	"vidgen-web/internal/subtitles"
)

// Spec — параметры построения графа.
type Spec struct {
	Width, Height, FPS int
	From, To           int64 // окно, базовые тики
	OutW               int   // ширина выхода (0 — ширина проекта)
	WithAudio          bool
	UseProxy           bool
	NoVideo            bool // только звук (замер loudnorm)
	Loud               *LoudSpec
	Assets             map[string]*store.Asset
	TmpDir             string
	Background         string // hex RRGGBB базы кадра, "" = чёрный
}

// bgColorHex санитизирует цвет базы для фильтра (строго 6 hex-цифр).
func bgColorHex(s string) string {
	if len(s) == 6 {
		ok := true
		for i := 0; i < 6; i++ {
			c := s[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				ok = false
				break
			}
		}
		if ok {
			return "0x" + s
		}
	}
	return "black"
}

// LoudSpec — явные параметры громкости (экспорт). Nil — из секвенции.
type LoudSpec struct {
	Mode     string // "once"|"dual"|"measure"|"off"
	Target   float64
	Measured Measured
}

// Input — вход ffmpeg: опции до -i + файл.
type Input struct {
	Args []string
	File string
}

// Graph — построенный граф.
type Graph struct {
	Inputs   []Input
	Filter   string
	VOut     string
	AOut     string
	DurSec   float64
	W, H     int
	Warnings []string
}

// MaxRangeTicks — кап диапазона превью-сегмента: 10 минут. Применяет его
// обработчик превью; сам Build не режет — им же собирается экспорт, и длинный
// ролик молча выходил бы обрезанным.
const MaxRangeTicks = int64(10 * 60 * 60000)

// win — клип, пересекающий окно рендера.
type win struct {
	clip       *projects.Clip
	track      *projects.Track
	cs, ce     int64 // клип целиком (тики)
	ws, we     int64 // окно пересечения (тики), на сетке кадров рендера
	fs, fe     int64 // то же в кадрах рендера: клип виден в кадрах [fs, fe)
	frames     int64 // сколько своих кадров в потоке клипа
	asset      *store.Asset
	file       string
	isImage    bool
	isText     bool
	speed      float64
	srcInSec   float64
	srcOffSec  float64 // старт окна в исходнике (с)
	winLenSec  float64 // длина окна на таймлайне (с)
	outW, outH int     // размер кадра клипа перед оверлеем (0 — неизвестен)
	prev       *win    // сосед слева вплотную (для переходов)
	transDegrd string  // деградация перехода (текст предупреждения)
	// Расширение окна под переход следующего клипа (кадры сверх fe):
	extFrames int64
	// Push-анимация этого клипа (он уезжает влево):
	pushOut      bool
	pushS, pushD float64 // старт и длина (с, композиционные)
}

// Build строит граф рендера окна [From, To).
func Build(doc *projects.Document, seq *projects.Sequence, spec Spec) (*Graph, error) {
	if spec.To <= spec.From {
		return nil, fmt.Errorf("пустой диапазон рендера")
	}
	fps := spec.FPS
	if fps <= 0 {
		fps = 30
	}
	W, H := spec.Width, spec.Height
	if spec.OutW > 0 && spec.OutW != W {
		H = spec.Height * spec.OutW / spec.Width
		W = spec.OutW
	}
	W -= W % 2
	H -= H % 2
	g := &builder{spec: spec, W: W, H: H, fps: fps, seq: seq, pk: 1,
		inputIdx: map[string]int{}}
	if doc != nil && doc.Project.Width > 0 {
		g.pk = float64(W) / float64(doc.Project.Width)
	}
	return g.build()
}

type builder struct {
	spec     Spec
	seq      *projects.Sequence
	W, H     int
	pk       float64 // во сколько раз выход крупнее кадра проекта (пиксельные величины)
	fps      int
	inputs   []Input
	inputIdx map[string]int
	filters  []string
	warnings []string
	vctr     int
}

func (b *builder) warn(format string, args ...any) {
	b.warnings = append(b.warnings, fmt.Sprintf(format, args...))
}

func (b *builder) addInput(args []string, file string) int {
	key := strings.Join(args, " ") + "\x00" + file
	if idx, ok := b.inputIdx[key]; ok {
		return idx
	}
	idx := len(b.inputs)
	b.inputs = append(b.inputs, Input{Args: args, File: file})
	b.inputIdx[key] = idx
	return idx
}

func (b *builder) label(prefix string) string {
	b.vctr++
	return fmt.Sprintf("%s%d", prefix, b.vctr)
}

func (b *builder) build() (*Graph, error) {
	from, to := b.spec.From, b.spec.To
	total := float64(to-from) / base
	var vwins []*win
	for ti := range b.seq.Tracks {
		tr := &b.seq.Tracks[ti]
		if tr.Muted {
			continue
		}
		if tr.Kind != projects.TrackVideo && tr.Kind != projects.TrackOverlay {
			continue
		}
		for ci := range tr.Clips {
			w := b.window(&tr.Clips[ci], tr, from, to)
			if w == nil {
				w = b.tailWindow(tr, ci, from)
			}
			if w != nil {
				vwins = append(vwins, w)
			}
		}
	}
	// Соседи слева для переходов + расширения окон под переходы.
	byID := map[string]*win{}
	for _, w := range vwins {
		byID[w.clip.ID] = w
	}
	for _, w := range vwins {
		w.prev = b.findPrev(w, byID)
		b.checkTransition(w)
	}
	for _, w := range vwins {
		if w.clip.Transition == nil || w.prev == nil {
			continue
		}
		tr := w.clip.Transition
		if tr.Type == "fade" {
			continue // наплыв из чёрного — расширение не нужно
		}
		S := bt(w.clip.Range.Start)
		if need := min64(b.frameOf(S+tr.DurTicks, from), b.frameOf(to, from)); w.prev.fe < need {
			w.prev.extFrames = need - w.prev.fe
		}
		if tr.Type == "push" {
			w.prev.pushOut = true
			w.prev.pushS = float64(S-from) / base
			w.prev.pushD = float64(tr.DurTicks) / base
		}
		if w.transDegrd != "" {
			b.warn("клип «%s»: %s", w.clip.Name, w.transDegrd)
		}
	}

	// База композиции (в NoVideo видео нет вообще).
	// Непрозрачная заливка: прозрачный nullsrc схлопывался в зелёный (0,135,0).
	cur := ""
	if !b.spec.NoVideo {
		b.filters = append(b.filters, fmt.Sprintf(
			"color=c=%s:size=%dx%d:rate=%d:duration=%s,format=yuva420p[base]",
			bgColorHex(b.spec.Background), b.W, b.H, b.fps, sec(to-from)))
		cur = "base"
	}

	// Оверлеи по порядку дорожек и времени (vwins уже в этом порядке).
	if !b.spec.NoVideo {
		for _, w := range vwins {
			vlabel, err := b.videoChain(w)
			if err != nil {
				b.warn("клип «%s» пропущен: %s", w.clip.Name, err)
				continue
			}
			x, y := b.overlayXY(w)
			// Клип виден в кадрах [fs, fe): поток сдвигается на целое число
			// кадров, а включение считается с допуском в полкадра. С дробным
			// временем (граница клипа на 5,005 с при 30 к/с) поток кончался
			// раньше, чем включался следующий, и на стыке выходил пустой кадр.
			half := 0.5 / float64(b.fps)
			S := float64(w.fs) / float64(b.fps)
			E := float64(w.fe+w.extFrames) / float64(b.fps)
			if S > 0 {
				// Поток клипа живёт в своём времени (0 = старт его окна). Без
				// сдвига overlay проматывал его кадры ещё до включения, и любой
				// клип не с начала окна выходил со сдвигом кадров и чёрным хвостом.
				shifted := b.label("vt")
				b.filters = append(b.filters, fmt.Sprintf("[%s]setpts=PTS+%s/TB[%s]", vlabel, fmtFloat(S), shifted))
				vlabel = shifted
			}
			next := b.label("ov")
			// Выражения — в кавычках: запятые внутри clip(...) иначе рвут граф.
			b.filters = append(b.filters, fmt.Sprintf("[%s][%s]overlay=x='%s':y='%s':enable='between(t,%s,%s)':eof_action=pass[%s]",
				cur, vlabel, x, y, fmtFloat(S-half), fmtFloat(E-half), next))
			cur = next
		}

		// Субтитры поверх: PNG-оверлеи (без libass, см. subrender).
		subbed, err := b.subtitleOverlays(cur, from, to)
		if err != nil {
			return nil, err
		}
		cur = subbed
		b.filters = append(b.filters, fmt.Sprintf("[%s]fps=%d,setsar=1,format=yuv420p[vout]", cur, b.fps))
	}

	g := &Graph{
		Filter:   strings.Join(b.filters, ";"),
		VOut:     "vout",
		DurSec:   total,
		W:        b.W,
		H:        b.H,
		Warnings: b.warnings,
	}
	if b.spec.NoVideo {
		g.VOut = ""
	}
	for _, in := range b.inputs {
		g.Inputs = append(g.Inputs, in)
	}
	if b.spec.WithAudio {
		alabel, awarn, err := b.audioAssembly(from, to)
		if err != nil {
			return nil, err
		}
		g.Warnings = append(g.Warnings, awarn...)
		g.AOut = alabel
		if alabel != "" {
			// audioAssembly дописала свои фильтры — пересобрать.
			g.Filter = strings.Join(b.filters, ";")
			g.Inputs = b.inputs
		}
	}
	return g, nil
}

// window строит окно клипа на диапазон (nil — мимо).
func (b *builder) window(c *projects.Clip, tr *projects.Track, from, to int64) *win {
	cs := bt(c.Range.Start)
	ce := cs + bt(c.Range.Dur)
	if ce <= from || cs >= to {
		return nil
	}
	ws, we := cs, ce
	if ws < from {
		ws = from
	}
	if we > to {
		we = to
	}
	// Кадр k рендера стоит на from + k/fps и показывает клип, в чьё время
	// попадает: окно клипа — кадры [fs, fe), его границы поднимаются до сетки.
	fs, fe := b.frameOf(ws, from), b.frameOf(we, from)
	if fe <= fs {
		return nil // клип короче кадра и ни на один не попал
	}
	ws, we = b.frameTick(fs, from), b.frameTick(fe, from)
	w := &win{clip: c, track: tr, cs: cs, ce: ce, ws: ws, we: we, fs: fs, fe: fe, frames: fe - fs}
	w.speed = rat(c.Speed, 1)
	if w.speed <= 0 {
		w.speed = 1
	}
	w.srcInSec = float64(bt(c.SourceIn)) / base
	w.srcOffSec = w.srcInSec + float64(ws-cs)/base*w.speed
	w.winLenSec = float64(we-ws) / base
	if c.Kind == projects.ClipText {
		w.isText = true
		return w
	}
	if c.AssetID == "" {
		return nil // без исходника нечего показать (субтитры идут через ASS)
	}
	a, ok := b.spec.Assets[c.AssetID]
	if !ok {
		b.warn("клип «%s»: исходник не найден в библиотеке", c.Name)
		return nil
	}
	w.asset = a
	if _, err := os.Stat(a.Path); err != nil {
		b.warn("клип «%s»: файл недоступен", c.Name)
		return nil
	}
	file := a.Path
	if b.spec.UseProxy && a.ProxyPath != "" {
		if _, err := os.Stat(a.ProxyPath); err == nil {
			file = a.ProxyPath
		}
	}
	w.file = file
	w.isImage = c.Kind == projects.ClipImage
	return w
}

// frameOf — номер первого кадра рендера не раньше момента t (кадр k стоит
// на from + k/fps).
func (b *builder) frameOf(t, from int64) int64 {
	d := (t - from) * int64(b.fps)
	if d <= 0 {
		return 0
	}
	return (d + base - 1) / base
}

// frameTick — момент кадра k в тиках (ближайший, если кадр не кратен тику).
func (b *builder) frameTick(k, from int64) int64 {
	return from + (2*k*base+int64(b.fps))/(2*int64(b.fps))
}

// findPrev ищет соседа слева вплотную среди окон (для перехода).
// Сосед вне окна — nil (переход деградирует).
func (b *builder) findPrev(w *win, byID map[string]*win) *win {
	if w.clip.Transition == nil {
		return nil
	}
	S := bt(w.clip.Range.Start)
	for ci := range w.track.Clips {
		o := &w.track.Clips[ci]
		if o.ID == w.clip.ID {
			continue
		}
		os := bt(o.Range.Start)
		if os+bt(o.Range.Dur) == S && os < S {
			return byID[o.ID] // nil, если сосед вне окна
		}
	}
	return nil
}

// checkTransition проверяет/деградирует переход клипа.
func (b *builder) checkTransition(w *win) {
	tr := w.clip.Transition
	if tr == nil {
		return
	}
	if !fx.ValidTransition(tr.Type) {
		b.warn("клип «%s»: неизвестный переход %q — склейка", w.clip.Name, tr.Type)
		w.clip = w.clip.Clone()
		w.clip.Transition = nil
		return
	}
	if tr.Type == "fade" {
		return // наплыв из чёрного — сосед не нужен
	}
	if w.prev == nil {
		if tr.Type == "dissolve" {
			w.transDegrd = "растворение без соседа — наплыв из чёрного"
			wc := w.clip.Clone()
			wc.Transition = &projects.Transition{Type: "fade", DurTicks: tr.DurTicks}
			w.clip = wc
			return
		}
		w.transDegrd = fmt.Sprintf("переход %s без соседа — склейка", tr.Type)
		wc := w.clip.Clone()
		wc.Transition = nil
		w.clip = wc
	}
}

// overlayXY — позиция оверлея клипа (с учётом transition-анимаций).
// Время t — композиционное (от from).
func (b *builder) overlayXY(w *win) (string, string) {
	c := w.clip
	offx := rat(c.Transform.Offset[0], 0)
	offy := rat(c.Transform.Offset[1], 0)
	ax := float64(c.Transform.Anchor[0]) / 2
	ay := float64(c.Transform.Anchor[1]) / 2
	if c.Kind == projects.ClipText {
		// Текст позиционируется целиком: привязка + сдвиг.
		return fmt.Sprintf("(W-w)*%s+(%s)*%d", fmtFloat(ax), fmtFloat(offx), b.W),
			fmt.Sprintf("(H-h)*%s+(%s)*%d", fmtFloat(ay), fmtFloat(offy), b.H)
	}
	// cover/contain/fill: pad/кроп уже применили anchor; здесь центр + сдвиг.
	x := fmt.Sprintf("(W-w)/2+(%s)*%d", fmtFloat(offx), b.W)
	y := fmt.Sprintf("(H-h)/2+(%s)*%d", fmtFloat(offy), b.H)
	if fitOf(c) == projects.FitOriginal {
		x = fmt.Sprintf("(W-w)*%s+(%s)*%d", fmtFloat(ax), fmtFloat(offx), b.W)
		y = fmt.Sprintf("(H-h)*%s+(%s)*%d", fmtFloat(ay), fmtFloat(offy), b.H)
	}
	if c.Transition != nil && (c.Transition.Type == "slide" || c.Transition.Type == "push") {
		// Въезд справа в свою обычную позицию; t — композиционное.
		S := float64(bt(c.Range.Start)-b.spec.From) / base
		D := float64(c.Transition.DurTicks) / base
		x = fmt.Sprintf("(%s)+W*(1-clip((t-(%s))/%s,0,1))", x, fmtFloat(S), fmtFloat(D))
	}
	if w.pushOut {
		// Выезд влево (этот клип — фон push-перехода).
		x = fmt.Sprintf("(%s)-W*clip((t-(%s))/%s,0,1)", x, fmtFloat(w.pushS), fmtFloat(w.pushD))
	}
	return x, y
}

func fitOf(c *projects.Clip) projects.FitRule {
	if c.Transform.Fit == "" {
		return projects.FitAuto
	}
	return c.Transform.Fit
}

// videoChain строит цепочку клипа до оверлея. Возвращает метку.
func (b *builder) videoChain(w *win) (string, error) {
	c := w.clip
	if c.Kind == projects.ClipText {
		return b.textChain(w)
	}
	// Поток клипа — ровно w.frames кадров на сетке fps: обрезка по времени
	// давала то на кадр меньше, то на кадр больше.
	half := 0.5 / float64(b.fps)
	var iv string
	if w.isImage {
		idx := b.addInput([]string{"-loop", "1", "-t", fmtFloat(w.winLenSec + 0.5)}, w.file)
		iv = fmt.Sprintf("[%d:v]", idx)
	} else {
		seek := w.srcOffSec - 1
		if seek < 0 {
			seek = 0
		}
		idx := b.addInput([]string{"-ss", fmtFloat(seek)}, w.file)
		iv = fmt.Sprintf("[%d:v]", idx)
	}
	pre := []string{"setsar=1"}
	if w.isImage {
		pre = append(pre, fmt.Sprintf("fps=%d", b.fps), fmt.Sprintf("trim=end_frame=%d", w.frames))
	} else {
		seek := w.srcOffSec - 1
		if seek < 0 {
			seek = 0
		}
		// Сначала скорость и частота кадров проекта, потом окно: при trim до
		// fps в окно одного кадра у исходника 24 fps (или замедленного) мог
		// не попасть ни один кадр — превью моргало чёрным.
		if w.speed != 1 {
			pre = append(pre, fmt.Sprintf("setpts=PTS/%s", fmtFloat(w.speed)))
		}
		// Первый кадр — ближайший на сетке к старту окна (допуск полкадра).
		a := (w.srcOffSec-seek)/w.speed - half
		pre = append(pre, fmt.Sprintf("fps=%d", b.fps),
			fmt.Sprintf("trim=start=%s,setpts=PTS-STARTPTS", fmtFloat(a)))
		// Исходник мог кончиться раньше окна — на кадр-другой (длина клипа
		// взята из длины файла) или намного (клип растянут): последний кадр
		// замирает, а лишнее срезает счёт кадров.
		pad := int64(2)
		if w.asset != nil && w.asset.DurTimescale > 0 {
			srcDur := float64(w.asset.DurTicks) / float64(w.asset.DurTimescale)
			srcEnd := w.srcOffSec + w.winLenSec*w.speed
			if srcEnd > srcDur+0.05 {
				pad += int64(math.Ceil((srcEnd - srcDur) / w.speed * float64(b.fps)))
				b.warn("клип «%s» длиннее исходника — хвост заморожен", c.Name)
			}
		}
		pre = append(pre, fmt.Sprintf("tpad=stop_mode=clone:stop=%d", pad),
			fmt.Sprintf("trim=end_frame=%d", w.frames))
	}
	// Расширение под переход следующего клипа.
	if w.extFrames > 0 {
		pre = append(pre, fmt.Sprintf("tpad=stop_mode=clone:stop=%d", w.extFrames))
	}
	// Кроп исходника.
	if c.Transform.Crop != nil {
		l := rat(c.Transform.Crop[0], 0)
		tp := rat(c.Transform.Crop[1], 0)
		r := rat(c.Transform.Crop[2], 0)
		bb := rat(c.Transform.Crop[3], 0)
		pre = append(pre, fmt.Sprintf("crop=w='iw*(%s)':h='ih*(%s)':x='iw*%s':y='ih*%s'",
			fmtFloat(1-l-r), fmtFloat(1-tp-bb), fmtFloat(l), fmtFloat(tp)))
	}
	if c.Transform.Rotate != 0 {
		pre = append(pre, fmt.Sprintf("rotate=%s:fillcolor=black",
			fmtFloat(c.Transform.Rotate*3.14159265/180)))
	}
	pre = append(pre, b.fitChain(c)...)
	preLbl := b.label("v")
	b.filters = append(b.filters, fmt.Sprintf("%s%s[%s]", iv, strings.Join(pre, ","), preLbl))
	cur := preLbl
	// Ветвящиеся фоны contain (blur/gradient).
	if bc := backdropBranch(c); bc != "" {
		cur = b.fitBackdrop(w, cur, bc)
	}
	post := []string{}
	// Ken Burns (фаза — от старта клипа: on+off).
	if c.Transform.KenBurns != nil {
		kb := c.Transform.KenBurns
		N := float64(bt(c.Range.Dur)) / base * float64(b.fps)
		if N < 1 {
			N = 1
		}
		off := float64(w.ws-w.cs) / base * float64(b.fps)
		z0 := rat(kb.FromScale, 1)
		z1 := rat(kb.ToScale, 1)
		x0 := rat(kb.FromX, 0.5)
		x1 := rat(kb.ToX, 0.5)
		y0 := rat(kb.FromY, 0.5)
		y1 := rat(kb.ToY, 0.5)
		fr := fmt.Sprintf("(on+%s)/%s", fmtFloat(off), fmtFloat(N))
		post = append(post,
			fmt.Sprintf("scale=%d:%d", b.W*2, b.H*2),
			// (iw-iw/zoom) — запас хода при текущем увеличении; с (iw-ow)
			// zoompan упирался в край и «центр» уезжал в правый нижний угол.
			fmt.Sprintf("zoompan=z='%s+(%s)*%s':x='(iw-iw/zoom)*(%s+(%s)*%s)':y='(ih-ih/zoom)*(%s+(%s)*%s)':d=1:s=%dx%d:fps=%d",
				fmtFloat(z0), fmtFloat(z1-z0), fr,
				fmtFloat(x0), fmtFloat(x1-x0), fr,
				fmtFloat(y0), fmtFloat(y1-y0), fr,
				b.W, b.H, b.fps))
	}
	// Масштаб-множитель.
	if k := rat(c.Transform.Scale, 1); k != 1 {
		post = append(post, fmt.Sprintf("scale=w='iw*%s':h='ih*%s'", fmtFloat(k), fmtFloat(k)))
	}
	// Эффекты.
	var ids []string
	var params []map[string]float64
	for _, e := range c.Effects {
		ids = append(ids, e.Effect)
		params = append(params, e.Params)
	}
	if fxChain := fx.Chain(ids, params, b.pk); fxChain != "" {
		post = append(post, fxChain)
	}
	post = append(post, "format=yuva420p")
	if c.Opacity != 1 {
		post = append(post, fmt.Sprintf("colorchannelmixer=aa=%s", fmtFloat(c.Opacity)))
	}
	// Видео-фейды и переход (потоковое время: 0 = старт окна).
	b.appendVideoFades(w, &post)
	out := b.label("v")
	b.filters = append(b.filters, fmt.Sprintf("[%s]%s[%s]", cur, strings.Join(post, ","), out))
	if fitOf(c) != projects.FitOriginal {
		k := rat(c.Transform.Scale, 1)
		w.outW, w.outH = int(float64(b.W)*k), int(float64(b.H)*k)
	}
	return b.transitionIn(w, out), nil
}

// backdropBranch — нужен ли ветвящийся фон (blur/gradient) для contain.
func backdropBranch(c *projects.Clip) string {
	if fitOf(c) != projects.FitContain {
		return ""
	}
	switch c.Transform.Backdrop {
	case projects.BackdropBlurredSrc:
		return "blur"
	case projects.BackdropGradient:
		return "gradient"
	}
	return ""
}

// fitBackdrop собирает фон-ветку: возвращает метку композиции W×H.
func (b *builder) fitBackdrop(w *win, fg, kind string) string {
	t := &w.clip.Transform
	ax := float64(t.Anchor[0]) / 2
	ay := float64(t.Anchor[1]) / 2
	bg := b.label("bg")
	if kind == "blur" {
		fg2 := b.label("v")
		b.filters = append(b.filters,
			fmt.Sprintf("[%s]split=2[%s][%s]", fg, fg2, bg+"0"),
			fmt.Sprintf("[%s0]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,gblur=sigma=%s[%s]",
				bg, b.W, b.H, b.W, b.H, fmtFloat(20*b.pk), bg))
		fg = fg2
	} else {
		color := "0x" + orDefault(t.BgColor, "000000")
		b.filters = append(b.filters, fmt.Sprintf(
			"gradients=size=%dx%d:c0=%s:c1=black:x0=0:y0=0:x1=0:y1=1:rate=%d,trim=end_frame=%d,format=yuva420p[%s]",
			b.W, b.H, color, b.fps, w.frames+w.extFrames, bg))
	}
	out := b.label("v")
	b.filters = append(b.filters, fmt.Sprintf("[%s][%s]overlay=x='(W-w)*%s':y='(H-h)*%s'[%s]",
		bg, fg, fmtFloat(ax), fmtFloat(ay), out))
	return out
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// fitChain — вписывание в кадр W×H. Ветвящиеся фоны (blur/gradient)
// даёт только scale-уменьшение — ветку строит fitBackdrop.
func (b *builder) fitChain(c *projects.Clip) []string {
	t := &c.Transform
	ax := float64(t.Anchor[0]) / 2
	ay := float64(t.Anchor[1]) / 2
	W, H := b.W, b.H
	switch fitOf(c) {
	case projects.FitCover, projects.FitAuto:
		return []string{
			fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase", W, H),
			fmt.Sprintf("crop=%d:%d:x='(iw-ow)*%s':y='(ih-oh)*%s'", W, H, fmtFloat(ax), fmtFloat(ay)),
		}
	case projects.FitFill:
		return []string{fmt.Sprintf("scale=%d:%d", W, H)}
	case projects.FitOriginal:
		// «Исходный размер» задан в пикселях проекта: при выходе другой
		// ширины (превью 540p, экспорт в 720p) масштабируем так же, как
		// кадр, — иначе клип занимал бы иную долю кадра.
		if b.pk != 1 {
			return []string{fmt.Sprintf("scale=w='iw*%s':h='ih*%s'", fmtFloat(b.pk), fmtFloat(b.pk))}
		}
		return nil
	case projects.FitContain:
		chain := []string{fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", W, H)}
		switch t.Backdrop {
		case projects.BackdropBlurredSrc, projects.BackdropGradient:
			return chain
		default:
			color := "black"
			if t.Backdrop == projects.BackdropColor && t.BgColor != "" {
				color = "0x" + t.BgColor
			}
			if t.Backdrop == projects.BackdropNone {
				chain = append(chain, "format=yuva420p")
				color = "black@0"
			}
			chain = append(chain, fmt.Sprintf("pad=%d:%d:x='(ow-iw)*%s':y='(oh-ih)*%s':color=%s",
				W, H, fmtFloat(ax), fmtFloat(ay), color))
			return chain
		}
	}
	return nil
}

// fadeAt — альфа-фейд с началом в потоковой секунде st. Окно может начаться
// посреди фейда (st < 0), а отрицательный st ffmpeg не принимает: на время
// фейда метки времени сдвигаются вперёд и потом обратно. Так кадр внутри
// фейда получает свою прозрачность, а не «фейд с нуля» (кадр — функция времени).
func fadeAt(name, dir string, st, d float64) []string {
	if st >= 0 {
		return []string{fmt.Sprintf("%s=t=%s:st=%s:d=%s", name, dir, fmtFloat(st), fmtFloat(d))}
	}
	pts := "setpts"
	if name == "afade" {
		pts = "asetpts"
	}
	sh := fmtFloat(-st)
	return []string{
		fmt.Sprintf("%s=PTS+%s/TB", pts, sh),
		fmt.Sprintf("%s=t=%s:st=0:d=%s", name, dir, fmtFloat(d)),
		fmt.Sprintf("%s=PTS-%s/TB", pts, sh),
	}
}

// alphaFade — fadeAt по альфа-каналу видеопотока.
func alphaFade(dir string, st, d float64) []string {
	out := fadeAt("fade", dir, st, d)
	for i, f := range out {
		if strings.HasPrefix(f, "fade=") {
			out[i] = f + ":alpha=1"
		}
	}
	return out
}

// appendVideoFades добавляет фейды клипа в потоковом времени (0 = старт окна).
func (b *builder) appendVideoFades(w *win, chain *[]string) {
	c := w.clip
	win := float64(w.we-w.ws) / base
	if c.FadeInTicks > 0 {
		st := float64(w.cs-w.ws) / base // ≤ 0: окно не раньше клипа
		d := float64(c.FadeInTicks) / base
		if st+d > 0 {
			*chain = append(*chain, alphaFade("in", st, d)...)
		}
	}
	if c.FadeOutTicks > 0 {
		st := float64(w.ce-int64(c.FadeOutTicks)-w.ws) / base
		d := float64(c.FadeOutTicks) / base
		if st < win && st+d > 0 {
			*chain = append(*chain, alphaFade("out", st, d)...)
		}
	}
}

// transitionIn достраивает переход на входе клипа. Время — потоковое
// (0 = старт окна), поэтому старт перехода S ≤ 0, когда окно началось
// внутри клипа; прогресс T при этом продолжается с нужного места.
// slide/push анимируются на оверлее (overlayXY) — здесь поток не меняется.
func (b *builder) transitionIn(w *win, in string) string {
	tr := w.clip.Transition
	if tr == nil {
		return in
	}
	S := float64(w.cs-w.ws) / base
	D := float64(tr.DurTicks) / base
	if D <= 0 || S+D <= 0 {
		return in // переход закончился до начала окна
	}
	typ := tr.Type
	if typ == "zoom" && (w.outW <= 0 || w.outH <= 0) {
		b.warn("клип «%s»: зум-переход при исходном размере недоступен — растворение", w.clip.Name)
		typ = "dissolve"
	}
	T := fmt.Sprintf("clip((t-(%s))/%s,0,1)", fmtFloat(S), fmtFloat(D))
	end := fmtFloat(S + D)
	fadeIn := strings.Join(alphaFade("in", S, D), ",")
	out := b.label("v")
	switch typ {
	case "dissolve", "fade":
		b.filters = append(b.filters, fmt.Sprintf("[%s]%s[%s]", in, fadeIn, out))
	case "wipe":
		// Шторка — маской по альфе: чёрная плашка съезжает вправо, открывая
		// клип слева направо. crop для этого не годится: его ширина считается
		// один раз, а не на каждом кадре.
		c1, c2, a1, a2, blk, m := b.label("v"), b.label("v"), b.label("v"), b.label("v"), b.label("v"), b.label("v")
		b.filters = append(b.filters,
			fmt.Sprintf("[%s]split[%s][%s]", in, c1, c2),
			fmt.Sprintf("[%s]alphaextract,split[%s][%s]", c2, a1, a2),
			fmt.Sprintf("[%s]lutyuv=y=0[%s]", a2, blk),
			fmt.Sprintf("[%s][%s]overlay=x='W*%s':y=0[%s]", a1, blk, T, m),
			fmt.Sprintf("[%s][%s]alphamerge[%s]", c1, m, out))
	case "zoom":
		// Увеличенная копия поверх клипа на время перехода: сам клип через
		// zoompan не идёт и после перехода остаётся нетронутым.
		s1, s2, z := b.label("v"), b.label("v"), b.label("v")
		Tn := fmt.Sprintf("clip((on/%d-(%s))/%s,0,1)", b.fps, fmtFloat(S), fmtFloat(D))
		b.filters = append(b.filters,
			fmt.Sprintf("[%s]split[%s][%s]", in, s1, s2),
			fmt.Sprintf("[%s]trim=end=%s,scale=iw*2:ih*2,zoompan=z='1.2-0.2*%s':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=1:s=%dx%d:fps=%d[%s]",
				s2, end, Tn, w.outW, w.outH, b.fps, z),
			fmt.Sprintf("[%s][%s]overlay=x='(W-w)/2':y='(H-h)/2':format=auto:eof_action=pass,%s[%s]", s1, z, fadeIn, out))
	case "blur":
		// Размытая копия поверх резкой, её альфа гаснет: сила размытия в
		// gblur от времени зависеть не умеет.
		s1, s2, bl := b.label("v"), b.label("v"), b.label("v")
		b.filters = append(b.filters,
			fmt.Sprintf("[%s]split[%s][%s]", in, s1, s2),
			fmt.Sprintf("[%s]trim=end=%s,gblur=sigma=%s,%s[%s]", s2, end, fmtFloat(20*b.pk),
				strings.Join(alphaFade("out", S, D), ","), bl),
			fmt.Sprintf("[%s][%s]overlay=format=auto:eof_action=pass,%s[%s]", s1, bl, fadeIn, out))
	default: // slide, push
		return in
	}
	return out
}

// tailWindow — стоп-кадр клипа, который кончился до окна, но ещё нужен как
// фон перехода следующего клипа (окно началось внутри перехода). Без него
// кадр посреди перехода показывал бы склейку, а не переход.
func (b *builder) tailWindow(tr *projects.Track, ci int, from int64) *win {
	c := &tr.Clips[ci]
	ce := bt(c.Range.Start) + bt(c.Range.Dur)
	if ce > from || c.FadeOutTicks > 0 {
		return nil // затухший клип — прозрачный фон, стоп-кадр не нужен
	}
	var next *projects.Clip
	for i := range tr.Clips {
		if i != ci && bt(tr.Clips[i].Range.Start) == ce {
			next = &tr.Clips[i]
			break
		}
	}
	if next == nil || next.Transition == nil || next.Transition.Type == "fade" ||
		!fx.ValidTransition(next.Transition.Type) || ce+next.Transition.DurTicks <= from {
		return nil
	}
	frame := int64(base) / int64(b.fps)
	w := b.window(c, tr, ce-frame, ce) // последний кадр клипа
	if w == nil {
		return nil
	}
	w.ws, w.we = from, from // на шкале его держит только расширение под переход
	w.fs, w.fe = 0, 0
	return w
}

// textChain — титр через PNG-оверлей (позиция — трансформом клипа).
func (b *builder) textChain(w *win) (string, error) {
	c := w.clip
	if c.Text == "" {
		return "", fmt.Errorf("пустой текст")
	}
	fontFile, err := b.resolveFontPath()
	if err != nil {
		return "", err
	}
	st := subrenderStyle(b.seq.Subtitle, b.W, b.H, fontFile)
	st.FallbackPath = FallbackFontFile(fontFile)
	st.MaxWidth = b.W * 9 / 10
	img, err := subrender.Render(c.Text, st)
	if err != nil {
		return "", err
	}
	pngPath := filepath.Join(b.spec.TmpDir, fmt.Sprintf("text%d.png", b.vctr))
	if err := subrender.SavePNG(img, pngPath); err != nil {
		return "", err
	}
	idx := b.addInput([]string{"-loop", "1", "-framerate", fmt.Sprint(b.fps),
		"-t", fmtFloat(w.winLenSec + 0.5)}, pngPath)
	chain := []string{
		fmt.Sprintf("fps=%d", b.fps),
		fmt.Sprintf("trim=end_frame=%d", w.frames),
		"format=yuva420p",
	}
	if c.Opacity != 1 {
		chain = append(chain, fmt.Sprintf("colorchannelmixer=aa=%s", fmtFloat(c.Opacity)))
	}
	b.appendVideoFades(w, &chain)
	out := b.label("v")
	b.filters = append(b.filters, fmt.Sprintf("[%d:v]%s[%s]", idx, strings.Join(chain, ","), out))
	w.outW, w.outH = img.Bounds().Dx(), img.Bounds().Dy()
	return b.transitionIn(w, out), nil
}

func subrenderStyle(st *projects.SubStyle, W, H int, fontFile string) subrender.Style {
	size := 54
	margin := 0
	_ = margin
	outline := 2
	var color, outlineColor string
	if st != nil {
		if st.SizePx > 0 {
			size = st.SizePx
		}
		outline = st.OutlinePx()
		color, outlineColor = st.Color, st.OutlineColor
	}
	size = size * H / 1080
	if size < 12 {
		size = 12
	}
	return subrender.Style{
		FontPath: fontFile, SizePx: size, Color: color,
		OutlineColor: outlineColor, OutlinePx: outline, MaxWidth: W * 9 / 10,
	}
}

func (b *builder) seqSubMargin() int {
	margin := 60
	if b.seq.Subtitle != nil && b.seq.Subtitle.MarginV > 0 {
		margin = b.seq.Subtitle.MarginV
	}
	return margin * b.H / 1080
}

// resolveFontPath ищет пригодный файл шрифта (см. ResolveFontFile).
func (b *builder) resolveFontPath() (string, error) {
	path, warns, err := ResolveFontFile(b.seq.Subtitle)
	for _, w := range warns {
		b.warn("%s", w)
	}
	return path, err
}

// ResolveFontFile ищет пригодный шрифт под стиль: FontPath → FontName →
// первый со знаками всех трёх языков продукта (иначе армянские реплики
// молча не рисуются) → с кириллицей → любой.
func ResolveFontFile(st *projects.SubStyle) (string, []string, error) {
	var warns []string
	if st != nil && st.FontPath != "" {
		if subtitles.UsableFont(st.FontPath) {
			return st.FontPath, warns, nil
		}
		warns = append(warns, fmt.Sprintf("шрифт %s не годится — взят системный", st.FontPath))
	}
	want := ""
	if st != nil && st.FontName != "" {
		want = strings.ToLower(st.FontName)
	}
	all := autoFonts()
	if want != "" {
		for _, f := range all {
			if strings.ToLower(f.Name) == want {
				return f.Path, warns, nil
			}
		}
		for _, f := range all {
			if strings.Contains(strings.ToLower(f.Name), want) {
				return f.Path, warns, nil
			}
		}
		warns = append(warns, fmt.Sprintf("шрифт %q не найден — автоподбор", st.FontName))
	}
	if p := pickAuto(all); p != "" {
		return p, warns, nil
	}
	return "", warns, fmt.Errorf("в системе нет пригодных шрифтов")
}

func pickAuto(all []subtitles.Font) string {
	for _, sample := range []string{"ԱաБбAa", "Бб"} {
		for _, f := range all {
			if subtitles.Covers(f.Path, sample) {
				return f.Path
			}
		}
	}
	if len(all) > 0 {
		return all[0].Path
	}
	return ""
}

var (
	autoMu   sync.Mutex
	autoPath string
	autoAt   time.Time
)

// FallbackFontFile — запасной шрифт для знаков, которых нет в основном:
// тот, что выбрал бы автоподбор (знаки всех трёх языков). У армянских
// шрифтов системы нет цифр и пунктуации, у латинских — армянского: без
// запасного эти знаки в кадре пропадали. "" — запасной не нужен или его нет.
func FallbackFontFile(main string) string {
	autoMu.Lock()
	if autoPath == "" || time.Since(autoAt) > time.Minute {
		autoPath, autoAt = pickAuto(autoFonts()), time.Now()
	}
	p := autoPath
	autoMu.Unlock()
	if p == main {
		return ""
	}
	return p
}

// autoFonts — пригодные шрифты в порядке автоподбора: обычные файлы раньше
// коллекций, служебные шрифты системы (имя с точки) — последними. Порядок
// держит «Авто» прежним: коллекции стали пригодными позже, и без него старые
// проекты без выбранного шрифта сменили бы вид.
func autoFonts() []subtitles.Font {
	var all []subtitles.Font
	for _, f := range subtitles.ListFonts() {
		if subtitles.UsableFont(f.Path) {
			all = append(all, f)
		}
	}
	rank := func(f subtitles.Font) int {
		r := 0
		if strings.HasPrefix(f.Name, ".") {
			r += 2
		}
		if path, _ := subtitles.SplitFontRef(f.Path); !strings.EqualFold(filepath.Ext(path), ".ttf") &&
			!strings.EqualFold(filepath.Ext(path), ".otf") {
			r++
		}
		return r
	}
	sort.SliceStable(all, func(i, j int) bool { return rank(all[i]) < rank(all[j]) })
	return all
}

// awin — звуковое окно клипа.
type awin struct {
	clip     *projects.Clip
	track    *projects.Track
	file     string
	aOff     float64 // старт окна в исходнике (с)
	winLen   float64
	speed    float64
	offTicks int64 // ws-cs (тики, для огибающей/фейдов)
	ws       int64
}

// audioAssembly строит звук окна. Возвращает метку выхода ("" — тишина).
func (b *builder) audioAssembly(from, to int64) (string, []string, error) {
	var warns []string
	// Группировка по дорожкам для кроссфейдов.
	trackClips := map[string][]*awin{}
	var order []string
	for ti := range b.seq.Tracks {
		tr := &b.seq.Tracks[ti]
		if tr.Muted {
			continue
		}
		if tr.Kind != projects.TrackAudio && tr.Kind != projects.TrackVideo && tr.Kind != projects.TrackOverlay {
			continue
		}
		for ci := range tr.Clips {
			c := &tr.Clips[ci]
			if c.Kind != projects.ClipAudio && c.Kind != projects.ClipVideo {
				continue
			}
			if c.AssetID == "" {
				continue
			}
			a, ok := b.spec.Assets[c.AssetID]
			if !ok || !a.HasAudio {
				continue
			}
			if _, err := os.Stat(a.Path); err != nil {
				continue
			}
			cs := bt(c.Range.Start)
			ce := cs + bt(c.Range.Dur)
			if ce <= from || cs >= to {
				continue
			}
			ws, we := cs, ce
			if ws < from {
				ws = from
			}
			if we > to {
				we = to
			}
			speed := rat(c.Speed, 1)
			if speed <= 0 {
				speed = 1
			}
			file := a.Path
			if b.spec.UseProxy && a.ProxyPath != "" {
				if _, err := os.Stat(a.ProxyPath); err == nil {
					file = a.ProxyPath
				}
			}
			aw := &awin{clip: c, track: tr, file: file,
				aOff:     float64(bt(c.SourceIn))/base + float64(ws-cs)/base*speed,
				winLen:   float64(we-ws) / base,
				speed:    speed,
				offTicks: ws - cs, ws: ws}
			if _, seen := trackClips[tr.ID]; !seen {
				order = append(order, tr.ID)
			}
			trackClips[tr.ID] = append(trackClips[tr.ID], aw)
		}
	}
	if len(order) == 0 {
		return "", warns, nil
	}
	var mixed []string
	for _, tid := range order {
		clips := trackClips[tid]
		sort.Slice(clips, func(i, j int) bool { return clips[i].ws < clips[j].ws })
		// Каждый клип — на своё место (adelay), стыки — их собственными
		// фейдами (afade в audioChain). acrossfade здесь не годится: клипы на
		// шкале не перекрываются, он укорачивал бы группу на длину перехода
		// (звук убегал от картинки) и накладывал фейд второй раз.
		for _, aw := range clips {
			lbl := b.audioChain(aw)
			if vol := aw.track.VolumeOr1(); vol != 1 {
				out := b.label("av")
				b.filters = append(b.filters, fmt.Sprintf("[%s]volume=%s[%s]", lbl, fmtFloat(vol), out))
				lbl = out
			}
			if ms := (aw.ws - from) * 1000 / base; ms > 0 {
				out := b.label("ad")
				b.filters = append(b.filters, fmt.Sprintf("[%s]adelay=%d|%d[%s]", lbl, ms, ms, out))
				lbl = out
			}
			mixed = append(mixed, lbl)
		}
	}
	var out string
	if len(mixed) == 1 {
		out = mixed[0]
	} else {
		out = b.label("am")
		ins := ""
		for _, m := range mixed {
			ins += "[" + m + "]"
		}
		b.filters = append(b.filters, fmt.Sprintf("%samix=inputs=%d:duration=longest:dropout_transition=0:normalize=0[%s]",
			ins, len(mixed), out))
	}
	au := b.seq.AudioOrDefault()
	if au.Master() != 1 {
		next := b.label("am")
		b.filters = append(b.filters, fmt.Sprintf("[%s]volume=%s[%s]", out, fmtFloat(au.Master()), next))
		out = next
	}
	next := b.label("am")
	b.filters = append(b.filters, fmt.Sprintf("[%s]%s[%s]", out, LimiterChain(au.LimiterCeilDb), next))
	out = next
	mode, target := "once", au.LufsTarget
	if au.LufsOff {
		mode = "off"
	}
	if b.spec.Loud != nil {
		mode, target = b.spec.Loud.Mode, b.spec.Loud.Target
	}
	switch mode {
	case "off":
	case "dual":
		next := b.label("am")
		b.filters = append(b.filters, fmt.Sprintf("[%s]%s[%s]", out, LoudnormApply(target, b.spec.Loud.Measured), next))
		out = next
	case "measure":
		next := b.label("am")
		b.filters = append(b.filters, fmt.Sprintf("[%s]loudnorm=I=%g:TP=-1.5:LRA=11:print_format=json[%s]",
			out, target, next))
		out = next
	default:
		next := b.label("am")
		b.filters = append(b.filters, fmt.Sprintf("[%s]%s[%s]", out, LoudnormOnce(target), next))
		out = next
	}
	b.filters = append(b.filters, fmt.Sprintf("[%s]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo[aout]", out))
	return "aout", warns, nil
}

// audioChain — цепочка одного звукового окна.
func (b *builder) audioChain(aw *awin) string {
	c := aw.clip
	seek := aw.aOff - 1
	if seek < 0 {
		seek = 0
	}
	idx := b.addInput([]string{"-ss", fmtFloat(seek)}, aw.file)
	a := aw.aOff - seek
	bb := a + aw.winLen*aw.speed
	chain := []string{fmt.Sprintf("atrim=start=%s:end=%s,asetpts=PTS-STARTPTS", fmtFloat(a), fmtFloat(bb))}
	if tc := AtempoChain(aw.speed); tc != "" {
		chain = append(chain, tc)
	}
	if c.Gain != 1 {
		chain = append(chain, fmt.Sprintf("volume=%s", fmtFloat(c.Gain)))
	}
	if env := EnvelopeExpr(c.Envelope, float64(aw.offTicks)/base); env != "" {
		chain = append(chain, fmt.Sprintf("volume='%s':eval=frame", env))
	}
	// Фейды в потоковом времени (0 = старт окна).
	dur := bt(c.Range.Dur)
	off := aw.offTicks
	winTicks := int64(aw.winLen*base + 0.5)
	if c.FadeInTicks > 0 {
		if re := int64(c.FadeInTicks) - off; re > 0 {
			chain = append(chain, fadeAt("afade", "in", float64(-off)/base, float64(c.FadeInTicks)/base)...)
		}
	}
	if c.FadeOutTicks > 0 {
		rs := dur - int64(c.FadeOutTicks) - off
		if re := dur - off; re > 0 && rs < winTicks {
			chain = append(chain, fadeAt("afade", "out", float64(rs)/base, float64(c.FadeOutTicks)/base)...)
		}
	}
	chain = append(chain, "aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo")
	out := b.label("a")
	b.filters = append(b.filters, fmt.Sprintf("[%d:a]%s[%s]", idx, strings.Join(chain, ","), out))
	return out
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
