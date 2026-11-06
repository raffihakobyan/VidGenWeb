package speech

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// langData — таблицы языка.
type langData struct {
	spell    func(int64) string
	ord      func(int64) string
	zero     string
	point    string
	percent  func(int64) string
	yearWord string // թվական|год|year
	bce      string
	months   []string // именительный
	monthsG  []string // родительный (ru) / именительный
	century  func(int64) string
	abbr     map[string]string
	symbols  map[string]string
	tech     map[string]string // латиница: точные слова (нижний регистр)
	letters  map[rune]string   // латиница: побуквенно
	units    map[string]*unitForms
	currency map[string]*unitForms
}

type unitForms struct {
	One, Few, Many string // ru: 3 формы; другие: One(+s по флагу)
	PluralS        bool   // en: +s во мн.ч.
	Fem            bool   // ru: женский род — «одна минута», «две тонны»
	// Sub — сотая часть валюты (цент, копейка): «$2.50» — два доллара
	// пятьдесят центов.
	Sub *unitForms
}

// formGen — ru: слово после числа в родительном («до пяти килограммов»,
// «около двадцати одной минуты»).
func (u *unitForms) formGen(n int64) string {
	if genOne(n) {
		return u.Few
	}
	return u.Many
}

func (u *unitForms) form(lang string, n int64, frac bool) string {
	if lang == "ru" {
		if frac {
			return u.Few // дроби — род.ед.: 2,5 килограмма
		}
		return pluralRu(n, u.One, u.Few, u.Many)
	}
	if u.PluralS && (n != 1 || frac) {
		if strings.HasSuffix(u.One, "s") {
			return u.One
		}
		return u.One + "s"
	}
	return u.One
}

// --- таблицы ---

