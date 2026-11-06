// Package timeline — чистые операции над секвенцией (§1: без сети и фронта).
// Время — рациональное (§3): float во времени запрещён.
package timeline

import (
	"fmt"
	"strconv"
	"strings"
)

// BaseTimescale — базовый масштаб времени проекта.
const BaseTimescale int32 = 60000

// Time — момент или длительность в тиках заданного масштаба.
type Time struct {
	Ticks     int64 `json:"ticks"`
	Timescale int32 `json:"timescale"`
}

// At создаёт время; timescale <= 0 заменяется базовым.
func At(ticks int64, timescale int32) Time {
	if timescale <= 0 {
		timescale = BaseTimescale
	}
	return Time{Ticks: ticks, Timescale: timescale}
}

// Rescale переводит в другой масштаб (округление к ближайшему).
func (t Time) Rescale(ts int32) Time {
	if ts <= 0 || ts == t.Timescale {
		return t
	}
	num := t.Ticks * int64(ts)
	den := int64(t.Timescale)
	if num >= 0 {
		num += den / 2
	} else {
		num -= den / 2
	}
	return Time{Ticks: num / den, Timescale: ts}
}

// Add складывает два времени (результат — в масштабе левого).
func (t Time) Add(o Time) Time {
	if o.Timescale != t.Timescale {
		o = o.Rescale(t.Timescale)
	}
	return Time{Ticks: t.Ticks + o.Ticks, Timescale: t.Timescale}
}

// Sub вычитает (результат — в масштабе левого).
func (t Time) Sub(o Time) Time {
	if o.Timescale != t.Timescale {
		o = o.Rescale(t.Timescale)
	}
	return Time{Ticks: t.Ticks - o.Ticks, Timescale: t.Timescale}
}

// Cmp сравнивает: -1, 0, 1.
func (t Time) Cmp(o Time) int {
	if t.Timescale == o.Timescale {
		switch {
		case t.Ticks < o.Ticks:
			return -1
		case t.Ticks > o.Ticks:
			return 1
		}
		return 0
	}
	a := t.Rescale(BaseTimescale).Ticks
	b := o.Rescale(BaseTimescale).Ticks
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// IsZero — нулевое время.
func (t Time) IsZero() bool { return t.Ticks == 0 }

// String — чтение человеком: "1.500s@60000".
func (t Time) String() string {
	whole := t.Ticks / int64(t.Timescale)
	rem := t.Ticks % int64(t.Timescale)
	if rem < 0 {
		rem = -rem
	}
	// Миллисекунды целой арифметикой.
	ms := rem * 1000 / int64(t.Timescale)
	return fmt.Sprintf("%d.%03ds", whole, ms)
}

// Range — интервал: начало + длительность. Конец вычисляется (§3).
type Range struct {
	Start Time `json:"start"`
	Dur   Time `json:"dur"`
}

// End вычисляет конец интервала (не хранится).
func (r Range) End() Time { return r.Start.Add(r.Dur) }

// Contains — точка внутри [start, end).
func (r Range) Contains(t Time) bool {
	return r.Start.Cmp(t) <= 0 && t.Cmp(r.End()) < 0
}

// Overlaps — интервалы пересекаются.
func (r Range) Overlaps(o Range) bool {
	return r.Start.Cmp(o.End()) < 0 && o.Start.Cmp(r.End()) < 0
}

// Parse понимает "TICKS@TIMESCALE" и "1.5s".
func Parse(s string) (Time, error) {
	if strings.HasSuffix(s, "s") {
		f := strings.TrimSuffix(s, "s")
		parts := strings.SplitN(f, ".", 2)
		sec, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return Time{}, fmt.Errorf("неверное время %q", s)
		}
		ticks := sec * int64(BaseTimescale)
		if len(parts) == 2 {
			frac := parts[1]
			if len(frac) > 3 {
				frac = frac[:3]
			}
			for len(frac) < 3 {
				frac += "0"
			}
			ms, err := strconv.ParseInt(frac, 10, 64)
			if err != nil {
				return Time{}, fmt.Errorf("неверное время %q", s)
			}
			ticks += ms * int64(BaseTimescale) / 1000
		}
		return Time{Ticks: ticks, Timescale: BaseTimescale}, nil
	}
	parts := strings.SplitN(s, "@", 2)
	if len(parts) != 2 {
		return Time{}, fmt.Errorf("неверное время %q: нужно TICKS@TIMESCALE или 1.5s", s)
	}
	ticks, err1 := strconv.ParseInt(parts[0], 10, 64)
	ts, err2 := strconv.ParseInt(parts[1], 10, 32)
	if err1 != nil || err2 != nil || ts <= 0 {
		return Time{}, fmt.Errorf("неверное время %q", s)
	}
	return Time{Ticks: ticks, Timescale: int32(ts)}, nil
}
