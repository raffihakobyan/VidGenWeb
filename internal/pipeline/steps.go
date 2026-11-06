package pipeline

import (
	"fmt"
	"strings"

	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
)

// trailCost суммирует цену удачных попыток.
func trailCost(trail []providers.Attempt) float64 {
	var total float64
	for _, a := range trail {
		if a.OK {
			total += a.Cost
		}
	}
	return total
}

// llmText вызывает текстовую цепочку (модель: шаг → прогон → запись).
func llmText(ctx *Ctx, system, prompt string) (string, float64, []providers.Attempt, error) {
	ch := ctx.Registry.ChainFor(store.ProvText)
	ch.OnEvent = func(msg string) { ctx.Logf("%s", msg) }
	cctx := providers.WithProgress(ctx.Context, func(f float64, msg string) { ctx.Progress(f, msg) })
	model := PString(ctx.Step, "model", PString(ctx.Params, "textModel", ""))
	res, err := ch.GenerateText(cctx, providers.TextRequest{
		Model: model, System: system, Prompt: prompt, Temperature: 0.7,
	})
	trail := ch.Trail()
	if err != nil {
		return "", 0, trail, err
	}
	return res.Text, trailCost(trail), trail, nil
}

// langName — имя языка для промптов.
func langName(lang string) string {
	switch lang {
	case "hy":
		return "Armenian"
	case "en":
		return "English"
	default:
		return "Russian"
	}
}

// charsPerSec — темп начитки для оценки тайминга.
func charsPerSec(lang string) float64 {
	switch lang {
	case "hy":
		return 12
	case "en":
		return 15
	default:
		return 14
	}
}

// --- шаг 1: сценарий ---

type stepScript struct{}

func (s *stepScript) ID() string      { return SScript }
func (s *stepScript) Needs() []string { return nil }

func (s *stepScript) CacheKey(ctx *Ctx) string {
	return KeyOf(SScript, map[string]any{
		"topic": PString(ctx.Params, "topic", ""),
		"lang":  PString(ctx.Params, "lang", "hy"),
		"dur":   PInt(ctx.Params, "durationSec", 60),
		"style": PString(ctx.Params, "style", ""),
		"model": PString(ctx.Step, "model", PString(ctx.Params, "textModel", "")),
	})
}

func (s *stepScript) Run(ctx *Ctx) (*Output, error) {
	topic := strings.TrimSpace(PString(ctx.Params, "topic", ""))
	if topic == "" {
		return nil, fmt.Errorf("нужна тема (params.topic)")
	}
	lang := PString(ctx.Params, "lang", "hy")
	dur := PInt(ctx.Params, "durationSec", 60)
	style := PString(ctx.Params, "style", "")
	chars := int(float64(dur) * charsPerSec(lang))
	system := fmt.Sprintf("You write voiceover scripts for short vertical videos (Shorts/TikTok/Reels). "+
		"Language: %s. Length: about %d characters of narration. %s",
		langName(lang), chars, styleHint(style))
	prompt := fmt.Sprintf("Topic: %s\n\nWrite:\nLine 1: TITLE of the video.\nThen a blank line.\nThen the narration text (plain paragraphs, no stage directions, speakable aloud).", topic)
	ctx.Progress(0.1, "сценарий…")
	text, cost, trail, err := llmText(ctx, system, prompt)
	if err != nil {
		return nil, err
	}
	title, script := splitTitle(text)
	if strings.TrimSpace(script) == "" {
		return nil, fmt.Errorf("модель вернула пустой сценарий — перегенерируйте")
	}
	return &Output{Data: map[string]any{"title": title, "script": script}, Cost: cost, Trail: trail}, nil
}

func styleHint(style string) string {
	if style == "" {
		return "Tone: engaging, dynamic."
	}
	return "Style: " + style
}

// splitTitle режет ответ на заголовок и текст.
func splitTitle(text string) (string, string) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return "", ""
	}
	title := strings.TrimSpace(lines[0])
	for _, p := range []string{"TITLE:", "Title:", "НАЗВАНИЕ:", "Название:", "Վերնագիր:"} {
		title = strings.TrimSpace(strings.TrimPrefix(title, p))
	}
	title = strings.Trim(title, "#* ")
	rest := strings.TrimSpace(strings.Join(lines[1:], "\n"))
	if rest == "" {
		// Весь ответ — одна строка: заголовок из первых слов.
		words := strings.Fields(title)
		if len(words) > 6 {
			title = strings.Join(words[:6], " ")
		}
		return title, text
	}
	return title, rest
}