var ruData = &langData{
	spell: func(n int64) string { return spellRu(n, 'm') },
	ord:   func(n int64) string { return ordRu(n, 'm') },
	zero:  "ноль", point: "точка",
	percent:  func(n int64) string { return pluralRu(n, "процент", "процента", "процентов") },
	yearWord: "год", bce: "до нашей эры",
	months:  []string{"", "январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"},
	monthsG: []string{"", "января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	century: func(n int64) string { return ordRu(n, 'm') + " век" },
	abbr: map[string]string{
		"т.е.": "то есть", "т.д.": "так далее", "т.п.": "тому подобное",
		"т.к.": "так как", "напр.": "например", "рис.": "рисунок",
		"см.": "смотри", "ср.": "сравни", "гг.": "годы",
		"ул.": "улица", "д.": "дом", "кв.": "квартира", "обл.": "область",
		"руб.": "рублей", "коп.": "копеек", "г.": "год",
		"Mr.": "мистер", "Mrs.": "миссис", "Ms.": "мисс", "Dr.": "доктор",
	},
	symbols: map[string]string{"&": "и", "@": "собака", "#": "номер", "+": "плюс", "=": "равно", "°": "градус"},
	tech: map[string]string{
		"iphone": "айфон", "youtube": "ютуб", "tiktok": "тикток",
		"instagram": "инстаграм", "facebook": "фейсбук", "telegram": "телеграм",
		"whatsapp": "вотсап", "google": "гугл", "chatgpt": "чат джипити",
		"android": "андроид", "wifi": "вайфай", "bluetooth": "блютус",
	},
	letters: map[rune]string{
		'a': "эй", 'b': "би", 'c': "си", 'd': "ди", 'e': "и", 'f': "эф",
		'g': "джи", 'h': "эйч", 'i': "ай", 'j': "джей", 'k': "кей", 'l': "эл",
		'm': "эм", 'n': "эн", 'o': "о", 'p': "пи", 'q': "кью", 'r': "ар",
		's': "эс", 't': "ти", 'u': "ю", 'v': "ви", 'w': "даблъю", 'x': "икс",
		'y': "уай", 'z': "зед",
	},
	units: map[string]*unitForms{
		"кг":   {One: "килограмм", Few: "килограмма", Many: "килограммов"},
		"г":    {One: "грамм", Few: "грамма", Many: "граммов"},
		"т":    {One: "тонна", Few: "тонны", Many: "тонн", Fem: true},
		"км":   {One: "километр", Few: "километра", Many: "километров"},
		"м":    {One: "метр", Few: "метра", Many: "метров"},
		"см":   {One: "сантиметр", Few: "сантиметра", Many: "сантиметров"},
		"мм":   {One: "миллиметр", Few: "миллиметра", Many: "миллиметров"},
		"л":    {One: "литр", Few: "литра", Many: "литров"},
		"мл":   {One: "миллилитр", Few: "миллилитра", Many: "миллилитров"},
		"ч":    {One: "час", Few: "часа", Many: "часов"},
		"мин":  {One: "минута", Few: "минуты", Many: "минут", Fem: true},
		"с":    {One: "секунда", Few: "секунды", Many: "секунд", Fem: true},
		"сек":  {One: "секунда", Few: "секунды", Many: "секунд", Fem: true},
		"день": {One: "день", Few: "дня", Many: "дней"},
		"дн":   {One: "день", Few: "дня", Many: "дней"},
		"нед":  {One: "неделя", Few: "недели", Many: "недель", Fem: true},
		"мес":  {One: "месяц", Few: "месяца", Many: "месяцев"},
		"раз":  {One: "раз", Few: "раза", Many: "раз"},
		"раза": {One: "раз", Few: "раза", Many: "раз"},
		"шт":   {One: "штука", Few: "штуки", Many: "штук", Fem: true},
		"чел":  {One: "человек", Few: "человека", Many: "человек"},
		"стр":  {One: "страница", Few: "страницы", Many: "страниц", Fem: true},
		"гб":   {One: "гигабайт", Few: "гигабайта", Many: "гигабайтов"},
		"мб":   {One: "мегабайт", Few: "мегабайта", Many: "мегабайтов"},
		"кб":   {One: "килобайт", Few: "килобайта", Many: "килобайтов"},
		"км/ч": {One: "километров в час", Few: "километров в час", Many: "километров в час"},
		"м/с":  {One: "метров в секунду", Few: "метров в секунду", Many: "метров в секунду"},
		"°":    {One: "градус", Few: "градуса", Many: "градусов"},
		"°C":   {One: "градус Цельсия", Few: "градуса Цельсия", Many: "градусов Цельсия"},
		"°С":   {One: "градус Цельсия", Few: "градуса Цельсия", Many: "градусов Цельсия"},
	},
	currency: map[string]*unitForms{
		"$": {One: "доллар", Few: "доллара", Many: "долларов", Sub: &unitForms{One: "цент", Few: "цента", Many: "центов"}},
		"€": {One: "евро", Few: "евро", Many: "евро", Sub: &unitForms{One: "цент", Few: "цента", Many: "центов"}},
		"₽": {One: "рубль", Few: "рубля", Many: "рублей", Sub: &unitForms{One: "копейка", Few: "копейки", Many: "копеек", Fem: true}},
		"֏": {One: "драм", Few: "драма", Many: "драмов"},
		"£": {One: "фунт", Few: "фунта", Many: "фунтов", Sub: &unitForms{One: "пенс", Few: "пенса", Many: "пенсов"}},
	},
}

var hyData = &langData{
	spell: spellHy, ord: ordHy,
	zero: "զրո", point: "կետ",
	percent:  func(int64) string { return "տոկոս" },
	yearWord: "թվական", bce: "մեր թվարկությունից առաջ",
	months:  []string{"", "հունվար", "փետրվար", "մարտ", "ապրիլ", "մայիս", "հունիս", "հուլիս", "օգոստոս", "սեպտեմբեր", "հոկտեմբեր", "նոյեմբեր", "դեկտեմբեր"},
	monthsG: []string{"", "հունվար", "փետրվար", "մարտ", "ապրիլ", "մայիս", "հունիս", "հուլիս", "օգոստոս", "սեպտեմբեր", "հոկտեմբեր", "նոյեմբեր", "դեկտեմբեր"},
	century: func(n int64) string { return ordHy(n) + " դար" },
	abbr: map[string]string{
		"թ.": "թվական", "թթ.": "թվականներ", "օր.": "օրինակ",
		"ժ.": "ժամ", "տ.": "տարի", "ամ.": "ամիս",
		"թարգ.": "թարգմանություն", "նույն.": "նույնը", "էջ.": "էջ",
	},
	symbols: map[string]string{"&": "և", "@": "շնիկ", "#": "համար", "+": "գումարած", "=": "հավասար է", "°": "աստիճան"},
	tech: map[string]string{
		"iphone": "այֆոն", "youtube": "յութուբ", "tiktok": "թիքթոք",
		"instagram": "ինստագրամ", "facebook": "ֆեյսբուք", "telegram": "տելեգրամ",
		"whatsapp": "վոթսափ", "google": "գուգլ", "chatgpt": "չաթ ջի փի թի",
		"android": "անդրոիդ", "wifi": "վայֆայ", "bluetooth": "բլութութ",
		"ios": "այոս", "ai": "արհեստական բանականություն",
	},
	letters: map[rune]string{
		'a': "էյ", 'b': "բի", 'c': "սի", 'd': "դի", 'e': "ի", 'f': "էֆ",
		'g': "ջի", 'h': "էյչ", 'i': "այ", 'j': "ջեյ", 'k': "քեյ", 'l': "էլ",
		'm': "էմ", 'n': "էն", 'o': "օ", 'p': "փի", 'q': "քյու", 'r': "առ",
		's': "էս", 't': "թի", 'u': "յու", 'v': "վի", 'w': "դաբլյու", 'x': "էքս",
		'y': "վայ", 'z': "զեդ",
	},
	units: map[string]*unitForms{
		"կգ": {One: "կիլոգրամ"}, "գ": {One: "գրամ"}, "տ": {One: "տոննա"},
		"կմ": {One: "կիլոմետր"}, "մ": {One: "մետր"}, "սմ": {One: "սանտիմետր"},
		"մմ": {One: "միլիմետր"}, "լ": {One: "լիտր"}, "մլ": {One: "միլիլիտր"},
		"ժամ": {One: "ժամ"}, "ժ": {One: "ժամ"}, "րոպե": {One: "րոպե"},
		"ր": {One: "րոպե"}, "վայրկյան": {One: "վայրկյան"}, "վ": {One: "վայրկյան"},
		"օր": {One: "օր"}, "շաբաթ": {One: "շաբաթ"}, "ամիս": {One: "ամիս"},
		"տարի": {One: "տարի"}, "անգամ": {One: "անգամ"},
		"հատ": {One: "հատ"}, "մարդ": {One: "մարդ"}, "էջ": {One: "էջ"},
		"գբ": {One: "գիգաբայթ"}, "մբ": {One: "մեգաբայթ"},
	},
	currency: map[string]*unitForms{
		"$": {One: "դոլար", Sub: &unitForms{One: "ցենտ"}}, "€": {One: "եվրո", Sub: &unitForms{One: "ցենտ"}},
		"₽": {One: "ռուբլի", Sub: &unitForms{One: "կոպեկ"}},
		"֏": {One: "դրամ"}, "£": {One: "ֆունտ", Sub: &unitForms{One: "պենս"}},
	},
}

var enData = &langData{
	spell: spellEn, ord: ordEn,
	zero: "zero", point: "point",
	percent:  func(int64) string { return "percent" },
	yearWord: "year", bce: "before Christ",
	months:  []string{"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	monthsG: []string{"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	century: func(n int64) string { return ordEn(n) + " century" },
	abbr: map[string]string{
		"e.g.": "for example", "i.e.": "that is", "etc.": "etcetera",
		"Mr.": "mister", "Mrs.": "missus", "Ms.": "miss", "Dr.": "doctor",
		"vs.": "versus", "approx.": "approximately", "min.": "minutes",
		"St.": "street", "Ave.": "avenue", "ft.": "feet",
	},
	symbols: map[string]string{"&": "and", "@": "at", "#": "number", "+": "plus", "=": "equals", "°": "degrees"},
	units: map[string]*unitForms{
		"kg": {One: "kilogram", PluralS: true}, "g": {One: "gram", PluralS: true},
		"km": {One: "kilometer", PluralS: true}, "m": {One: "meter", PluralS: true},
		"cm": {One: "centimeter", PluralS: true}, "mm": {One: "millimeter", PluralS: true},
		"l": {One: "liter", PluralS: true}, "ml": {One: "milliliter", PluralS: true},
		"h": {One: "hour", PluralS: true}, "hr": {One: "hour", PluralS: true},
		"min": {One: "minute", PluralS: true}, "s": {One: "second", PluralS: true},
		"sec": {One: "second", PluralS: true}, "day": {One: "day", PluralS: true},
		"week": {One: "week", PluralS: true}, "month": {One: "month", PluralS: true},
		"year": {One: "year", PluralS: true}, "time": {One: "time", PluralS: true},
		"times": {One: "time", PluralS: true}, "ft": {One: "foot", PluralS: false},
		"lb": {One: "pound", PluralS: true}, "oz": {One: "ounce", PluralS: true},
		"gb": {One: "gigabyte", PluralS: true}, "mb": {One: "megabyte", PluralS: true},
	},
	currency: map[string]*unitForms{
		"$": {One: "dollar", PluralS: true, Sub: &unitForms{One: "cent", PluralS: true}},
		"€": {One: "euro", PluralS: true, Sub: &unitForms{One: "cent", PluralS: true}},
		"₽": {One: "ruble", PluralS: true, Sub: &unitForms{One: "kopeck", PluralS: true}},
		"֏": {One: "dram", PluralS: true},
		"£": {One: "pound", PluralS: true, Sub: &unitForms{One: "pence"}},
	},
}

func langTable(lang string) *langData {
	switch lang {
	case "hy":
		return hyData
	case "en":
		return enData
	default:
		return ruData
	}
}

// --- конвейер ---

// numTok — числовой токен целиком: группы тысяч через пробел (или запятую)
// либо обычное число, плюс дробная часть. Без «съедания» соседних чисел
// через пробелы и запятые.
const numTok = `-?(?:\d{1,3}(?:[ \x{2009},]\d{3})+|\d+)(?:[.,]\d+)?`

var reThousandsTok = regexp.MustCompile(`^-?[1-9]\d{0,2}(?:[ \x{2009},]\d{3})+$`)

// spellNum раскрывает числовой токен. Возвращает текст, целую часть (для
// согласования слова после числа) и признак дроби. Запятая-разделитель тысяч
// — только в английском; в русском и армянском запятая — дробная («2,5 кг»).
func spellNum(d *langData, lang, tok string) (string, int64, bool) {
	return spellNumAs(d, lang, tok, false, false)
}

// reCommaGrouped — «1,234.56»: запятые делят тысячи, дробь — после точки.
var reCommaGrouped = regexp.MustCompile(`^-?[1-9]\d{0,2}(?:,\d{3})+\.\d+$`)

// spellNumAs — то же с согласованием по-русски: fem — женский род («две
// минуты»), gen — родительный падеж («до пяти»; для дробей не применяется).
func spellNumAs(d *langData, lang, tok string, fem, gen bool) (string, int64, bool) {
	tok = strings.TrimSpace(tok)
	clean := strings.NewReplacer(" ", "", "\u2009", "").Replace(tok)
	whole := func(n int64) string {
		switch {
		case lang != "ru":
			return d.spell(n)
		case gen:
			return spellRuGen(n, fem)
		case fem:
			return spellRu(n, 'f')
		}
		return d.spell(n)
	}
	if reThousandsTok.MatchString(tok) && (lang == "en" || !strings.Contains(tok, ",")) {
		n, _ := strconv.ParseInt(strings.ReplaceAll(clean, ",", ""), 10, 64)
		return whole(n), n, false
	}
	if lang == "en" && reCommaGrouped.MatchString(clean) {
		clean = strings.ReplaceAll(clean, ",", "")
	}
	if i := strings.IndexAny(clean, ".,"); i >= 0 {
		n, _ := strconv.ParseInt(clean[:i], 10, 64)
		var digits []string
		for _, r := range clean[i+1:] {
			if r >= '0' && r <= '9' {
				digits = append(digits, d.spell(int64(r-'0')))
			}
		}
		head := d.spell(n)
		if lang == "ru" && fem {
			head = spellRu(n, 'f')
		}
		return head + " " + d.point + " " + strings.Join(digits, " "), n, true
	}
	n, _ := strconv.ParseInt(clean, 10, 64)
	return whole(n), n, false
}

var (
	reDateDMY  = regexp.MustCompile(`\b(\d{1,2})\.(\d{1,2})\.(\d{4})\b`)
	reDateYMD  = regexp.MustCompile(`\b(\d{4})-(\d{1,2})-(\d{1,2})\b`)
	reYearMark = regexp.MustCompile(`(\d{3,4})\s?(թ\.?|г\.?|года?|year)($|[^\p{L}\p{N}_])`)
	reBCE      = regexp.MustCompile(`(մ\.թ\.ա\.|до н\.э\.|BC)\s?(\d{1,4})`)
	reTime     = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)\b`)
	reDecimal  = regexp.MustCompile(`-?\d+[.,]\d+`)
	reThousand = regexp.MustCompile(`\d{1,3}(?:[ \x{2009}]\d{3})+`)
	reFrac     = regexp.MustCompile(`\b(\d+)\s?/\s?(\d+)\b`)
	// Перед числом — необязательный предлог родительного падежа (ruGenLead):
	// «до 5%» — до пяти процентов.
	rePercent = regexp.MustCompile(ruGenLead + `(` + numTok + `)\s?%`)
	reCurPre  = regexp.MustCompile(ruGenLead + `([$€₽֏£])\s?(` + numTok + `)`)
	reCurPost = regexp.MustCompile(ruGenLead + `(` + numTok + `)\s?([$€₽֏£])`)
	// «$1,234.56» — запись на американский лад: запятые делят тысячи.
	reUSMoney = regexp.MustCompile(`^[1-9]\d{0,2}(?:,\d{3})+(?:\.\d+)?$`)
	reCents   = regexp.MustCompile(`^(\d[\d ,\x{2009}]*)[.,](\d{2})$`)
	// Дефис между буквой/цифрой и цифрой — не минус: «10-15 минут», «COVID-19».
	reHyphenNum = regexp.MustCompile(`([\p{L}\p{N}])-(\d)`)
	// Хвост ($|[^\p{L}\p{N}_]) вместо \b: ASCII-граница не видит кириллицу/армянский.
	// Только настоящие окончания порядковых: «20-летний» и «5-этажный» — не порядковые.
	reOrdRu = regexp.MustCompile(`\b(\d+)-(й|я|е|го|му|м|ю|х|ой|ый|ий|ая|ое|ые|ых|ым|ом|ем|ую|ей)($|[^\p{L}\p{N}_])`)
	// «20-летний», «5-этажный», «100-летие» — число сливается со словом:
	// двадцатилетний, пятиэтажный, столетие. Хвост от 4 букв — короче только
	// окончания порядковых.
	reCompoundRu = regexp.MustCompile(`(^|[^\p{L}\p{N}_-])(\d{1,4})-([А-Яа-яЁё]{4,})`)
	// 1,000,000 — тысячи через запятую (только английский).
	reCommaThousands = regexp.MustCompile(`\b[1-9]\d{0,2}(?:,\d{3})+\b`)
	reOrdEn          = regexp.MustCompile(`\b(\d+)(st|nd|rd|th)($|[^\p{L}\p{N}_])`)
	reOrdHy          = regexp.MustCompile(`\b(\d+)-(ին|րդ)($|[^\p{L}\p{N}_])`)
	// Одиночные римские — только из I, V, X (до 39): «Людовик XIV», «часть II».
	// С L, C, D, M под шаблон попадали ID, DVD, DC, CD, MIX.
	reRoman = regexp.MustCompile(`\b([IVX]{2,6})\b`)
	reInt   = regexp.MustCompile(`-?\d+`)
	reLatin = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*`)
)

