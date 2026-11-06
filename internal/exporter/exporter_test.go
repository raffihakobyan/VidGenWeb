package exporter

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/timeline"
)

func TestBitrate(t *testing.T) {
	shorts := ByID("shorts")
	// 1080*1920*30*0.2 = 12_441_600
	if br := shorts.Bitrate(1080, 1920, 30); br != 12_441_600 {
		t.Fatalf("shorts br=%d", br)
	}
	u4k := ByID("youtube4k")
	// 3840*2160*30*0.2*0.6 = 29_859_840
	if br := u4k.Bitrate(3840, 2160, 30); br != 29_859_840 {
		t.Fatalf("4k br=%d", br)
	}
	if ByID("master").Bitrate(1920, 1080, 30) != 0 {
		t.Fatal("prores без битрейта")
	}
	if ByID("nope") != nil {
		t.Fatal("неизвестный пресет")
	}
	// Пол.
	tiny := &Preset{ID: "t", VideoCodec: "h264", PixelBase: 0.2}
	if br := tiny.Bitrate(16, 16, 1); br != BitrateFloor {
		t.Fatalf("floor=%d", br)
	}
}

func testDoc(t *testing.T) (*projects.Document, *projects.Sequence, map[string]*store.Asset) {
	t.Helper()
	mp4 := filepath.Join(t.TempDir(), "test.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=1:size=640x480:rate=30",
		"-pix_fmt", "yuv420p", mp4)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg fixture: %v %s", err, out)
	}
	doc := projects.NewDocument("p", "t", 640, 480, 30)
	seq := &doc.Sequences[0]
	seq.Tracks[0].Clips = []projects.Clip{{
		ID: "A", Kind: projects.ClipVideo, Name: "A",
		Range:    timeline.Range{Start: timeline.At(0, 60000), Dur: timeline.At(120000, 60000)},
		SourceIn: timeline.At(0, 60000), Speed: "1/1", AssetID: "a1", Opacity: 1, Gain: 1,
	}}
	assets := map[string]*store.Asset{
		"a1": {ID: "a1", Path: mp4, Name: "t.mp4",
			Width: 640, Height: 480, HasVideo: true},
	}
	return doc, seq, assets
}

func TestPreflightLimit(t *testing.T) {
	doc, seq, assets := testDoc(t)
	p := ByID("shorts")
	c := Preflight(doc, seq, p, 0, 120000, assets, t.TempDir()+"/o.mp4")
	if !c.OK {
		t.Fatalf("errors: %v", c.Errors)
	}
	if c.DurSec != 2 || c.SizeBytes <= 0 {
		t.Fatalf("оценка: %+v", c)
	}
	// Превышение лимита.
	p2 := *p
	p2.LimitSec = 1
	c2 := Preflight(doc, seq, &p2, 0, 120000, assets, t.TempDir()+"/o.mp4")
	if c2.OK {
		t.Fatal("лимит должен ругаться")
	}
}

func TestPreflightMissing(t *testing.T) {
	doc, seq, _ := testDoc(t)
	p := ByID("shorts")
	c := Preflight(doc, seq, p, 0, 120000, map[string]*store.Asset{}, t.TempDir()+"/o.mp4")
	if c.OK || len(c.Errors) == 0 {
		t.Fatalf("пропажа должна быть ошибкой: %+v", c)
	}
}

func TestPreflightUpscale(t *testing.T) {
	doc, seq, assets := testDoc(t)
	assets["a1"].Width, assets["a1"].Height = 100, 100
	p := ByID("youtube4k")
	c := Preflight(doc, seq, p, 0, 120000, assets, t.TempDir()+"/o.mp4")
	if !c.OK {
		t.Fatalf("апскейл — предупреждение, не ошибка: %v", c.Errors)
	}
	found := false
	for _, w := range c.Warnings {
		if contains(w, "апскейл") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings: %v", c.Warnings)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// Проект без звука и с другими пропорциями экспортируется в кадре пресета:
// раньше экспорт падал на «нет звука для замера», а высота пресета игнорировалась.
func TestExportSilentInPresetFrame(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("нет ffmpeg")
	}
	dir := t.TempDir()
	png := filepath.Join(dir, "red.png")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=red:s=64x48",
		"-frames:v", "1", png).CombinedOutput(); err != nil {
		t.Fatalf("исходник: %s %s", err, out)
	}
	doc := projects.NewDocument("p", "t", 640, 360, 30)
	doc.Sequences[0].Tracks[0].Clips = []projects.Clip{{
		ID: "A", Kind: projects.ClipImage, Name: "A", AssetID: "red", Speed: "1/1", Opacity: 1, Gain: 1,
		Range: timeline.Range{Start: timeline.At(0, 60000), Dur: timeline.At(60000, 60000)}, SourceIn: timeline.At(0, 60000),
		Transform: projects.Transform{Fit: projects.FitAuto, Anchor: [2]int{1, 1}, Offset: [2]string{"0/1", "0/1"}, Scale: "1/1"},
	}}
	var preset *Preset
	for i := range Presets {
		if Presets[i].ID == "shorts" {
			preset = &Presets[i]
		}
	}
	out := filepath.Join(dir, "o.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	if _, err := Export(ctx, &Request{Doc: doc, Seq: &doc.Sequences[0], Preset: preset, From: 0, To: 60000,
		OutPath: out, Assets: map[string]*store.Asset{"red": {ID: "red", Path: png, Kind: "image", HasVideo: true}},
		TmpDir: dir}, nil); err != nil {
		t.Fatalf("экспорт без звука: %s", err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height", "-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(probe)); got != "1080,1920" {
		t.Fatalf("кадр экспорта %s, ждали 1080,1920", got)
	}
}
