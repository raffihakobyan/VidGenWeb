package projects

// Чистые операции монтажа (§4.1): сплит, трим, roll, slip, slide, move, insert.
// Живут здесь, а не в internal/timeline: работают с типами документа,
// а timeline не может импортировать projects (цикл). Без IO — длительности
// исходников приходят через Resolver. Ошибки — словами (§4.1).

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"vidgen-web/internal/timeline"
)

// MinClipBaseTicks — минимальная длина клипа в базовых тиках (~полкадра 30fps).
const MinClipBaseTicks = int64(1000)

// base — базовый масштаб для арифметики операций.
const base = timeline.BaseTimescale

// MediaInfo — сведения об исходнике клипа.
type MediaInfo struct {
	Kind   string // video|audio|image
	Dur    timeline.Time
	HasDur bool // false у картинок: один кадр, трим свободный
}

// Resolver отдаёт сведения об исходнике. ok=false — исходник неизвестен
// (удалён из библиотеки): консервативно разрешаем, кроме slip.
type Resolver func(assetID string) (MediaInfo, bool)

// bt переводит время в базовые тики.
func bt(t timeline.Time) int64 { return t.Rescale(base).Ticks }

// mk собирает время в заданном масштабе из базовых тиков.
func mk(ticks int64, ts int32) timeline.Time {
	return timeline.At(ticks, base).Rescale(ts)
}

// speed разбирает "num/den" (кривое → 1/1).
func speed(s string) (int64, int64) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return 1, 1
	}
	num, err1 := strconv.ParseInt(parts[0], 10, 64)
	den, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || den <= 0 || num <= 0 {
		return 1, 1
	}
	return num, den
}

// srcLen считает расход исходника за timeline-отрезок при скорости.
func srcLen(tlTicks, num, den int64) int64 { return tlTicks * num / den }

// tlLen считает timeline-отрезок за расход исходника.
func tlLen(srcTicks, num, den int64) int64 { return srcTicks * den / num }

// clipPos — положение клипа в документе.
type clipPos struct {
	seq   *Sequence
	track *Track
	idx   int
}

func (p *clipPos) clip() *Clip { return &p.track.Clips[p.idx] }

// sortTrack приводит дорожку к каноническому порядку (по старту).
func sortTrack(t *Track) {
	sort.SliceStable(t.Clips, func(i, j int) bool {
		return bt(t.Clips[i].Range.Start) < bt(t.Clips[j].Range.Start)
	})
}