func normalizeRu(s string) string { return runPipeline(s, "ru", ruData) }
func normalizeHy(s string) string { return runPipeline(s, "hy", hyData) }
func normalizeEn(s string) string { return runPipeline(s, "en", enData) }

func runPipeline(s, lang string, d *langData) string {
	// Даты.
	s = reDateDMY.ReplaceAllStringFunc(s, func(m string) string {
		p := reDateDMY.FindStringSubmatch(m)
		day, _ := strconv.Atoi(p[1])
		mon, _ := strconv.Atoi(p[2])
		year, _ := strconv.Atoi(p[3])
		if mon < 1 || mon > 12 || day < 1 || day > 31 {
			return m
		}
		return formatDate(lang, d, day, mon, int64(year))
	})
	s = reDateYMD.ReplaceAllStringFunc(s, func(m string) string {
		p := reDateYMD.FindStringSubmatch(m)
		year, _ := strconv.Atoi(p[1])
		mon, _ := strconv.Atoi(p[2])
		day, _ := strconv.Atoi(p[3])
		if mon < 1 || mon > 12 || day < 1 || day > 31 {
			return m
		}
		return formatDate(lang, d, day, mon, int64(year))
	})
	// Годы с маркером. По-русски — порядковым в падеже слова «год» и предлога.
	if lang == "ru" {
		s = ruYears(s)
	} else {
		s = reYearMark.ReplaceAllStringFunc(s, func(m string) string {
			p := reYearMark.FindStringSubmatch(m)
			if p[2] == "г" && len(p[1]) != 4 {
				return m
			}
			n, _ := strconv.ParseInt(p[1], 10, 64)
			return d.spell(n) + " " + d.yearWord + p[3]
		})
	}
	// До н.э.
	s = reBCE.ReplaceAllStringFunc(s, func(m string) string {
		p := reBCE.FindStringSubmatch(m)
		n, _ := strconv.ParseInt(p[2], 10, 64)
		return d.bce + " " + d.spell(n)
	})
	// Время чч:мм.
	s = reTime.ReplaceAllStringFunc(s, func(m string) string {
		p := reTime.FindStringSubmatch(m)
		h, _ := strconv.Atoi(p[1])
		min, _ := strconv.Atoi(p[2])
		ms := d.spell(int64(min))
		if min < 10 {
			ms = d.zero + " " + ms
		}
		return d.spell(int64(h)) + " " + ms
	})
	// Дефис перед числом после буквы или цифры — тире, а не минус.
	s = reHyphenNum.ReplaceAllString(s, "$1 – $2")
	// Число с хвостом (%, валюта, единица) — раньше общих проходов по
	// десятичным и тысячам: иначе те съедали число, и хвост оставался
	// нераскрытым («2,5 кг» → «два точка пять кг»).
	// lead — что стояло перед числом (символ и предлог), как было в тексте.
	lead := func(pre, prep string) string {
		if prep == "" {
			return ""
		}
		return pre + prep + " "
	}
	s = rePercent.ReplaceAllStringFunc(s, func(m string) string {
		p := rePercent.FindStringSubmatch(m)
		gen := lang == "ru" && p[2] != ""
		text, n, frac := spellNumAs(d, lang, p[3], false, gen)
		switch {
		case frac && lang == "ru":
			// После дроби — родительный единственного: «99,9 процента».
			return lead(p[1], p[2]) + text + " процента"
		case gen:
			return lead(p[1], p[2]) + text + " " + (&unitForms{Few: "процента", Many: "процентов"}).formGen(n)
		}
		return lead(p[1], p[2]) + text + " " + d.percent(n)
	})
	// Валюты.
	curFn := func(m, pre, prep, numPart, symPart string, usStyle bool) string {
		u, ok := d.currency[symPart]
		if !ok {
			return m
		}
		gen := lang == "ru" && prep != ""
		if usStyle && reUSMoney.MatchString(numPart) {
			numPart = strings.ReplaceAll(numPart, ",", "")
		}
		// Ровно две цифры после разделителя — сотые: центы, копейки.
		if c := reCents.FindStringSubmatch(numPart); c != nil && u.Sub != nil {
			whole, n, _ := spellNumAs(d, lang, strings.ReplaceAll(c[1], ",", ""), u.Fem, gen)
			cents, _ := strconv.ParseInt(c[2], 10, 64)
			out := whole + " " + u.form(lang, n, false)
			if gen {
				out = whole + " " + u.formGen(n)
			}
			if cents > 0 {
				ctext, _, _ := spellNumAs(d, lang, c[2], u.Sub.Fem, false)
				if lang == "en" {
					out += " and"
				}
				out += " " + ctext + " " + u.Sub.form(lang, cents, false)
			}
			return lead(pre, prep) + out
		}
		text, n, frac := spellNumAs(d, lang, numPart, u.Fem, gen)
		if gen && !frac {
			return lead(pre, prep) + text + " " + u.formGen(n)
		}
		return lead(pre, prep) + text + " " + u.form(lang, n, frac)
	}
	s = reCurPre.ReplaceAllStringFunc(s, func(m string) string {
		p := reCurPre.FindStringSubmatch(m)
		return curFn(m, p[1], p[2], p[4], p[3], true)
	})
	s = reCurPost.ReplaceAllStringFunc(s, func(m string) string {
		p := reCurPost.FindStringSubmatch(m)
		return curFn(m, p[1], p[2], p[3], p[4], false)
	})
	// Единицы после числа.
	s = replaceUnits(s, lang, d)
	if lang == "ru" {
		// Число без единицы после предлога — тоже в родительном.
		s = ruGenitiveBare(s)
	}
	if lang == "en" {
		s = reCommaThousands.ReplaceAllStringFunc(s, func(m string) string {
			n, _ := strconv.ParseInt(strings.ReplaceAll(m, ",", ""), 10, 64)
			return d.spell(n)
		})
	}
	// Десятичные (до тысяч: 1,000 — тысячи, если ровно 3 цифры).
	s = reDecimal.ReplaceAllStringFunc(s, func(m string) string {
		sep := ","
		if strings.Contains(m, ".") {
			sep = "."
		}
		parts := strings.SplitN(m, sep, 2)
		// 1,000 — тысяча (en), не decimal; «0,125» и русское «1,500» — дроби.
		if sep == "," && len(parts[1]) == 3 && lang == "en" && !strings.HasPrefix(strings.TrimPrefix(parts[0], "-"), "0") {
			if n, err := strconv.ParseInt(parts[0]+parts[1], 10, 64); err == nil {
				return d.spell(n)
			}
		}
		ip, _ := strconv.ParseInt(strings.ReplaceAll(parts[0], " ", ""), 10, 64)
		var digits []string
		for _, r := range parts[1] {
			if r >= '0' && r <= '9' {
				digits = append(digits, d.spell(int64(r-'0')))
			}
		}
		return d.spell(ip) + " " + d.point + " " + strings.Join(digits, " ")
	})
	// Тысячи с пробелом.
	s = reThousand.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseInt(strings.ReplaceAll(strings.ReplaceAll(m, " ", ""), "\u2009", ""), 10, 64)
		return d.spell(n)
	})
	// Дроби.
	s = reFrac.ReplaceAllStringFunc(s, func(m string) string {
		p := reFrac.FindStringSubmatch(m)
		a, _ := strconv.ParseInt(p[1], 10, 64)
		b, _ := strconv.ParseInt(p[2], 10, 64)
		return formatFraction(lang, d, a, b)
	})
	if lang == "ru" {
		s = reCompoundRu.ReplaceAllStringFunc(s, func(m string) string {
			p := reCompoundRu.FindStringSubmatch(m)
			n, _ := strconv.ParseInt(p[2], 10, 64)
			head, ok := ruCompound(n)
			if !ok {
				return m
			}
			return p[1] + head + p[3]
		})
	}
	// Порядковые прописью.
	s = reOrdRu.ReplaceAllStringFunc(s, func(m string) string {
		p := reOrdRu.FindStringSubmatch(m)
		n, _ := strconv.ParseInt(p[1], 10, 64)
		return ordRuCase(n, p[2]) + p[3]
	})
	s = reOrdEn.ReplaceAllStringFunc(s, func(m string) string {
		p := reOrdEn.FindStringSubmatch(m)
		n, _ := strconv.ParseInt(p[1], 10, 64)
		return ordEn(n) + p[3]
	})
	s = reOrdHy.ReplaceAllStringFunc(s, func(m string) string {
		p := reOrdHy.FindStringSubmatch(m)
		n, _ := strconv.ParseInt(p[1], 10, 64)
		// «1991-ին», «մայիսի 5-ին» — «в 1991-м», «5-го»: количественное с
		// окончанием, а не порядковое. Порядковое — только «1-ին» и «N-րդ».
		if p[2] == "ին" && n != 1 {
			return hyWithIn(d.spell(n)) + p[3]
		}
		return ordHy(n) + p[3]
	})
	// Римские: сначала «XX век», потом одиночные.
	s = replaceRomanCentury(s, lang, d)
	s = replaceRoman(s, lang, d)
	// Целые (en: эвристика года 1100–2099).
	s = reInt.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseInt(m, 10, 64)
		if lang == "en" && n >= 1100 && n <= 2099 {
			return yearEn(n)
		}
		return d.spell(n)
	})
	// Аббревиатуры — длинные первыми и в постоянном порядке. Обход map
	// случаен: иногда «д.» срабатывало раньше «т.д.» («и т.дом»), а разный
	// текст — это ещё и разный ключ кэша речи, то есть повторный платный синтез.
	for _, abbr := range sortedKeys(d.abbr) {
		s = replaceWord(s, abbr, d.abbr[abbr])
	}
	// Символы.
	for _, sym := range sortedKeys(d.symbols) {
		s = strings.ReplaceAll(s, sym, " "+d.symbols[sym]+" ")
	}
	// Латиница внутри hy/ru.
	if lang == "hy" || lang == "ru" {
		s = reLatin.ReplaceAllStringFunc(s, func(m string) string {
			return latinWord(m, lang, d)
		})
	}
	return s
}

