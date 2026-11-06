package exporter

import (
	"fmt"
	"os"
	"path/filepath"

	"vidgen-web/internal/preview"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/subtitles"
)

// Check — итог предполётной проверки (§13): ошибки и предупреждения раздельно.
type Check struct {
	OK        bool     `json:"ok"`
	Errors    []string `json:"errors"`
	Warnings  []string `json:"warnings"`
	SizeBytes int64    `json:"sizeBytes"`
	DurSec    float64  `json:"durSec"`
}

// Preflight проверяет экспорт до запуска.
func Preflight(doc *projects.Document, seq *projects.Sequence, p *Preset, from, to int64, assets map[string]*store.Asset, outPath string) Check {
	// Пустые списки — [] в JSON, а не null: фронт читает .length без проверок.
	c := Check{OK: true, Errors: []string{}, Warnings: []string{}}
	durSec := float64(to-from) / 60000
	c.DurSec = durSec
	if to <= from {
		c.Errors = append(c.Errors, "пустой диапазон экспорта")
	}
	// Клипы в диапазоне.
	clips := 0
	hasAudio := false
	for i := range seq.Tracks {
		for _, cl := range seq.Tracks[i].Clips {
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			e := s + cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale)
			if e > from && s < to {
				clips++
				if cl.Kind == projects.ClipAudio || cl.Kind == projects.ClipVideo {
					hasAudio = true
				}
			}
		}
	}
	if clips == 0 {
		c.Errors = append(c.Errors, "в диапазоне нет клипов — экспортировать нечего")
	}
	if p.LimitSec > 0 && durSec > float64(p.LimitSec) {
		c.Errors = append(c.Errors, fmt.Sprintf("длина %.0fс превышает лимит пресетa %s (%dс)",
			durSec, p.Name, p.LimitSec))
	}
	// Отсутствующие файлы.
	missing := missingFiles(doc, seq, from, to, assets)
	for i, m := range missing {
		if i >= 5 {
			c.Errors = append(c.Errors, fmt.Sprintf("…и ещё отсутствующих файлов: %d", len(missing)-5))
			break
		}
		c.Errors = append(c.Errors, "файл недоступен: "+m)
	}
	// Оценка размера и место.
	w, h := outDims(doc, p)
	if pw, ph := doc.Project.Width, doc.Project.Height; pw > 0 && ph > 0 && w > 0 && h > 0 {
		if d := float64(w)/float64(h) - float64(pw)/float64(ph); d > 0.01 || d < -0.01 {
			c.Warnings = append(c.Warnings, fmt.Sprintf(
				"пропорции пресета (%d×%d) не совпадают с проектом (%d×%d) — кадр будет перекомпонован по правилам вписывания клипов",
				w, h, pw, ph))
		}
	}
	fps := doc.Project.FPS
	if fps <= 0 {
		fps = 30
	}
	vbr := p.Bitrate(w, h, fps)
	abr := int64(192_000)
	if p.AudioCodec == "pcm" {
		abr = 48000 * 2 * 2 * 8 // 48кГц × стерео × 16 бит
	}
	if p.VideoCodec == "prores" {
		// ProRes 422 ≈ 147 Мбит/с при 1080p30 — масштабируем от пикселей.
		vbr = int64(float64(w*h) * float64(fps) * 147_000_000 / (1920 * 1080 * 30))
	}
	c.SizeBytes = int64(float64(vbr+abr) * durSec / 8)
	if !hasAudio {
		c.SizeBytes = int64(float64(vbr) * durSec / 8)
	}
	if outPath != "" {
		if free, err := freeBytes(filepath.Dir(outPath)); err == nil {
			need := c.SizeBytes + c.SizeBytes/10 + 100<<20
			if free < uint64(need) {
				c.Errors = append(c.Errors, fmt.Sprintf("не хватает места: нужно ~%s, свободно %s",
					humanBytes(need), humanBytes(int64(free))))
			}
		}
	}
	// Глифы субтитров.
	c.checkGlyphs(seq, from, to)
	// Апскейл.
	c.checkUpscale(seq, from, to, assets, w, h)
	// CPS субтитров.
	c.checkCPS(seq, from, to)
	if !hasAudio && p.AudioCodec != "" && p.VideoCodec != "none" {
		c.Warnings = append(c.Warnings, "в диапазоне нет звука — выйдет немое видео")
	}
	c.OK = len(c.Errors) == 0
	return c
}

