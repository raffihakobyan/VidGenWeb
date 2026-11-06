package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vidgen-web/internal/media"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/speech"
	"vidgen-web/internal/store"
)

// --- шаг 4: озвучка ---

type stepVoice struct{}

func (s *stepVoice) ID() string      { return SVoice }
func (s *stepVoice) Needs() []string { return []string{SScenes} }

func (s *stepVoice) CacheKey(ctx *Ctx) string {
	return KeyOf(SVoice, map[string]any{
		"scenes": ctx.Prior[SScenes]["scenes"],
		"voice":  voiceOf(ctx), "model": voiceModelOf(ctx),
		"lang": PString(ctx.Params, "lang", "hy"),
		"dict": dictHashOf(ctx),
	})
}

func voiceOf(ctx *Ctx) string {
	return PString(ctx.Step, "voice", PString(ctx.Params, "voice", ""))
}

func voiceModelOf(ctx *Ctx) string {
	return PString(ctx.Step, "model", PString(ctx.Params, "voiceModel", ""))
}

// dictEntries собирает словарь: глобальный + params.dict.
func dictEntries(ctx *Ctx) []speech.Entry {
	var out []speech.Entry
	if globals, err := ctx.Store.ListDict(); err == nil {
		for _, e := range globals {
			out = append(out, speech.Entry{Match: e.Match, Replace: e.Replace, Lang: e.Lang})
		}
	}
	if raw, ok := ctx.Params["dict"].([]any); ok {
		for _, r := range raw {
			if m, ok := r.(map[string]any); ok {
				out = append(out, speech.Entry{
					Match: strVal(m, "match"), Replace: strVal(m, "replace"), Lang: strVal(m, "lang"),
				})
			}
		}
	}
	return out
}

func dictHashOf(ctx *Ctx) string { return speech.DictHash(dictEntries(ctx)) }

func (s *stepVoice) Run(ctx *Ctx) (*Output, error) {
	raw, ok := ctx.Prior[SScenes]["scenes"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("нет сцен для озвучки")
	}
	lang := PString(ctx.Params, "lang", "hy")
	vp := speech.VoiceParams{Model: voiceModelOf(ctx), Voice: voiceOf(ctx), Lang: lang,
		Rate: PFloat(ctx.Params, "voiceRate", 0), Format: "mp3"}
	recs, _ := ctx.Store.ListRecords(store.ProvSpeech)
	var dialects []string
	for _, r := range recs {
		if r.Enabled {
			dialects = append(dialects, r.Dialect)
		}
	}
	limit := speech.ChunkLimit(dialects)
	dict := dictEntries(ctx)
	dictHash := speech.DictHash(dict)
	ch := ctx.Registry.ChainFor(store.ProvSpeech)
	ch.OnEvent = func(msg string) { ctx.Logf("%s", msg) }

	var scenes []map[string]any
	var cost float64
	var allTrail []providers.Attempt
	speechDir := filepath.Join(ctx.DerivedDir, "speech")
	_ = os.MkdirAll(speechDir, 0o755)
	for i, r := range raw {
		m, _ := r.(map[string]any)
		id, narration := strVal(m, "id"), strVal(m, "narration")
		ctx.Progress(float64(i)/float64(len(raw)), fmt.Sprintf("сцена %d/%d…", i+1, len(raw)))
		norm := speech.Normalize(narration, lang, dict)
		chunks := speech.SplitChunks(norm, limit)
		if len(chunks) == 0 {
			continue
		}
		var files []string
		var sceneCost float64
		for _, chunk := range chunks {
			path, c, trail, err := speech.SynthOne(ctx.Context,
				speech.SynthDeps{Chain: ch, Store: ctx.Store, SpeechDir: speechDir},
				vp, chunk, dictHash,
				func(f string, a ...any) { ctx.Logf(f, a...) },
				func(f float64, msg string) { ctx.Progress(f, msg) })
			allTrail = append(allTrail, trail...)
			if err != nil {
				return nil, fmt.Errorf("сцена %s: %w", id, err)
			}
			c += providers.CostAudioMin(ctx.Store, trail, probeMin(ctx, path))
			cost += c
			sceneCost += c
			files = append(files, path)
		}
		sceneFile := filepath.Join(ctx.TmpDir, id+".mp3")
		if err := speech.Glue(ctx.Context, ctx.FFmpeg, ctx.TmpDir, files, sceneFile, nil); err != nil {
			return nil, fmt.Errorf("сцена %s: склейка: %w", id, err)
		}
		rawAudio, err := os.ReadFile(sceneFile)
		if err != nil {
			return nil, err
		}
		final := filepath.Join(speechDir, ctx.Run.ID+"-"+id+".mp3")
		assetID, err := registerBytes(ctx, final, rawAudio)
		if err != nil {
			return nil, err
		}
		media.Derive(ctx.Context, ctx.Importer, ctx.Store, assetID, ctx.TmpDir, ctx.Logf)
		durSec := probeSec(ctx, final)
		cues := sceneCues(narration, durSec)
		scenes = append(scenes, map[string]any{
			"id": id, "narration": narration, "assetId": assetID,
			"durSec": durSec, "cues": cues, "cost": sceneCost,
			"voice": vp.Voice, "model": vp.Model,
		})
	}
	return &Output{Data: map[string]any{"scenes": scenes}, Cost: cost, Trail: allTrail}, nil
}

