package preview

import (
	"strings"
	"testing"

	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/timeline"
)

func T(ticks int64) timeline.Time { return timeline.At(ticks, 60000) }

func testDoc() *projects.Document {
	doc := projects.NewDocument("p", "t", 1080, 1920, 30)
	seq := &doc.Sequences[0]
	seq.Tracks[0].Clips = []projects.Clip{{
		ID: "A", Kind: projects.ClipVideo, Name: "A",
		Range:    timeline.Range{Start: T(0), Dur: T(120000)},
		SourceIn: T(0), Speed: "1/1", AssetID: "a1",
		Transform: projects.Transform{Fit: projects.FitAuto, Anchor: [2]int{1, 1},
			Offset: [2]string{"0/1", "0/1"}, Scale: "1/1"},
		Opacity: 1, Gain: 1,
	}}
	seq.Tracks[1].Clips = []projects.Clip{{
		ID: "M", Kind: projects.ClipAudio, Name: "M",
		Range:    timeline.Range{Start: T(0), Dur: T(120000)},
		SourceIn: T(0), Speed: "1/1", AssetID: "a1",
		Opacity: 1, Gain: 1,
		Envelope: []projects.EnvelopePoint{{At: T(0), Value: 1}, {At: T(120000), Value: 0.5}},
	}}
	return doc
}

func TestEnvelopeExpr(t *testing.T) {
	if e := EnvelopeExpr(nil, 0); e != "" {
		t.Fatalf("пустая: %q", e)
	}
	pts := []projects.EnvelopePoint{{At: T(0), Value: 1}, {At: T(60000), Value: 0.5}}
	e := EnvelopeExpr(pts, 0)
	if !strings.Contains(e, "clip(t,0,1)") || !strings.Contains(e, "1-0.5") && !strings.Contains(e, "-0.5") {
		t.Fatalf("expr: %q", e)
	}
	e2 := EnvelopeExpr(pts, 0.5)
	if !strings.Contains(e2, "(t+0.5)") {
		t.Fatalf("сдвиг: %q", e2)
	}
}

func TestBuildVideoGraph(t *testing.T) {
	doc := testDoc()
	assets := map[string]*store.Asset{
		"a1": {ID: "a1", Path: "/tmp/nonexistent.mp4", HasVideo: true, HasAudio: true,
			DurTicks: 120000, DurTimescale: 60000},
	}
	g, err := Build(doc, &doc.Sequences[0], Spec{
		Width: 1080, Height: 1920, FPS: 30, From: 0, To: 120000,
		OutW: 540, WithAudio: false, Assets: assets, TmpDir: t.TempDir(),
	})
	// Файла нет — клип пропускается с предупреждением, граф строится.
	if err != nil {
		t.Fatalf("build: %s", err)
	}
	if len(g.Warnings) == 0 {
		t.Fatal("ждали предупреждение о недоступном файле")
	}
	if !strings.Contains(g.Filter, "color=c=black") || !strings.Contains(g.Filter, "format=yuv420p[vout]") {
		t.Fatalf("граф:\n%s", g.Filter)
	}
	if g.W != 540 || g.H != 960 {
		t.Fatalf("размеры: %dx%d", g.W, g.H)
	}
}

func TestBuildEmptyRange(t *testing.T) {
	doc := testDoc()
	g, err := Build(doc, &doc.Sequences[0], Spec{
		Width: 1080, Height: 1920, FPS: 30, From: 600000, To: 660000,
		Assets: map[string]*store.Asset{}, TmpDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Пустое окно — только база.
	if strings.Contains(g.Filter, "overlay=") {
		t.Fatalf("лишние оверлеи:\n%s", g.Filter)
	}
}

func TestCacheKeyStable(t *testing.T) {
	a := CacheKey([]byte("doc"), "s", 0, 100, 540, true)
	b := CacheKey([]byte("doc"), "s", 0, 100, 540, true)
	c := CacheKey([]byte("doc2"), "s", 0, 100, 540, true)
	if a != b || a == c {
		t.Fatal("ключи нестабильны")
	}
}

func TestBuildBackground(t *testing.T) {
	doc := testDoc()
	doc.Project.Background = "112233"
	assets := map[string]*store.Asset{}
	g, err := Build(doc, &doc.Sequences[0], Spec{
		Width: 1080, Height: 1920, FPS: 30, From: 0, To: 120000,
		OutW: 540, Assets: assets, TmpDir: t.TempDir(), Background: "112233",
	})
	if err != nil {
		t.Fatalf("build: %s", err)
	}
	if !strings.Contains(g.Filter, "color=c=0x112233") {
		t.Fatalf("граф:\n%s", g.Filter)
	}
	// Мусор — чёрный.
	g2, err := Build(doc, &doc.Sequences[0], Spec{
		Width: 1080, Height: 1920, FPS: 30, From: 0, To: 120000,
		OutW: 540, Assets: assets, TmpDir: t.TempDir(), Background: "zzz",
	})
	if err != nil {
		t.Fatalf("build: %s", err)
	}
	if !strings.Contains(g2.Filter, "color=c=black") || strings.Contains(g2.Filter, "zzz") {
		t.Fatalf("граф:\n%s", g2.Filter)
	}
}