func outDims(doc *projects.Document, p *Preset) (int, int) {
	if p.Width > 0 {
		return p.Width, p.Height
	}
	return doc.Project.Width, doc.Project.Height
}

func (c *Check) checkGlyphs(seq *projects.Sequence, from, to int64) {
	var text string
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle {
			continue
		}
		for _, cl := range tr.Clips {
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			if s < to && s+cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale) > from {
				text += cl.Text + "\n"
			}
		}
	}
	if text == "" {
		return
	}
	fontPath, _, err := preview.ResolveFontFile(seq.Subtitle)
	if err != nil {
		c.Warnings = append(c.Warnings, "субтитры: нет пригодного шрифта — "+err.Error())
		return
	}
	if miss, err := subtitles.MissingGlyphsIn(text, fontPath, preview.FallbackFontFile(fontPath)); err == nil && len(miss) > 0 {
		var runes []string
		for i, r := range miss {
			if i >= 10 {
				break
			}
			runes = append(runes, string(r))
		}
		c.Warnings = append(c.Warnings, "в шрифте нет глифов: "+joinSp(runes))
	}
}

func (c *Check) checkUpscale(seq *projects.Sequence, from, to int64, assets map[string]*store.Asset, ow, oh int) {
	n := 0
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackVideo && tr.Kind != projects.TrackOverlay {
			continue
		}
		for _, cl := range tr.Clips {
			if cl.Kind != projects.ClipVideo && cl.Kind != projects.ClipImage {
				continue
			}
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			if s >= to || s+cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale) <= from {
				continue
			}
			a, ok := assets[cl.AssetID]
			if !ok || a.Width <= 0 {
				continue
			}
			if a.Width < ow/2 || a.Height < oh/2 {
				n++
			}
		}
	}
	if n > 0 {
		c.Warnings = append(c.Warnings, fmt.Sprintf("клипов с сильным апскейлом: %d", n))
	}
}

func (c *Check) checkCPS(seq *projects.Sequence, from, to int64) {
	maxCPS := 20
	if seq.Subtitle != nil && seq.Subtitle.MaxCPS > 0 {
		maxCPS = seq.Subtitle.MaxCPS
	}
	n := 0
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Kind != projects.TrackSubtitle {
			continue
		}
		for _, cl := range tr.Clips {
			dur := cl.Range.Dur.Ticks * 60000 / int64(cl.Range.Dur.Timescale)
			if subtitles.CPS(cl.Text, dur) > float64(maxCPS) {
				n++
			}
		}
	}
	if n > 0 {
		c.Warnings = append(c.Warnings, fmt.Sprintf("реплик быстрее %d зн/с: %d", maxCPS, n))
	}
}

// missingFiles собирает имена недоступных исходников диапазона.
func missingFiles(doc *projects.Document, seq *projects.Sequence, from, to int64, assets map[string]*store.Asset) []string {
	seen := map[string]bool{}
	var out []string
	_ = doc
	for i := range seq.Tracks {
		for _, cl := range seq.Tracks[i].Clips {
			if cl.AssetID == "" || seen[cl.AssetID] {
				continue
			}
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			e := s + cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale)
			if e <= from || s >= to {
				continue
			}
			seen[cl.AssetID] = true
			a, ok := assets[cl.AssetID]
			if !ok {
				out = append(out, cl.Name+" (нет в библиотеке)")
				continue
			}
			if _, err := os.Stat(a.Path); err != nil {
				out = append(out, a.Name)
			}
		}
	}
	return out
}

func humanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const u = 1024
	if n < u {
		return fmt.Sprintf("%d Б", n)
	}
	div, exp := int64(u), 0
	for n/div >= u && exp < 3 {
		div *= u
		exp++
	}
	return fmt.Sprintf("%.1f %s", float64(n)/float64(div), []string{"КБ", "МБ", "ГБ", "ТБ"}[exp])
}

func joinSp(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += " "
		}
		out += s
	}
	return out
}
