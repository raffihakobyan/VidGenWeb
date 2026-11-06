package exporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"vidgen-web/internal/media"
	"vidgen-web/internal/preview"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
)

// Request — параметры экспорта.
type Request struct {
	Doc      *projects.Document
	Seq      *projects.Sequence
	Preset   *Preset
	From, To int64
	OutPath  string
	Title    string
	Cover    bool
	CoverAt  int64 // тики; <0 — середина
	Assets   map[string]*store.Asset
	FFmpeg   string
	TmpDir   string
}

// Export рендерит файл: замер loudnorm → рендер → обложка → метаданные.
// Всегда из оригиналов, детерминированно (threads=1, bitexact).
func Export(ctx context.Context, req *Request, progress func(float64)) ([]string, error) {
	var warnings []string
	p := req.Preset
	w, h := outDims(req.Doc, p)
	fps := req.Doc.Project.FPS
	if fps <= 0 {
		fps = 30
	}
	hasAudio := rangeHasAudio(req.Seq, req.From, req.To, req.Assets)
	// Замер громкости (dual-pass), если нужна нормализация и есть звук.
	var measured preview.Measured
	needLoud := !p.LufsOff && hasAudio && p.AudioCodec != "none"
	if needLoud {
		m, warns, err := measure(ctx, req)
		warnings = append(warnings, warns...)
		switch {
		case errors.Is(err, errNoAudio):
			// В графе звука не оказалось (все исходники без звуковой дорожки).
			hasAudio, needLoud = false, false
		case err != nil:
			return warnings, err
		case m.Silent():
			// Цифровая тишина: мерить нечего, loudnorm отдаёт бесконечности
			// и второй проход падал на «offset out of range».
			needLoud = false
			warnings = append(warnings, "звук в диапазоне — тишина, нормализация громкости пропущена")
		default:
			measured = m
		}
	}
	// Граф.
	// Кадр композиции — кадр пресета: трансформы клипов — правила вписывания
	// (§4.2), под другие пропорции композиция пересчитывается. Раньше от
	// пресета бралась только ширина, и «Shorts» из проекта 16:9 выходил 1080×606.
	spec := preview.Spec{
		Width: w, Height: h, FPS: fps,
		From: req.From, To: req.To, OutW: w, WithAudio: hasAudio && p.AudioCodec != "",
		UseProxy: false, Assets: req.Assets, TmpDir: req.TmpDir,
		Background: req.Doc.Project.Background,
	}
	if p.VideoCodec == "none" {
		spec.NoVideo = true
	}
	if p.LufsOff || !hasAudio || !needLoud {
		spec.Loud = &preview.LoudSpec{Mode: "off"}
	} else if needLoud {
		spec.Loud = &preview.LoudSpec{Mode: "dual", Target: p.LufsTarget, Measured: measured}
	}
	g, err := preview.Build(req.Doc, req.Seq, spec)
	if err != nil {
		return warnings, err
	}
	warnings = append(warnings, g.Warnings...)
	script := filepath.Join(req.TmpDir, "graph.txt")
	if err := os.WriteFile(script, []byte(g.Filter), 0o644); err != nil {
		return warnings, err
	}
	var args []string
	for _, in := range g.Inputs {
		args = append(args, in.Args...)
		args = append(args, "-i", in.File)
	}
	args = append(args, media.FilterScriptArgs(req.FFmpeg, script)...)
	if g.VOut != "" {
		args = append(args, "-map", "["+g.VOut+"]")
	}
	if g.AOut != "" {
		args = append(args, "-map", "["+g.AOut+"]")
	}
	args = append(args, videoArgs(p, w, h, fps)...)
	args = append(args, audioArgs(p)...)
	// Детерминизм (§24): один поток кодирования + точные заголовки.
	args = append(args, "-threads", "1", "-fflags", "+bitexact")
	for k, v := range metadata(req, p) {
		args = append(args, "-metadata", k+"="+v)
	}
	args = append(args, "-t", fmtFloat(g.DurSec+0.5), "-y", req.OutPath)
	live := func(f float64) {
		if progress != nil {
			progress(0.1 + f*0.85)
		}
	}
	if err := media.RunFFmpegLive(ctx, req.FFmpeg, req.TmpDir, args, g.DurSec, live); err != nil {
		return warnings, fmt.Errorf("рендер: %w", err)
	}
	// Обложка: кадр + attached_pic + отдельный файл.
	if req.Cover && g.VOut != "" {
		if err := muxCover(ctx, req, w); err != nil {
			warnings = append(warnings, "обложка: "+err.Error())
		}
	}
	if progress != nil {
		progress(1)
	}
	return warnings, nil
}

