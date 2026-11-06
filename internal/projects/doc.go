// Package projects — формат .vidgenproj, undo, автосохранение, миграции (§1, §3).
// Совместим с нативным VidGen: проекты открываются в обе стороны.
package projects

import (
	"encoding/json"
	"strings"

	"vidgen-web/internal/timeline"
)

// CurrentVersion — версия формата документа (миграции в format.go).
const CurrentVersion = 1

// Виды дорожек (§3).
type TrackKind string

const (
	TrackVideo    TrackKind = "video"
	TrackAudio    TrackKind = "audio"
	TrackSubtitle TrackKind = "subtitle"
	TrackOverlay  TrackKind = "overlay"
)

// Виды клипов (§3).
type ClipKind string

const (
	ClipVideo    ClipKind = "video"
	ClipImage    ClipKind = "image"
	ClipAudio    ClipKind = "audio"
	ClipText     ClipKind = "text"
	ClipSubtitle ClipKind = "subtitle"
)

// Правило вписывания трансформа (§4.2): хранится правилом, не цифрами.
type FitRule string

const (
	FitCover    FitRule = "cover"
	FitContain  FitRule = "contain"
	FitFill     FitRule = "fill"
	FitOriginal FitRule = "original"
	FitAuto     FitRule = "auto"
)

// Фон трансформа.
type Backdrop string

const (
	BackdropNone       Backdrop = "none"
	BackdropColor      Backdrop = "color"
	BackdropGradient   Backdrop = "gradient"
	BackdropBlurredSrc Backdrop = "blurredSource"
)

// Интерполяция ключевых кадров (§4.3).
type Interp string

const (
	InterpLinear  Interp = "linear"
	InterpEaseIn  Interp = "easeIn"
	InterpEaseOut Interp = "easeOut"
	InterpHold    Interp = "hold"
	InterpBezier  Interp = "bezier"
)

// Document — корень document.json.
type Document struct {
	Version   int        `json:"version"`
	Project   Project    `json:"project"`
	Sequences []Sequence `json:"sequences"`
}

// DictEntry — замена проектного словаря произношений (§7).
type DictEntry struct {
	Match   string `json:"match"`
	Replace string `json:"replace"`
	Lang    string `json:"lang,omitempty"` // "" = все языки
}

// Project — метаданные проекта.
type Project struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Width     int         `json:"width"`
	Height    int         `json:"height"`
	FPS       int         `json:"fps"`
	Seed      int64       `json:"seed"` // фиксированный seed проекта (§10)
	StylePack string      `json:"stylePack,omitempty"`
	Dict      []DictEntry `json:"dict,omitempty"` // проектный словарь (§7)
	// Background — цвет базы кадра, hex RRGGBB; "" = чёрный.
	Background string `json:"background,omitempty"`
}

// Sequence — секвенция (таймлайн).
type Sequence struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Tracks   []Track   `json:"tracks"`
	Audio    *SeqAudio `json:"audio,omitempty"`
	Subtitle *SubStyle `json:"subtitle,omitempty"`
}

// MarshalJSON гарантирует "tracks":[] вместо null (та же причина, что у Track).
func (s Sequence) MarshalJSON() ([]byte, error) {
	type raw Sequence
	if s.Tracks == nil {
		s.Tracks = []Track{}
	}
	return json.Marshal(raw(s))
}

// Normalize раскрывает nil-срезы в пустые (проекты, записанные до фикса
// MarshalJSON, хранят clips:null). Вызывается после Load.
func (d *Document) Normalize() {
	if d.Sequences == nil {
		d.Sequences = []Sequence{}
	}
	for i := range d.Sequences {
		if d.Sequences[i].Tracks == nil {
			d.Sequences[i].Tracks = []Track{}
		}
		for j := range d.Sequences[i].Tracks {
			tr := &d.Sequences[i].Tracks[j]
			if tr.Clips == nil {
				tr.Clips = []Clip{}
			}
			kept := tr.Clips[:0]
			for k := range tr.Clips {
				tr.Clips[k].repairTimes()
				if tr.Clips[k].Range.Dur.Ticks > 0 {
					kept = append(kept, tr.Clips[k])
				}
			}
			tr.Clips = kept
		}
	}
}

