package projects

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"vidgen-web/internal/fx"
	"vidgen-web/internal/subtitles"
	"vidgen-web/internal/timeline"
)

// CommandError — неприменимая команда: словами + действие (→ HTTP 422).
type CommandError struct {
	Message string
	Action  string
	Details string
}

func (e *CommandError) Error() string { return e.Message }

// DocCommand мутирует документ (вызывается внутри undo-единицы).
// Тики в аргументах — всегда в базовом масштабе 60000.
type DocCommand func(svc *Service, doc *Document, args map[string]any) error

// commands — таблица команд документа.
var commands = map[string]DocCommand{
	"project.rename":        cmdProjectRename,
	"project.dictSet":       cmdProjectDictSet,
	"project.setBackground": cmdProjectSetBackground,
	"sequence.add":          cmdSequenceAdd,
	"sequence.rename":       cmdSequenceRename,
	"track.add":             cmdTrackAdd,
	"track.remove":          cmdTrackRemove,
	"track.rename":          cmdTrackRename,
	"clip.add":              cmdClipAdd,
	"clip.remove":           cmdClipRemove,
	"clip.setName":          cmdClipSetName,
	"clip.setProps":         cmdClipSetProps,
	"clip.setText":          cmdClipSetText,
	"clip.setFades":         cmdClipSetFades,
	"clip.setEffects":       cmdClipSetEffects,
	"clip.setTransition":    cmdClipSetTransition,
	"clip.setTransform":     cmdClipSetTransform,
	"clip.split":            cmdClipSplit,
	"clip.splitAll":         cmdClipSplitAll,
	"clip.trim":             cmdClipTrim,
	"clip.roll":             cmdClipRoll,
	"clip.slip":             cmdClipSlip,
	"clip.slide":            cmdClipSlide,
	"clip.move":             cmdClipMove,
	"track.setVolume":       cmdTrackSetVolume,
	"track.setRole":         cmdTrackSetRole,
	"track.setMuted":        cmdTrackSetMuted,
	"track.setLocked":       cmdTrackSetLocked,
	"track.ducking":         cmdTrackDucking,
	"seq.setAudio":          cmdSeqSetAudio,
	"seq.setSubStyle":       cmdSeqSetSubStyle,
	"subtitle.import":       cmdSubtitleImport,
	"subtitle.setWord":      cmdSubtitleSetWord,
	"subtitle.splitCPS":     cmdSubtitleSplitCPS,
}

func strArg(args map[string]any, key string) string {
	v, _ := args[key].(string)
	return v
}

// numArg читает число из JSON (float64) или int64.
func numArg(args map[string]any, key string) (int64, bool) {
	switch v := args[key].(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	}
	return 0, false
}

func cmdProjectRename(_ *Service, doc *Document, args map[string]any) error {
	name := strings.TrimSpace(strArg(args, "name"))
	if name == "" {
		return &CommandError{Message: "Пустое название.", Action: "Введите название проекта."}
	}
	doc.Project.Name = name
	return nil
}

func cmdProjectSetBackground(_ *Service, doc *Document, args map[string]any) error {
	c := strings.TrimSpace(strArg(args, "color"))
	c = strings.TrimPrefix(c, "#")
	if c == "" {
		doc.Project.Background = ""
		return nil
	}
	if len(c) != 6 {
		return &CommandError{Message: fmt.Sprintf("Неверный цвет фона: %q.", c),
			Action: "Цвет — 6 hex-цифр RRGGBB, пусто — чёрный."}
	}
	for i := 0; i < 6; i++ {
		ch := c[i]
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F') {
			return &CommandError{Message: fmt.Sprintf("Неверный цвет фона: %q.", c),
				Action: "Цвет — 6 hex-цифр RRGGBB, пусто — чёрный."}
		}
	}
	doc.Project.Background = strings.ToUpper(c)
	return nil
}

// cmdProjectDictSet заменяет проектный словарь целиком.
func cmdProjectDictSet(_ *Service, doc *Document, args map[string]any) error {
	raw, _ := args["entries"].([]any)
	var out []DictEntry
	for _, r := range raw {
		m, _ := r.(map[string]any)
		if m == nil {
			continue
		}
		match, _ := m["match"].(string)
		replace, _ := m["replace"].(string)
		lang, _ := m["lang"].(string)
		if match == "" {
			continue
		}
		out = append(out, DictEntry{Match: match, Replace: replace, Lang: lang})
	}
	doc.Project.Dict = out
	return nil
}

func cmdSequenceRename(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	seq.Name = strArg(args, "name")
	return nil
}

func cmdSequenceAdd(_ *Service, doc *Document, args map[string]any) error {
	name := strArg(args, "name")
	if name == "" {
		name = fmt.Sprintf("Секвенция %d", len(doc.Sequences)+1)
	}
	doc.Sequences = append(doc.Sequences, Sequence{ID: genID(), Name: name})
	return nil
}

func cmdTrackAdd(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	kind := TrackKind(strArg(args, "kind"))
	switch kind {
	case TrackVideo, TrackAudio, TrackSubtitle, TrackOverlay:
	default:
		return &CommandError{Message: fmt.Sprintf("Неверный вид дорожки: %q.", kind),
			Action: "Вид: video, audio, subtitle или overlay."}
	}
	name := strArg(args, "name")
	if name == "" {
		name = nextTrackName(seq, kind)
	}
	id := strArg(args, "id")
	if id == "" {
		id = genID()
	} else if findTrack(doc, seq.ID, id) != nil {
		return &CommandError{Message: "Дорожка с таким id уже есть.", Action: "Укажите другой id."}
	}
	nt := Track{ID: id, Kind: kind, Name: name, Clips: []Clip{}}
	if idx, ok := numArg(args, "atIndex"); ok && idx >= 0 && idx < int64(len(seq.Tracks)) {
		seq.Tracks = append(seq.Tracks[:idx], append([]Track{nt}, seq.Tracks[idx:]...)...)
	} else {
		seq.Tracks = append(seq.Tracks, nt)
	}
	return nil
}