func formatDate(lang string, d *langData, day, mon int, year int64) string {
	switch lang {
	case "ru":
		return ordRu(int64(day), 'n') + " " + d.monthsG[mon] + " " + yearRu(year, "го") + " года"
	case "hy":
		return d.spell(int64(day)) + " " + d.months[mon] + " " + d.spell(year) + " " + d.yearWord
	default:
		return d.months[mon] + " " + ordEn(int64(day)) + " " + yearEn(year)
	}
}

func formatFraction(lang string, d *langData, a, b int64) string {
	switch lang {
	case "ru":
		if a == 1 && b == 2 {
			return "половина"
		}
		if a == 1 && b == 4 {
			return "четверть"
		}
		return spellRu(a, 'f') + " " + pluralOrdRu(b)
	case "hy":
		if a == 1 && b == 2 {
			return "կես"
		}
		if a == 1 && b == 4 {
			return "քառորդ"
		}
		return spellHy(a) + " " + ordHy(b)
	default:
		if a == 1 && b == 2 {
			return "one half"
		}
		if a == 1 && b == 4 {
			return "one quarter"
		}
		s := ordEn(b)
		if a != 1 {
			s += "s"
		}
		return spellEn(a) + " " + s
	}
}

// pluralOrdRu — род.п. мн.ч. порядкового (вторых, пятых).
func pluralOrdRu(b int64) string {
	s := ordRu(b, 'm')
	for _, suf := range []struct{ old, new string }{{"ый", "ых"}, {"ой", "ых"}, {"ий", "их"}} {
		if strings.HasSuffix(s, suf.old) {
			// Только последнее слово.
			idx := strings.LastIndex(s, " ")
			tail := s
			head := ""
			if idx >= 0 {
				head, tail = s[:idx+1], s[idx+1:]
			}
			return head + strings.TrimSuffix(tail, suf.old) + suf.new
		}
	}
	return s
}