// repairTimes чинит время клипа из повреждённого или правленного руками
// файла: масштаб 0 — деление на ноль в рендере и экспорте. Тики при нулевом
// масштабе читаются как базовые; клип без длительности Normalize выбрасывает.
func (c *Clip) repairTimes() {
	fix := func(t *timeline.Time) {
		if t.Timescale <= 0 {
			t.Timescale = timeline.BaseTimescale
		}
	}
	fix(&c.Range.Start)
	fix(&c.Range.Dur)
	fix(&c.SourceIn)
	if c.Range.Start.Ticks < 0 {
		c.Range.Start.Ticks = 0
	}
	if c.SourceIn.Ticks < 0 {
		c.SourceIn.Ticks = 0
	}
	for i := range c.Envelope {
		fix(&c.Envelope[i].At)
	}
	for i := range c.Keyframes {
		fix(&c.Keyframes[i].At)
	}
}

// SeqAudio — звук секвенции (§9). Нули = умолчания (см. AudioOrDefault).
// MasterGain — указателем: «не задано» (1) и «0, тишина» — разные вещи;
// с плоским числом и omitempty ползунок в 0% звучал на 100%.
type SeqAudio struct {
	MasterGain    *float64 `json:"masterGain,omitempty"`    // nil = 1
	LimiterCeilDb float64  `json:"limiterCeilDb,omitempty"` // 0 = −1 dBFS
	LufsTarget    float64  `json:"lufsTarget,omitempty"`    // 0 = −14 LUFS
	LufsOff       bool     `json:"lufsOff,omitempty"`       // мастер без нормализации
	Ducking       Ducking  `json:"ducking,omitempty"`
}

// Ducking — параметры дакинга (§9). Нули = умолчания.
type Ducking struct {
	DepthDb    float64 `json:"depthDb,omitempty"`    // 0 = −12
	AttackSec  float64 `json:"attackSec,omitempty"`  // 0 = 0.15
	ReleaseSec float64 `json:"releaseSec,omitempty"` // 0 = 0.4
}

// AudioOrDefault раскрывает умолчания звука.
func (s *Sequence) AudioOrDefault() SeqAudio {
	one := 1.0
	a := SeqAudio{MasterGain: &one, LimiterCeilDb: -1, LufsTarget: -14,
		Ducking: Ducking{DepthDb: -12, AttackSec: 0.15, ReleaseSec: 0.4}}
	if s.Audio == nil {
		return a
	}
	if s.Audio.MasterGain != nil {
		a.MasterGain = s.Audio.MasterGain
	}
	if s.Audio.LimiterCeilDb != 0 {
		a.LimiterCeilDb = s.Audio.LimiterCeilDb
	}
	if s.Audio.LufsTarget != 0 {
		a.LufsTarget = s.Audio.LufsTarget
	}
	a.LufsOff = s.Audio.LufsOff
	if s.Audio.Ducking.DepthDb != 0 {
		a.Ducking.DepthDb = s.Audio.Ducking.DepthDb
	}
	if s.Audio.Ducking.AttackSec != 0 {
		a.Ducking.AttackSec = s.Audio.Ducking.AttackSec
	}
	if s.Audio.Ducking.ReleaseSec != 0 {
		a.Ducking.ReleaseSec = s.Audio.Ducking.ReleaseSec
	}
	return a
}