// sceneCues режет текст сцены по предложениям пропорционально длительности.
func sceneCues(narration string, durSec float64) []map[string]any {
	parts := speech.SplitChunks(narration, 120)
	if len(parts) == 0 {
		return nil
	}
	total := 0
	for _, p := range parts {
		total += len([]rune(p))
	}
	var out []map[string]any
	start := 0.0
	for i, p := range parts {
		var dur float64
		if i == len(parts)-1 {
			dur = durSec - start
		} else {
			dur = durSec * float64(len([]rune(p))) / float64(total)
		}
		out = append(out, map[string]any{
			"start": int64(start * 60000), "dur": int64(dur * 60000),
			"text": p, "approx": true,
		})
		start += dur
	}
	return out
}

// probeSec измеряет длительность файла.
func probeSec(ctx *Ctx, path string) float64 {
	info, err := media.Probe(ctx.Importer.FFProbePath, path)
	if err != nil {
		return 0
	}
	return float64(info.Duration.Ticks) / float64(info.Duration.Timescale)
}

func probeMin(ctx *Ctx, path string) float64 { return probeSec(ctx, path) / 60 }

// registerBytes сохраняет байты и вносит в библиотеку.
func registerBytes(ctx *Ctx, path string, data []byte) (string, error) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	asset, _, err := ctx.Importer.Import(path, nil)
	if err != nil {
		return "", fmt.Errorf("зондирование: %w", err)
	}
	id, _, err := ctx.Store.UpsertAsset(asset)
	return id, err
}

// --- шаг 6: изображения ---

type stepImages struct{}

func (s *stepImages) ID() string      { return SImages }
func (s *stepImages) Needs() []string { return []string{SPrompts} }

func (s *stepImages) CacheKey(ctx *Ctx) string {
	return KeyOf(SImages, map[string]any{
		"prompts":  ctx.Prior[SPrompts]["scenes"],
		"aspect":   PString(ctx.Params, "aspect", "9:16"),
		"seed":     PInt(ctx.Params, "seed", 0),
		"model":    PString(ctx.Step, "model", PString(ctx.Params, "imageModel", "")),
		"variants": PInt(ctx.Step, "variants", PInt(ctx.Params, "variants", 1)),
	})
}

func (s *stepImages) Run(ctx *Ctx) (*Output, error) {
	raw, ok := ctx.Prior[SPrompts]["scenes"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("нет промптов для картинок")
	}
	if PString(ctx.Params, "imageMode", "generate") == "search" {
		return nil, fmt.Errorf("поиск стоков — этап W5 (внешние источники); выберите generate")
	}
	w, h := 1080, 1920
	if PString(ctx.Params, "aspect", "9:16") == "16:9" {
		w, h = 1920, 1080
	}
	variants := PInt(ctx.Step, "variants", PInt(ctx.Params, "variants", 1))
	if variants < 1 {
		variants = 1
	}
	if variants > 4 {
		variants = 4
	}
	seed := int64(PInt(ctx.Params, "seed", 0))
	model := PString(ctx.Step, "model", PString(ctx.Params, "imageModel", ""))
	ch := ctx.Registry.ChainFor(store.ProvImage)
	ch.OnEvent = func(msg string) { ctx.Logf("%s", msg) }
	imgDir := filepath.Join(ctx.DerivedDir, "generated")
	_ = os.MkdirAll(imgDir, 0o755)

	var scenes []map[string]any
	var cost float64
	var allTrail []providers.Attempt
	total := len(raw) * variants
	done := 0
	for si, r := range raw {
		m, _ := r.(map[string]any)
		id := strVal(m, "id")
		var vars []string
		var seeds []int64
		var sceneCost float64
		for v := range variants {
			if ctx.Context.Err() != nil {
				return nil, fmt.Errorf("отменено")
			}
			ctx.Progress(float64(done)/float64(total), fmt.Sprintf("кадр %d/%d…", done+1, total))
			sd := seed
			if sd != 0 {
				sd = seed + int64(si*100+v)
			}
			cctx := providers.WithProgress(ctx.Context, func(f float64, msg string) {
				ctx.Progress((float64(done)+f)/float64(total), msg)
			})
			bytes, err := ch.GenerateImage(cctx, providers.ImageRequest{
				Model: model, Prompt: strVal(m, "prompt"), Negative: strVal(m, "negative"),
				Width: w, Height: h, Seed: sd,
			})
			trail := ch.Trail()
			allTrail = append(allTrail, trail...)
			if err != nil {
				return nil, fmt.Errorf("сцена %s: %w", id, err)
			}
			vc := trailCost(trail)
			cost += vc
			sceneCost += vc
			ext := ".jpg"
			if len(bytes) > 8 && string(bytes[1:4]) == "PNG" {
				ext = ".png"
			}
			assetID, err := registerBytes(ctx, filepath.Join(imgDir,
				fmt.Sprintf("%s-%s-v%d%s", ctx.Run.ID, id, v, ext)), bytes)
			if err != nil {
				return nil, err
			}
			media.Derive(ctx.Context, ctx.Importer, ctx.Store, assetID, ctx.TmpDir, ctx.Logf)
			vars = append(vars, assetID)
			seeds = append(seeds, sd)
			done++
		}
		scenes = append(scenes, map[string]any{"id": id, "variants": vars, "picked": 0, "seeds": seeds,
			"cost": sceneCost, "model": model})
	}
	return &Output{Data: map[string]any{"scenes": scenes}, Cost: cost, Trail: allTrail}, nil
}