// nextTrackName — имя по умолчанию в духе стартовых V1/A1: первая свободная
// буква вида с номером (V2, A3…), а не «video»/«audio».
func nextTrackName(seq *Sequence, kind TrackKind) string {
	prefix := map[TrackKind]string{TrackVideo: "V", TrackAudio: "A", TrackSubtitle: "S", TrackOverlay: "O"}[kind]
	used := map[string]bool{}
	for i := range seq.Tracks {
		used[seq.Tracks[i].Name] = true
	}
	for n := 1; ; n++ {
		if name := fmt.Sprintf("%s%d", prefix, n); !used[name] {
			return name
		}
	}
}

func cmdTrackRemove(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	ids := trackIDsArg(args)
	if len(ids) == 0 {
		return &CommandError{Message: "Нет дорожек для удаления.", Action: "Укажите trackIds."}
	}
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		if findTrack(doc, seq.ID, id) == nil {
			return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
		}
		drop[id] = true
	}
	out := seq.Tracks[:0]
	for _, t := range seq.Tracks {
		if !drop[t.ID] {
			out = append(out, t)
		}
	}
	seq.Tracks = out
	if len(seq.Tracks) == 0 {
		seq.Tracks = []Track{}
	}
	return nil
}

func cmdTrackRename(_ *Service, doc *Document, args map[string]any) error {
	tr := findTrack(doc, strArg(args, "sequenceId"), strArg(args, "trackId"))
	if tr == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	name := strings.TrimSpace(strArg(args, "name"))
	if name == "" {
		return &CommandError{Message: "Пустое имя дорожки.", Action: "Введите новое имя."}
	}
	tr.Name = name
	return nil
}

// trackIDsArg принимает trackIds (массив) или trackId (один).
func trackIDsArg(args map[string]any) []string {
	var out []string
	if raw, ok := args["trackIds"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	if s := strArg(args, "trackId"); s != "" {
		out = append(out, s)
	}
	return out
}

// defaultStillDur — длина вставки картинки/текста без длительности: 3 с.
const defaultStillDur = 3 * 60_000

func cmdClipAdd(svc *Service, doc *Document, args map[string]any) error {
	seqID, trackID := strArg(args, "sequenceId"), strArg(args, "trackId")
	assetID := strArg(args, "assetId")
	kind := ClipKind(strArg(args, "kind"))
	name := strArg(args, "name")
	mode := strArg(args, "mode")
	at, hasAt := numArg(args, "atTicks")
	dur, hasDur := numArg(args, "durTicks")
	srcIn, _ := numArg(args, "sourceInTicks")

	if assetID != "" {
		if svc.Resolver == nil {
			return &CommandError{Message: "Библиотека недоступна.", Action: "Попробуйте позже."}
		}
		mi, ok := svc.Resolver(assetID)
		if !ok {
			return &CommandError{Message: "Исходник не найден в библиотеке.",
				Action: "Проверьте, что файл на месте, или перепривяжите его."}
		}
		if kind == "" {
			switch mi.Kind {
			case "audio":
				kind = ClipAudio
			case "image":
				kind = ClipImage
			default:
				kind = ClipVideo
			}
		}
		if !hasDur {
			if mi.HasDur {
				dur = bt(mi.Dur)
			} else {
				dur = defaultStillDur
			}
		}
		if name == "" {
			name = mi.Kind
		}
	}
	if kind == "" {
		return &CommandError{Message: "Не указан вид клипа.", Action: "Передайте kind или assetId."}
	}
	if dur <= 0 {
		dur = defaultStillDur
	}
	if !hasAt {
		// По умолчанию — в конец дорожки.
		at = trackEnd(doc, seqID, trackID)
	}
	id := strArg(args, "id")
	if id == "" {
		id = genID()
	} else if findClip(doc, seqID, id) != nil {
		return &CommandError{Message: "Клип с таким id уже есть.", Action: "Укажите другой id."}
	}
	c := Clip{
		ID:       id,
		Kind:     kind,
		Name:     name,
		Range:    timeline.Range{Start: timeline.At(at, base), Dur: timeline.At(dur, base)},
		SourceIn: timeline.At(srcIn, base),
		Speed:    "1/1",
		AssetID:  assetID,
		Text:     strArg(args, "text"), // текст/субтитр одной undo-единицей
		Transform: Transform{
			Fit:    FitAuto,
			Anchor: [2]int{1, 1},
			Offset: [2]string{"0/1", "0/1"},
			Scale:  "1/1",
		},
		Opacity: 1,
		Gain:    1,
	}
	return OpInsert(doc, seqID, trackID, c, mode)
}

// trackEnd — конец последнего клипа дорожки (или 0).
func trackEnd(doc *Document, seqID, trackID string) int64 {
	track := findTrack(doc, seqID, trackID)
	if track == nil {
		return 0
	}
	var end int64
	for _, c := range track.Clips {
		if e := bt(c.Range.Start) + bt(c.Range.Dur); e > end {
			end = e
		}
	}
	return end
}

func cmdClipRemove(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	clipID := strArg(args, "clipId")
	for ti := range seq.Tracks {
		for ci, c := range seq.Tracks[ti].Clips {
			if c.ID == clipID {
				seq.Tracks[ti].Clips = append(seq.Tracks[ti].Clips[:ci], seq.Tracks[ti].Clips[ci+1:]...)
				return nil
			}
		}
	}
	return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
}

func cmdClipSetName(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	c.Name = strArg(args, "name")
	return nil
}

func cmdClipSetProps(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	if name, ok := args["name"].(string); ok {
		c.Name = name
	}
	if gain, ok := numArg(args, "gainPermille"); ok {
		if gain < 0 || gain > 4000 {
			return &CommandError{Message: "Громкость: 0–400%.", Action: "Введите 0–4000 (промилле)."}
		}
		c.Gain = float64(gain) / 1000
	}
	if op, ok := numArg(args, "opacityPermille"); ok {
		if op < 0 || op > 1000 {
			return &CommandError{Message: "Непрозрачность: 0–100%.", Action: "Введите 0–1000 (промилле)."}
		}
		c.Opacity = float64(op) / 1000
	}
	return nil
}

// isHex6 — ровно шесть шестнадцатеричных цифр (RRGGBB).
func isHex6(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// floatArg читает число (JSON float64 / int).
func floatArg(args map[string]any, key string) (float64, bool) {
	switch v := args[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	}
	return 0, false
}

// parseRat проверяет рациональное "a/b" (a может быть отрицательным).
func parseRat(s string) (float64, bool) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return 0, false
	}
	var a, b int64
	var err error
	if a, err = parseInt(parts[0]); err != nil {
		return 0, false
	}
	if b, err = parseInt(parts[1]); err != nil || b <= 0 {
		return 0, false
	}
	return float64(a) / float64(b), true
}