// SubStyle — стиль субтитров секвенции (§8). Пустые = умолчания рендера.
type SubStyle struct {
	FontName string `json:"fontName,omitempty"` // + FontPath точнее
	FontPath string `json:"fontPath,omitempty"`
	SizePx   int    `json:"sizePx,omitempty"` // 0 = 5% высоты
	Color    string `json:"color,omitempty"`  // "FFFFFF", 0 = белый
	// Outline — указателем: «не задан» (2) и «0, без контура» — разные вещи.
	// С плоским числом ползунок в нуле возвращался на 2, а пресеты с плашкой
	// рисовались с чёрным контуром.
	Outline      *int   `json:"outline,omitempty"`
	OutlineColor string `json:"outlineColor,omitempty"` // 0 = чёрный
	MarginV      int    `json:"marginV,omitempty"`      // от низа, px при 1080p; 0 = 60
	MaxCPS       int    `json:"maxCPS,omitempty"`       // 0 = 20

	// Оформление «как в шортсах». Все размеры в px — при высоте кадра 1080.
	Uppercase      bool       `json:"uppercase,omitempty"`      // ЗАГЛАВНЫМИ
	Bold           bool       `json:"bold,omitempty"`           // утолщённое начертание
	PosX           *float64   `json:"posX,omitempty"`           // центр блока, доля ширины; nil = 0.5
	PosY           *float64   `json:"posY,omitempty"`           // центр блока, доля высоты; nil = от низа по MarginV
	WordsPerScreen int        `json:"wordsPerScreen,omitempty"` // слов на экране разом; 0 = вся реплика
	Box            *SubBox    `json:"box,omitempty"`            // плашка под блоком
	Active         *SubActive `json:"active,omitempty"`         // слово, которое сейчас звучит
	Preset         string     `json:"preset,omitempty"`         // id пресета, из которого собран стиль
}

// SubBox — плашка под текстом.
type SubBox struct {
	Color   string  `json:"color,omitempty"` // "RRGGBB", пусто = чёрный
	Opacity float64 `json:"opacity"`         // 0..1
	Radius  int     `json:"radius"`          // скругление углов
	PadX    int     `json:"padX"`            // поля по горизонтали
	PadY    int     `json:"padY"`            // поля по вертикали
}

// SubActive — оформление звучащего слова.
type SubActive struct {
	Mode       string  `json:"mode,omitempty"`     // color — цветом, box — своей плашкой, "" — без выделения
	Color      string  `json:"color,omitempty"`    // цвет слова (в режиме box — цвет текста на плашке)
	BoxColor   string  `json:"boxColor,omitempty"` // плашка слова
	BoxOpacity float64 `json:"boxOpacity"`         // 0..1
	BoxRadius  int     `json:"boxRadius"`
	Effect     string  `json:"effect,omitempty"` // zoom — крупнее, pop — «выстрел», lift — подскок, "" — нет
	Scale      float64 `json:"scale,omitempty"`  // во сколько раз крупнее (zoom/pop); 0 = 1.2
}

// CueWord — слово реплики: когда звучит и чем отличается от стиля реплики.
type CueWord struct {
	Text  string `json:"text"`
	Start int64  `json:"start"` // базовые тики от начала реплики
	Dur   int64  `json:"dur"`
	// Личные правки слова (поверх стиля): размер, сдвиг, цвет.
	Scale float64 `json:"scale,omitempty"` // множитель размера; 0 = 1
	Dx    float64 `json:"dx,omitempty"`    // сдвиг, доля ширины кадра
	Dy    float64 `json:"dy,omitempty"`    // сдвиг, доля высоты кадра
	Color string  `json:"color,omitempty"` // "RRGGBB"
}

// CueWordsOf — слова реплики с таймингами. Сохранённые от распознавания —
// как есть, пока совпадают с текстом; иначе текст делится по пробелам, а
// время — пропорционально длине слов (личные правки слов при этом остаются).
func CueWordsOf(c *Clip) []CueWord {
	tokens := strings.Fields(c.Text)
	stored := len(c.Words) == len(tokens) && len(tokens) > 0
	if stored && !c.WordsAuto {
		out := make([]CueWord, len(c.Words))
		copy(out, c.Words)
		for i := range out {
			out[i].Text = tokens[i] // текст реплики — истина (регистр, пунктуация)
		}
		return out
	}
	out := SpreadWords(tokens, c.Range.Dur.Ticks*60000/int64(max(c.Range.Dur.Timescale, 1)))
	if stored {
		for i := range out {
			w := c.Words[i]
			out[i].Scale, out[i].Dx, out[i].Dy, out[i].Color = w.Scale, w.Dx, w.Dy, w.Color
		}
	}
	return out
}

