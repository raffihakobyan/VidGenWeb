// Package speech — озвучка (§7): нормализация текста, словарь произношений,
// чанки, кэш речи. Нормализация — данные (таблицы), а не ветвления.
package speech

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// NormVersion — версия правил нормализации (пишется в рецепт и лог).
// v2: число с хвостом (%, валюта, единица) разбирается целиком; годы и
// порядковые в русском — с падежом; армянские «N-ին»/«N-րդ»; абзацы.
// v3: русские «5-ой/3-ей/3-ем»; число, слитое со словом («20-летний» →
// «двадцатилетний»); годы в падеже («в 1991 году»); родительный после
// предлога («от 3 до 5»); женский род единиц («две минуты»); центы и копейки.
const NormVersion = 3

// cacheKeyVersion — версия формата ключа кэша речи. От NormVersion не
// зависит: нормализованный текст сам входит в ключ, а смена номера сбросила
// бы весь кэш и заставила заново платить за уже озвученное.
const cacheKeyVersion = 1

// Entry — словарная замена (глобальный или проектный словарь).
type Entry struct {
	Match   string
	Replace string
	Lang    string // "" = все языки
}

// Normalize приводит текст к произносимому виду (lang: hy|ru|en).
// Абзацы сохраняются переводом строки: по ним SplitChunks режет длинный
// текст на запросы к синтезу (раньше переводы строк съедались до нарезки).
func Normalize(text, lang string, dict []Entry) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		if s := normalizeLine(ln, lang, dict); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

func normalizeLine(text, lang string, dict []Entry) string {
	s := applyDict(text, lang, dict)
	switch lang {
	case "hy":
		s = normalizeHy(s)
	case "en":
		s = normalizeEn(s)
	default:
		s = normalizeRu(s)
	}
	return strings.Join(strings.Fields(s), " ")
}

// applyDict применяет словарь (длинные совпадения first, границы слов).
func applyDict(text, lang string, dict []Entry) string {
	var applicable []Entry
	for _, e := range dict {
		if e.Lang == "" || e.Lang == lang {
			applicable = append(applicable, e)
		}
	}
	sort.Slice(applicable, func(i, j int) bool {
		return len(applicable[i].Match) > len(applicable[j].Match)
	})
	for _, e := range applicable {
		text = replaceWord(text, e.Match, e.Replace)
	}
	return text
}

// replaceWord заменяет match на границах слов (без учёта регистра).
func replaceWord(text, match, replace string) string {
	if match == "" {
		return text
	}
	lower, lowMatch := strings.ToLower(text), strings.ToLower(match)
	var b strings.Builder
	i := 0
	for i < len(text) {
		j := strings.Index(lower[i:], lowMatch)
		if j < 0 {
			b.WriteString(text[i:])
			break
		}
		j += i
		if isWordBound(text, j, j+len(match)) {
			b.WriteString(text[i:j])
			b.WriteString(replace)
			i = j + len(match)
		} else {
			b.WriteString(text[i : j+1])
			i = j + 1
		}
	}
	return b.String()
}

func isWordBound(s string, from, to int) bool {
	if from > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:from]); isWordRune(r) {
			return false
		}
	}
	if to < len(s) {
		if r, _ := utf8.DecodeRuneInString(s[to:]); isWordRune(r) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
		r >= '0' && r <= '9' || r >= 0x370
}

// --- армянские числа ---

var hyUnits = []string{"", "մեկ", "երկու", "երեք", "չորս", "հինգ", "վեց", "յոթ", "ութ", "ինը"}
var hyTeens = []string{"տասը", "տասնմեկ", "տասներկու", "տասներեք", "տասնչորս", "տասնհինգ", "տասնվեց", "տասնյոթ", "տասնութ", "տասնինը"}
var hyTens = []string{"", "", "քսան", "երեսուն", "քառասուն", "հիսուն", "վաթսուն", "յոթանասուն", "ութսուն", "իննսուն"}