// parseNum разбирает число с пробелами/запятыми (целая часть).
func parseNum(s string) int64 {
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\u2009", "")
	if i := strings.IndexAny(s, ".,"); i >= 0 {
		s = s[:i]
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// replaceUnits раскрывает единицы после чисел.
func replaceUnits(s, lang string, d *langData) string {
	// Длинные ключи first (км/ч раньше км).
	var keys []string
	for k := range d.units {
		keys = append(keys, k)
	}
	sortByLen(keys)
	for _, u := range keys {
		// Хвост «. слово со строчной» — точка сокращения («500 г. муки»), а не
		// конец предложения: её убираем.
		re := unitRegexp(u)
		forms := d.units[u]
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			p := re.FindStringSubmatch(m)
			gen := lang == "ru" && p[2] != ""
			text, n, frac := spellNumAs(d, lang, p[3], forms.Fem, gen)
			pre := ""
			if p[2] != "" {
				pre = p[1] + p[2] + " "
			}
			tail := p[4]
			if len(tail) > 1 {
				tail = tail[1:]
			}
			if gen && !frac {
				return pre + text + " " + forms.formGen(n) + tail
			}
			return pre + text + " " + forms.form(lang, n, frac) + tail
		})
	}
	return s
}

var unitRes sync.Map // единица → *regexp.Regexp

