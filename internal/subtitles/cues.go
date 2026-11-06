package subtitles

import (
	"sort"
	"strings"
)

// Word — слово с таймингами (секунды).
type Word struct {
	Text       string
	Start, End float64
}

// WordsToCues группирует слова в реплики (≤42 символа, разрыв >0.8с, CPS).
// Без слов — одна приблизительная реплика на всю длину.
func WordsToCues(words []Word, fullText string, durSec float64, maxCPS int) []Segment {
	if len(words) == 0 {
		if strings.TrimSpace(fullText) == "" {
			return nil
		}
		return []Segment{{StartTicks: 0, DurTicks: int64(durSec * Base), Text: fullText, Approx: true}}
	}
	var out []Segment
	var cur []Word
	flush := func() {
		if len(cur) == 0 {
			return
		}
		var b strings.Builder
		for i, w := range cur {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(w.Text)
		}
		start := int64(cur[0].Start * Base)
		end := int64(cur[len(cur)-1].End * Base)
		if end <= start {
			end = start + Base
		}
		seg := Segment{StartTicks: start, DurTicks: end - start, Text: b.String()}
		for _, w := range cur {
			// Слово из нескольких частей («не-а», пробел внутри) сломало бы
			// соответствие «слово ↔ токен текста» — тогда слова не отдаём.
			if len(strings.Fields(w.Text)) != 1 {
				seg.Words = nil
				break
			}
			ws := int64(w.Start*Base) - start
			seg.Words = append(seg.Words, SegWord{Text: w.Text, StartTicks: max(ws, 0),
				DurTicks: max(int64((w.End-w.Start)*Base), 1)})
		}
		out = append(out, seg)
		cur = nil
	}
	curLen := 0
	for i, w := range words {
		add := len([]rune(w.Text)) + 1
		needBreak := false
		if len(cur) > 0 {
			if w.Start-words[i-1].End > 0.8 {
				needBreak = true
			}
			if curLen+add > 42 {
				needBreak = true
			}
			if d := w.End - cur[0].Start; d > 0 && float64(curLen+add)/d > float64(maxCPS) && len(cur) >= 3 {
				needBreak = true
			}
		}
		if needBreak {
			flush()
			curLen = 0
		}
		cur = append(cur, w)
		curLen += add
	}
	flush()
	return out
}

// Untangle упорядочивает реплики по времени и снимает перекрытия: конец
// предыдущей обрезается по началу следующей (на одной дорожке реплики не
// накладываются). Реплика, от которой осталось меньше minTicks, выпадает.
func Untangle(segs []Segment, minTicks int64) []Segment {
	out := make([]Segment, 0, len(segs))
	for _, sg := range segs {
		if sg.StartTicks < 0 {
			sg.DurTicks += sg.StartTicks
			sg.StartTicks = 0
		}
		if sg.DurTicks >= minTicks {
			out = append(out, sg)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTicks < out[j].StartTicks })
	res := out[:0]
	for _, sg := range out {
		if n := len(res); n > 0 {
			prev := &res[n-1]
			// Две реплики с одного момента (двуязычные файлы) — одна в две строки.
			if prev.StartTicks == sg.StartTicks {
				prev.Text += "\n" + sg.Text
				prev.DurTicks = max(prev.DurTicks, sg.DurTicks)
				continue
			}
			if over := prev.StartTicks + prev.DurTicks - sg.StartTicks; over > 0 {
				prev.DurTicks -= over
				if prev.DurTicks < minTicks {
					res = res[:n-1]
				}
			}
		}
		res = append(res, sg)
	}
	return res
}
