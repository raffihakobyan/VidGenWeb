package pipeline

import (
	"encoding/json"
	"fmt"

	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/recipes"
	"vidgen-web/internal/speech"
)

// stepAssembly — сборка готового проекта из частей (§11).
type stepAssembly struct{}

func (s *stepAssembly) ID() string      { return SAssembly }
func (s *stepAssembly) Needs() []string { return nil } // терпит пропуски

func (s *stepAssembly) CacheKey(ctx *Ctx) string { return "" } // сборка дешёвая, всегда заново

func (s *stepAssembly) Run(ctx *Ctx) (*Output, error) {
	title := PString(ctx.Prior[SScript], "title", PString(ctx.Params, "topic", "Без названия"))
	aspect := PString(ctx.Params, "aspect", "9:16")
	w, h := 1080, 1920
	if aspect == "16:9" {
		w, h = 1920, 1080
	}
	o, err := ctx.Projects.Create(title, w, h, 30)
	if err != nil {
		return nil, err
	}
	pid := o.ID
	seq := o.Doc.Sequences[0]
	seqID := seq.ID
	var videoTr, audioTr, subTr string
	for _, tr := range seq.Tracks {
		switch tr.Kind {
		case "video":
			if videoTr == "" {
				videoTr = tr.ID
			}
		case "audio":
			if audioTr == "" {
				audioTr = tr.ID
			}
		case "subtitle":
			if subTr == "" {
				subTr = tr.ID
			}
		}
	}

	// Данные шагов (с fallback).
	voiceScenes := scenesOf(ctx.Prior[SVoice])
	imgScenes := scenesOf(ctx.Prior[SImages])
	baseScenes := scenesOf(ctx.Prior[SScenes])
	imgByID := indexScenes(imgScenes)

	musicID, _ := ctx.Prior[SMusic]["assetId"].(string)
	transType := PString(ctx.Params, "transition", "dissolve")
	transDur := int64(PInt(ctx.Params, "transitionMs", 500)) * 60 // мс → тики
	kenburns := PBool(ctx.Params, "kenburns", true)

	rid := ctx.Run.ID
	if len(rid) > 8 {
		rid = rid[:8]
	}
	musicTr := "trk-music-" + rid
	var cmds []projects.BatchCmd
	cmds = append(cmds, projects.BatchCmd{Name: "track.add", Args: map[string]any{
		"sequenceId": seqID, "kind": "audio", "name": "Музыка", "id": musicTr}})
	cmds = append(cmds, projects.BatchCmd{Name: "track.setRole", Args: map[string]any{
		"sequenceId": seqID, "trackId": audioTr, "role": "voice"}})

	var warnings []string
	var t int64
	n := len(baseScenes)
	if len(voiceScenes) > n {
		n = len(voiceScenes)
	}
	if n == 0 {
		return nil, fmt.Errorf("нет сцен для сборки — выполните сцены или озвучку")
	}
	recipeAssets := map[string]map[string]any{} // assetID → данные рецепта
	for i := 0; i < n; i++ {
		// Длительность: реальная озвучка → оценка → 5с.
		var durSec float64
		var vscene map[string]any
		if i < len(voiceScenes) {
			vscene = voiceScenes[i]
			if d, ok := vscene["durSec"].(float64); ok && d > 0 {
				durSec = d
			}
		}
		if durSec <= 0 && i < len(baseScenes) {
			if d, ok := baseScenes[i]["durHint"].(float64); ok && d > 0 {
				durSec = d
			}
		}
		if durSec <= 0 {
			durSec = 5
			warnings = append(warnings, fmt.Sprintf("сцена %d: длительность неизвестна — 5с", i+1))
		}
		durTicks := int64(durSec * 60000)
		vid := fmt.Sprintf("asm-v%d-%s", i, rid)
		// Видео: подобранный вариант.
		if isc, ok := imgByID[sceneIDAt([][]map[string]any{baseScenes, voiceScenes}, i)]; ok {
			vars, _ := isc["variants"].([]any)
			picked := 0
			if p, ok := isc["picked"].(float64); ok {
				picked = int(p)
			}
			if picked >= 0 && picked < len(vars) {
				assetID, _ := vars[picked].(string)
				fit, backdrop := fitFor(ctx, assetID, w, h)
				cmds = append(cmds, projects.BatchCmd{Name: "clip.add", Args: map[string]any{
					"sequenceId": seqID, "trackId": videoTr, "assetId": assetID,
					"kind": "image", "name": fmt.Sprintf("Кадр %d", i+1), "id": vid,
					"atTicks": float64(t), "durTicks": float64(durTicks), "mode": "insert",
				}})
				tf := map[string]any{"sequenceId": seqID, "clipId": vid, "fit": fit}
				if backdrop != "" {
					tf["backdrop"] = backdrop
				}
				if kenburns {
					tf["kenBurns"] = map[string]any{"fromScale": "1/1", "toScale": "27/25",
						"fromX": "1/2", "fromY": "1/2", "toX": "1/2", "toY": "1/2"}
				}
				cmds = append(cmds, projects.BatchCmd{Name: "clip.setTransform", Args: tf})
				if i > 0 {
					cmds = append(cmds, projects.BatchCmd{Name: "clip.setTransition", Args: map[string]any{
						"sequenceId": seqID, "clipId": vid, "type": transType, "durTicks": float64(transDur),
					}})
				}
				recipeAssets[assetID] = map[string]any{"step": SImages, "scene": i,
					"cost": numVal(isc, "cost"), "model": strVal(isc, "model"), "variant": picked}
			}
		} else {
			warnings = append(warnings, fmt.Sprintf("сцена %d: без картинки", i+1))
		}
		// Голос.
		if vscene != nil {
			if assetID, ok := vscene["assetId"].(string); ok && assetID != "" {
				aid := fmt.Sprintf("asm-a%d-%s", i, rid)
				cmds = append(cmds, projects.BatchCmd{Name: "clip.add", Args: map[string]any{
					"sequenceId": seqID, "trackId": audioTr, "assetId": assetID,
					"kind": "audio", "name": fmt.Sprintf("Голос %d", i+1), "id": aid,
					"atTicks": float64(t), "durTicks": float64(durTicks), "mode": "insert",
				}})
				recipeAssets[assetID] = map[string]any{"step": SVoice, "scene": i,
					"cost": numVal(vscene, "cost"), "model": strVal(vscene, "model"),
					"voice": strVal(vscene, "voice")}
			}
			// Субтитры сцены со сдвигом.
			if cues, ok := vscene["cues"].([]any); ok {
				for ci, cr := range cues {
					cm, _ := cr.(map[string]any)
					cs := int64(numVal(cm, "start")) + t
					cd := int64(numVal(cm, "dur"))
					if cd <= 0 {
						continue
					}
					cmds = append(cmds, projects.BatchCmd{Name: "clip.add", Args: map[string]any{
						"sequenceId": seqID, "trackId": subTr,
						"kind": "subtitle", "name": strVal(cm, "text"),
						"text":    strVal(cm, "text"),
						"id":      fmt.Sprintf("asm-s%d-%d-%s", i, ci, rid),
						"atTicks": float64(cs), "durTicks": float64(cd), "mode": "insert",
					}})
				}
			}
		}
		t += durTicks
	}
	// Музыка + дакинг.
	if musicID != "" {
		mid := "asm-mus-" + rid
		cmds = append(cmds, projects.BatchCmd{Name: "clip.add", Args: map[string]any{
			"sequenceId": seqID, "trackId": musicTr, "assetId": musicID,
			"kind": "audio", "name": "Музыка", "id": mid,
			"atTicks": float64(0), "durTicks": float64(t), "mode": "insert",
		}})
		cmds = append(cmds, projects.BatchCmd{Name: "clip.setFades", Args: map[string]any{
			"sequenceId": seqID, "clipId": mid,
			"fadeInTicks": float64(60000), "fadeOutTicks": float64(60000),
		}})
		cmds = append(cmds, projects.BatchCmd{Name: "track.ducking", Args: map[string]any{
			"sequenceId": seqID, "musicTrackId": musicTr,
		}})
	}
	if _, err := ctx.Projects.ApplyBatch(pid, cmds); err != nil {
		return nil, fmt.Errorf("сборка: %w", err)
	}
	// Рецепты.
	po, _ := ctx.Projects.Get(pid)
	steps, _ := ctx.Store.GetSteps(ctx.Run.ID)
	trailByStep := map[string][]map[string]any{}
	costByStep := map[string]float64{}
	for _, st := range steps {
		if tr, ok := st.Output["_trail"].([]any); ok {
			for _, a := range tr {
				if m, ok := a.(map[string]any); ok {
					trailByStep[st.StepID] = append(trailByStep[st.StepID], m)
				}
			}
		}
		costByStep[st.StepID] += st.Cost
	}
	_ = costByStep
	for assetID, info := range recipeAssets {
		stepID, _ := info["step"].(string)
		trail := decodeTrail(trailByStep[stepID])
		_ = recipes.Append(po.Dir, &recipes.Recipe{
			ID: media.NewID(), AssetID: assetID, StepID: stepID, RunID: ctx.Run.ID,
			Provider: trailProvider(trail), Model: strOr(info["model"], ""),
			Params: info, NormVersion: speech.NormVersion,
			Trail: trail, Cost: numVal(info, "cost"),
		})
	}
	// Итоговая цена.
	var total float64
	allSteps, _ := ctx.Store.GetSteps(ctx.Run.ID)
	for _, st := range allSteps {
		total += st.Cost
	}
	return &Output{Data: map[string]any{
		"projectId": pid, "scenes": n, "durSec": float64(t) / 60000,
		"cost": total,
	}, Warnings: warnings}, nil
}

