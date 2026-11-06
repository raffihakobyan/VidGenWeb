package preview

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/timeline"
)

// realDoc: 4-секундный ролик 640x480: A[0..2] + B[2..4] с растворением,
// моно-эффект на B, реплика-субтитр, огибающая на звуке.
func realDoc() *projects.Document {
	doc := projects.NewDocument("p", "t", 640, 480, 30)
	seq := &doc.Sequences[0]
	mk := func(id, name string, start, dur int64) projects.Clip {
		return projects.Clip{ID: id, Kind: projects.ClipVideo, Name: name,
			Range:    timeline.Range{Start: T(start), Dur: T(dur)},
			SourceIn: T(0), Speed: "1/1", AssetID: "a1",
			Transform: projects.Transform{Fit: projects.FitAuto, Anchor: [2]int{1, 1},
				Offset: [2]string{"0/1", "0/1"}, Scale: "1/1"},
			Opacity: 1, Gain: 1}
	}
	a := mk("A", "A", 0, 120000)
	b := mk("B", "B", 120000, 120000)
	b.Transition = &projects.Transition{Type: "dissolve", DurTicks: 30000}
	b.Effects = []projects.EffectInstance{{Effect: "mono"}}
	seq.Tracks[0].Clips = []projects.Clip{a, b}
	seq.Tracks[1].Clips = []projects.Clip{{
		ID: "M", Kind: projects.ClipAudio, Name: "M",
		Range:    timeline.Range{Start: T(0), Dur: T(240000)},
		SourceIn: T(0), Speed: "1/1", AssetID: "a1", Opacity: 1, Gain: 1,
		Envelope: []projects.EnvelopePoint{{At: T(0), Value: 1}, {At: T(240000), Value: 0.5}},
	}}
	seq.Tracks[2].Clips = []projects.Clip{{
		ID: "S", Kind: projects.ClipSubtitle, Name: "s", Text: "Բարև Привет Hello",
		Range:    timeline.Range{Start: T(30000), Dur: T(60000)},
		SourceIn: T(0), Speed: "1/1", Opacity: 1, Gain: 1,
	}}
	return doc
}

func realAssets(t *testing.T) map[string]*store.Asset {
	t.Helper()
	path := "/tmp/vg-media/test.mp4"
	if _, err := os.Stat(path); err != nil {
		t.Skip("нет тестового файла /tmp/vg-media/test.mp4")
	}
	return map[string]*store.Asset{
		"a1": {ID: "a1", Path: path, Kind: "video", HasVideo: true, HasAudio: true,
			DurTicks: 120000, DurTimescale: 60000},
	}
}

func TestRealFrame(t *testing.T) {
	assets := realAssets(t)
	doc := realDoc()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	jpg, warns, err := RenderFrame(ctx, "", doc, &doc.Sequences[0], 60000, 320, assets, false, t.TempDir())
	if err != nil {
		t.Fatalf("кадр: %s (warn: %v)", err, warns)
	}
	if len(jpg) < 1000 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Fatalf("не JPEG: %d байт", len(jpg))
	}
	t.Logf("кадр: %d байт, warn=%v", len(jpg), warns)
}

func TestRealSegment(t *testing.T) {
	assets := realAssets(t)
	doc := realDoc()
	tmp := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	out := tmp + "/seg.mp4"
	g, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
		Width: 640, Height: 480, FPS: 30, From: 0, To: 240000,
		OutW: 320, Assets: assets, TmpDir: tmp,
	}, out, nil)
	if err != nil {
		t.Fatalf("сегмент: %s", err)
	}
	st, err := os.Stat(out)
	if err != nil || st.Size() < 10000 {
		t.Fatalf("выход: %v", err)
	}
	probe, _ := exec.Command("ffprobe", "-v", "error", "-show_entries",
		"stream=codec_type,width,height", "-show_entries", "format=duration",
		"-of", "csv", out).CombinedOutput()
	t.Logf("сегмент: %d байт\n%s\nwarn=%v", st.Size(), probe, g.Warnings)
}