func parseInt(s string) (int64, error) {
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	if s == "" {
		return 0, fmt.Errorf("пусто")
	}
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("не число")
		}
		n = n*10 + int64(s[i]-'0')
		if n > 1<<40 {
			return 0, fmt.Errorf("слишком большое")
		}
	}
	if neg {
		n = -n
	}
	return n, nil
}

func cmdClipSetText(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	if c.Kind != ClipText && c.Kind != ClipSubtitle {
		return &CommandError{Message: "Текст есть только у титров и субтитров.",
			Action: "Выберите клип вида text/subtitle."}
	}
	c.Text = strArg(args, "text")
	// Слова с таймингами и личными правками живут, пока число слов то же
	// (исправили опечатку). Иначе тайминги уже не про этот текст — сбрасываем,
	// и время раскладывается по словам заново (CueWordsOf).
	if tokens := strings.Fields(c.Text); len(tokens) == len(c.Words) {
		for i := range c.Words {
			c.Words[i].Text = tokens[i]
		}
	} else {
		c.Words, c.WordsAuto = nil, false
	}
	return nil
}

func cmdClipSetFades(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	dur := bt(c.Range.Dur)
	if v, ok := numArg(args, "fadeInTicks"); ok {
		if v < 0 || v > dur/2 {
			return &CommandError{Message: "Фейд длиннее половины клипа.",
				Action: "Уменьшите длительность фейда."}
		}
		c.FadeInTicks = v
	}
	if v, ok := numArg(args, "fadeOutTicks"); ok {
		if v < 0 || v > dur/2 {
			return &CommandError{Message: "Фейд длиннее половины клипа.",
				Action: "Уменьшите длительность фейда."}
		}
		c.FadeOutTicks = v
	}
	return nil
}

// cmdClipSetEffects заменяет цепочку эффектов клипа целиком:
// effects: [{effect, params?}]. Порядок — порядок применения.
func cmdClipSetEffects(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	if c.Kind != ClipVideo && c.Kind != ClipImage {
		return &CommandError{Message: "Эффекты — только для видео и картинок.",
			Action: "Выберите видеоклип или картинку."}
	}
	raw, _ := args["effects"].([]any)
	out := make([]EffectInstance, 0, len(raw))
	for _, r := range raw {
		m, _ := r.(map[string]any)
		id, _ := m["effect"].(string)
		e, ok := fx.Lookup(id)
		if !ok {
			return &CommandError{Message: fmt.Sprintf("Неизвестный эффект: %q.", id),
				Action: "Эффекты: " + strings.Join(fx.List(), ", ") + "."}
		}
		inst := EffectInstance{Effect: id}
		if pm, _ := m["params"].(map[string]any); len(pm) > 0 {
			inst.Params = map[string]float64{}
			for _, d := range e.Params {
				v, ok := floatArg(pm, d.Name)
				if !ok {
					continue
				}
				if v < d.Min || v > d.Max {
					return &CommandError{Message: fmt.Sprintf("Эффект %s: %s вне %g…%g.", id, d.Name, d.Min, d.Max),
						Action: "Уменьшите или увеличьте значение."}
				}
				inst.Params[d.Name] = v
			}
		}
		out = append(out, inst)
	}
	if len(out) == 0 {
		out = nil
	}
	c.Effects = out
	return nil
}

func cmdClipSetTransition(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	typ := strArg(args, "type")
	if typ == "" || typ == "none" {
		c.Transition = nil
		return nil
	}
	switch typ {
	case "dissolve", "fade", "wipe", "slide", "push", "zoom", "blur":
	default:
		return &CommandError{Message: fmt.Sprintf("Неизвестный переход: %q.", typ),
			Action: "Тип: dissolve, fade, wipe, slide, push, zoom, blur."}
	}
	dur, _ := numArg(args, "durTicks")
	if dur <= 0 || dur > bt(c.Range.Dur)/2 {
		return &CommandError{Message: "Длина перехода — от кадра до половины клипа.",
			Action: "Укажите durTicks в допустимом диапазоне."}
	}
	c.Transition = &Transition{Type: typ, DurTicks: dur}
	return nil
}

