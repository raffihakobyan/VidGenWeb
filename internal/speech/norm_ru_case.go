package speech

import (
	"regexp"
	"strconv"
	"strings"
)

// Падежи русских числительных: годы («в 1991 году» — в тысяча девятьсот
// девяносто первом году) и родительный после предлогов («от 3 до 5 дней» —
// от трёх до пяти дней). Раньше число читалось в именительном, и диктор
// произносил «в одна тысяча девятьсот девяносто один году».

// ruGenPreps — предлоги и сравнения, после которых число всегда в родительном.
const ruGenPreps = `от|до|из|без|около|более|менее|больше|меньше|свыше|после|для|порядка|старше|младше|выше|ниже|кроме|среди`

// ruGenLead — необязательное «предлог + пробел» перед числом. Группы: символ
// перед предлогом и сам предлог (пустые, когда предлога нет).
const ruGenLead = `(?:(^|[^\p{L}\p{N}_])((?i:` + ruGenPreps + `))\s+)?`

var (
	ruGenOnes  = []string{"", "одного", "двух", "трёх", "четырёх", "пяти", "шести", "семи", "восьми", "девяти"}
	ruGenTeens = []string{"десяти", "одиннадцати", "двенадцати", "тринадцати", "четырнадцати",
		"пятнадцати", "шестнадцати", "семнадцати", "восемнадцати", "девятнадцати"}
	ruGenTens = []string{"", "", "двадцати", "тридцати", "сорока", "пятидесяти", "шестидесяти",
		"семидесяти", "восьмидесяти", "девяноста"}
	ruGenHund = []string{"", "ста", "двухсот", "трёхсот", "четырёхсот", "пятисот", "шестисот",
		"семисот", "восьмисот", "девятисот"}
)

func spellRuGen999(n int64, fem bool) string {
	var parts []string
	if n >= 100 {
		parts = append(parts, ruGenHund[n/100])
		n %= 100
	}
	if n >= 20 {
		parts = append(parts, ruGenTens[n/10])
		n %= 10
	}
	switch {
	case n >= 10:
		parts = append(parts, ruGenTeens[n-10])
	case n == 1 && fem:
		parts = append(parts, "одной")
	case n > 0:
		parts = append(parts, ruGenOnes[n])
	}
	return strings.Join(parts, " ")
}

// genOne — после числа в родительном слово стоит в единственном (21 → да).
func genOne(n int64) bool {
	if n < 0 {
		n = -n
	}
	return n%10 == 1 && n%100 != 11
}

// spellRuGen — количественное в родительном падеже: 5 → пяти, 21 → двадцати
// одного, 1500 → тысячи пятисот.
func spellRuGen(n int64, fem bool) string {
	if n == 0 {
		return "нуля"
	}
	if n < 0 {
		return "минус " + spellRuGen(-n, fem)
	}
	var parts []string
	group := func(v int64, fem bool, one, many string) {
		word := many
		if genOne(v) {
			word = one
		}
		if v == 1 {
			parts = append(parts, word) // «тысячи», а не «одной тысячи»
			return
		}
		parts = append(parts, spellRuGen999(v, fem)+" "+word)
	}
	if n >= 1_000_000_000 {
		group(n/1_000_000_000, false, "миллиарда", "миллиардов")
		n %= 1_000_000_000
	}
	if n >= 1_000_000 {
		group(n/1_000_000, false, "миллиона", "миллионов")
		n %= 1_000_000
	}
	if n >= 1000 {
		group(n/1000, true, "тысячи", "тысяч")
		n %= 1000
	}
	if n > 0 {
		parts = append(parts, spellRuGen999(n, fem))
	}
	return strings.Join(parts, " ")
}

// --- годы ---

