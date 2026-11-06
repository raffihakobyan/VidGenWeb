package preview

import (
	"strconv"
	"strings"

	"vidgen-web/internal/timeline"
)

// base — тиков в секунде.
const base = 60000

// bt — время в базовых тиках.
func bt(t timeline.Time) int64 { return t.Rescale(base).Ticks }

// sec — базовые тики в секунды строкой для ffmpeg.
func sec(ticks int64) string {
	return strconv.FormatFloat(float64(ticks)/base, 'f', 6, 64)
}

// rat разбирает рациональное "a/b" во float (кривое → def).
func rat(s string, def float64) float64 {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return def
	}
	var a, b float64
	var err error
	if a, err = strconv.ParseFloat(parts[0], 64); err != nil {
		return def
	}
	if b, err = strconv.ParseFloat(parts[1], 64); err != nil || b == 0 {
		return def
	}
	return a / b
}

// escapeFilterPath — экранирование пути по правилам ffmpeg: \ ' : ; , [ ] =
func escapeFilterPath(path string) string {
	var b strings.Builder
	for _, r := range path {
		switch r {
		case '\\', '\'', ':', ';', ',', '[', ']', '=':
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// fmtFloat — компактный float для выражений и аргументов ffmpeg. Без
// экспоненты: «5e-05» в -ss и trim ffmpeg не понимает («Invalid duration»).
func fmtFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