func cmdClipSetTransform(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Клип не найден.", Action: "Обновите документ."}
	}
	t := &c.Transform
	if v := strArg(args, "fit"); v != "" {
		switch FitRule(v) {
		case FitCover, FitContain, FitFill, FitOriginal, FitAuto:
			t.Fit = FitRule(v)
		default:
			return &CommandError{Message: fmt.Sprintf("Неверное вписывание: %q.", v),
				Action: "fit: cover, contain, fill, original, auto."}
		}
	}
	if v, ok := numArg(args, "anchorX"); ok {
		if v < 0 || v > 2 {
			return &CommandError{Message: "Привязка: 0..2.", Action: "Укажите anchorX 0, 1 или 2."}
		}
		t.Anchor[0] = int(v)
	}
	if v, ok := numArg(args, "anchorY"); ok {
		if v < 0 || v > 2 {
			return &CommandError{Message: "Привязка: 0..2.", Action: "Укажите anchorY 0, 1 или 2."}
		}
		t.Anchor[1] = int(v)
	}
	if v := strArg(args, "offsetX"); v != "" {
		if _, ok := parseRat(v); !ok {
			return &CommandError{Message: fmt.Sprintf("Неверный сдвиг: %q.", v),
				Action: "Сдвиг — рациональным «a/b» в долях кадра."}
		}
		t.Offset[0] = v
	}
	if v := strArg(args, "offsetY"); v != "" {
		if _, ok := parseRat(v); !ok {
			return &CommandError{Message: fmt.Sprintf("Неверный сдвиг: %q.", v),
				Action: "Сдвиг — рациональным «a/b» в долях кадра."}
		}
		t.Offset[1] = v
	}
	if v := strArg(args, "scale"); v != "" {
		f, ok := parseRat(v)
		if !ok || f <= 0 || f > 100 {
			return &CommandError{Message: fmt.Sprintf("Неверный масштаб: %q.", v),
				Action: "Масштаб — «a/b» от 0 до 100."}
		}
		t.Scale = v
	}
	if v, ok := floatArg(args, "rotate"); ok {
		if v < -360 || v > 360 {
			return &CommandError{Message: "Поворот: −360..360°.", Action: "Уменьшите угол."}
		}
		t.Rotate = v
	}
	if v := strArg(args, "backdrop"); v != "" {
		switch Backdrop(v) {
		case BackdropNone, BackdropColor, BackdropGradient, BackdropBlurredSrc:
			t.Backdrop = Backdrop(v)
		default:
			return &CommandError{Message: fmt.Sprintf("Неверный фон: %q.", v),
				Action: "backdrop: none, color, gradient, blurredSource."}
		}
	}
	if v, has := args["bgColor"]; has {
		s, _ := v.(string)
		s = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "#"))
		// Значение уходит в текст ffmpeg-фильтра: только 6 hex-цифр или пусто.
		if s != "" && !isHex6(s) {
			return &CommandError{Message: fmt.Sprintf("Неверный цвет фона: %q.", s),
				Action: "Цвет — 6 hex-цифр RRGGBB."}
		}
		t.BgColor = s
	}
	if v, has := args["kenBurns"]; has {
		if v == nil {
			t.KenBurns = nil
		} else if m, ok := v.(map[string]any); ok {
			kb := &KenBurns{}
			for _, f := range []struct {
				key string
				dst *string
			}{{"fromScale", &kb.FromScale}, {"toScale", &kb.ToScale}, {"fromX", &kb.FromX},
				{"fromY", &kb.FromY}, {"toX", &kb.ToX}, {"toY", &kb.ToY}} {
				s, _ := m[f.key].(string)
				if s == "" {
					s = "1/1"
				}
				if _, ok := parseRat(s); !ok {
					return &CommandError{Message: fmt.Sprintf("Ken Burns: неверное %s.", f.key),
						Action: "Значения — рациональными «a/b»."}
				}
				*f.dst = s
			}
			t.KenBurns = kb
		} else {
			return &CommandError{Message: "Ken Burns: объект или null.",
				Action: "Передайте fromScale/toScale/fromX/fromY/toX/toY."}
		}
	}
	if v, has := args["crop"]; has {
		if v == nil {
			t.Crop = nil
		} else if arr, ok := v.([]any); ok && len(arr) == 4 {
			var crop [4]string
			for i, e := range arr {
				s, _ := e.(string)
				f, ok := parseRat(s)
				if !ok || f < 0 || f >= 1 {
					return &CommandError{Message: "Кроп: четыре доли «a/b» от 0 до 1.",
						Action: "Проверьте стороны кропа."}
				}
				crop[i] = s
			}
			t.Crop = &crop
		} else {
			return &CommandError{Message: "Кроп: четыре доли или null.",
				Action: "Передайте [лево, верх, право, низ]."}
		}
	}
	return nil
}

func cmdTrackSetVolume(_ *Service, doc *Document, args map[string]any) error {
	tr := findTrack(doc, strArg(args, "sequenceId"), strArg(args, "trackId"))
	if tr == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	v, ok := floatArg(args, "volume")
	if !ok || v < 0 || v > 4 {
		return &CommandError{Message: "Громкость дорожки: 0–400%.",
			Action: "Передайте volume числом 0–4."}
	}
	tr.Volume = &v
	return nil
}

func cmdTrackSetRole(_ *Service, doc *Document, args map[string]any) error {
	tr := findTrack(doc, strArg(args, "sequenceId"), strArg(args, "trackId"))
	if tr == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	role := strArg(args, "role")
	switch role {
	case "", RoleVoice, RoleMusic, RoleSfx:
		tr.Role = role
		return nil
	}
	return &CommandError{Message: fmt.Sprintf("Неверная роль: %q.", role),
		Action: "role: voice, music, sfx или пусто."}
}

func cmdTrackSetMuted(_ *Service, doc *Document, args map[string]any) error {
	ids := trackIDsArg(args)
	if len(ids) == 0 {
		return &CommandError{Message: "Нет дорожек.", Action: "Укажите trackIds."}
	}
	for _, id := range ids {
		tr := findTrack(doc, strArg(args, "sequenceId"), id)
		if tr == nil {
			return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
		}
		tr.Muted = boolArg(args, "muted")
	}
	return nil
}

func cmdTrackSetLocked(_ *Service, doc *Document, args map[string]any) error {
	ids := trackIDsArg(args)
	if len(ids) == 0 {
		return &CommandError{Message: "Нет дорожек.", Action: "Укажите trackIds."}
	}
	for _, id := range ids {
		tr := findTrack(doc, strArg(args, "sequenceId"), id)
		if tr == nil {
			return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
		}
		tr.Locked = boolArg(args, "locked")
	}
	return nil
}

func boolArg(args map[string]any, key string) bool {
	v, _ := args[key].(bool)
	return v
}