var (
	// «с 1990 по 2000 г.» — первое число без слова «год».
	reYearRangeRu = regexp.MustCompile(`(^|[^\p{L}\p{N}_])((?i:с|со))\s+(\d{4})\s+((?i:по))\s+(\d{4})(?:\s?(?:годы|год|гг\.|г\.|г))?($|[^\p{L}\p{N}_])`)
	reYearRu      = regexp.MustCompile(`(^|[^\p{L}\p{N}_])(?:((?i:в|во|к|ко|с|со|до|от|после|около|из|о|об|при|на|по|за))(\s+))?(\d{3,4})\s?((?i:годом|году|года|год|г\.|г))($|[^\p{L}\p{N}_])`)
)

func yearLike(n int64) bool { return n >= 1000 && n <= 2199 }

// ruYears читает годы порядковым числительным в падеже, который задают слово
// «год» и предлог перед числом.
func ruYears(s string) string {
	s = reYearRangeRu.ReplaceAllStringFunc(s, func(m string) string {
		p := reYearRangeRu.FindStringSubmatch(m)
		a, _ := strconv.ParseInt(p[3], 10, 64)
		b, _ := strconv.ParseInt(p[5], 10, 64)
		if !yearLike(a) || !yearLike(b) {
			return m
		}
		return p[1] + p[2] + " " + yearRu(a, "го") + " " + p[4] + " " + yearRu(b, "й") + " год" + p[6]
	})
	return reYearRu.ReplaceAllStringFunc(s, func(m string) string {
		p := reYearRu.FindStringSubmatch(m)
		prep, word := strings.ToLower(p[2]), strings.ToLower(p[5])
		n, _ := strconv.ParseInt(p[4], 10, 64)
		short := word == "г" || word == "г."
		// «500 г. муки» — граммы: сокращение читаем годом только у четырёх
		// цифр, похожих на год.
		if short && (len(p[4]) != 4 || !yearLike(n)) {
			return m
		}
		ending, yearWord := "й", "год"
		switch {
		case word == "года":
			ending, yearWord = "го", "года"
		case word == "годом":
			ending, yearWord = "ым", "годом"
		case word == "году" || short && strings.Contains(" в во о об при на к ко ", " "+prep+" "):
			ending, yearWord = "м", "году" // предложный: в … первом году
			if prep == "к" || prep == "ко" || prep == "по" && word == "году" {
				ending = "му" // дательный: к … первому году
			}
		case short && strings.Contains(" с со до от после около из ", " "+prep+" "):
			ending, yearWord = "го", "года"
		}
		return p[1] + p[2] + p[3] + yearRu(n, ending) + " " + yearWord + p[6]
	})
}

// --- родительный после предлога ---

// reGenBareRu — «предлог + целое число», за которым не идёт продолжение числа
// (дробь, диапазон, время): единицы и проценты к этому проходу уже раскрыты.
var reGenBareRu = regexp.MustCompile(`(^|[^\p{L}\p{N}_])((?i:` + ruGenPreps + `))(\s+)(\d{1,3}(?:[ \x{2009}]\d{3})+|\d+)($|[^\p{L}\p{N}_.,:/%-]|[.,](?:$|[^\d]))`)

func ruGenitiveBare(s string) string {
	// Два прохода: в «от 3 до 5» второе совпадение начинается с пробела,
	// который съело первое.
	for i := 0; i < 2; i++ {
		s = reGenBareRu.ReplaceAllStringFunc(s, func(m string) string {
			p := reGenBareRu.FindStringSubmatch(m)
			digits := strings.NewReplacer(" ", "", "\u2009", "").Replace(p[4])
			n, err := strconv.ParseInt(digits, 10, 64)
			// Похожее на год не трогаем: «после 1945» — не «тысячи девятисот…».
			// Число с пробелом между тысячами («1 500») — точно не год.
			if err != nil || yearLike(n) && digits == p[4] {
				return m
			}
			return p[1] + p[2] + p[3] + spellRuGen(n, false) + p[5]
		})
	}
	return s
}
