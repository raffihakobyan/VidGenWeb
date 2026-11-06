package exporter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vidgen-web/internal/jobs"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
)

// ExportDeps — зависимости экспорта.
type ExportDeps struct {
	Store      *store.Store
	Projects   *projects.Service
	FFmpeg     string
	ExportsDir string
	Allowed    func(path string) bool
}

// NewExportHandler: export {projectId, seqId?, preset, fromTicks?, toTicks?, outPath?, cover?, title?}.
func NewExportHandler(d ExportDeps) jobs.Handler {
	return func(ctx context.Context, jc *jobs.Ctx) (string, float64, error) {
		var p struct {
			ProjectID string `json:"projectId"`
			SeqID     string `json:"seqId"`
			Preset    string `json:"preset"`
			From      int64  `json:"fromTicks"`
			To        int64  `json:"toTicks"`
			OutPath   string `json:"outPath"`
			Title     string `json:"title"`
			Cover     *bool  `json:"cover"`
			CoverAt   *int64 `json:"coverAt"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.ProjectID == "" {
			return "", 0, fmt.Errorf("нужны projectId и preset")
		}
		preset := ByID(p.Preset)
		if preset == nil {
			return "", 0, fmt.Errorf("неизвестный пресет: %s", p.Preset)
		}
		o, err := d.Projects.Open(p.ProjectID)
		if err != nil {
			return "", 0, err
		}
		var seq *projects.Sequence
		for i := range o.Doc.Sequences {
			if p.SeqID == "" || o.Doc.Sequences[i].ID == p.SeqID {
				seq = &o.Doc.Sequences[i]
				break
			}
		}
		if seq == nil {
			return "", 0, fmt.Errorf("секвенция не найдена")
		}
		from, to := p.From, p.To
		if to <= from {
			to = seqEnd(seq)
		}
		if to <= from {
			return "", 0, fmt.Errorf("в проекте нет клипов")
		}
		out := p.OutPath
		if out == "" {
			_ = os.MkdirAll(d.ExportsDir, 0o755)
			out = filepath.Join(d.ExportsDir, fmt.Sprintf("%s-%s-%s.%s",
				safeName(o.Doc.Project.Name), preset.ID,
				time.Now().Format("20060102-150405"), preset.Container))
		}
		if d.Allowed != nil && !d.Allowed(out) {
			return "", 0, fmt.Errorf("путь вывода вне разрешённых корней")
		}
		assets, err := allAssetsMap(d.Store)
		if err != nil {
			return "", 0, err
		}
		// Предполётка — до рендера.
		check := Preflight(o.Doc, seq, preset, from, to, assets, out)
		for _, w := range check.Warnings {
			jc.Logf("предполётка: %s", w)
		}
		if !check.OK {
			return "", 0, fmt.Errorf("предполётка: %s", joinErrs(check.Errors))
		}
		jc.Logf("экспорт %s → %s (≈%s)", preset.Name, out, humanSize(check.SizeBytes))
		cover := true
		if p.Cover != nil {
			cover = *p.Cover
		}
		coverAt := int64(-1)
		if p.CoverAt != nil {
			coverAt = *p.CoverAt
		}
		title := p.Title
		if title == "" {
			title = o.Doc.Project.Name
		}
		// Рендер — во временную папку задачи, на место — только готовый файл:
		// сбой или отмена не должны портить или удалять прежний экспорт по
		// тому же пути (раньше ffmpeg писал сразу в него, а ошибка его стирала).
		ext := filepath.Ext(out)
		tmpOut := filepath.Join(jc.TmpDir, "export"+ext)
		warns, err := Export(ctx, &Request{
			Doc: o.Doc, Seq: seq, Preset: preset, From: from, To: to,
			OutPath: tmpOut, Title: title, Cover: cover, CoverAt: coverAt,
			Assets: assets, FFmpeg: d.FFmpeg, TmpDir: jc.TmpDir,
		}, func(f float64) { jc.Progress(f, "рендер…") })
		for _, w := range warns {
			jc.Logf("замечание: %s", w)
		}
		if err != nil {
			if ctx.Err() != nil || jc.Cancelled() {
				return "", 0, fmt.Errorf("отменена")
			}
			return "", 0, err
		}
		if err := moveFile(tmpOut, out); err != nil {
			return "", 0, fmt.Errorf("сохранить файл: %w", err)
		}
		if tmpCover := strings.TrimSuffix(tmpOut, ext) + "-cover.jpg"; fileExists(tmpCover) {
			_ = moveFile(tmpCover, strings.TrimSuffix(out, ext)+"-cover.jpg")
		}
		if warns == nil {
			warns = []string{}
		}
		st, _ := os.Stat(out)
		var size int64
		if st != nil {
			size = st.Size()
		}
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"path": out, "size": size, "warnings": warns})
		return string(res), 0, nil
	}
}

func seqEnd(seq *projects.Sequence) int64 {
	var end int64
	for i := range seq.Tracks {
		for _, c := range seq.Tracks[i].Clips {
			e := c.Range.Start.Ticks*60000/int64(c.Range.Start.Timescale) +
				c.Range.Dur.Ticks*60000/int64(c.Range.Dur.Timescale)
			if e > end {
				end = e
			}
		}
	}
	return end
}

func allAssetsMap(st *store.Store) (map[string]*store.Asset, error) {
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

func joinErrs(errs []string) string {
	out := ""
	for i, e := range errs {
		if i > 0 {
			out += " / "
		}
		out += e
	}
	return out
}

func humanSize(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d КБ", n>>10)
	}
	return fmt.Sprintf("%.1f МБ", float64(n)/(1<<20))
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "video"
	}
	return b.String()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// moveFile переносит файл; между разными томами — копией с удалением.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Remove(src)
}
