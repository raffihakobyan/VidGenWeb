package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/speech"
	"vidgen-web/internal/store"
	"vidgen-web/internal/subtitles"
)

// Виды генеративных задач (W3).
const (
	KindVoiceover  = "speech.voiceover"
	KindImageGen   = "image.generate"
	KindTranscribe = "audio.transcribe"
)

// GenDeps — зависимости генеративных обработчиков.
type GenDeps struct {
	Store      *store.Store
	Registry   *providers.Registry
	Projects   *projects.Service
	Importer   *media.Importer
	FFmpeg     string
	DerivedDir string
}

func (d GenDeps) speechDir() string {
	dir := filepath.Join(d.DerivedDir, "speech")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (d GenDeps) imageDir() string {
	dir := filepath.Join(d.DerivedDir, "generated")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// chainFor возвращает цепочку: одна запись (без фолбэка) или вся модальность.
func (d GenDeps) chainFor(kind, recordID string) (*providers.Chain, error) {
	if recordID != "" {
		return d.Registry.ChainSingle(recordID, kind)
	}
	return d.Registry.ChainFor(kind), nil
}

// dictFor собирает словарь: глобальный + проектный.
func (d GenDeps) dictFor(projectID string) []speech.Entry {
	var out []speech.Entry
	if globals, err := d.Store.ListDict(); err == nil {
		for _, e := range globals {
			out = append(out, speech.Entry{Match: e.Match, Replace: e.Replace, Lang: e.Lang})
		}
	}
	if projectID != "" {
		if o, err := d.Projects.Open(projectID); err == nil {
			for _, e := range o.Doc.Project.Dict {
				out = append(out, speech.Entry{Match: e.Match, Replace: e.Replace, Lang: e.Lang})
			}
		}
	}
	return out
}

// chainDialects возвращает диалекты записей модальности (для лимитов).
func (d GenDeps) chainDialects(kind string) []string {
	recs, err := d.Store.ListRecords(kind)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range recs {
		if r.Enabled {
			out = append(out, r.Dialect)
		}
	}
	return out
}

// registerFile сохраняет байты, зондирует и вносит в библиотеку.
func (d GenDeps) registerFile(path string, data []byte) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	asset, _, err := d.Importer.Import(path, nil)
	if err != nil {
		return "", fmt.Errorf("зондирование результата: %w", err)
	}
	id, _, err := d.Store.UpsertAsset(asset)
	return id, err
}

// sumTrail суммирует цену удачных попыток следа.
func sumTrail(trail []providers.Attempt) float64 {
	var total float64
	for _, a := range trail {
		if a.OK {
			total += a.Cost
		}
	}
	return total
}

// audioMinCost досчитывает цену audio_min по реальной длительности.
func (d GenDeps) audioMinCost(trail []providers.Attempt, durMin float64) float64 {
	return providers.CostAudioMin(d.Store, trail, durMin)
}

// synthOne синтезирует один кусок (общее ядро speech.SynthOne).
func (d GenDeps) synthOne(ctx context.Context, jc *Ctx, ch *providers.Chain, p voiceParams, text string, dictHash string) (string, float64, []providers.Attempt, error) {
	return speech.SynthOne(ctx, speech.SynthDeps{Chain: ch, Store: d.Store, SpeechDir: d.speechDir()},
		speech.VoiceParams{Model: p.Model, Voice: p.Voice, Lang: p.Lang, Rate: p.Rate, Format: p.Format, Extra: p.Extra},
		text, dictHash, jc.Logf, func(f float64, msg string) { jc.Progress(f, msg) })
}

type voiceParams struct {
	Model  string
	Voice  string
	Lang   string
	Rate   float64
	Format string
	Extra  map[string]string
}

// NewVoiceoverHandler: speech.voiceover — озвучка текста или реплик.
// mode=text: {text, projectId?, insert?} или диалог turns:[{text, voice?}].
// mode=cues: {projectId, seqId, cueIds, trackId}.
func NewVoiceoverHandler(d GenDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			Mode      string            `json:"mode"`
			Text      string            `json:"text"`
			Turns     []voiceTurn       `json:"turns"`
			ProjectID string            `json:"projectId"`
			SeqID     string            `json:"seqId"`
			CueIDs    []string          `json:"cueIds"`
			TrackID   string            `json:"trackId"`
			Voice     string            `json:"voice"`
			Model     string            `json:"model"`
			RecordID  string            `json:"recordId"`
			Lang      string            `json:"lang"`
			Rate      float64           `json:"rate"`
			Format    string            `json:"format"`
			Extra     map[string]string `json:"extra"`
			Insert    *insertTarget     `json:"insert"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil {
			return "", 0, fmt.Errorf("параметры: %w", err)
		}
		if p.Lang == "" {
			p.Lang = "hy"
		}
		if p.Format == "" {
			p.Format = "mp3"
		}
		vp := voiceParams{Model: p.Model, Voice: p.Voice, Lang: p.Lang, Rate: p.Rate, Format: p.Format, Extra: p.Extra}
		ch, err := d.chainFor(store.ProvSpeech, p.RecordID)
		if err != nil {
			return "", 0, err
		}
		ch.OnEvent = func(msg string) { jc.Logf("%s", msg) }
		limit := speech.ChunkLimit(d.chainDialects(store.ProvSpeech))

		if p.Mode == "cues" || len(p.CueIDs) > 0 {
			return voiceoverCues(ctx, jc, d, ch, vp, p.ProjectID, p.SeqID, p.CueIDs, p.TrackID, limit)
		}
		return voiceoverText(ctx, jc, d, ch, vp, p.Text, p.Turns, p.ProjectID, limit, p.Insert)
	}
}

// voiceTurn — реплика диалога: свой текст + голос (пустой = голос задачи).
type voiceTurn struct {
	Text  string `json:"text"`
	Voice string `json:"voice"`
}

type insertTarget struct {
	ProjectID string `json:"projectId"`
	SeqID     string `json:"seqId"`
	TrackID   string `json:"trackId"`
	AtTicks   *int64 `json:"atTicks"`
}

// voiceoverText озвучивает произвольный текст или диалог turns
// (каждая реплика — своим голосом, склейка стык в стык, один клип).
func voiceoverText(ctx context.Context, jc *Ctx, d GenDeps, ch *providers.Chain, vp voiceParams, text string, turns []voiceTurn, projectID string, limit int, ins *insertTarget) (string, float64, error) {
	if len(turns) == 0 {
		turns = []voiceTurn{{Text: text}}
	}
	dict := d.dictFor(projectID)
	dictHash := speech.DictHash(dict)
	type job struct {
		chunk string
		vp    voiceParams
		turn  int
	}
	var queue []job
	for ti, turn := range turns {
		norm := speech.Normalize(turn.Text, vp.Lang, dict)
		chunks := speech.SplitChunks(norm, limit)
		tvp := vp
		if turn.Voice != "" {
			tvp.Voice = turn.Voice
		}
		for _, chunk := range chunks {
			queue = append(queue, job{chunk: chunk, vp: tvp, turn: ti + 1})
		}
	}
	if len(queue) == 0 {
		return "", 0, fmt.Errorf("пустой текст")
	}
	if len(turns) > 1 {
		jc.Logf("реплик: %d, чанков: %d (нормализация v%d)", len(turns), len(queue), speech.NormVersion)
	} else {
		jc.Logf("чанков: %d (нормализация v%d)", len(queue), speech.NormVersion)
	}
	var files []string
	var cost float64
	var allTrail []providers.Attempt
	for i, q := range queue {
		if jc.Cancelled() {
			return "", 0, fmt.Errorf("отменена")
		}
		jc.Progress(float64(i)/float64(len(queue))*0.9, fmt.Sprintf("чанк %d/%d…", i+1, len(queue)))
		path, c, trail, err := d.synthOne(ctx, jc, ch, q.vp, q.chunk, dictHash)
		allTrail = append(allTrail, trail...)
		if err != nil {
			if len(turns) > 1 {
				return "", 0, fmt.Errorf("реплика %d, чанк %d: %w", q.turn, i+1, err)
			}
			return "", 0, fmt.Errorf("чанк %d: %w", i+1, err)
		}
		cost += c + d.audioMinCost(trail, mediaDurMin(d, path))
		files = append(files, path)
	}
	jc.Progress(0.92, "склейка…")
	out := filepath.Join(jc.TmpDir, "voiceover.mp3")
	if err := speech.Glue(ctx, d.FFmpeg, jc.TmpDir, files, out, nil); err != nil {
		return "", 0, err
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return "", 0, err
	}
	final := filepath.Join(d.speechDir(), "vo-"+jc.Job.ID+".mp3")
	assetID, err := d.registerFile(final, raw)
	if err != nil {
		return "", 0, err
	}
	media.Derive(ctx, d.Importer, d.Store, assetID, jc.TmpDir, jc.Logf)
	res := map[string]any{"assetId": assetID, "chunks": len(queue), "turns": len(turns), "trail": allTrail}
	if ins != nil {
		args := map[string]any{
			"sequenceId": ins.SeqID, "trackId": ins.TrackID,
			"assetId": assetID, "kind": "audio", "name": "Озвучка", "mode": "insert",
		}
		if ins.AtTicks != nil {
			args["atTicks"] = float64(*ins.AtTicks)
		}
		if _, err := d.Projects.ApplyCommand(ins.ProjectID, "clip.add", args); err != nil {
			return "", 0, fmt.Errorf("вставка в таймлайн: %w", err)
		}
		res["inserted"] = true
	}
	jc.Progress(1, "готово")
	out2, _ := json.Marshal(res)
	return string(out2), cost, nil
}

// voiceoverCues озвучивает реплики субтитров, клипы — на их позиции.
func voiceoverCues(ctx context.Context, jc *Ctx, d GenDeps, ch *providers.Chain, vp voiceParams, projectID, seqID string, cueIDs []string, trackID string, limit int) (string, float64, error) {
	if projectID == "" || len(cueIDs) == 0 || trackID == "" {
		return "", 0, fmt.Errorf("нужны projectId, cueIds, trackId")
	}
	o, err := d.Projects.Open(projectID)
	if err != nil {
		return "", 0, err
	}
	if seqID == "" && len(o.Doc.Sequences) > 0 {
		seqID = o.Doc.Sequences[0].ID
	}
	// Найти реплики.
	type cue struct {
		id    string
		text  string
		start int64
	}
	var cues []cue
	for i := range o.Doc.Sequences {
		seq := &o.Doc.Sequences[i]
		if seq.ID != seqID {
			continue
		}
		for ti := range seq.Tracks {
			for _, c := range seq.Tracks[ti].Clips {
				for _, id := range cueIDs {
					if c.ID == id {
						cues = append(cues, cue{c.ID, c.Text, c.Range.Start.Ticks * 60000 / int64(c.Range.Start.Timescale)})
					}
				}
			}
		}
	}
	if len(cues) == 0 {
		return "", 0, fmt.Errorf("реплики не найдены")
	}
	dict := d.dictFor(projectID)
	dictHash := speech.DictHash(dict)
	var cost float64
	var allTrail []providers.Attempt
	var items []map[string]any
	for i, cu := range cues {
		if jc.Cancelled() {
			return "", 0, fmt.Errorf("отменена")
		}
		jc.Progress(float64(i)/float64(len(cues)), fmt.Sprintf("реплика %d/%d…", i+1, len(cues)))
		norm := speech.Normalize(cu.text, vp.Lang, dict)
		chunks := speech.SplitChunks(norm, limit)
		if len(chunks) == 0 {
			items = append(items, map[string]any{"cueId": cu.id, "skipped": true})
			continue
		}
		var files []string
		for _, chunk := range chunks {
			path, c, trail, err := d.synthOne(ctx, jc, ch, vp, chunk, dictHash)
			allTrail = append(allTrail, trail...)
			if err != nil {
				return "", 0, fmt.Errorf("реплика «%s»: %w", excerpt(cu.text), err)
			}
			cost += c + d.audioMinCost(trail, mediaDurMin(d, path))
			files = append(files, path)
		}
		tmp := filepath.Join(jc.TmpDir, fmt.Sprintf("cue-%d.mp3", i))
		if err := speech.Glue(ctx, d.FFmpeg, jc.TmpDir, files, tmp, nil); err != nil {
			return "", 0, err
		}
		raw, err := os.ReadFile(tmp)
		if err != nil {
			return "", 0, err
		}
		// Имя файла — с id задачи: повторная озвучка не затирает файл под
		// прежним ассетом (на нём может держаться undo).
		assetID, err := d.registerFile(filepath.Join(d.speechDir(),
			fmt.Sprintf("cue-%s-%.8s.mp3", cu.id, jc.Job.ID)), raw)
		if err != nil {
			return "", 0, err
		}
		media.Derive(ctx, d.Importer, d.Store, assetID, jc.TmpDir, jc.Logf)
		// Прежняя озвучка этой же реплики на дорожке заменяется одной
		// undo-единицей: иначе уже оплаченный синтез падал на «Место занято».
		var cmds []projects.BatchCmd
		if cur, err := d.Projects.Open(projectID); err == nil {
			for si := range cur.Doc.Sequences {
				if cur.Doc.Sequences[si].ID != seqID {
					continue
				}
				for _, tr := range cur.Doc.Sequences[si].Tracks {
					if tr.ID != trackID {
						continue
					}
					for _, c := range tr.Clips {
						a, err := d.Store.GetAsset(c.AssetID)
						if err == nil && c.AssetID != assetID && strings.HasPrefix(filepath.Base(a.Path), "cue-"+cu.id) {
							cmds = append(cmds, projects.BatchCmd{Name: "clip.remove",
								Args: map[string]any{"sequenceId": seqID, "clipId": c.ID}})
						}
					}
				}
			}
		}
		cmds = append(cmds, projects.BatchCmd{Name: "clip.add", Args: map[string]any{
			"sequenceId": seqID, "trackId": trackID, "assetId": assetID,
			"kind": "audio", "name": "Озвучка: " + excerpt(cu.text),
			"atTicks": float64(cu.start), "mode": "overwrite",
		}})
		_, err = d.Projects.ApplyBatch(projectID, cmds)
		if err != nil {
			return "", 0, fmt.Errorf("реплика «%s»: вставка: %w", excerpt(cu.text), err)
		}
		items = append(items, map[string]any{"cueId": cu.id, "assetId": assetID})
	}
	jc.Progress(1, "готово")
	res, _ := json.Marshal(map[string]any{"items": items, "trail": allTrail})
	return string(res), cost, nil
}

func excerpt(s string) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 30 {
		return string([]rune(s)[:27]) + "…"
	}
	if s == "" {
		return "реплика"
	}
	return s
}

// mediaDurMin измеряет длительность файла в минутах (0 — не удалось).
func mediaDurMin(d GenDeps, path string) float64 {
	info, err := media.Probe(d.Importer.FFProbePath, path)
	if err != nil {
		return 0
	}
	return float64(info.Duration.Ticks) / float64(info.Duration.Timescale) / 60
}

// NewImageHandler: image.generate — картинка в библиотеку (+вставка).
func NewImageHandler(d GenDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			Prompt   string `json:"prompt"`
			Negative string `json:"negative"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			Seed     int64  `json:"seed"`
			Model    string `json:"model"`
			RecordID string `json:"recordId"`
			Insert   *struct {
				ProjectID string `json:"projectId"`
				SeqID     string `json:"seqId"`
				TrackID   string `json:"trackId"`
				AtTicks   *int64 `json:"atTicks"`
				DurTicks  int64  `json:"durTicks"`
			} `json:"insert"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil {
			return "", 0, fmt.Errorf("параметры: %w", err)
		}
		if strings.TrimSpace(p.Prompt) == "" {
			return "", 0, fmt.Errorf("пустой промпт")
		}
		ch, err := d.chainFor(store.ProvImage, p.RecordID)
		if err != nil {
			return "", 0, err
		}
		ch.OnEvent = func(msg string) { jc.Logf("%s", msg) }
		ctx = providers.WithProgress(ctx, func(f float64, msg string) { jc.Progress(f, msg) })
		jc.Progress(0.05, "генерация…")
		raw, err := ch.GenerateImage(ctx, providers.ImageRequest{
			Model: p.Model, Prompt: p.Prompt, Negative: p.Negative,
			Width: p.Width, Height: p.Height, Seed: p.Seed,
		})
		trail := ch.Trail()
		if err != nil {
			return "", 0, err
		}
		ext := ".jpg"
		if len(raw) > 8 && string(raw[1:4]) == "PNG" {
			ext = ".png"
		}
		assetID, err := d.registerFile(filepath.Join(d.imageDir(), "gen-"+jc.Job.ID+ext), raw)
		if err != nil {
			return "", 0, err
		}
		media.Derive(ctx, d.Importer, d.Store, assetID, jc.TmpDir, jc.Logf)
		res := map[string]any{"assetId": assetID, "trail": trail}
		if p.Insert != nil {
			args := map[string]any{
				"sequenceId": p.Insert.SeqID, "trackId": p.Insert.TrackID,
				"assetId": assetID, "kind": "image", "name": excerpt(p.Prompt), "mode": "insert",
			}
			if p.Insert.AtTicks != nil {
				args["atTicks"] = float64(*p.Insert.AtTicks)
			}
			if p.Insert.DurTicks > 0 {
				args["durTicks"] = float64(p.Insert.DurTicks)
			}
			if _, err := d.Projects.ApplyCommand(p.Insert.ProjectID, "clip.add", args); err != nil {
				return "", 0, fmt.Errorf("вставка: %w", err)
			}
			res["inserted"] = true
		}
		jc.Progress(1, "готово")
		out, _ := json.Marshal(res)
		return string(out), sumTrail(trail), nil
	}
}

// NewTranscribeHandler: audio.transcribe — распознавание (+субтитры в проект).
func NewTranscribeHandler(d GenDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			AssetID     string `json:"assetId"`
			Model       string `json:"model"`
			RecordID    string `json:"recordId"`
			Language    string `json:"language"`
			ProjectID   string `json:"projectId"`
			SeqID       string `json:"seqId"`
			TrackID     string `json:"trackId"`
			MaxCPS      int    `json:"maxCPS"`
			OffsetTicks int64  `json:"offsetTicks"`
			// Клипы ассета на таймлайне: реплики встают в их окна,
			// прежние реплики в окнах заменяются. Пусто — весь файл.
			Clips []clipWindow `json:"clips"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil {
			return "", 0, fmt.Errorf("параметры: %w", err)
		}
		a, err := d.Store.GetAsset(p.AssetID)
		if err != nil {
			return "", 0, fmt.Errorf("ассет не найден")
		}
		raw, err := os.ReadFile(a.Path)
		if err != nil {
			return "", 0, fmt.Errorf("файл недоступен — перепривяжите в библиотеке")
		}
		durMin := float64(a.DurTicks) / float64(a.DurTimescale) / 60
		ch, err := d.chainFor(store.ProvTranscription, p.RecordID)
		if err != nil {
			return "", 0, err
		}
		ch.OnEvent = func(msg string) { jc.Logf("%s", msg) }
		ctx = providers.WithProgress(ctx, func(f float64, msg string) { jc.Progress(f, msg) })
		jc.Progress(0.05, "распознавание…")
		tr, err := ch.Transcribe(ctx, providers.TranscribeRequest{
			Model: p.Model, Audio: raw, Filename: filepath.Base(a.Path),
			Language: p.Language, DurationMin: durMin,
		})
		trail := ch.Trail()
		if err != nil {
			return "", 0, err
		}
		maxCPS := p.MaxCPS
		if maxCPS <= 0 {
			maxCPS = 20
		}
		var words []subtitles.Word
		for _, w := range tr.Words {
			words = append(words, subtitles.Word{Text: w.Word, Start: w.Start, End: w.End})
		}
		var cues []cueSeg
		importArgs := map[string]any{"trackId": p.TrackID, "mode": "insert"}
		if len(p.Clips) > 0 {
			cues = cuesForClips(words, tr.Text, maxCPS, p.Clips)
			ranges := make([]any, 0, len(p.Clips))
			for _, cw := range p.Clips {
				ranges = append(ranges, map[string]any{
					"startTicks": float64(cw.StartTicks), "durTicks": float64(cw.DurTicks),
				})
			}
			importArgs["mode"] = "replace"
			importArgs["ranges"] = ranges
		} else {
			for _, sg := range subtitles.WordsToCues(words, tr.Text, durMin*60, maxCPS) {
				start := sg.StartTicks + p.OffsetTicks
				if start < 0 {
					start = 0
				}
				cues = append(cues, cueSeg{start: start, dur: sg.DurTicks, text: sg.Text, approx: sg.Approx, words: sg.Words})
			}
		}
		res := map[string]any{"text": tr.Text, "cues": len(cues), "trail": trail}
		if p.ProjectID != "" && len(cues) > 0 {
			seqID := p.SeqID
			if seqID == "" {
				o, err := d.Projects.Open(p.ProjectID)
				if err != nil {
					return "", 0, err
				}
				if len(o.Doc.Sequences) == 0 {
					return "", 0, fmt.Errorf("в проекте нет секвенций")
				}
				seqID = o.Doc.Sequences[0].ID
			}
			rawSegs := make([]any, 0, len(cues))
			for _, cu := range cues {
				rawSegs = append(rawSegs, map[string]any{
					"startTicks": float64(cu.start), "durTicks": float64(cu.dur),
					"text": cu.text, "approx": cu.approx, "words": cu.rawWords(),
				})
			}
			importArgs["sequenceId"] = seqID
			importArgs["segments"] = rawSegs
			if _, err := d.Projects.ApplyCommand(p.ProjectID, "subtitle.import", importArgs); err != nil {
				return "", 0, fmt.Errorf("импорт субтитров: %w", err)
			}
			res["imported"] = len(cues)
		} else if p.ProjectID != "" {
			res["imported"] = 0 // в окнах клипов речи нет — проект не трогаем
		}
		jc.Progress(1, "готово")
		out, _ := json.Marshal(res)
		return string(out), sumTrail(trail), nil
	}
}