// --- шаг 7: музыка ---

type stepMusic struct{}

func (s *stepMusic) ID() string      { return SMusic }
func (s *stepMusic) Needs() []string { return nil }

func (s *stepMusic) CacheKey(ctx *Ctx) string {
	return KeyOf(SMusic, map[string]any{
		"tags":     PString(ctx.Params, "musicTags", ""),
		"duration": voiceTotal(ctx),
	})
}

// voiceTotal — суммарная длительность озвучки (или оценка).
func voiceTotal(ctx *Ctx) float64 {
	if v, ok := ctx.Prior[SVoice]; ok {
		if raw, ok := v["scenes"].([]any); ok {
			var total float64
			for _, r := range raw {
				if m, ok := r.(map[string]any); ok {
					if d, ok := m["durSec"].(float64); ok {
						total += d
					}
				}
			}
			if total > 0 {
				return total
			}
		}
	}
	// Оценка по сценам.
	if s, ok := ctx.Prior[SScenes]; ok {
		if raw, ok := s["scenes"].([]any); ok {
			var total float64
			for _, r := range raw {
				if m, ok := r.(map[string]any); ok {
					if d, ok := m["durHint"].(float64); ok {
						total += d
					}
				}
			}
			return total
		}
	}
	return 60
}

func (s *stepMusic) Run(ctx *Ctx) (*Output, error) {
	if PBool(ctx.Params, "musicGenerate", false) {
		return &Output{Data: map[string]any{"assetId": nil, "source": "none"},
			Warnings: []string{"генерация музыки недоступна (нет музыкального провайдера) — пропущено"}}, nil
	}
	total := voiceTotal(ctx)
	wantTags := strings.Fields(PString(ctx.Params, "musicTags", "music"))
	items, _, err := ctx.Store.ListAssets("", "", "audio", 200, 0)
	if err != nil {
		return nil, err
	}
	// Подбор: совпадение тегов + длина не короче трети ролика.
	var best *store.Asset
	bestScore := -1
	for _, a := range items {
		if a.Missing {
			continue
		}
		dur := float64(a.DurTicks) / float64(a.DurTimescale)
		if dur < total/3 {
			continue
		}
		score := 0
		for _, t := range a.Tags {
			for _, w := range wantTags {
				if strings.EqualFold(t, w) {
					score += 10
				}
			}
		}
		if dur >= total {
			score += 5
		}
		if score > bestScore {
			bestScore, best = score, a
		}
	}
	if best == nil {
		return &Output{Data: map[string]any{"assetId": nil, "source": "none"},
			Warnings: []string{"в библиотеке нет подходящей музыки — ролик без фона"}}, nil
	}
	ctx.Logf("музыка: %s", best.Name)
	var warnings []string
	tagged := false
	for _, tg := range best.Tags {
		for _, w := range wantTags {
			if strings.EqualFold(tg, w) {
				tagged = true
			}
		}
	}
	if !tagged {
		warnings = append(warnings, fmt.Sprintf("у «%s» нет тега музыки — взято ближайшее по длине", best.Name))
	}
	return &Output{Data: map[string]any{"assetId": best.ID, "source": "library", "ducking": true},
		Warnings: warnings}, nil
}