// spellHy — количественное 0..999_999_999.
func spellHy(n int64) string {
	if n == 0 {
		return "զրո"
	}
	if n < 0 {
		return "մինուս " + spellHy(-n)
	}
	var parts []string
	if n >= 1_000_000_000 {
		parts = append(parts, spellHy(n/1_000_000_000)+" միլիարդ")
		n %= 1_000_000_000
	}
	if n >= 1_000_000 {
		if n/1_000_000 == 1 {
			parts = append(parts, "միլիոն")
		} else {
			parts = append(parts, spellHy(n/1_000_000)+" միլիոն")
		}
		n %= 1_000_000
	}
	if n >= 1000 {
		if n/1000 == 1 {
			parts = append(parts, "հազար")
		} else {
			parts = append(parts, spellHy(n/1000)+" հազար")
		}
		n %= 1000
	}
	if n >= 100 {
		if n/100 == 1 {
			parts = append(parts, "հարյուր")
		} else {
			parts = append(parts, hyUnits[n/100]+" հարյուր")
		}
		n %= 100
	}
	if n >= 20 {
		if n%10 == 0 {
			parts = append(parts, hyTens[n/10])
		} else {
			parts = append(parts, hyTens[n/10]+hyUnits[n%10])
		}
	} else if n >= 10 {
		parts = append(parts, hyTeens[n-10])
	} else if n > 0 {
		parts = append(parts, hyUnits[n])
	}
	return strings.Join(parts, " ")
}

var hyUnitOrd = map[int64]string{1: "մեկերորդ", 2: "երկուերորդ", 3: "երեքերորդ",
	4: "չորրորդ", 5: "հինգերորդ", 6: "վեցերորդ", 7: "յոթերորդ", 8: "ութերորդ", 9: "իններորդ"}

// ordHy — порядковое.
func ordHy(n int64) string {
	switch n {
	case 1:
		return "առաջին"
	case 2:
		return "երկրորդ"
	case 3:
		return "երրորդ"
	}
	if n <= 0 {
		return spellHy(n)
	}
	// Круглые разряды.
	if n < 10 {
		return hyUnitOrd[n]
	}
	if n == 10 {
		return "տասներորդ"
	}
	if n < 20 {
		// տասնինը → տասնիններորդ: конечное «ը» перед суффиксом выпадает.
		if t := hyTeens[n-10]; strings.HasSuffix(t, "ինը") {
			return strings.TrimSuffix(t, "ը") + "ներորդ"
		}
		return hyTeens[n-10] + "երորդ"
	}
	if n < 100 {
		if n%10 == 0 {
			return hyTens[n/10] + "երորդ"
		}
		// В составных — количественное + «երորդ»: քսանչորսերորդ (не «…չորրորդ»).
		if n%10 == 4 {
			return hyTens[n/10] + "չորսերորդ"
		}
		return hyTens[n/10] + hyUnitOrd[n%10]
	}
	// Составные: старшие количественно + младшая группа порядково.
	for _, scale := range []struct {
		v int64
		w string
	}{{1_000_000, "միլիոն"}, {1000, "հազար"}} {
		if n >= scale.v {
			hi, lo := n/scale.v, n%scale.v
			head := scale.w
			if hi > 1 {
				head = spellHy(hi) + " " + scale.w
			}
			if lo == 0 {
				return head + "երորդ"
			}
			return head + " " + ordHy(lo)
		}
	}
	if n >= 100 {
		hi, lo := n/100, n%100
		head := "հարյուր"
		if hi > 1 {
			head = hyUnits[hi] + " հարյուր"
		}
		if lo == 0 {
			return head + "երորդ"
		}
		return head + " " + ordHy(lo)
	}
	return spellHy(n)
}

// --- русские числа ---