// HasEdits — есть ли у слова личная правка (размер, сдвиг, цвет).
func (w CueWord) HasEdits() bool {
	return w.Scale != 0 || w.Dx != 0 || w.Dy != 0 || w.Color != ""
}

func anyWordEdits(ws []CueWord) bool {
	for _, w := range ws {
		if w.HasEdits() {
			return true
		}
	}
	return false
}

// SpreadWords раскладывает слова по длительности пропорционально их длине.
func SpreadWords(tokens []string, durTicks int64) []CueWord {
	total := 0
	for _, t := range tokens {
		total += len([]rune(t)) + 1
	}
	out := make([]CueWord, 0, len(tokens))
	var acc int
	for _, t := range tokens {
		n := len([]rune(t)) + 1
		start := durTicks * int64(acc) / int64(max(total, 1))
		end := durTicks * int64(acc+n) / int64(max(total, 1))
		out = append(out, CueWord{Text: t, Start: start, Dur: end - start})
		acc += n
	}
	return out
}

// Роли звуковых дорожек (дакинг: voice приглушает music).
const (
	RoleVoice = "voice"
	RoleMusic = "music"
	RoleSfx   = "sfx"
)

// Track — дорожка одного вида.
type Track struct {
	ID     string    `json:"id"`
	Kind   TrackKind `json:"kind"`
	Name   string    `json:"name"`
	Muted  bool      `json:"muted,omitempty"`
	Locked bool      `json:"locked,omitempty"`
	Volume *float64  `json:"volume,omitempty"` // фейдер; nil = 1, 0 — тишина
	Role   string    `json:"role,omitempty"`   // voice|music|sfx|"" — для аудио
	Clips  []Clip    `json:"clips"`
}

// MarshalJSON гарантирует "clips":[] вместо null для пустых дорожек:
// фронт итерирует массив без проверок, null ронял весь UI (чёрный экран).
func (t Track) MarshalJSON() ([]byte, error) {
	type raw Track
	if t.Clips == nil {
		t.Clips = []Clip{}
	}
	return json.Marshal(raw(t))
}

// VolumeOr1 раскрывает фейдер.
func (t *Track) VolumeOr1() float64 {
	if t.Volume == nil {
		return 1
	}
	return *t.Volume
}

// OutlinePx — ширина контура субтитров, px при высоте кадра 1080 (не задана — 2).
func (s *SubStyle) OutlinePx() int {
	if s == nil || s.Outline == nil {
		return 2
	}
	return max(*s.Outline, 0)
}

// Master — мастер-громкость (не задана — 1).
func (a SeqAudio) Master() float64 {
	if a.MasterGain == nil {
		return 1
	}
	return *a.MasterGain
}

// Transition — переход на входе клипа (§16). Nil = жёсткий стык.
type Transition struct {
	Type     string `json:"type"`     // dissolve|fade|wipe|slide|push|zoom|blur
	DurTicks int64  `json:"durTicks"` // базовые тики
}