func scenesOf(prior map[string]any) []map[string]any {
	raw, ok := prior["scenes"].([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func indexScenes(list []map[string]any) map[string]map[string]any {
	m := map[string]map[string]any{}
	for _, s := range list {
		if id, ok := s["id"].(string); ok {
			m[id] = s
		}
	}
	return m
}

// sceneIDAt возвращает id сцены по индексу (приоритет спискам).
func sceneIDAt(lists [][]map[string]any, i int) string {
	for _, l := range lists {
		if i < len(l) {
			if id, ok := l[i]["id"].(string); ok {
				return id
			}
		}
	}
	return ""
}

func numVal(m map[string]any, key string) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

func strOr(v any, def string) string {
	if s, ok := v.(string); ok {
		return s
	}
	return def
}

// fitFor решает вписывание: несовпадение ориентаций — contain на блюре.
func fitFor(ctx *Ctx, assetID string, projW, projH int) (string, string) {
	a, err := ctx.Store.GetAsset(assetID)
	if err != nil || a.Width <= 0 || a.Height <= 0 {
		return "cover", ""
	}
	srcVert := a.Height >= a.Width
	projVert := projH >= projW
	if srcVert != projVert {
		return "contain", "blurredSource"
	}
	return "cover", ""
}

func decodeTrail(raw []map[string]any) []providers.Attempt {
	if len(raw) == 0 {
		return nil
	}
	data, _ := json.Marshal(raw)
	var out []providers.Attempt
	_ = json.Unmarshal(data, &out)
	return out
}

// trailProvider — провайдер удачной попытки.
func trailProvider(trail []providers.Attempt) string {
	for _, a := range trail {
		if a.OK {
			return a.RecordName
		}
	}
	return ""
}