var ruOnesM = []string{"", "один", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
var ruOnesF = []string{"", "одна", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
var ruTeens = []string{"десять", "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать", "семнадцать", "восемнадцать", "девятнадцать"}
var ruTens = []string{"", "", "двадцать", "тридцать", "сорок", "пятьдесят", "шестьдесят", "семьдесят", "восемьдесят", "девяносто"}
var ruHund = []string{"", "сто", "двести", "триста", "четыреста", "пятьсот", "шестьсот", "семьсот", "восемьсот", "девятьсот"}

// pluralRu — форма по числу: 1, 2–4, остальные (11–14 → many).
func pluralRu(n int64, one, few, many string) string {
	if n < 0 {
		n = -n
	}
	n %= 100
	if n >= 11 && n <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

func spellRu999(n int64, fem bool) string {
	ones := ruOnesM
	if fem {
		ones = ruOnesF
	}
	var parts []string
	if n >= 100 {
		parts = append(parts, ruHund[n/100])
		n %= 100
	}
	if n >= 20 {
		parts = append(parts, ruTens[n/10])
		n %= 10
	}
	if n >= 10 {
		parts = append(parts, ruTeens[n-10])
	} else if n > 0 {
		parts = append(parts, ones[n])
	}
	return strings.Join(parts, " ")
}

// spellRu — количественное (gender: m|f для единиц).
func spellRu(n int64, gender byte) string {
	if n == 0 {
		return "ноль"
	}
	if n < 0 {
		return "минус " + spellRu(-n, gender)
	}
	var parts []string
	if n >= 1_000_000_000 {
		v := n / 1_000_000_000
		parts = append(parts, spellRu999(v, false)+" "+pluralRu(v, "миллиард", "миллиарда", "миллиардов"))
		n %= 1_000_000_000
	}
	if n >= 1_000_000 {
		v := n / 1_000_000
		parts = append(parts, spellRu999(v, false)+" "+pluralRu(v, "миллион", "миллиона", "миллионов"))
		n %= 1_000_000
	}
	if n >= 1000 {
		v := n / 1000
		parts = append(parts, spellRu999(v, true)+" "+pluralRu(v, "тысяча", "тысячи", "тысяч"))
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, spellRu999(n, gender == 'f'))
	}
	return strings.Join(parts, " ")
}

var ruOrdM = map[int64]string{1: "первый", 2: "второй", 3: "третий", 4: "четвёртый",
	5: "пятый", 6: "шестой", 7: "седьмой", 8: "восьмой", 9: "девятый", 10: "десятый",
	11: "одиннадцатый", 12: "двенадцатый", 13: "тринадцатый", 14: "четырнадцатый",
	15: "пятнадцатый", 16: "шестнадцатый", 17: "семнадцатый", 18: "восемнадцатый",
	19: "девятнадцатый", 20: "двадцатый", 30: "тридцатый", 40: "сороковой",
	50: "пятидесятый", 60: "шестидесятый", 70: "семидесятый", 80: "восьмидесятый", 90: "девяностый"}
var ruOrdN = map[int64]string{1: "первое", 2: "второе", 3: "третье", 4: "четвёртое",
	5: "пятое", 6: "шестое", 7: "седьмое", 8: "восьмое", 9: "девятое", 10: "десятое",
	11: "одиннадцатое", 12: "двенадцатое", 13: "тринадцатое", 14: "четырнадцатое",
	15: "пятнадцатое", 16: "шестнадцатое", 17: "семнадцатое", 18: "восемнадцатое",
	19: "девятнадцатое", 20: "двадцатое", 30: "тридцатое", 40: "сороковое",
	50: "пятидесятое", 60: "шестидесятое", 70: "семидесятое", 80: "восьмидесятое", 90: "девяностое"}
var ruHundOrdM = map[int64]string{1: "сотый", 2: "двухсотый", 3: "трёхсотый",
	4: "четырёхсотый", 5: "пятисотый", 6: "шестисотый", 7: "семисотый",
	8: "восьмисотый", 9: "девятисотый"}
var ruHundOrdN = map[int64]string{1: "сотое", 2: "двухсотое", 3: "трёхсотое",
	4: "четырёхсотое", 5: "пятисотое", 6: "шестисотое", 7: "семисотое",
	8: "восьмисотое", 9: "девятисотое"}

// ordRu — порядковое (gender m|n).
func ordRu(n int64, gender byte) string {
	ord := ruOrdM
	if gender == 'n' {
		ord = ruOrdN
	}
	if n < 100 {
		if n >= 20 && n%10 != 0 {
			return ruTens[n/10] + " " + ord[n%10]
		}
		if v, ok := ord[n]; ok {
			return v
		}
		return spellRu(n, 'm')
	}
	// Точные тысячи/миллионы.
	if n%1000 == 0 {
		if n == 1000 {
			if gender == 'n' {
				return "тысячное"
			}
			return "тысячный"
		}
		if n%1_000_000 == 0 {
			v := n / 1_000_000
			prefix := map[int64]string{1: "миллион", 2: "двухмиллион", 3: "трёхмиллион",
				4: "четырёхмиллион", 5: "пятимиллион"}[v]
			if prefix == "" {
				prefix = spellRu(v, 'm') + "миллион"
			}
			if gender == 'n' {
				return prefix + "ное"
			}
			return prefix + "ный"
		}
		v := n / 1000
		prefix := map[int64]string{2: "двухтысяч", 3: "трёхтысяч", 4: "четырёхтысяч",
			5: "пятитысяч", 6: "шеститысяч", 7: "семитысяч", 8: "восьмитысяч",
			9: "девятитысяч", 10: "десятитысяч"}[v]
		if prefix == "" {
			prefix = spellRu(v, 'm') + "тысяч"
		}
		if gender == 'n' {
			return prefix + "ное"
		}
		return prefix + "ный"
	}
	// Составные: старшие количественно + младшая тройка порядково.
	hi := n / 1000
	lo := n % 1000
	var head string
	if hi > 0 {
		head = spellRu(hi*1000, 'm')
	}
	var tail string
	if lo >= 100 && lo%100 == 0 {
		if gender == 'n' {
			tail = ruHundOrdN[lo/100]
		} else {
			tail = ruHundOrdM[lo/100]
		}
	} else if lo >= 100 {
		tail = ruHund[lo/100] + " " + ordRu(lo%100, gender)
	} else {
		tail = ordRu(lo, gender)
	}
	if head == "" {
		return tail
	}
	return head + " " + tail
}

// --- английские числа ---

var enOnes = []string{"", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine",
	"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
var enTens = []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}

func spellEn999(n int64) string {
	var parts []string
	if n >= 100 {
		parts = append(parts, enOnes[n/100]+" hundred")
		n %= 100
	}
	if n >= 20 {
		if n%10 == 0 {
			parts = append(parts, enTens[n/10])
		} else {
			parts = append(parts, enTens[n/10]+"-"+enOnes[n%10])
		}
	} else if n > 0 {
		parts = append(parts, enOnes[n])
	}
	return strings.Join(parts, " ")
}

// spellEn — количественное.
func spellEn(n int64) string {
	if n == 0 {
		return "zero"
	}
	if n < 0 {
		return "minus " + spellEn(-n)
	}
	var parts []string
	if n >= 1_000_000_000 {
		parts = append(parts, spellEn999(n/1_000_000_000)+" billion")
		n %= 1_000_000_000
	}
	if n >= 1_000_000 {
		parts = append(parts, spellEn999(n/1_000_000)+" million")
		n %= 1_000_000
	}
	if n >= 1000 {
		parts = append(parts, spellEn999(n/1000)+" thousand")
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, spellEn999(n))
	}
	return strings.Join(parts, " ")
}

var enOrdSmall = map[int64]string{1: "first", 2: "second", 3: "third", 5: "fifth",
	8: "eighth", 9: "ninth", 12: "twelfth"}
var enTensOrd = map[int64]string{20: "twentieth", 30: "thirtieth", 40: "fortieth",
	50: "fiftieth", 60: "sixtieth", 70: "seventieth", 80: "eightieth", 90: "ninetieth"}

// ordEn — порядковое.
func ordEn(n int64) string {
	if v, ok := enOrdSmall[n]; ok {
		return v
	}
	if n < 20 {
		return enOnes[n] + "th"
	}
	if n < 100 {
		if n%10 == 0 {
			return enTensOrd[n]
		}
		return enTens[n/10] + "-" + ordEn(n%10)
	}
	// Составные: старшие количественно + младшее порядково.
	for _, sc := range []struct {
		v int64
		w string
	}{{1_000_000_000, "billion"}, {1_000_000, "million"}, {1000, "thousand"}, {100, "hundred"}} {
		if n >= sc.v {
			hi, lo := n/sc.v, n%sc.v
			head := spellEn999(hi) + " " + sc.w
			if lo == 0 {
				return head + "th"
			}
			return head + " " + ordEn(lo)
		}
	}
	return spellEn(n)
}

// yearEn — чтение года (1990 → nineteen ninety).
func yearEn(year int64) string {
	if year < 1000 || year > 2999 {
		return spellEn(year)
	}
	ab, cd := year/100, year%100
	var first string
	if ab < 20 {
		first = enOnes[ab]
	} else if ab%10 == 0 {
		first = enTens[ab/10]
	} else {
		first = enTens[ab/10] + "-" + enOnes[ab%10]
	}
	if cd == 0 {
		if ab == 20 {
			return "two thousand"
		}
		return first + " hundred"
	}
	if ab == 20 && cd < 10 {
		return "two thousand " + enOnes[cd]
	}
	var second string
	if cd < 10 {
		second = "oh " + enOnes[cd]
	} else if cd < 20 {
		second = enOnes[cd]
	} else if cd%10 == 0 {
		second = enTens[cd/10]
	} else {
		second = enTens[cd/10] + "-" + enOnes[cd%10]
	}
	if ab == 20 {
		return "twenty " + second
	}
	return first + " " + second
}