// Clip — клип на дорожке.
type Clip struct {
	ID        string           `json:"id"`
	Kind      ClipKind         `json:"kind"`
	Name      string           `json:"name"`
	Range     timeline.Range   `json:"range"`    // положение на таймлайне
	SourceIn  timeline.Time    `json:"sourceIn"` // вход в исходнике
	Speed     string           `json:"speed"`    // рациональное строкой "1/1"
	AssetID   string           `json:"assetId,omitempty"`
	Text      string           `json:"text,omitempty"` // text/subtitle
	Transform Transform        `json:"transform"`
	Opacity   float64          `json:"opacity"`
	Gain      float64          `json:"gain"` // громкость клипа (множитель §9)
	Envelope  []EnvelopePoint  `json:"envelope,omitempty"`
	Effects   []EffectInstance `json:"effects,omitempty"`
	Keyframes []Keyframe       `json:"keyframes,omitempty"`
	LinkGroup string           `json:"linkGroup,omitempty"` // связь A/V, группы (§4.1)
	// W2: фейды (базовые тики, 0 — нет), переход на входе, субтитровые пометки.
	FadeInTicks  int64       `json:"fadeInTicks,omitempty"`
	FadeOutTicks int64       `json:"fadeOutTicks,omitempty"`
	Transition   *Transition `json:"transition,omitempty"`
	Approx       bool        `json:"approx,omitempty"` // тайминги приблизительные (§8)
	Conf         float64     `json:"conf,omitempty"`   // уверенность 0..1 (0 = ручной ввод)
	// Слова реплики с таймингами и личными правками (см. CueWordsOf).
	Words []CueWord `json:"words,omitempty"`
	// WordsAuto — тайминги слов расчётные (слова сохранены только ради личных
	// правок): время делится по текущей длине реплики при каждом чтении.
	// Иначе после правки слова расчётные тайминги «застывали», и укороченная
	// реплика теряла подсветку хвоста.
	WordsAuto bool `json:"wordsAuto,omitempty"`
}

// Transform — правило композиции (§4.2).
type Transform struct {
	Fit      FitRule    `json:"fit"`
	Anchor   [2]int     `json:"anchor"` // привязка 3x3: 0..2, 0..2
	Offset   [2]string  `json:"offset"` // сдвиг в долях кадра, рац. строкой
	Scale    string     `json:"scale"`  // рац. строкой
	Rotate   float64    `json:"rotate"` // градусы
	Backdrop Backdrop   `json:"backdrop"`
	BgColor  string     `json:"bgColor,omitempty"` // цвет подложки "RRGGBB", 0 = чёрный
	Crop     *[4]string `json:"crop,omitempty"`    // лево/верх/право/низ, доли
	KenBurns *KenBurns  `json:"kenBurns,omitempty"`
}

// KenBurns — параметры эффекта наезда.
type KenBurns struct {
	FromScale string `json:"fromScale"`
	ToScale   string `json:"toScale"`
	FromX     string `json:"fromX"`
	FromY     string `json:"fromY"`
	ToX       string `json:"toX"`
	ToY       string `json:"toY"`
}

// EnvelopePoint — точка огибающей громкости.
type EnvelopePoint struct {
	At    timeline.Time `json:"at"`
	Value float64       `json:"value"`
}

// EffectInstance — применение эффекта из каталога (§16: id + числа).
type EffectInstance struct {
	Effect string             `json:"effect"`
	Params map[string]float64 `json:"params,omitempty"`
}

// Keyframe — ключевой кадр (§4.3: адрес строкой).
type Keyframe struct {
	Path   string        `json:"path"` // "transform.offset.x", "opacity", ...
	At     timeline.Time `json:"at"`
	Value  float64       `json:"value"`
	Interp Interp        `json:"interp"`
}

// Clone копирует клип (деградация перехода без мутации документа).
func (c *Clip) Clone() *Clip {
	cp := *c
	return &cp
}

// NewDocument создаёт пустой документ 9:16 по умолчанию.
func NewDocument(id, name string, width, height, fps int) *Document {
	if width <= 0 {
		width, height = 1080, 1920
	}
	if fps <= 0 {
		fps = 30
	}
	return &Document{
		Version: CurrentVersion,
		Project: Project{ID: id, Name: name, Width: width, Height: height, FPS: fps},
		Sequences: []Sequence{{
			ID: "seq-1", Name: "Секвенция 1",
			Tracks: []Track{
				{ID: "v1", Kind: TrackVideo, Name: "V1", Clips: []Clip{}},
				{ID: "a1", Kind: TrackAudio, Name: "A1", Clips: []Clip{}},
				{ID: "s1", Kind: TrackSubtitle, Name: "Субтитры", Clips: []Clip{}},
			},
		}},
	}
}
