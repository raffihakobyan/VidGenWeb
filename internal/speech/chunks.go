package speech

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// ChunkLimit возвращает лимит чанка по диалектам цепочки.
// Boson держит ~300 символов — берём минимум по записям.
func ChunkLimit(dialects []string) int {
	limit := 1200
	for _, d := range dialects {
		if d == "boson" && limit > 280 {
			limit = 280
		}
	}
	return limit
}

// SplitChunks режет текст на чанки не длиннее maxChars:
// по абзацам и предложениям, длинные — по запятым/словам.
func SplitChunks(text string, maxChars int) []string {
	if maxChars <= 0 {
		maxChars = 1200
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if len([]rune(text)) <= maxChars {
		// Одним запросом — одной строкой (как и раньше: ключ кэша речи тот же).
		return []string{strings.Join(strings.Fields(text), " ")}
	}
	// Предложения.
	var sentences []string
	var cur strings.Builder
	runes := []rune(text)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			sentences = append(sentences, s)
		}
		cur.Reset()
	}
	for i, r := range runes {
		cur.WriteRune(r)
		if r == '\n' {
			flush()
			continue
		}
		// «։» — армянская точка (верджакет): без неё армянский текст резался
		// по словам посреди предложения, и на стыках запросов был слышен шов.
		if r == '.' || r == '!' || r == '?' || r == '…' || r == '։' {
			// Конец предложения, если дальше пробел/конец (и не сокращение-одиночка).
			next := ' '
			if i+1 < len(runes) {
				next = runes[i+1]
			}
			if next == ' ' || next == '\n' || next == '\t' || i+1 == len(runes) {
				flush()
			}
		}
	}
	flush()
	// Упаковка в чанки.
	var out []string
	var acc strings.Builder
	accLen := 0
	push := func(s string) {
		if len([]rune(s)) > maxChars {
			// Жёсткая нарезка длинного предложения.
			for _, part := range hardSplit(s, maxChars) {
				if accLen > 0 {
					out = append(out, strings.TrimSpace(acc.String()))
					acc.Reset()
					accLen = 0
				}
				out = append(out, part)
			}
			return
		}
		if accLen+1+len([]rune(s)) > maxChars && accLen > 0 {
			out = append(out, strings.TrimSpace(acc.String()))
			acc.Reset()
			accLen = 0
		}
		if accLen > 0 {
			acc.WriteString(" ")
			accLen++
		}
		acc.WriteString(s)
		accLen += len([]rune(s))
	}
	for _, s := range sentences {
		push(s)
	}
	if accLen > 0 {
		out = append(out, strings.TrimSpace(acc.String()))
	}
	return out
}

// hardSplit режет по запятым/пробелам.
func hardSplit(s string, max int) []string {
	words := strings.Fields(s)
	var out []string
	var cur strings.Builder
	clen := 0
	for _, w := range words {
		wl := len([]rune(w))
		if wl > max {
			// Одно слово длиннее лимита — режем посередине.
			if clen > 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				clen = 0
			}
			rs := []rune(w)
			for len(rs) > max {
				out = append(out, string(rs[:max]))
				rs = rs[max:]
			}
			cur.WriteString(string(rs))
			clen = len(rs)
			continue
		}
		if clen+1+wl > max && clen > 0 {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			clen = 0
		}
		if clen > 0 {
			cur.WriteString(" ")
			clen++
		}
		cur.WriteString(w)
		clen += wl
	}
	if clen > 0 {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// CacheKey считает ключ кэша речи (§7): текст + модель + голос + язык +
// параметры + extra + версии правил и словаря. scope — чьи умолчания
// подставятся, когда модель или голос не названы (см. Chain.SpeechScope);
// пустой scope ключ не меняет.
func CacheKey(text, model, voice, lang string, rate float64, format string, dictHash string, extra map[string]string, scope string) string {
	h := sha256.New()
	fmt.Fprintf(h, "v%d\x00%s\x00%s\x00%s\x00%s\x00%g\x00%s\x00%s\x00%s",
		cacheKeyVersion, text, model, voice, lang, rate, format, dictHash, flatExtra(extra))
	if scope != "" {
		fmt.Fprintf(h, "\x00scope=%s", scope)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// flatExtra сворачивает extra в строку (ключи по алфавиту — детерминизм).
func flatExtra(extra map[string]string) string {
	if len(extra) == 0 {
		return ""
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(extra[k])
		b.WriteString(";")
	}
	return b.String()
}

// DictHash считает версию словаря (глобальный + проектный).
func DictHash(entries []Entry) string {
	cp := append([]Entry{}, entries...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].Lang != cp[j].Lang {
			return cp[i].Lang < cp[j].Lang
		}
		return cp[i].Match < cp[j].Match
	})
	h := sha256.New()
	for _, e := range cp {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", e.Lang, e.Match, e.Replace)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