// videoArgs — видеокодек пресетa.
func videoArgs(p *Preset, w, h, fps int) []string {
	switch p.VideoCodec {
	case "none":
		return []string{"-vn"}
	case "prores":
		return []string{"-c:v", "prores_ks", "-profile:v", "3", "-pix_fmt", "yuv422p10le"}
	case "hevc":
		br := p.Bitrate(w, h, fps)
		return []string{"-c:v", "libx265", "-preset", "medium",
			"-b:v", fmt.Sprintf("%dk", br/1000),
			"-maxrate", fmt.Sprintf("%dk", br*3/2/1000),
			"-bufsize", fmt.Sprintf("%dk", br*2/1000),
			"-pix_fmt", "yuv420p", "-tag:v", "hvc1"}
	default: // h264
		br := p.Bitrate(w, h, fps)
		return []string{"-c:v", "libx264", "-preset", "slow",
			"-b:v", fmt.Sprintf("%dk", br/1000),
			"-maxrate", fmt.Sprintf("%dk", br*3/2/1000),
			"-bufsize", fmt.Sprintf("%dk", br*2/1000),
			"-pix_fmt", "yuv420p", "-movflags", "+faststart"}
	}
}

// audioArgs — звук пресетa (AAC 192/48к стерео; мастер — PCM).
func audioArgs(p *Preset) []string {
	switch p.AudioCodec {
	case "pcm":
		return []string{"-c:a", "pcm_s16le", "-ar", "48000", "-ac", "2"}
	default:
		return []string{"-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2"}
	}
}