func cmdSeqSetAudio(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	if seq.Audio == nil {
		seq.Audio = &SeqAudio{}
	}
	a := seq.Audio
	if v, ok := floatArg(args, "masterGain"); ok {
		if v < 0 || v > 4 {
			return &CommandError{Message: "Мастер: 0–400%.", Action: "Передайте masterGain 0–4."}
		}
		a.MasterGain = &v
	}
	if v, ok := floatArg(args, "lufsTarget"); ok {
		if v < -70 || v > 0 {
			return &CommandError{Message: "LUFS-цель: −70..0.", Action: "Обычные: −14 (соцсети), −13 (TikTok)."}
		}
		a.LufsTarget = v
	}
	if _, has := args["lufsOff"]; has {
		a.LufsOff = boolArg(args, "lufsOff")
	}
	if v, ok := floatArg(args, "duckDepthDb"); ok {
		a.Ducking.DepthDb = v
	}
	if v, ok := floatArg(args, "duckAttackSec"); ok {
		a.Ducking.AttackSec = v
	}
	if v, ok := floatArg(args, "duckReleaseSec"); ok {
		a.Ducking.ReleaseSec = v
	}
	return nil
}

func cmdSeqSetSubStyle(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	// replace: true — стиль задаётся целиком (пресет, редактор стиля):
	// всё, чего нет в аргументах, возвращается к умолчанию.
	if seq.Subtitle == nil || boolArg(args, "replace") {
		seq.Subtitle = &SubStyle{}
	}
	st := seq.Subtitle
	if v := strArg(args, "fontName"); v != "" {
		st.FontName = v
	}
	if v, has := args["fontPath"]; has {
		s, _ := v.(string)
		st.FontPath = s
	}
	if v, ok := numArg(args, "sizePx"); ok {
		st.SizePx = int(v)
	}
	// Присутствие ключа, а не непустое значение: пустая строка — «вернуть
	// по умолчанию». Иначе раз выбранный цвет нельзя было сбросить.
	if v, has := args["color"]; has {
		s, _ := v.(string)
		st.Color = s
	}
	// Ключ есть: число — ширина (0 — без контура), null — вернуть умолчание.
	if raw, has := args["outline"]; has {
		st.Outline = nil
		if v, ok := numArg(args, "outline"); ok && raw != nil {
			n := min(max(int(v), 0), 60)
			st.Outline = &n
		}
	}
	if v, has := args["outlineColor"]; has {
		s, _ := v.(string)
		st.OutlineColor = s
	}
	if v, ok := numArg(args, "marginV"); ok {
		st.MarginV = int(v)
	}
	if v, ok := numArg(args, "maxCPS"); ok && v > 0 {
		st.MaxCPS = int(v)
	}
	return setSubLook(st, args)
}

// setSubLook разбирает оформление: регистр, позицию, плашку, звучащее слово.
// Ключ есть — значение ставится (null — сброс), ключа нет — поле не трогаем.
func setSubLook(st *SubStyle, args map[string]any) error {
	bad := func(what, how string) error {
		return &CommandError{Message: "Стиль субтитров: " + what + ".", Action: how}
	}
	hex := func(m map[string]any, key string) (string, error) {
		s, _ := m[key].(string)
		s = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "#"))
		if s != "" && !isHex6(s) {
			return "", bad(fmt.Sprintf("неверный цвет %q", s), "Цвет — 6 hex-цифр RRGGBB.")
		}
		return s, nil
	}
	unit := func(m map[string]any, key string, lo, hi float64) (float64, error) {
		v, ok := floatArg(m, key)
		if !ok {
			return 0, nil
		}
		if v < lo || v > hi {
			return 0, bad(fmt.Sprintf("%s вне %g…%g", key, lo, hi), "Поправьте значение.")
		}
		return v, nil
	}
	if _, has := args["uppercase"]; has {
		st.Uppercase = boolArg(args, "uppercase")
	}
	if _, has := args["bold"]; has {
		st.Bold = boolArg(args, "bold")
	}
	for key, dst := range map[string]**float64{"posX": &st.PosX, "posY": &st.PosY} {
		v, has := args[key]
		if !has {
			continue
		}
		if v == nil {
			*dst = nil
			continue
		}
		f, err := unit(args, key, 0, 1)
		if err != nil {
			return err
		}
		*dst = &f
	}
	if v, ok := numArg(args, "wordsPerScreen"); ok {
		if v < 0 || v > 12 {
			return bad("слов на экране — от 0 до 12", "0 — вся реплика целиком.")
		}
		st.WordsPerScreen = int(v)
	}
	if v, has := args["preset"]; has {
		s, _ := v.(string)
		st.Preset = s
	}
	if v, has := args["box"]; has {
		m, _ := v.(map[string]any)
		if m == nil {
			st.Box = nil
		} else {
			box := &SubBox{}
			var err error
			if box.Color, err = hex(m, "color"); err != nil {
				return err
			}
			if box.Opacity, err = unit(m, "opacity", 0, 1); err != nil {
				return err
			}
			for key, dst := range map[string]*int{"radius": &box.Radius, "padX": &box.PadX, "padY": &box.PadY} {
				f, err := unit(m, key, 0, 300)
				if err != nil {
					return err
				}
				*dst = int(f)
			}
			st.Box = box
		}
	}
	if v, has := args["active"]; has {
		m, _ := v.(map[string]any)
		if m == nil {
			st.Active = nil
		} else {
			a := &SubActive{}
			a.Mode, _ = m["mode"].(string)
			a.Effect, _ = m["effect"].(string)
			switch a.Mode {
			case "", "color", "box":
			default:
				return bad(fmt.Sprintf("неизвестное выделение %q", a.Mode), "Выделение: color, box или пусто.")
			}
			switch a.Effect {
			case "", "zoom", "pop", "lift":
			default:
				return bad(fmt.Sprintf("неизвестный эффект %q", a.Effect), "Эффект: zoom, pop, lift или пусто.")
			}
			var err error
			if a.Color, err = hex(m, "color"); err != nil {
				return err
			}
			if a.BoxColor, err = hex(m, "boxColor"); err != nil {
				return err
			}
			if a.BoxOpacity, err = unit(m, "boxOpacity", 0, 1); err != nil {
				return err
			}
			r, err := unit(m, "boxRadius", 0, 300)
			if err != nil {
				return err
			}
			a.BoxRadius = int(r)
			if a.Scale, err = unit(m, "scale", 1, 2); err != nil {
				return err
			}
			st.Active = a
		}
	}
	return nil
}