// locate находит клип (дорожку предварительно сортирует).
func locate(doc *Document, seqID, clipID string) (*clipPos, *CommandError) {
	seq := findSequence(doc, seqID)
	if seq == nil {
		return nil, &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	for ti := range seq.Tracks {
		sortTrack(&seq.Tracks[ti])
		for ci := range seq.Tracks[ti].Clips {
			if seq.Tracks[ti].Clips[ci].ID == clipID {
				return &clipPos{seq: seq, track: &seq.Tracks[ti], idx: ci}, nil
			}
		}
	}
	return nil, &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
}

// members возвращает группу клипа (связи A/V, §4.1): все с тем же LinkGroup
// в той же секвенции, включая сам клип. Без группы — только сам.
func members(doc *Document, at *clipPos) []*clipPos {
	self := at.clip()
	if self.LinkGroup == "" {
		return []*clipPos{at}
	}
	seq := findSequence(doc, at.seq.ID)
	var out []*clipPos
	for ti := range seq.Tracks {
		sortTrack(&seq.Tracks[ti])
		for ci := range seq.Tracks[ti].Clips {
			if seq.Tracks[ti].Clips[ci].LinkGroup == self.LinkGroup {
				out = append(out, &clipPos{seq: seq, track: &seq.Tracks[ti], idx: ci})
			}
		}
	}
	return out
}

// srcInfo отдаёт сведения об исходнике клипа.
func srcInfo(c *Clip, res Resolver) (MediaInfo, bool) {
	if c.AssetID == "" {
		return MediaInfo{}, false // текст/субтитры: исходника нет, трим свободный
	}
	if res == nil {
		return MediaInfo{}, false
	}
	return res(c.AssetID)
}

// overlap — пересечение [s1,e1) и [s2,e2) в базовых тиках.
func overlap(s1, e1, s2, e2 int64) bool { return s1 < e2 && s2 < e1 }

// lockedErr — отказ для запертой дорожки.
func lockedErr() *CommandError {
	return &CommandError{Message: "Дорожка заперта.", Action: "Отоприте дорожку."}
}

// splitAtPoint режет клип под точкой (для insert): строго внутри с отступом.
// Нечего резать — тихо ничего не делает.
func splitAtPoint(doc *Document, seqID, trackID string, s int64) {
	track := findTrack(doc, seqID, trackID)
	if track == nil || track.Locked {
		return
	}
	sortTrack(track)
	for _, c := range track.Clips {
		st := bt(c.Range.Start)
		en := st + bt(c.Range.Dur)
		if s > st+MinClipBaseTicks && s < en-MinClipBaseTicks {
			_ = OpSplit(doc, seqID, c.ID, timeline.At(s, base))
			return
		}
	}
}

func clamp(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// --- split ---

// OpSplit режет клип в точке at. Связи сохраняются на обеих половинах.
func OpSplit(doc *Document, seqID, clipID string, at timeline.Time) error {
	atQT, ce := locate(doc, seqID, clipID)
	if ce != nil {
		return ce
	}
	if atQT.track.Locked {
		return lockedErr()
	}
	c := atQT.clip()
	start, dur := bt(c.Range.Start), bt(c.Range.Dur)
	cut := bt(at)
	if cut <= start || cut >= start+dur {
		return &CommandError{Message: "Точка разреза вне клипа.", Action: "Поставьте курсор внутрь клипа."}
	}
	if cut-start < MinClipBaseTicks || start+dur-cut < MinClipBaseTicks {
		return &CommandError{Message: "Точка слишком близко к краю клипа.",
			Action: "Отступите хотя бы на кадр от края."}
	}
	num, den := speed(c.Speed)
	off := cut - start
	left := *c
	right := *c
	detach(&right) // половины не должны делить срезы и указатели
	right.ID = genID()
	left.Range.Dur = mk(off, c.Range.Dur.Timescale)
	right.Range.Start = mk(cut, c.Range.Start.Timescale)
	right.Range.Dur = mk(dur-off, c.Range.Dur.Timescale)
	right.SourceIn = mk(bt(c.SourceIn)+srcLen(off, num, den), c.SourceIn.Timescale)
	// Ключевые кадры и огибающая — относительно старта клипа, липнут к
	// контенту: разрез делит их по сторонам, правая сторона перебазируется.
	left.Keyframes, right.Keyframes = splitKeyframes(c.Keyframes, off)
	left.Envelope, right.Envelope = splitEnvelope(c.Envelope, off)
	// Вход клипа остаётся левой половине, выход — правой. Иначе на месте
	// разреза появлялись затухание, появление и второй переход входа.
	splitCueText(c, &left, &right, off)
	left.FadeOutTicks = 0
	right.FadeInTicks = 0
	right.Transition = nil
	clampFades(&left)
	clampFades(&right)
	atQT.track.Clips[atQT.idx] = left
	atQT.track.Clips = append(atQT.track.Clips[:atQT.idx+1], append([]Clip{right}, atQT.track.Clips[atQT.idx+1:]...)...)
	return nil
}

func splitKeyframes(all []Keyframe, off int64) ([]Keyframe, []Keyframe) {
	var l, r []Keyframe
	for _, k := range all {
		if bt(k.At) < off {
			l = append(l, k)
		} else {
			k.At = mk(bt(k.At)-off, k.At.Timescale)
			r = append(r, k)
		}
	}
	return l, r
}

func splitEnvelope(all []EnvelopePoint, off int64) ([]EnvelopePoint, []EnvelopePoint) {
	var l, r []EnvelopePoint
	for _, p := range all {
		if bt(p.At) < off {
			l = append(l, p)
		} else {
			p.At = mk(bt(p.At)-off, p.At.Timescale)
			r = append(r, p)
		}
	}
	return l, r
}

// shiftKeys сдвигает ключи и огибающую на d базовых тиков (липнут к контенту).
func shiftKeys(c *Clip, d int64) {
	for i := range c.Keyframes {
		c.Keyframes[i].At = mk(bt(c.Keyframes[i].At)+d, c.Keyframes[i].At.Timescale)
	}
	for i := range c.Envelope {
		c.Envelope[i].At = mk(bt(c.Envelope[i].At)+d, c.Envelope[i].At.Timescale)
	}
	for i := range c.Words {
		c.Words[i].Start += d // тайминги слов — тоже от старта клипа
	}
}

// OpSplitAll режет сквозной разрез: все незапертые дорожки в точке at.
// Возвращает число разрезов.
func OpSplitAll(doc *Document, seqID string, at timeline.Time) (int, error) {
	seq := findSequence(doc, seqID)
	if seq == nil {
		return 0, &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	cut := bt(at)
	n := 0
	for ti := range seq.Tracks {
		if seq.Tracks[ti].Locked {
			continue
		}
		sortTrack(&seq.Tracks[ti])
		for _, c := range seq.Tracks[ti].Clips {
			s, e := bt(c.Range.Start), bt(c.Range.Start)+bt(c.Range.Dur)
			if cut > s+MinClipBaseTicks && cut < e-MinClipBaseTicks {
				if err := OpSplit(doc, seqID, c.ID, at); err == nil {
					n++
				}
				break
			}
		}
	}
	if n == 0 {
		return 0, &CommandError{Message: "На этой позиции нечего резать.",
			Action: "Поставьте курсор внутрь клипа."}
	}
	return n, nil
}

// splitCueText делит текст реплики по времени разреза: слова, начавшиеся до
// него, остаются слева, остальные уходят вправо (раньше обе половины получали
// весь текст). Если одной из сторон слов не досталось — текст не трогаем.
func splitCueText(c, left, right *Clip, off int64) {
	if c.Kind != ClipSubtitle && c.Kind != ClipText {
		return
	}
	words := CueWordsOf(c)
	cut := 0
	for cut < len(words) && words[cut].Start+words[cut].Dur/2 < off {
		cut++
	}
	if cut == 0 || cut == len(words) {
		// Все слова по одну сторону: текст остаётся обеим половинам, а тайминги
		// слов — той, где слова звучат; другая делит время заново.
		keep, other := left, right
		if cut == 0 {
			keep, other = right, left
			for i := range keep.Words {
				keep.Words[i].Start = max(keep.Words[i].Start-off, 0)
			}
		}
		if other.WordsAuto = anyWordEdits(other.Words); !other.WordsAuto {
			other.Words = nil
		}
		return
	}
	join := func(ws []CueWord) string {
		parts := make([]string, len(ws))
		for i, w := range ws {
			parts[i] = w.Text
		}
		return strings.Join(parts, " ")
	}
	lw := append([]CueWord(nil), words[:cut]...)
	rw := append([]CueWord(nil), words[cut:]...)
	for i := range rw {
		rw[i].Start = max(rw[i].Start-off, 0)
	}
	left.Text, right.Text = join(lw), join(rw)
	left.Name, right.Name = excerpt(left.Text), excerpt(right.Text)
	// Слова храним, когда тайминги настоящие (тогда как есть) или есть личные
	// правки (тогда время половина делит заново).
	stored := len(c.Words) == len(words)
	real := stored && !c.WordsAuto
	left.Words, right.Words = nil, nil
	if real || stored && anyWordEdits(lw) {
		left.Words = lw
	}
	if real || stored && anyWordEdits(rw) {
		right.Words = rw
	}
	left.WordsAuto = !real && left.Words != nil
	right.WordsAuto = !real && right.Words != nil
}

// detach переносит срезы и указатели клипа-копии в собственную память: после
// `b := *a` правка слов, эффектов или кадрирования одной копии меняла и другую.
func detach(c *Clip) {
	c.Words = append([]CueWord(nil), c.Words...)
	c.Envelope = append([]EnvelopePoint(nil), c.Envelope...)
	c.Keyframes = append([]Keyframe(nil), c.Keyframes...)
	if c.Effects != nil {
		fx := make([]EffectInstance, len(c.Effects))
		for i, e := range c.Effects {
			fx[i] = EffectInstance{Effect: e.Effect}
			if e.Params != nil {
				fx[i].Params = make(map[string]float64, len(e.Params))
				for k, v := range e.Params {
					fx[i].Params[k] = v
				}
			}
		}
		c.Effects = fx
	}
	if c.Transform.Crop != nil {
		crop := *c.Transform.Crop
		c.Transform.Crop = &crop
	}
	if c.Transform.KenBurns != nil {
		kb := *c.Transform.KenBurns
		c.Transform.KenBurns = &kb
	}
	if c.Transition != nil {
		tr := *c.Transition
		c.Transition = &tr
	}
}

// clampFades ужимает фейды и переход под новую длину клипа (не больше половины).
func clampFades(c *Clip) {
	half := bt(c.Range.Dur) / 2
	if c.FadeInTicks > half {
		c.FadeInTicks = half
	}
	if c.FadeOutTicks > half {
		c.FadeOutTicks = half
	}
	if c.Transition != nil && c.Transition.DurTicks > half {
		c.Transition.DurTicks = half
	}
}

// timedSource — у клипа исходник со шкалой времени (видео, звук): край
// нельзя увести раньше его начала. Картинка — стоп-кадр, её тянут свободно.
func timedSource(c *Clip) bool {
	return c.AssetID != "" && c.Kind != ClipImage
}

// --- trim ---

// trimRange считает допустимый диапазон дельты для края клипа.
// edge: "head" (двигаем старт) или "tail". Дельта в базовых тиках.
func trimRange(doc *Document, at *clipPos, edge string, res Resolver) (int64, int64, *CommandError) {
	c := at.clip()
	start := bt(c.Range.Start)
	dur := bt(c.Range.Dur)
	num, den := speed(c.Speed)
	srcIn := bt(c.SourceIn)
	const inf = int64(1) << 60
	if edge == "tail" {
		lo := MinClipBaseTicks - dur
		hi := inf
		if mi, ok := srcInfo(c, res); ok && mi.HasDur {
			avail := bt(mi.Dur) - (srcIn + srcLen(dur, num, den))
			hi = tlLen(avail, num, den)
		}
		if at.idx+1 < len(at.track.Clips) {
			next := bt(at.track.Clips[at.idx+1].Range.Start)
			if hi > next-(start+dur) {
				hi = next - (start + dur)
			}
		}
		return lo, hi, nil
	}
	// head
	hi := dur - MinClipBaseTicks
	lo := -start // не раньше нуля
	if at.idx > 0 {
		prevEnd := bt(at.track.Clips[at.idx-1].Range.Start) + bt(at.track.Clips[at.idx-1].Range.Dur)
		if lo < prevEnd-start {
			lo = prevEnd - start
		}
	}
	if timedSource(c) {
		if srcLo := -tlLen(srcIn, num, den); lo < srcLo {
			lo = srcLo // не раньше начала исходника
		}
	}
	return lo, hi, nil
}

// OpTrim двигает край клипа (и его группы) на delta базовых тиков.
// Частично возможный трим — упирается в предел; невозможный — ошибка словами.
func OpTrim(doc *Document, seqID, clipID, edge string, delta int64, res Resolver) error {
	if edge != "head" && edge != "tail" {
		return &CommandError{Message: "Край: head или tail.", Action: "Укажите край клипа."}
	}
	at, ce := locate(doc, seqID, clipID)
	if ce != nil {
		return ce
	}
	grp := members(doc, at)
	lo, hi := int64(-1)<<60, int64(1)<<60
	for _, m := range grp {
		if m.track.Locked {
			return lockedErr()
		}
		mlo, mhi, ce := trimRange(doc, m, edge, res)
		if ce != nil {
			return ce
		}
		lo, hi = max(lo, mlo), min(hi, mhi)
	}
	if lo > hi {
		return &CommandError{Message: "Группу двигать некуда — держит сосед.",
			Action: "Освободите место рядом."}
	}
	d := clamp(delta, lo, hi)
	if d == 0 && delta != 0 {
		if edge == "tail" && delta > 0 {
			return &CommandError{Message: trimBlockReason(doc, at, edge, res),
				Action: "Освободите место или укоротите соседний клип."}
		}
		return &CommandError{Message: "Край упёрся в предел.", Action: trimBlockReason(doc, at, edge, res)}
	}
	for _, m := range grp {
		applyTrim(m.clip(), edge, d)
		if edge == "head" {
			shiftKeys(m.clip(), -d) // контент сдвинулся — ключи за ним
		}
	}
	return nil
}

func trimBlockReason(doc *Document, at *clipPos, edge string, res Resolver) string {
	c := at.clip()
	if edge == "tail" {
		if mi, ok := srcInfo(c, res); ok && mi.HasDur {
			num, den := speed(c.Speed)
			if bt(c.SourceIn)+srcLen(bt(c.Range.Dur), num, den) >= bt(mi.Dur) {
				return "Вышли за край исходника."
			}
		}
		return "Сосед мешает."
	}
	if bt(c.SourceIn) <= 0 && timedSource(c) {
		return "Дошли до начала исходника."
	}
	return "Сосед мешает."
}

func applyTrim(c *Clip, edge string, d int64) {
	num, den := speed(c.Speed)
	if edge == "tail" {
		c.Range.Dur = mk(bt(c.Range.Dur)+d, c.Range.Dur.Timescale)
		return
	}
	c.Range.Start = mk(bt(c.Range.Start)+d, c.Range.Start.Timescale)
	c.Range.Dur = mk(bt(c.Range.Dur)-d, c.Range.Dur.Timescale)
	c.SourceIn = mk(bt(c.SourceIn)+srcLen(d, num, den), c.SourceIn.Timescale)
}

// --- roll ---

// OpRoll катит монтажную точку между клипом leftID и его правым соседом.
func OpRoll(doc *Document, seqID, leftID string, delta int64, res Resolver) error {
	at, ce := locate(doc, seqID, leftID)
	if ce != nil {
		return ce
	}
	if at.track.Locked {
		return lockedErr()
	}
	if at.idx+1 >= len(at.track.Clips) {
		return &CommandError{Message: "Справа нет клипа.", Action: "Катить можно только стык двух клипов."}
	}
	a := &at.track.Clips[at.idx]
	b := &at.track.Clips[at.idx+1]
	aEnd := bt(a.Range.Start) + bt(a.Range.Dur)
	if aEnd != bt(b.Range.Start) {
		return &CommandError{Message: "Между клипами пустота — катить нечего.",
			Action: "Сомкните клипы или двигайте край тримом."}
	}
	lo, hi := rollRange(a, b, res)
	if lo > hi {
		return &CommandError{Message: "Стык двигать некуда.", Action: "Мешают края исходников."}
	}
	d := clamp(delta, lo, hi)
	if d == 0 && delta != 0 {
		return &CommandError{Message: "Стык упёрся в край исходника.", Action: "Двигайте в другую сторону."}
	}
	bnum, bden := speed(b.Speed)
	a.Range.Dur = mk(bt(a.Range.Dur)+d, a.Range.Dur.Timescale)
	b.Range.Start = mk(bt(b.Range.Start)+d, b.Range.Start.Timescale)
	b.Range.Dur = mk(bt(b.Range.Dur)-d, b.Range.Dur.Timescale)
	b.SourceIn = mk(bt(b.SourceIn)+srcLen(d, bnum, bden), b.SourceIn.Timescale)
	shiftKeys(b, -d)
	return nil
}

func rollRange(a, b *Clip, res Resolver) (int64, int64) {
	const inf = int64(1) << 60
	lo, hi := -inf, inf
	anum, aden := speed(a.Speed)
	bnum, bden := speed(b.Speed)
	// Левый: длина и край исходника.
	if l := MinClipBaseTicks - bt(a.Range.Dur); lo < l {
		lo = l
	}
	if mi, ok := srcInfo(a, res); ok && mi.HasDur {
		avail := bt(mi.Dur) - (bt(a.SourceIn) + srcLen(bt(a.Range.Dur), anum, aden))
		if h := tlLen(avail, anum, aden); hi > h {
			hi = h
		}
	}
	// Правый: длина и начало исходника.
	if h := bt(b.Range.Dur) - MinClipBaseTicks; hi > h {
		hi = h
	}
	if timedSource(b) {
		if l := -tlLen(bt(b.SourceIn), bnum, bden); lo < l {
			lo = l
		}
	}
	return lo, hi
}

// --- slip ---

// OpSlip двигает окно исходника внутри неподвижного клипа (и группы).
func OpSlip(doc *Document, seqID, clipID string, delta int64, res Resolver) error {
	at, ce := locate(doc, seqID, clipID)
	if ce != nil {
		return ce
	}
	grp := members(doc, at)
	lo, hi := int64(-1)<<60, int64(1)<<60
	for _, m := range grp {
		if m.track.Locked {
			return lockedErr()
		}
		c := m.clip()
		mi, ok := srcInfo(c, res)
		if c.AssetID == "" || (ok && !mi.HasDur) {
			return &CommandError{Message: fmt.Sprintf("«%s»: двигать по исходнику некуда.", c.Name),
				Action: "У картинки и текста нет длительности исходника."}
		}
		if !ok {
			return &CommandError{Message: "Неизвестна длительность исходника.",
				Action: "Проверьте, что файл на месте в библиотеке."}
		}
		num, den := speed(c.Speed)
		srcIn := bt(c.SourceIn)
		used := srcLen(bt(c.Range.Dur), num, den)
		mlo := -tlLen(srcIn, num, den)
		mhi := tlLen(bt(mi.Dur)-srcIn-used, num, den)
		lo, hi = max(lo, mlo), min(hi, mhi)
	}
	if lo > hi {
		return &CommandError{Message: "Двигать некуда.", Action: "Клип уже во всю длину исходника."}
	}
	d := clamp(delta, lo, hi)
	if d == 0 && delta != 0 {
		return &CommandError{Message: "Вышли за край исходника.", Action: "Двигайте в другую сторону."}
	}
	for _, m := range grp {
		c := m.clip()
		num, den := speed(c.Speed)
		c.SourceIn = mk(bt(c.SourceIn)+srcLen(d, num, den), c.SourceIn.Timescale)
		shiftKeys(c, -d)
	}
	return nil
}

// --- slide ---

// OpSlide двигает клип по таймлайну, соседи поглощают сдвиг (контент тот же).
func OpSlide(doc *Document, seqID, clipID string, delta int64, res Resolver) error {
	at, ce := locate(doc, seqID, clipID)
	if ce != nil {
		return ce
	}
	if at.track.Locked {
		return lockedErr()
	}
	grp := members(doc, at)
	if len(grp) > 1 {
		return &CommandError{Message: "Группы целиком не скользят.",
			Action: "Двигайте группу операцией move."}
	}
	if at.idx == 0 || at.idx+1 >= len(at.track.Clips) {
		return &CommandError{Message: "Для скольжения нужны соседи с обеих сторон.",
			Action: "Сомкните клипы или двигайте операцией move."}
	}
	prev := &at.track.Clips[at.idx-1]
	c := at.clip()
	next := &at.track.Clips[at.idx+1]
	start := bt(c.Range.Start)
	if bt(prev.Range.Start)+bt(prev.Range.Dur) != start || start+bt(c.Range.Dur) != bt(next.Range.Start) {
		return &CommandError{Message: "Клип не сомкнут с соседями.", Action: "Сомкните клипы вплотную."}
	}
	lo, hi := slideRange(prev, next, res)
	if lo > hi {
		return &CommandError{Message: "Скользить некуда.", Action: "Мешают края исходников соседей."}
	}
	d := clamp(delta, lo, hi)
	if d == 0 && delta != 0 {
		return &CommandError{Message: "Сосед мешает.", Action: "Укоротите соседний клип."}
	}
	nnum, nden := speed(next.Speed)
	c.Range.Start = mk(start+d, c.Range.Start.Timescale)
	prev.Range.Dur = mk(bt(prev.Range.Dur)+d, prev.Range.Dur.Timescale)
	next.Range.Start = mk(bt(next.Range.Start)+d, next.Range.Start.Timescale)
	next.Range.Dur = mk(bt(next.Range.Dur)-d, next.Range.Dur.Timescale)
	next.SourceIn = mk(bt(next.SourceIn)+srcLen(d, nnum, nden), next.SourceIn.Timescale)
	shiftKeys(next, -d)
	return nil
}

func slideRange(prev, next *Clip, res Resolver) (int64, int64) {
	const inf = int64(1) << 60
	lo, hi := -inf, inf
	pnum, pden := speed(prev.Speed)
	nnum, nden := speed(next.Speed)
	// Левый сосед: длина и край исходника (при расширении).
	if l := MinClipBaseTicks - bt(prev.Range.Dur); lo < l {
		lo = l
	}
	if mi, ok := srcInfo(prev, res); ok && mi.HasDur {
		avail := bt(mi.Dur) - (bt(prev.SourceIn) + srcLen(bt(prev.Range.Dur), pnum, pden))
		if h := tlLen(avail, pnum, pden); hi > h {
			hi = h
		}
	}
	// Правый сосед: длина и начало исходника.
	if h := bt(next.Range.Dur) - MinClipBaseTicks; hi > h {
		hi = h
	}
	if timedSource(next) {
		if l := -tlLen(bt(next.SourceIn), nnum, nden); lo < l {
			lo = l
		}
	}
	return lo, hi
}

// --- move ---

// OpMove двигает клип (и группу) на новую позицию, возможно на другую дорожку.
// mode: "overwrite" (в занятое — ошибка) или "insert" (раздвинуть последующие).
// Группы — только overwrite.
func OpMove(doc *Document, seqID, clipID string, newStart timeline.Time, newTrackID, mode string) error {
	if mode == "" {
		mode = "overwrite"
	}
	if mode != "overwrite" && mode != "insert" {
		return &CommandError{Message: "Режим: overwrite или insert.", Action: "Укажите режим перемещения."}
	}
	at, ce := locate(doc, seqID, clipID)
	if ce != nil {
		return ce
	}
	grp := members(doc, at)
	if len(grp) > 1 && mode == "insert" {
		return &CommandError{Message: "Группу целиком можно двигать только в свободное место.",
			Action: "Используйте режим overwrite."}
	}
	targetID := at.track.ID
	if newTrackID != "" {
		targetID = newTrackID
	}
	seq := findSequence(doc, seqID)
	var target *Track
	for i := range seq.Tracks {
		if seq.Tracks[i].ID == targetID {
			target = &seq.Tracks[i]
			break
		}
	}
	if target == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	if target.Locked || at.track.Locked {
		return lockedErr()
	}
	ns := bt(newStart)
	if ns < 0 {
		return &CommandError{Message: "Позиция раньше нуля.", Action: "Двигайте вправо."}
	}
	// Совместимость видов: переезжает только схваченный клип,
	// остальные члены группы остаются на своих дорожках.
	if !trackAccepts(target.Kind, at.clip().Kind) {
		return &CommandError{
			Message: fmt.Sprintf("Дорожка %s не принимает клипы вида %s.", target.Kind, at.clip().Kind),
			Action:  "Выберите дорожку подходящего вида."}
	}
	selfID := at.clip().ID
	delta := ns - bt(at.clip().Range.Start)
	if mode == "overwrite" {
		// Проверка всех членов группы на новом месте.
		for _, m := range grp {
			c := m.clip()
			t := m.track
			if c.ID == selfID {
				t = target
			}
			s := bt(c.Range.Start) + delta
			e := s + bt(c.Range.Dur)
			for _, o := range t.Clips {
				if o.ID == c.ID || inGroup(grp, o.ID) {
					continue
				}
				if overlap(s, e, bt(o.Range.Start), bt(o.Range.Start)+bt(o.Range.Dur)) {
					return &CommandError{Message: fmt.Sprintf("Место занято: мешает «%s».", o.Name),
						Action: "Освободите место или используйте режим insert."}
				}
			}
		}
		for _, m := range grp {
			c := m.clip()
			c.Range.Start = mk(bt(c.Range.Start)+delta, c.Range.Start.Timescale)
		}
		// Переезд схваченного клипа на другую дорожку.
		if target.ID != at.track.ID {
			moved := *at.clip()
			at.track.Clips = append(at.track.Clips[:at.idx], at.track.Clips[at.idx+1:]...)
			target.Clips = append(target.Clips, moved)
			sortTrack(target)
		} else {
			sortTrack(at.track)
		}
		return nil
	}
	// insert, одиночный клип: снять копию, разрезать под точкой, раздвинуть, положить.
	moved := *at.clip()
	d := bt(moved.Range.Dur)
	at.track.Clips = append(at.track.Clips[:at.idx], at.track.Clips[at.idx+1:]...)
	splitAtPoint(doc, seqID, target.ID, ns)
	sortTrack(target)
	for i := range target.Clips {
		if bt(target.Clips[i].Range.Start) >= ns {
			target.Clips[i].Range.Start = mk(bt(target.Clips[i].Range.Start)+d, target.Clips[i].Range.Start.Timescale)
		}
	}
	moved.Range.Start = mk(ns, moved.Range.Start.Timescale)
	target.Clips = append(target.Clips, moved)
	sortTrack(target)
	return nil
}

func inGroup(grp []*clipPos, id string) bool {
	for _, m := range grp {
		if m.clip().ID == id {
			return true
		}
	}
	return false
}

// trackAccepts — совместимость вида клипа и дорожки.
func trackAccepts(track TrackKind, clip ClipKind) bool {
	switch clip {
	case ClipVideo, ClipImage:
		return track == TrackVideo || track == TrackOverlay
	case ClipAudio:
		return track == TrackAudio
	case ClipText:
		return track == TrackSubtitle || track == TrackOverlay
	case ClipSubtitle:
		return track == TrackSubtitle
	}
	return false
}

// --- insert ---

// OpInsert вставляет готовый клип на дорожку.
// mode: "insert" (раздвинуть) или "overwrite" (в занятое — ошибка).
func OpInsert(doc *Document, seqID, trackID string, c Clip, mode string) error {
	seq := findSequence(doc, seqID)
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	var track *Track
	for i := range seq.Tracks {
		if seq.Tracks[i].ID == trackID {
			track = &seq.Tracks[i]
			break
		}
	}
	if track == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	if track.Locked {
		return &CommandError{Message: "Дорожка заперта.", Action: "Отоприте дорожку."}
	}
	if !trackAccepts(track.Kind, c.Kind) {
		return &CommandError{Message: fmt.Sprintf("Дорожка %s не принимает клипы вида %s.", track.Kind, c.Kind),
			Action: "Выберите дорожку подходящего вида."}
	}
	s := bt(c.Range.Start)
	d := bt(c.Range.Dur)
	if s < 0 {
		return &CommandError{Message: "Позиция раньше нуля.", Action: "Вставляйте на нуле или правее."}
	}
	if d < MinClipBaseTicks {
		return &CommandError{Message: "Клип короче кадра.", Action: "Увеличьте длительность."}
	}
	sortTrack(track)
	if mode == "" {
		mode = "insert"
	}
	if mode == "overwrite" {
		for _, o := range track.Clips {
			if overlap(s, s+d, bt(o.Range.Start), bt(o.Range.Start)+bt(o.Range.Dur)) {
				return &CommandError{Message: fmt.Sprintf("Место занято: мешает «%s».", o.Name),
					Action: "Вставьте в режиме insert или освободите место."}
			}
		}
	} else if mode == "insert" {
		splitAtPoint(doc, seqID, track.ID, s)
		// Точка у самого края клипа (ближе кадра) клип не режет. Оставь её
		// как есть — клип не сдвинется, и новый ляжет поверх него. Притягиваем
		// точку к этому краю: вставка встаёт вплотную перед клипом или за ним.
		for i := range track.Clips {
			os := bt(track.Clips[i].Range.Start)
			oe := os + bt(track.Clips[i].Range.Dur)
			if s > os && s < oe {
				if s-os <= oe-s {
					s = os
				} else {
					s = oe
				}
				c.Range.Start = mk(s, c.Range.Start.Timescale)
				break
			}
		}
		for i := range track.Clips {
			if bt(track.Clips[i].Range.Start) >= s {
				track.Clips[i].Range.Start = mk(bt(track.Clips[i].Range.Start)+d, track.Clips[i].Range.Start.Timescale)
			}
		}
	} else {
		return &CommandError{Message: "Режим: overwrite или insert.", Action: "Укажите режим вставки."}
	}
	if c.ID == "" {
		c.ID = genID()
	}
	track.Clips = append(track.Clips, c)
	sortTrack(track)
	return nil
}
