package speech

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func TestSplitChunks(t *testing.T) {
	text := "Первое предложение. Второе! А третье? Четвёртое."
	parts := SplitChunks(text, 40)
	if len(parts) != 2 {
		t.Fatalf("частей %d: %q", len(parts), parts)
	}
	for _, p := range parts {
		if len([]rune(p)) > 40 {
			t.Fatalf("длинный чанк: %q", p)
		}
	}
	joined := strings.Join(parts, " ")
	for _, w := range []string{"Первое", "Второе", "третье", "Четвёртое"} {
		if !strings.Contains(joined, w) {
			t.Fatalf("потеряно %q: %q", w, joined)
		}
	}
}

func TestSplitLongSentence(t *testing.T) {
	s := strings.Repeat("слово ", 100)
	parts := SplitChunks(s, 100)
	if len(parts) < 5 {
		t.Fatalf("частей %d", len(parts))
	}
	for _, p := range parts {
		if len([]rune(p)) > 100 {
			t.Fatalf("длинный: %d", len([]rune(p)))
		}
	}
}

func TestChunkLimit(t *testing.T) {
	if ChunkLimit(nil) != 1200 || ChunkLimit([]string{"openAICompatible"}) != 1200 {
		t.Fatal("дефолт")
	}
	if ChunkLimit([]string{"elevenLabs", "boson"}) != 280 {
		t.Fatal("boson должен ужать")
	}
}

func TestCacheKeyStable(t *testing.T) {
	a := CacheKey("hi", "m", "v", "hy", 1, "mp3", "d", nil, "")
	b := CacheKey("hi", "m", "v", "hy", 1, "mp3", "d", nil, "")
	c := CacheKey("hi!", "m", "v", "hy", 1, "mp3", "d", nil, "")
	d := CacheKey("hi", "m", "v", "hy", 1, "mp3", "d", map[string]string{"stability": "0.5"}, "")
	if a != b || a == c || a == d {
		t.Fatal("ключи нестабильны")
	}
}

func TestDictHashOrder(t *testing.T) {
	a := DictHash([]Entry{{Match: "x", Replace: "y"}, {Match: "a", Replace: "b"}})
	b := DictHash([]Entry{{Match: "a", Replace: "b"}, {Match: "x", Replace: "y"}})
	if a != b {
		t.Fatal("хеш зависит от порядка")
	}
}

// Армянский текст режется по предложениям («։»), а не по словам.
func TestSplitChunksArmenianSentences(t *testing.T) {
	sent := "Սա փորձնական նախադասություն է հայերենով։"
	text := strings.TrimSpace(strings.Repeat(sent+" ", 12))
	for _, ch := range SplitChunks(text, 120) {
		if !strings.HasSuffix(ch, "։") {
			t.Fatalf("кусок оборван посреди предложения: %q", ch)
		}
	}
}

// Абзацы доживают до нарезки, а короткий текст остаётся одной строкой.
func TestNormalizeKeepsParagraphs(t *testing.T) {
	norm := Normalize("Первый абзац.\n\nВторой абзац.", "ru", nil)
	if !strings.Contains(norm, "\n") {
		t.Fatalf("перевод строки съеден: %q", norm)
	}
	if got := SplitChunks(norm, 1200); len(got) != 1 || strings.Contains(got[0], "\n") {
		t.Fatalf("короткий текст должен уйти одним запросом без переводов строк: %q", got)
	}
	if got := SplitChunks(norm, 16); len(got) != 2 {
		t.Fatalf("длинный текст режется по абзацам: %q", got)
	}
}

// Аббревиатуры раскрываются одинаково при каждом прогоне.
func TestNormalizeAbbrDeterministic(t *testing.T) {
	first := Normalize("книги, журналы и т.д.", "ru", nil)
	for i := 0; i < 100; i++ {
		if got := Normalize("книги, журналы и т.д.", "ru", nil); got != first {
			t.Fatalf("прогон %d: %q, раньше было %q", i, got, first)
		}
	}
	if strings.Contains(first, "дом") {
		t.Fatalf("«т.д.» раскрыто как «д.» → дом: %q", first)
	}
}

// Модель и голос «по умолчанию» у разных записей провайдера разные: ключ
// кэша различает, чьи умолчания, а с названными моделью и голосом остаётся
// прежним (уже оплаченная озвучка не пропадает).
func TestCacheKeyScope(t *testing.T) {
	plain := CacheKey("hi", "", "", "hy", 1, "mp3", "d", nil, "")
	a := CacheKey("hi", "", "", "hy", 1, "mp3", "d", nil, "recA|m1|v1")
	b := CacheKey("hi", "", "", "hy", 1, "mp3", "d", nil, "recB|m1|v1")
	if a == b || a == plain {
		t.Fatalf("scope не влияет на ключ: %s %s %s", plain, a, b)
	}
	// Ключ без scope — тот же, что считался до появления scope.
	h := sha256.New()
	fmt.Fprintf(h, "v%d\x00%s\x00%s\x00%s\x00%s\x00%g\x00%s\x00%s\x00%s",
		cacheKeyVersion, "hi", "m", "v", "hy", 1.0, "mp3", "d", "")
	if got, want := CacheKey("hi", "m", "v", "hy", 1, "mp3", "d", nil, ""), hex.EncodeToString(h.Sum(nil))[:32]; got != want {
		t.Fatalf("ключ без scope изменился: %s != %s", got, want)
	}
}