// cmdSubtitleSetWord правит одно слово реплики: размер, сдвиг, цвет.
// reset: true — вернуть слово к стилю реплики.
func cmdSubtitleSetWord(_ *Service, doc *Document, args map[string]any) error {
	c := findClip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"))
	if c == nil {
		return &CommandError{Message: "Реплика не найдена.", Action: "Обновите документ."}
	}
	if c.Kind != ClipSubtitle && c.Kind != ClipText {
		return &CommandError{Message: "Слова есть только у титров и субтитров.",
			Action: "Выберите реплику."}
	}
	words := CueWordsOf(c)
	// Тайминги расчётные, если своих у реплики нет (или уже помечены так).
	auto := c.WordsAuto || len(c.Words) != len(words)
	idx, ok := numArg(args, "index")
	if !ok || idx < 0 || int(idx) >= len(words) {
		return &CommandError{Message: "Такого слова в реплике нет.", Action: "Выберите слово заново."}
	}
	w := &words[idx]
	if boolArg(args, "reset") {
		w.Scale, w.Dx, w.Dy, w.Color = 0, 0, 0, ""
	}
	if v, ok := floatArg(args, "scale"); ok {
		if v < 0.3 || v > 4 {
			return &CommandError{Message: "Размер слова: 30–400%.", Action: "Поправьте значение."}
		}
		w.Scale = v
		if v == 1 {
			w.Scale = 0
		}
	}
	for key, dst := range map[string]*float64{"dx": &w.Dx, "dy": &w.Dy} {
		if v, ok := floatArg(args, key); ok {
			if v < -1 || v > 1 {
				return &CommandError{Message: "Сдвиг слова — в пределах кадра.", Action: "Уменьшите сдвиг."}
			}
			*dst = v
		}
	}
	if v, has := args["color"]; has {
		s, _ := v.(string)
		s = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "#"))
		if s != "" && !isHex6(s) {
			return &CommandError{Message: fmt.Sprintf("Неверный цвет слова: %q.", s),
				Action: "Цвет — 6 hex-цифр RRGGBB."}
		}
		w.Color = s
	}
	if auto && !anyWordEdits(words) {
		// Правок не осталось, а тайминги расчётные — хранить нечего.
		c.Words, c.WordsAuto = nil, false
		return nil
	}
	c.Words, c.WordsAuto = words, auto
	return nil
}

// cmdTrackDucking пишет дакинг в огибающие клипов музыкальной дорожки (§9).
// Голос — клипы дорожек role=voice (незаглушённых). Огибающие перезаписываются.
func cmdTrackDucking(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	music := findTrack(doc, seq.ID, strArg(args, "musicTrackId"))
	if music == nil {
		return &CommandError{Message: "Дорожка не найдена.", Action: "Обновите документ."}
	}
	if music.Kind != TrackAudio {
		return &CommandError{Message: "Дакинг пишется только на аудиодорожку.",
			Action: "Выберите дорожку вида audio."}
	}
	var voice []duckSpan
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != TrackAudio || tr.Role != RoleVoice || tr.Muted {
			continue
		}
		for _, c := range tr.Clips {
			s := bt(c.Range.Start)
			voice = append(voice, duckSpan{s, s + bt(c.Range.Dur)})
		}
	}
	if len(voice) == 0 {
		return &CommandError{Message: "Нет голоса для дакинга.",
			Action: "Отметьте голосовую дорожку ролью voice."}
	}
	au := seq.AudioOrDefault()
	depth := pow10(au.Ducking.DepthDb / 20)
	attack := int64(au.Ducking.AttackSec*60000 + 0.5)
	release := int64(au.Ducking.ReleaseSec*60000 + 0.5)
	for ci := range music.Clips {
		c := &music.Clips[ci]
		c.Envelope = duckEnvelope(voice, bt(c.Range.Start), bt(c.Range.Dur), depth, attack, release)
	}
	return nil
}

// duckSpan — отрезок голоса (тики секвенции).
type duckSpan struct{ s, e int64 }

// duckEnvelope строит огибающую музыки под голос: между точками рендер
// интерполирует линейно, поэтому у каждого провала четыре точки — начало
// атаки (1), начало речи (глубина), конец речи (глубина), конец отпускания (1).
// Отрезки речи с паузой короче атаки+отпускания сливаются: музыка не успела бы
// вернуться, а точки «1» посреди речи заставляли её расти под голосом.
func duckEnvelope(voice []duckSpan, clipStart, dur int64, depth float64, attack, release int64) []EnvelopePoint {
	var loc []duckSpan
	for _, v := range voice {
		rs, re := max(v.s-clipStart, 0), min(v.e-clipStart, dur)
		if re > rs {
			loc = append(loc, duckSpan{rs, re})
		}
	}
	sort.Slice(loc, func(i, j int) bool { return loc[i].s < loc[j].s })
	var merged []duckSpan
	for _, sp := range loc {
		if n := len(merged); n > 0 && sp.s-merged[n-1].e <= attack+release {
			merged[n-1].e = max(merged[n-1].e, sp.e)
			continue
		}
		merged = append(merged, sp)
	}
	var env []EnvelopePoint
	add := func(t int64, v float64) {
		if n := len(env); n > 0 && bt(env[n-1].At) == t {
			env[n-1].Value = min(env[n-1].Value, v) // в одной точке побеждает провал
			return
		}
		env = append(env, EnvelopePoint{At: mk(t, base), Value: v})
	}
	add(0, 1)
	for _, sp := range merged {
		add(max(sp.s-attack, 0), 1)
		add(sp.s, depth)
		add(sp.e, depth)
		add(min(sp.e+release, dur), 1)
	}
	add(dur, 1)
	// Лишние — только внутренние точки ровного участка: края плато нужны,
	// иначе ровный участок превращается в рампу.
	out := env[:0]
	for i, p := range env {
		if i > 0 && i < len(env)-1 && env[i-1].Value == p.Value && env[i+1].Value == p.Value {
			continue
		}
		out = append(out, p)
	}
	return out
}