// unitRegexp — шаблон «число + единица»; собирается один раз: единиц десятки,
// а нормализуют каждую реплику.
func unitRegexp(u string) *regexp.Regexp {
	if re, ok := unitRes.Load(u); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(ruGenLead + `(` + numTok + `)\s?` + regexp.QuoteMeta(u) + `(\.\s+\p{Ll}|$|[^\p{L}\p{N}_])`)
	unitRes.Store(u, re)
	return re
}

func sortByLen(keys []string) {
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && len(keys[j]) > len(keys[j-1]); j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
}

// replaceRoman раскрывает одиночные римские цифры.
func replaceRoman(s, lang string, d *langData) string {
	_ = lang
	return reRoman.ReplaceAllStringFunc(s, func(m string) string {
		n := parseRoman(m)
		if n <= 0 {
			return m
		}
		return d.spell(n)
	})
}

// romanCentury обрабатывает «XX век» (вызывать ДО общего replaceRoman).
var reRomanCentury = regexp.MustCompile(`\b([IVXLCDM]{1,6})\s?(века?|веке|դար|century)($|[^\p{L}\p{N}_])`)

func replaceRomanCentury(s, lang string, d *langData) string {
	return reRomanCentury.ReplaceAllStringFunc(s, func(m string) string {
		p := reRomanCentury.FindStringSubmatch(m)
		n := parseRoman(p[1])
		if n <= 0 {
			return m
		}
		return d.century(n) + p[3]
	})
}