type cueSeg struct {
	start  int64
	dur    int64
	text   string
	approx bool
	words  []subtitles.SegWord // тайминги слов от начала реплики
}

// rawWords — слова реплики в аргументы subtitle.import.
func (c cueSeg) rawWords() []any {
	out := make([]any, 0, len(c.words))
	for _, w := range c.words {
		out = append(out, map[string]any{"text": w.Text,
			"start": float64(w.StartTicks), "dur": float64(w.DurTicks)})
	}
	return out
}

// clipWindow — клип ассета на таймлайне (базовые тики): что из файла
// (sourceIn, speed) и где на таймлайне (start, dur) звучит.
type clipWindow struct {
	StartTicks    int64  `json:"startTicks"`
	DurTicks      int64  `json:"durTicks"`
	SourceInTicks int64  `json:"sourceInTicks"`
	Speed         string `json:"speed"`
}

// cuesForClips раскладывает расшифровку файла по окнам клипов: слова,
// звучащие в окне, переводятся во время таймлайна (обрезка, скорость) и
// режутся на реплики; обрезанная часть файла в субтитры не попадает.
func cuesForClips(words []subtitles.Word, text string, maxCPS int, clips []clipWindow) []cueSeg {
	const base = float64(subtitles.Base)
	var out []cueSeg
	for _, cw := range clips {
		if cw.DurTicks <= 0 {
			continue
		}
		winEnd := cw.StartTicks + cw.DurTicks
		var segs []subtitles.Segment
		if len(words) == 0 {
			// Без пословных таймингов текст по окнам не разделить:
			// вся расшифровка — приблизительной репликой на клип.
			if strings.TrimSpace(text) != "" {
				segs = []subtitles.Segment{{StartTicks: cw.StartTicks, DurTicks: cw.DurTicks, Text: text, Approx: true}}
			}
		} else {
			num, den := int64(1), int64(1)
			if n, _ := fmt.Sscanf(cw.Speed, "%d/%d", &num, &den); n != 2 || num <= 0 || den <= 0 {
				num, den = 1, 1
			}
			k := float64(den) / float64(num) // секунда файла → секунды таймлайна
			t0, t1 := float64(cw.StartTicks)/base, float64(winEnd)/base
			src0 := float64(cw.SourceInTicks) / base
			var in []subtitles.Word
			for _, w := range words {
				s, e := t0+(w.Start-src0)*k, t0+(w.End-src0)*k
				if mid := (s + e) / 2; mid < t0 || mid >= t1 {
					continue
				}
				in = append(in, subtitles.Word{Text: w.Text, Start: max(s, t0), End: min(e, t1)})
			}
			segs = subtitles.WordsToCues(in, "", 0, maxCPS)
		}
		for _, sg := range segs {
			dur := min(sg.DurTicks, winEnd-sg.StartTicks)
			out = append(out, cueSeg{start: sg.StartTicks, dur: dur, text: sg.Text, approx: sg.Approx, words: sg.Words})
		}
	}
	// Окна могут пересекаться (клипы на разных дорожках), а реплики одной
	// дорожки субтитров — нет: поздняя уступает ранней.
	sort.SliceStable(out, func(i, j int) bool { return out[i].start < out[j].start })
	res := make([]cueSeg, 0, len(out))
	var end int64
	for _, c := range out {
		if c.start < end {
			shift := end - c.start
			c.dur -= shift
			c.start = end
			// Тайминги слов считаются от начала реплики — оно сдвинулось.
			ws := make([]subtitles.SegWord, len(c.words))
			for i, w := range c.words {
				w.StartTicks = max(w.StartTicks-shift, 0)
				ws[i] = w
			}
			c.words = ws
		}
		if c.dur < projects.MinClipBaseTicks {
			continue
		}
		end = c.start + c.dur
		res = append(res, c)
	}
	return res
}