// --- шаг 2: фактчек ---

type stepFact struct{}

func (s *stepFact) ID() string      { return SFact }
func (s *stepFact) Needs() []string { return []string{SScript} }

func (s *stepFact) CacheKey(ctx *Ctx) string {
	return KeyOf(SFact, map[string]any{
		"script": ctx.Prior[SScript]["script"],
		"model":  PString(ctx.Step, "model", PString(ctx.Params, "textModel", "")),
	})
}

func (s *stepFact) Run(ctx *Ctx) (*Output, error) {
	script, _ := ctx.Prior[SScript]["script"].(string)
	if strings.TrimSpace(script) == "" {
		return nil, fmt.Errorf("нет сценария для проверки")
	}
	lang := PString(ctx.Params, "lang", "hy")
	system := "You are a meticulous fact-checker for short video scripts. " +
		"Find factual claims (dates, numbers, names, events). For each claim output ONE line:\n" +
		"`OK | claim` — claim looks right.\n" +
		"`FIX | original | corrected | reason` — claim is wrong, give the fix.\n" +
		"`DISPUTE | claim | version A | version B` — genuinely disputed, keep both.\n" +
		"Write notes in " + langName(lang) + ". No other text."
	ctx.Progress(0.1, "проверка фактов…")
	text, cost, trail, err := llmText(ctx, system, "Script:\n"+script)
	if err != nil {
		return nil, err
	}
	claims, checked, warnings := parseFactcheck(script, text)
	out := &Output{
		Data: map[string]any{
			"checked_script": checked,
			"claims":         claims,
		},
		Cost: cost, Trail: trail, Warnings: warnings,
	}
	out.Data["verified"] = false // без веб-поиска (SearxNG — этап W5)
	return out, nil
}

func parseFactcheck(script, answer string) ([]map[string]string, string, []string) {
	var claims []map[string]string
	var warnings []string
	checked := script
	for _, line := range strings.Split(answer, "\n") {
		parts := strings.Split(line, "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) < 2 {
			continue
		}
		switch strings.ToUpper(parts[0]) {
		case "OK":
			claims = append(claims, map[string]string{"verdict": "ok", "text": parts[1]})
		case "FIX":
			if len(parts) < 4 {
				continue
			}
			claims = append(claims, map[string]string{"verdict": "fixed",
				"text": parts[1], "fixed": parts[2], "note": parts[3]})
			if strings.Contains(checked, parts[1]) {
				checked = strings.Replace(checked, parts[1], parts[2], 1)
			} else {
				warnings = append(warnings, "не нашлось место правки: "+parts[1])
			}
		case "DISPUTE":
			if len(parts) < 4 {
				continue
			}
			claims = append(claims, map[string]string{"verdict": "disputed",
				"text": parts[1], "versionA": parts[2], "versionB": parts[3]})
			warnings = append(warnings, "спорное утверждение: "+parts[1])
		}
	}
	return claims, checked, warnings
}

// --- шаг 3: сцены ---

type stepScenes struct{}

func (s *stepScenes) ID() string      { return SScenes }
func (s *stepScenes) Needs() []string { return nil } // checked_script ?? script

func (s *stepScenes) CacheKey(ctx *Ctx) string {
	return KeyOf(SScenes, map[string]any{
		"script": scriptForScenes(ctx),
		"model":  PString(ctx.Step, "model", PString(ctx.Params, "textModel", "")),
	})
}

