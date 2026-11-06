package preview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"vidgen-web/internal/jobs"
	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
)

// KindPreviewRender — задача рендера превью-сегмента.
const KindPreviewRender = "preview.render"

// DefaultWidth — ширина превью по умолчанию.
const DefaultWidth = 540

// KeepPreviews — сколько сегментов держать в кэше.
const KeepPreviews = 20

// graphVersion — версия правил сборки графа. Меняется при любой правке,
// от которой тот же документ даёт другую картинку или звук: иначе кэш
// продолжит отдавать сегменты, отрендеренные старым (возможно, ошибочным) графом.
const graphVersion = 4

// CacheKey считает ключ сегмента (док + диапазон + ширина + версия графа).
func CacheKey(docJSON []byte, seqID string, from, to int64, outW int, useProxy bool) string {
	h := sha256.New()
	h.Write(docJSON)
	fmt.Fprintf(h, "|%s|%d|%d|%d|%v|g%d", seqID, from, to, outW, useProxy, graphVersion)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// SeqEnd — конец секвенции (максимум концов клипов).
func SeqEnd(seq *projects.Sequence) int64 {
	var end int64
	for i := range seq.Tracks {
		for _, c := range seq.Tracks[i].Clips {
			if e := bt(c.Range.Start) + bt(c.Range.Dur); e > end {
				end = e
			}
		}
	}
	return end
}

// RenderMP4 рендерит окно в mp4.
func RenderMP4(ctx context.Context, ffmpegPath string, doc *projects.Document, seq *projects.Sequence, spec Spec, outPath string, progress func(float64)) (*Graph, error) {
	spec.WithAudio = true
	g, err := Build(doc, seq, spec)
	if err != nil {
		return nil, err
	}
	script := filepath.Join(spec.TmpDir, "graph.txt")
	if err := os.WriteFile(script, []byte(g.Filter), 0o644); err != nil {
		return nil, err
	}
	var args []string
	for _, in := range g.Inputs {
		args = append(args, in.Args...)
		args = append(args, "-i", in.File)
	}
	args = append(args, media.FilterScriptArgs(ffmpegPath, script)...)
	args = append(args, "-map", "["+g.VOut+"]")
	if g.AOut != "" {
		args = append(args, "-map", "["+g.AOut+"]")
	}
	args = append(args,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-b:a", "192k", "-ar", "48000",
		"-movflags", "+faststart",
		"-t", fmtFloat(g.DurSec+0.5),
		"-f", "mp4", // выход всегда mp4: временный .part сбивает автовыбор
		outPath)
	if err := media.RunFFmpegLive(ctx, ffmpegPath, spec.TmpDir, args, g.DurSec, progress); err != nil {
		return g, fmt.Errorf("рендер: %w", err)
	}
	return g, nil
}

// RenderFrame рендерит один кадр в JPEG (без звука).
func RenderFrame(ctx context.Context, ffmpegPath string, doc *projects.Document, seq *projects.Sequence, tick int64, outW int, assets map[string]*store.Asset, useProxy bool, tmpDir string) ([]byte, []string, error) {
	fps := doc.Project.FPS
	if fps <= 0 {
		fps = 30
	}
	step := int64(base / fps)
	if step < 1 {
		step = 1
	}
	spec := Spec{
		Width: doc.Project.Width, Height: doc.Project.Height, FPS: fps,
		From: tick, To: tick + step,
		OutW: outW, WithAudio: false, UseProxy: useProxy,
		Assets: assets, TmpDir: tmpDir, Background: doc.Project.Background,
	}
	g, err := Build(doc, seq, spec)
	if err != nil {
		return nil, nil, err
	}
	script := filepath.Join(tmpDir, "graph.txt")
	if err := os.WriteFile(script, []byte(g.Filter), 0o644); err != nil {
		return nil, nil, err
	}
	var args []string
	for _, in := range g.Inputs {
		args = append(args, in.Args...)
		args = append(args, "-i", in.File)
	}
	out := filepath.Join(tmpDir, "frame.jpg")
	args = append(args, media.FilterScriptArgs(ffmpegPath, script)...)
	args = append(args, "-map", "["+g.VOut+"]", "-frames:v", "1", "-q:v", "4", out)
	if err := media.RunFFmpeg(ctx, ffmpegPath, tmpDir, args, 0, nil); err != nil {
		return nil, g.Warnings, fmt.Errorf("кадр: %w", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, g.Warnings, err
	}
	return data, g.Warnings, nil
}

// NewRenderHandler строит обработчик preview.render.
// params: {projectId, seqId?, fromTicks?, toTicks?, width?} → {key, cached?, warnings}.
func NewRenderHandler(st *store.Store, svc *projects.Service, ffmpegPath, previewDir string, useProxy bool) jobs.Handler {
	return func(ctx context.Context, jc *jobs.Ctx) (string, float64, error) {
		var p struct {
			ProjectID string `json:"projectId"`
			SeqID     string `json:"seqId"`
			From      int64  `json:"fromTicks"`
			To        int64  `json:"toTicks"`
			Width     int    `json:"width"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.ProjectID == "" {
			return "", 0, fmt.Errorf("в задаче нет projectId")
		}
		o, err := svc.Open(p.ProjectID)
		if err != nil {
			return "", 0, err
		}
		doc := o.Doc
		var seq *projects.Sequence
		for i := range doc.Sequences {
			if p.SeqID == "" || doc.Sequences[i].ID == p.SeqID {
				seq = &doc.Sequences[i]
				if p.SeqID != "" {
					break
				}
			}
		}
		if seq == nil {
			return "", 0, fmt.Errorf("секвенция не найдена")
		}
		from := p.From
		if from < 0 {
			from = 0
		}
		to := p.To
		if to <= from {
			to = SeqEnd(seq)
		}
		if to-from > MaxRangeTicks {
			to = from + MaxRangeTicks
		}
		if to <= from {
			return "", 0, fmt.Errorf("в диапазоне нечего рендерить")
		}
		width := p.Width
		if width <= 0 {
			width = DefaultWidth
		}
		if width > 1280 {
			width = 1280
		}
		docJSON, _ := json.Marshal(doc)
		key := CacheKey(docJSON, seq.ID, from, to, width, useProxy)
		out := filepath.Join(previewDir, key+".mp4")
		if _, err := os.Stat(out); err == nil {
			res, _ := json.Marshal(map[string]any{"key": key, "cached": true})
			jc.Progress(1, "готово (из кэша)")
			return string(res), 0, nil
		}
		assets, err := allAssets(st)
		if err != nil {
			return "", 0, fmt.Errorf("библиотека: %w", err)
		}
		jc.Logf("превью %s–%s, %dpx", fmtTicks(from), fmtTicks(to), width)
		tmp := out + ".part"
		g, err := RenderMP4(ctx, ffmpegPath, doc, seq, Spec{
			Width: doc.Project.Width, Height: doc.Project.Height, FPS: doc.Project.FPS,
			From: from, To: to, OutW: width, UseProxy: useProxy,
			Assets: assets, TmpDir: jc.TmpDir, Background: doc.Project.Background,
		}, tmp, func(f float64) { jc.Progress(f, "рендер…") })
		if err != nil {
			_ = os.Remove(tmp)
			if ctx.Err() != nil || jc.Cancelled() {
				return "", 0, fmt.Errorf("отменена")
			}
			return "", 0, err
		}
		if err := os.Rename(tmp, out); err != nil {
			_ = os.Remove(tmp)
			return "", 0, err
		}
		for _, w := range g.Warnings {
			jc.Logf("замечание: %s", w)
		}
		GC(previewDir)
		res, _ := json.Marshal(map[string]any{"key": key, "warnings": g.Warnings})
		jc.Progress(1, "готово")
		return string(res), 0, nil
	}
}

func allAssets(st *store.Store) (map[string]*store.Asset, error) {
	items, _, err := st.ListAssets("", "", "", 10000, 0)
	if err != nil {
		return nil, err
	}
	m := make(map[string]*store.Asset, len(items))
	for _, a := range items {
		m[a.ID] = a
	}
	return m, nil
}

func fmtTicks(t int64) string {
	return fmt.Sprintf("%.1fс", float64(t)/base)
}

// GC вычищает старые сегменты, оставляя KeepPreviews свежих.
func GC(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".mp4" {
			continue
		}
		if st, err := e.Info(); err == nil {
			items = append(items, item{e.Name(), st.ModTime()})
		}
	}
	if len(items) <= KeepPreviews {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, it := range items[:len(items)-KeepPreviews] {
		_ = os.Remove(filepath.Join(dir, it.name))
	}
}