// parseRoman разбирает римское число (0 — мусор).
func parseRoman(s string) int64 {
	vals := map[byte]int64{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
	var total, prev int64
	for i := len(s) - 1; i >= 0; i-- {
		v, ok := vals[s[i]]
		if !ok {
			return 0
		}
		if v < prev {
			total -= v
		} else {
			total += v
		}
		prev = v
	}
	if total <= 0 || total > 3999 {
		return 0
	}
	return total
}

// latinWord — латиница внутри hy/ru: словарь → побуквенно (CAPS/короткие) → как есть.
func latinWord(m, lang string, d *langData) string {
	if full, ok := d.tech[strings.ToLower(m)]; ok {
		return full
	}
	upper := m == strings.ToUpper(m)
	if upper || len(m) <= 3 {
		var parts []string
		for _, r := range strings.ToLower(m) {
			if name, ok := d.letters[r]; ok {
				parts = append(parts, name)
			} else {
				parts = append(parts, string(r))
			}
		}
		return strings.Join(parts, " ")
	}
	return m
}

// sortedKeys — ключи по убыванию длины, равные — по алфавиту.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	return keys
}

// ordRuCase — порядковое в форме, заданной окончанием после дефиса:
// «5-го» → пятого, «1-я» → первая, «90-х» → девяностых. Незнакомое
// окончание — именительный мужского рода.
func ordRuCase(n int64, ending string) string {
	base := ordRu(n, 'm')
	i := strings.LastIndex(base, " ") + 1
	head, last := base[:i], []rune(base[i:])
	if len(last) < 3 {
		return base
	}
	third := string(last) == "третий"
	stem := string(last[:len(last)-2])
	form := map[string]string{
		"го": "ого", "му": "ому", "я": "ая", "ая": "ая", "е": "ое", "ое": "ое",
		"х": "ых", "ых": "ых", "ые": "ые", "ым": "ым", "ю": "ую", "ую": "ую", "ом": "ом", "м": "ом",
		// «5-ой» — пятой (женский род в косвенных падежах); у «второй»,
		// «шестой», «сороковой» та же форма — и именительный мужского.
		"ой": "ой", "ей": "ой",
	}[ending]
	if third {
		form = map[string]string{
			"го": "ьего", "му": "ьему", "я": "ья", "ая": "ья", "е": "ье", "ое": "ье",
			"х": "ьих", "ых": "ьих", "ые": "ьи", "ым": "ьим", "ю": "ью", "ую": "ью", "ом": "ьем", "м": "ьем",
			"ем": "ьем", "ой": "ьей", "ей": "ьей",
		}[ending]
		stem = "трет"
	}
	if form == "" {
		return base
	}
	return head + stem + form
}