func pow10(x float64) float64 { return math.Pow(10, x) }

// sortEnvelope сортирует огибающую по времени.
func sortEnvelope(env []EnvelopePoint) {
	sort.Slice(env, func(i, j int) bool { return env[i].At.Cmp(env[j].At) < 0 })
}

func cmdSubtitleImport(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	trackID := strArg(args, "trackId")
	if trackID == "" {
		for i := range seq.Tracks {
			if seq.Tracks[i].Kind == TrackSubtitle {
				trackID = seq.Tracks[i].ID
				break
			}
		}
		if trackID == "" {
			nt := Track{ID: genID(), Kind: TrackSubtitle, Name: "Субтитры", Clips: []Clip{}}
			seq.Tracks = append(seq.Tracks, nt)
			trackID = nt.ID
		}
	}
	raw, _ := args["segments"].([]any)
	if len(raw) == 0 {
		return &CommandError{Message: "Нет реплик для импорта.", Action: "Передайте segments."}
	}
	mode := strArg(args, "mode")
	if mode == "" {
		mode = "insert"
	}
	if mode == "replace" {
		// Реплики привязаны к звуку: встают ровно по своим таймингам,
		// раздвигать соседей нельзя. Прежние реплики в окнах — долой.
		if err := clearCueWindows(seq, trackID, args, raw); err != nil {
			return err
		}
		mode = "overwrite"
	}
	for i, r := range raw {
		m, _ := r.(map[string]any)
		if m == nil {
			return &CommandError{Message: fmt.Sprintf("Реплика %d испорчена.", i+1),
				Action: "Проверьте файл субтитров."}
		}
		start, _ := numArg(m, "startTicks")
		dur, _ := numArg(m, "durTicks")
		text, _ := m["text"].(string)
		if dur < MinClipBaseTicks {
			return &CommandError{Message: fmt.Sprintf("Реплика %d короче кадра.", i+1),
				Action: "Проверьте тайминги в файле."}
		}
		c := Clip{
			ID: genID(), Kind: ClipSubtitle, Name: excerpt(text), Text: text,
			Range:    timeline.Range{Start: timeline.At(start, base), Dur: timeline.At(dur, base)},
			SourceIn: timeline.At(0, base), Speed: "1/1",
			Opacity: 1, Gain: 1,
		}
		if v, _ := m["approx"].(bool); v {
			c.Approx = true
		}
		// Пословные тайминги (от распознавания) — для подсветки звучащего слова.
		if ws, _ := m["words"].([]any); len(ws) == len(strings.Fields(text)) {
			for _, raw := range ws {
				wm, _ := raw.(map[string]any)
				wt, _ := wm["text"].(string)
				ws0, _ := numArg(wm, "start")
				wd, _ := numArg(wm, "dur")
				c.Words = append(c.Words, CueWord{Text: wt, Start: ws0, Dur: wd})
			}
		}
		if v, ok := floatArg(m, "conf"); ok {
			c.Conf = v
		}
		if err := OpInsert(doc, seq.ID, trackID, c, mode); err != nil {
			if ce, ok := err.(*CommandError); ok {
				return &CommandError{Message: fmt.Sprintf("Реплика %d: %s", i+1, ce.Message),
					Action: ce.Action}
			}
			return err
		}
	}
	return nil
}

// clearCueWindows убирает с дорожки реплики, пересекающие окна ranges
// [{startTicks, durTicks}] и отрезки самих новых реплик (режим replace).
func clearCueWindows(seq *Sequence, trackID string, args map[string]any, segs []any) error {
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
		return lockedErr()
	}
	ranges, _ := args["ranges"].([]any)
	var spans [][2]int64
	for _, r := range append(append([]any{}, ranges...), segs...) {
		m, _ := r.(map[string]any)
		s, _ := numArg(m, "startTicks")
		d, _ := numArg(m, "durTicks")
		if d > 0 {
			spans = append(spans, [2]int64{s, s + d})
		}
	}
	kept := make([]Clip, 0, len(track.Clips))
	for _, c := range track.Clips {
		cs := bt(c.Range.Start)
		ce := cs + bt(c.Range.Dur)
		hit := false
		for _, sp := range spans {
			if overlap(cs, ce, sp[0], sp[1]) {
				hit = true
				break
			}
		}
		if !hit {
			kept = append(kept, c)
		}
	}
	track.Clips = kept
	return nil
}

// cmdSubtitleSplitCPS режет длинные реплики по лимиту символов в секунду.
// Одна undo-единица на всю дорожку. Производные реплики — approx.
func cmdSubtitleSplitCPS(_ *Service, doc *Document, args map[string]any) error {
	seq := findSequence(doc, strArg(args, "sequenceId"))
	if seq == nil {
		return &CommandError{Message: "Секвенция не найдена.", Action: "Обновите документ."}
	}
	maxCPS := 20
	if v, ok := numArg(args, "maxCPS"); ok && v > 0 {
		maxCPS = int(v)
	} else if seq.Subtitle != nil && seq.Subtitle.MaxCPS > 0 {
		maxCPS = seq.Subtitle.MaxCPS
	}
	changed := 0
	for ti := range seq.Tracks {
		tr := &seq.Tracks[ti]
		if tr.Kind != TrackSubtitle {
			continue
		}
		var rebuilt []Clip
		for _, c := range tr.Clips {
			if c.Kind != ClipSubtitle && c.Kind != ClipText {
				rebuilt = append(rebuilt, c)
				continue
			}
			parts := subtitles.SplitByCPS(subtitles.Segment{
				StartTicks: bt(c.Range.Start),
				DurTicks:   bt(c.Range.Dur),
				Text:       c.Text,
			}, maxCPS)
			if len(parts) < 2 {
				rebuilt = append(rebuilt, c)
				continue
			}
			changed++
			words := cpsPartWords(&c, parts)
			for i, p := range parts {
				nc := c
				nc.ID = genID()
				nc.Range = timeline.Range{
					Start: timeline.At(p.StartTicks, base),
					Dur:   timeline.At(p.DurTicks, base),
				}
				nc.Text = p.Text
				nc.Name = excerpt(p.Text)
				nc.Approx = true
				// Каждой части — её слова (раньше все части получали слова всей
				// реплики). Время части поделено по буквам, поэтому тайминги
				// слов расчётные; остаются только личные правки.
				nc.Words, nc.WordsAuto = nil, false
				if words != nil && anyWordEdits(words[i]) {
					nc.Words, nc.WordsAuto = words[i], true
				}
				rebuilt = append(rebuilt, nc)
			}
		}
		tr.Clips = rebuilt
	}
	if changed == 0 {
		return &CommandError{Message: "Все реплики уже влезают в лимит.",
			Action: "Уменьшите maxCPS или оставьте как есть."}
	}
	return nil
}