func scriptForScenes(ctx *Ctx) string {
	if f, ok := ctx.Prior[SFact]; ok {
		if s, ok := f["checked_script"].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	s, _ := ctx.Prior[SScript]["script"].(string)
	return s
}

func (s *stepScenes) Run(ctx *Ctx) (*Output, error) {
	script := scriptForScenes(ctx)
	if strings.TrimSpace(script) == "" {
		return nil, fmt.Errorf("нет сценария для разбивки")
	}
	lang := PString(ctx.Params, "lang", "hy")
	system := "You split a voiceover script into video scenes. " +
		"Output scenes separated by a line `---`. Each scene:\n" +
		"first line `SCENE: <one-line visual description in English>`,\n" +
		"then the scene narration in " + langName(lang) + " (preserve ALL script text across scenes, do not invent new facts)."
	ctx.Progress(0.1, "разбивка на сцены…")
	text, cost, trail, err := llmText(ctx, system, "Script:\n"+script)
	if err != nil {
		return nil, err
	}
	rate := charsPerSec(lang)
	var scenes []map[string]any
	for i, block := range strings.Split(text, "---") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		lines := strings.SplitN(block, "\n", 2)
		visual := strings.TrimSpace(lines[0])
		visual = strings.TrimSpace(strings.TrimPrefix(visual, "SCENE:"))
		narration := ""
		if len(lines) > 1 {
			narration = strings.TrimSpace(lines[1])
		}
		if narration == "" {
			narration, visual = visual, ""
		}
		scenes = append(scenes, map[string]any{
			"id":        fmt.Sprintf("sc%d", i+1),
			"visual":    visual,
			"narration": narration,
			"durHint":   float64(len([]rune(narration))) / rate,
		})
	}
	if len(scenes) == 0 {
		return nil, fmt.Errorf("модель не разбила на сцены — перегенерируйте")
	}
	return &Output{Data: map[string]any{"scenes": scenes}, Cost: cost, Trail: trail}, nil
}

// --- шаг 5: промпты ---

type stepPrompts struct{}

func (s *stepPrompts) ID() string      { return SPrompts }
func (s *stepPrompts) Needs() []string { return []string{SScenes} }

func (s *stepPrompts) CacheKey(ctx *Ctx) string {
	return KeyOf(SPrompts, map[string]any{
		"scenes": ctx.Prior[SScenes]["scenes"],
		"style":  PString(ctx.Params, "stylePrompt", ""),
		"model":  PString(ctx.Step, "model", PString(ctx.Params, "textModel", "")),
	})
}

func (s *stepPrompts) Run(ctx *Ctx) (*Output, error) {
	raw, ok := ctx.Prior[SScenes]["scenes"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("нет сцен для промптов")
	}
	aspect := PString(ctx.Params, "aspect", "9:16")
	var b strings.Builder
	for i, r := range raw {
		m, _ := r.(map[string]any)
		fmt.Fprintf(&b, "Scene %d (id %s): visual=%s | narration=%s\n",
			i+1, strVal(m, "id"), strVal(m, "visual"), strVal(m, "narration"))
	}
	system := "You write image-generation prompts for video scenes. " +
		"Output blocks separated by `---`. Each block: first line `ID: <scene id>`, " +
		"then ONE English prompt (cinematic, detailed, no text in image)."
	ctx.Progress(0.1, "промпты…")
	text, cost, trail, err := llmText(ctx, system, b.String())
	if err != nil {
		return nil, err
	}
	style := PString(ctx.Params, "stylePrompt", "")
	negative := PString(ctx.Params, "negativePrompt", "")
	orient := "vertical 9:16 composition"
	if aspect == "16:9" {
		orient = "horizontal 16:9 composition"
	}
	byID := map[string]string{}
	for _, block := range strings.Split(text, "---") {
		lines := strings.SplitN(strings.TrimSpace(block), "\n", 2)
		if len(lines) < 2 {
			continue
		}
		id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[0]), "ID:"))
		byID[id] = strings.TrimSpace(lines[1])
	}
	var scenes []map[string]any
	for _, r := range raw {
		m, _ := r.(map[string]any)
		id := strVal(m, "id")
		prompt, ok := byID[id]
		if !ok || prompt == "" {
			// Запасной вариант: промпт из описания/реплики.
			prompt = strVal(m, "visual")
			if prompt == "" {
				prompt = strVal(m, "narration")
			}
		}
		full := prompt + ", " + orient
		if style != "" {
			full += ", " + style
		}
		scenes = append(scenes, map[string]any{"id": id, "prompt": full, "negative": negative})
	}
	return &Output{Data: map[string]any{"scenes": scenes}, Cost: cost, Trail: trail}, nil
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