// measure выполняет первый проход loudnorm (только звук).
func measure(ctx context.Context, req *Request) (preview.Measured, []string, error) {
	var m preview.Measured
	fps := req.Doc.Project.FPS
	if fps <= 0 {
		fps = 30
	}
	spec := preview.Spec{
		Width: req.Doc.Project.Width, Height: req.Doc.Project.Height, FPS: fps,
		From: req.From, To: req.To, WithAudio: true, NoVideo: true,
		UseProxy: false, Assets: req.Assets, TmpDir: req.TmpDir,
		Loud: &preview.LoudSpec{Mode: "measure", Target: req.Preset.LufsTarget},
	}
	g, err := preview.Build(req.Doc, req.Seq, spec)
	if err != nil {
		return m, nil, err
	}
	if g.AOut == "" {
		return m, nil, errNoAudio
	}
	script := filepath.Join(req.TmpDir, "measure.txt")
	if err := os.WriteFile(script, []byte(g.Filter), 0o644); err != nil {
		return m, nil, err
	}
	ffmpeg := req.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	var args []string
	for _, in := range g.Inputs {
		args = append(args, in.Args...)
		args = append(args, "-i", in.File)
	}
	args = append(args, media.FilterScriptArgs(ffmpeg, script)...)
	args = append(args, "-map", "["+g.AOut+"]", "-f", "null", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, append([]string{"-y", "-v", "info"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return m, g.Warnings, fmt.Errorf("замер громкости: %w", err)
	}
	// JSON печатается в конец лога — вырезать {...}.
	s := string(out)
	start := strings.LastIndex(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return m, g.Warnings, fmt.Errorf("loudnorm не вернул JSON")
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &m); err != nil {
		return m, g.Warnings, fmt.Errorf("разобрать замер: %w", err)
	}
	return m, g.Warnings, nil
}

// muxCover вжигает обложку attached_pic + кладёт рядом PNG.
func muxCover(ctx context.Context, req *Request, outW int) error {
	at := req.CoverAt
	if at < 0 {
		at = (req.From + req.To) / 2
	}
	// Обложка — в кадре пресета, как и сам ролик.
	doc := *req.Doc
	if w, h := outDims(req.Doc, req.Preset); w > 0 && h > 0 {
		doc.Project.Width, doc.Project.Height = w, h
	}
	jpg, _, err := preview.RenderFrame(ctx, req.FFmpeg, &doc, req.Seq, at, outW,
		req.Assets, false, req.TmpDir)
	if err != nil {
		return err
	}
	coverPath := strings.TrimSuffix(req.OutPath, filepath.Ext(req.OutPath)) + "-cover.jpg"
	if err := os.WriteFile(coverPath, jpg, 0o644); err != nil {
		return err
	}
	// Ремукс с attached_pic.
	tmp := req.OutPath + ".covermux." + req.Preset.Container
	ffmpeg := req.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	args := []string{"-y", "-v", "error", "-i", req.OutPath, "-i", coverPath,
		"-map", "0", "-map", "1", "-c", "copy",
		"-disposition:v:1", "attached_pic", "-threads", "1", "-fflags", "+bitexact", tmp}
	if err := media.RunFFmpeg(ctx, ffmpeg, req.TmpDir, args, 0, nil); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("вложить обложку: %w", err)
	}
	return os.Rename(tmp, req.OutPath)
}

// metadata собирает теги файла (с атрибуцией, §13/§15).
func metadata(req *Request, p *Preset) map[string]string {
	m := map[string]string{}
	if req.Title != "" {
		m["title"] = req.Title
	}
	m["comment"] = attribution(req)
	m["encoder"] = "VidGen Web"
	_ = p
	return m
}

// attribution строит строку источников использованных ассетов.
func attribution(req *Request) string {
	seen := map[string]bool{}
	var parts []string
	for i := range req.Seq.Tracks {
		for _, cl := range req.Seq.Tracks[i].Clips {
			if cl.AssetID == "" || seen[cl.AssetID] {
				continue
			}
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			e := s + cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale)
			if e <= req.From || s >= req.To {
				continue
			}
			seen[cl.AssetID] = true
			a, ok := req.Assets[cl.AssetID]
			if !ok {
				continue
			}
			if a.Source == "" && a.Author == "" && a.License == "" {
				continue
			}
			bit := a.Name
			if a.Author != "" {
				bit += " — " + a.Author
			}
			if a.License != "" {
				bit += " (" + a.License + ")"
			}
			if a.Source != "" {
				bit += " [" + a.Source + "]"
			}
			parts = append(parts, bit)
		}
	}
	if len(parts) == 0 {
		return "Made with VidGen Web"
	}
	return "Sources: " + strings.Join(parts, "; ")
}

// rangeHasAudio проверяет звук в диапазоне.
// errNoAudio — в диапазоне нет ни одного звучащего потока.
var errNoAudio = errors.New("нет звука для замера")

// rangeHasAudio — есть ли в диапазоне клип со звуком. Видеоклип считается,
// только если у его исходника есть звуковая дорожка.
func rangeHasAudio(seq *projects.Sequence, from, to int64, assets map[string]*store.Asset) bool {
	for i := range seq.Tracks {
		tr := &seq.Tracks[i]
		if tr.Muted {
			continue
		}
		if tr.Kind != "audio" && tr.Kind != "video" && tr.Kind != "overlay" {
			continue
		}
		for _, cl := range tr.Clips {
			if cl.Kind != "audio" && cl.Kind != "video" {
				continue
			}
			if a, ok := assets[cl.AssetID]; ok && !a.HasAudio {
				continue
			}
			s := cl.Range.Start.Ticks * 60000 / int64(cl.Range.Start.Timescale)
			e := s + cl.Range.Dur.Ticks*60000/int64(cl.Range.Dur.Timescale)
			if e > from && s < to {
				return true
			}
		}
	}
	return false
}

func fmtFloat(f float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}