// cpsPartWords раздаёт слова реплики частям после деления по CPS (nil —
// своих слов у реплики нет или части легли не по границам слов).
func cpsPartWords(c *Clip, parts []subtitles.Segment) [][]CueWord {
	if len(c.Words) == 0 || len(c.Words) != len(strings.Fields(c.Text)) {
		return nil
	}
	out := make([][]CueWord, len(parts))
	at := 0
	for i, p := range parts {
		n := len(strings.Fields(p.Text))
		if at+n > len(c.Words) {
			return nil
		}
		out[i] = append([]CueWord(nil), c.Words[at:at+n]...)
		at += n
	}
	if at != len(c.Words) {
		return nil
	}
	return out
}

// excerpt — первые слова для имени клипа-реплики.
func excerpt(text string) string {
	words := strings.Fields(text)
	if len(words) > 4 {
		words = words[:4]
	}
	s := strings.Join(words, " ")
	// По рунам, не по байтам: кириллица и армянский — по 2 байта на букву,
	// срез по байтам резал букву пополам («�» в именах реплик).
	if r := []rune(s); len(r) > 40 {
		s = string(r[:37]) + "…"
	}
	if s == "" {
		s = "реплика"
	}
	return s
}

func cmdClipSplit(_ *Service, doc *Document, args map[string]any) error {
	at, ok := numArg(args, "atTicks")
	if !ok {
		return &CommandError{Message: "Не указана точка разреза.", Action: "Передайте atTicks."}
	}
	return OpSplit(doc, strArg(args, "sequenceId"), strArg(args, "clipId"), timeline.At(at, base))
}

func cmdClipSplitAll(_ *Service, doc *Document, args map[string]any) error {
	at, ok := numArg(args, "atTicks")
	if !ok {
		return &CommandError{Message: "Не указана точка разреза.", Action: "Передайте atTicks."}
	}
	_, err := OpSplitAll(doc, strArg(args, "sequenceId"), timeline.At(at, base))
	return err
}

func cmdClipTrim(svc *Service, doc *Document, args map[string]any) error {
	delta, ok := numArg(args, "deltaTicks")
	if !ok {
		return &CommandError{Message: "Не указан сдвиг.", Action: "Передайте deltaTicks."}
	}
	return OpTrim(doc, strArg(args, "sequenceId"), strArg(args, "clipId"),
		strArg(args, "edge"), delta, svc.Resolver)
}

func cmdClipRoll(svc *Service, doc *Document, args map[string]any) error {
	delta, ok := numArg(args, "deltaTicks")
	if !ok {
		return &CommandError{Message: "Не указан сдвиг.", Action: "Передайте deltaTicks."}
	}
	return OpRoll(doc, strArg(args, "sequenceId"), strArg(args, "clipId"), delta, svc.Resolver)
}

func cmdClipSlip(svc *Service, doc *Document, args map[string]any) error {
	delta, ok := numArg(args, "deltaTicks")
	if !ok {
		return &CommandError{Message: "Не указан сдвиг.", Action: "Передайте deltaTicks."}
	}
	return OpSlip(doc, strArg(args, "sequenceId"), strArg(args, "clipId"), delta, svc.Resolver)
}

func cmdClipSlide(svc *Service, doc *Document, args map[string]any) error {
	delta, ok := numArg(args, "deltaTicks")
	if !ok {
		return &CommandError{Message: "Не указан сдвиг.", Action: "Передайте deltaTicks."}
	}
	return OpSlide(doc, strArg(args, "sequenceId"), strArg(args, "clipId"), delta, svc.Resolver)
}

func cmdClipMove(_ *Service, doc *Document, args map[string]any) error {
	to, ok := numArg(args, "toTicks")
	if !ok {
		return &CommandError{Message: "Не указана позиция.", Action: "Передайте toTicks."}
	}
	return OpMove(doc, strArg(args, "sequenceId"), strArg(args, "clipId"),
		timeline.At(to, base), strArg(args, "toTrackId"), strArg(args, "mode"))
}

func findSequence(doc *Document, id string) *Sequence {
	for i := range doc.Sequences {
		if doc.Sequences[i].ID == id {
			return &doc.Sequences[i]
		}
	}
	return nil
}

func findTrack(doc *Document, seqID, trackID string) *Track {
	seq := findSequence(doc, seqID)
	if seq == nil {
		return nil
	}
	for i := range seq.Tracks {
		if seq.Tracks[i].ID == trackID {
			return &seq.Tracks[i]
		}
	}
	return nil
}

func findClip(doc *Document, seqID, clipID string) *Clip {
	seq := findSequence(doc, seqID)
	if seq == nil {
		return nil
	}
	for ti := range seq.Tracks {
		for ci := range seq.Tracks[ti].Clips {
			if seq.Tracks[ti].Clips[ci].ID == clipID {
				return &seq.Tracks[ti].Clips[ci]
			}
		}
	}
	return nil
}