var (
	ruCompOnes  = []string{"", "одно", "двух", "трёх", "четырёх", "пяти", "шести", "семи", "восьми", "девяти"}
	ruCompTeens = []string{"десяти", "одиннадцати", "двенадцати", "тринадцати", "четырнадцати",
		"пятнадцати", "шестнадцати", "семнадцати", "восемнадцати", "девятнадцати"}
	ruCompTens = []string{"", "", "двадцати", "тридцати", "сорока", "пятидесяти", "шестидесяти",
		"семидесяти", "восьмидесяти", "девяносто"}
	ruCompHund = []string{"", "сто", "двухсот", "трёхсот", "четырёхсот", "пятисот", "шестисот",
		"семисот", "восьмисот", "девятисот"}
)

// ruCompound — число первой частью сложного слова: 20 → «двадцати»
// (двадцатилетний), 3 → «трёх», 100 → «сто», 1000 → «тысяче». Понимает
// 1–999 и круглые тысячи до 9000.
func ruCompound(n int64) (string, bool) {
	if n <= 0 || n > 9000 {
		return "", false
	}
	if n >= 1000 {
		if n%1000 != 0 {
			return "", false
		}
		if n == 1000 {
			return "тысяче", true
		}
		return ruCompOnes[n/1000] + "тысяче", true
	}
	var b strings.Builder
	b.WriteString(ruCompHund[n/100])
	switch r := n % 100; {
	case r >= 20:
		b.WriteString(ruCompTens[r/10])
		b.WriteString(ruCompOnes[r%10])
	case r >= 10:
		b.WriteString(ruCompTeens[r-10])
	default:
		b.WriteString(ruCompOnes[r])
	}
	return b.String(), true
}

// yearRu — год по-русски: порядковым и без «одна» («тысяча девятьсот
// девяносто первый», а не «одна тысяча … один»).
func yearRu(n int64, ending string) string {
	return strings.TrimPrefix(ordRuCase(n, ending), "одна ")
}

// hyWithIn добавляет «ին» к количественному: «5-ին» → հինգին, «9-ին» →
// իննին, «10-ին» → տասին, «2-ին» → երկուսին.
func hyWithIn(word string) string {
	switch {
	case strings.HasSuffix(word, "ինը"):
		return strings.TrimSuffix(word, "ը") + "նին"
	case strings.HasSuffix(word, "ը"):
		return strings.TrimSuffix(word, "ը") + "ին"
	case strings.HasSuffix(word, "ու"):
		return word + "սին"
	}
	return word + "ին"
}
