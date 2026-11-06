package preview

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"vidgen-web/internal/fx"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
	"vidgen-web/internal/timeline"
)

// composeDoc: красная картинка A[0..2с] и синяя B[2..4с] на одной дорожке.
// Сам делает исходники через ffmpeg, поэтому не зависит от внешних файлов.
func composeDoc(t *testing.T) (*projects.Document, map[string]*store.Asset) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("нет ffmpeg")
	}
	dir := t.TempDir()
	assets := map[string]*store.Asset{}
	for id, color := range map[string]string{"red": "red", "blue": "blue"} {
		path := filepath.Join(dir, id+".png")
		if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i",
			"color=c="+color+":s=64x48", "-frames:v", "1", path).CombinedOutput(); err != nil {
			t.Fatalf("исходник %s: %s %s", id, err, out)
		}
		assets[id] = &store.Asset{ID: id, Path: path, Kind: "image", HasVideo: true}
	}
	doc := projects.NewDocument("p", "t", 64, 48, 30)
	mk := func(id, asset string, start int64) projects.Clip {
		return projects.Clip{ID: id, Kind: projects.ClipImage, Name: id,
			Range:    timeline.Range{Start: T(start), Dur: T(120000)},
			SourceIn: T(0), Speed: "1/1", AssetID: asset,
			Transform: projects.Transform{Fit: projects.FitAuto, Anchor: [2]int{1, 1},
				Offset: [2]string{"0/1", "0/1"}, Scale: "1/1"},
			Opacity: 1, Gain: 1}
	}
	doc.Sequences[0].Tracks[0].Clips = []projects.Clip{mk("A", "red", 0), mk("B", "blue", 120000)}
	return doc, assets
}

// frameRGB — цвет центра кадра на тике.
func frameRGB(t *testing.T, doc *projects.Document, assets map[string]*store.Asset, tick int64) (r, g, b int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	jpg, warns, err := RenderFrame(ctx, "", doc, &doc.Sequences[0], tick, 64, assets, false, t.TempDir())
	if err != nil {
		t.Fatalf("кадр на %d: %s (warn: %v)", tick, err, warns)
	}
	return centerRGB(t, jpg)
}

func centerRGB(t *testing.T, jpg []byte) (r, g, b int) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("не JPEG: %s", err)
	}
	bd := img.Bounds()
	cr, cg, cb, _ := img.At(bd.Dx()/2, bd.Dy()/2).RGBA()
	return int(cr >> 8), int(cg >> 8), int(cb >> 8)
}

// Второй клип дорожки виден в своё время и в сегменте, и покадрово.
// Раньше поток клипа не сдвигался на своё место: сегмент показывал его
// со сдвигом кадров и дальше чёрное — и в превью, и в экспорте.
func TestComposeSecondClip(t *testing.T) {
	doc, assets := composeDoc(t)
	if r, _, b := frameRGB(t, doc, assets, 60000); r < 180 || b > 80 {
		t.Fatalf("1с должна быть красной: r=%d b=%d", r, b)
	}
	if r, _, b := frameRGB(t, doc, assets, 180000); b < 180 || r > 80 {
		t.Fatalf("3с должна быть синей: r=%d b=%d", r, b)
	}
	tmp := t.TempDir()
	out := filepath.Join(tmp, "seg.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if _, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
		Width: 64, Height: 48, FPS: 30, From: 0, To: 240000, OutW: 64, Assets: assets, TmpDir: tmp,
	}, out, nil); err != nil {
		t.Fatalf("сегмент: %s", err)
	}
	shot := filepath.Join(tmp, "s.jpg")
	if o, err := exec.Command("ffmpeg", "-v", "error", "-ss", "3", "-i", out, "-frames:v", "1", shot).CombinedOutput(); err != nil {
		t.Fatalf("кадр сегмента: %s %s", err, o)
	}
	jpg, _ := os.ReadFile(shot)
	if r, _, b := centerRGB(t, jpg); b < 180 || r > 80 {
		t.Fatalf("сегмент на 3с должен быть синим: r=%d b=%d", r, b)
	}
}

// Каждый переход собирается и в сегменте через стык, и кадром посреди
// перехода; до и после перехода картинка — чистые клипы.
func TestComposeTransitions(t *testing.T) {
	for _, typ := range []string{"dissolve", "fade", "wipe", "slide", "push", "zoom", "blur"} {
		t.Run(typ, func(t *testing.T) {
			doc, assets := composeDoc(t)
			doc.Sequences[0].Tracks[0].Clips[1].Transition = &projects.Transition{Type: typ, DurTicks: 60000}
			if r, _, b := frameRGB(t, doc, assets, 90000); r < 180 || b > 80 {
				t.Fatalf("до перехода — красный: r=%d b=%d", r, b)
			}
			r, _, b := frameRGB(t, doc, assets, 150000) // середина перехода
			if typ == "dissolve" && (r < 60 || b < 60) {
				t.Fatalf("середина растворения — смесь: r=%d b=%d", r, b)
			}
			if typ == "fade" && (r > 40 || b < 60 || b > 200) {
				t.Fatalf("середина наплыва из чёрного — тёмно-синий: r=%d b=%d", r, b)
			}
			if r, _, b := frameRGB(t, doc, assets, 200000); b < 180 || r > 80 {
				t.Fatalf("после перехода — синий: r=%d b=%d", r, b)
			}
			tmp := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			if _, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
				Width: 64, Height: 48, FPS: 30, From: 90000, To: 200000, OutW: 64, Assets: assets, TmpDir: tmp,
			}, filepath.Join(tmp, "seg.mp4"), nil); err != nil {
				t.Fatalf("сегмент через стык: %s", err)
			}
		})
	}
}

// Кадр посреди фейда получает свою прозрачность, а не «фейд с нуля».
func TestComposeFadeMidpoint(t *testing.T) {
	doc, assets := composeDoc(t)
	c := &doc.Sequences[0].Tracks[0].Clips[0]
	c.FadeInTicks, c.FadeOutTicks = 60000, 60000
	if r, _, _ := frameRGB(t, doc, assets, 30000); r < 90 || r > 170 {
		t.Fatalf("середина появления — полуяркий красный: r=%d", r)
	}
	if r, _, _ := frameRGB(t, doc, assets, 60000); r < 220 {
		t.Fatalf("после появления — полный красный: r=%d", r)
	}
	if r, _, _ := frameRGB(t, doc, assets, 90000); r < 90 || r > 170 {
		t.Fatalf("середина затухания — полуяркий красный: r=%d", r)
	}
}

// Каждый эффект каталога собирается и не меняет размер клипа в кадре
// (угол кадра остаётся закрыт картинкой, а не фоном).
func TestComposeEffects(t *testing.T) {
	for _, id := range fx.List() {
		t.Run(id, func(t *testing.T) {
			doc, assets := composeDoc(t)
			doc.Project.Background = "00FF00" // фон виден, если клип «съёжился»
			doc.Sequences[0].Tracks[0].Clips[0].Effects = []projects.EffectInstance{{Effect: id}}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			jpg, warns, err := RenderFrame(ctx, "", doc, &doc.Sequences[0], 30000, 64, assets, false, t.TempDir())
			if err != nil {
				t.Fatalf("кадр: %s (warn: %v)", err, warns)
			}
			img, err := jpeg.Decode(bytes.NewReader(jpg))
			if err != nil {
				t.Fatal(err)
			}
			bd := img.Bounds()
			for _, p := range [][2]int{{3, 3}, {bd.Dx() - 4, bd.Dy() - 4}} {
				r, g, _, _ := img.At(p[0], p[1]).RGBA()
				if g>>8 > 150 && r>>8 < 100 {
					t.Fatalf("в точке %v виден фон: клип не закрывает кадр", p)
				}
			}
		})
	}
}

// Реплика, начинающаяся не с нуля, видна в сегменте в своё время
// (раньше в сегменте и экспорте она мелькала или не появлялась).
func TestComposeLateSubtitleInSegment(t *testing.T) {
	doc, assets := composeDoc(t)
	doc.Project.Width, doc.Project.Height = 360, 640
	if _, _, err := ResolveFontFile(nil); err != nil {
		t.Skip("нет пригодного шрифта")
	}
	doc.Sequences[0].Tracks[2].Clips = []projects.Clip{{
		ID: "S", Kind: projects.ClipSubtitle, Name: "s", Text: "TEST ТЕСТ",
		Range: timeline.Range{Start: T(150000), Dur: T(60000)}, SourceIn: T(0), Speed: "1/1", Opacity: 1, Gain: 1,
	}}
	tmp := t.TempDir()
	out := filepath.Join(tmp, "seg.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if _, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
		Width: 360, Height: 640, FPS: 30, From: 0, To: 240000, OutW: 360, Assets: assets, TmpDir: tmp,
	}, out, nil); err != nil {
		t.Fatalf("сегмент: %s", err)
	}
	bright := func(sec string) int {
		shot := filepath.Join(tmp, "s"+sec+".jpg")
		if o, err := exec.Command("ffmpeg", "-v", "error", "-y", "-ss", sec, "-i", out, "-frames:v", "1", shot).CombinedOutput(); err != nil {
			t.Fatalf("кадр сегмента: %s %s", err, o)
		}
		raw, _ := os.ReadFile(shot)
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		bd := img.Bounds()
		for y := bd.Dy() / 2; y < bd.Dy(); y++ {
			for x := 0; x < bd.Dx(); x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 200 && g>>8 > 200 && b>>8 > 200 {
					n++
				}
			}
		}
		return n
	}
	if n := bright("3.0"); n < 20 {
		t.Fatalf("на 3.0с реплики не видно (светлых точек: %d)", n)
	}
	if n := bright("3.4"); n < 20 {
		t.Fatalf("на 3.4с реплика уже пропала (светлых точек: %d)", n)
	}
	if n := bright("1.0"); n > 5 {
		t.Fatalf("на 1.0с реплики быть не должно (светлых точек: %d)", n)
	}
}

// Два звуковых клипа встык с фейдами собираются (раньше стык с фейдами
// ронял ffmpeg на acrossfade), и длина звука не укорачивается.
func TestComposeAdjacentAudioFades(t *testing.T) {
	doc, assets := composeDoc(t)
	wav := filepath.Join(t.TempDir(), "tone.wav")
	if o, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=4", wav).CombinedOutput(); err != nil {
		t.Fatalf("тон: %s %s", err, o)
	}
	assets["tone"] = &store.Asset{ID: "tone", Path: wav, Kind: "audio", HasAudio: true, DurTicks: 240000, DurTimescale: 60000}
	mk := func(id string, start int64) projects.Clip {
		return projects.Clip{ID: id, Kind: projects.ClipAudio, Name: id, AssetID: "tone", Speed: "1/1", Opacity: 1, Gain: 1,
			Range: timeline.Range{Start: T(start), Dur: T(120000)}, SourceIn: T(0),
			FadeInTicks: 30000, FadeOutTicks: 30000}
	}
	doc.Sequences[0].Tracks[1].Clips = []projects.Clip{mk("a1", 0), mk("a2", 120000)}
	tmp := t.TempDir()
	out := filepath.Join(tmp, "seg.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if _, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
		Width: 64, Height: 48, FPS: 30, From: 0, To: 240000, OutW: 64, Assets: assets, TmpDir: tmp, WithAudio: true,
	}, out, nil); err != nil {
		t.Fatalf("сегмент со стыком фейдов: %s", err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=duration", "-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	var dur float64
	fmt.Sscanf(string(bytes.TrimSpace(probe)), "%g", &dur)
	if dur < 3.8 {
		t.Fatalf("звук укоротился: %.2fс вместо 4", dur)
	}
}

// Исходник 24 fps в проекте 30 fps: каждый кадр превью получает картинку.
func TestComposeLowFpsSourceNoBlackFrames(t *testing.T) {
	doc, assets := composeDoc(t)
	mp4 := filepath.Join(t.TempDir(), "v24.mp4")
	if o, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=white:s=64x48:r=24:d=2",
		"-pix_fmt", "yuv420p", mp4).CombinedOutput(); err != nil {
		t.Skipf("нет кодировщика для тестового видео: %s %s", err, o)
	}
	assets["v24"] = &store.Asset{ID: "v24", Path: mp4, Kind: "video", HasVideo: true, DurTicks: 120000, DurTimescale: 60000}
	c := &doc.Sequences[0].Tracks[0].Clips[0]
	c.Kind, c.AssetID = projects.ClipVideo, "v24"
	c.Range.Dur = T(90000)
	doc.Sequences[0].Tracks[0].Clips = doc.Sequences[0].Tracks[0].Clips[:1]
	for tick := int64(2000); tick < 62000; tick += 2000 {
		if r, g, b := frameRGB(t, doc, assets, tick); r+g+b < 300 {
			t.Fatalf("кадр на тике %d чёрный (r=%d g=%d b=%d)", tick, r, g, b)
		}
	}
}

// Build не режет длинный диапазон: потолок 10 минут — только у превью.
func TestBuildDoesNotCapRange(t *testing.T) {
	doc, assets := composeDoc(t)
	g, err := Build(doc, &doc.Sequences[0], Spec{Width: 64, Height: 48, FPS: 30,
		From: 0, To: MaxRangeTicks + 60000*60, OutW: 64, Assets: assets, TmpDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if g.DurSec < 659 {
		t.Fatalf("диапазон обрезан: %.0fс", g.DurSec)
	}
}

// Граница клипа не на сетке кадров (5,005 с при 30 к/с — обычное дело: длины
// берутся из файлов) не должна давать пустой кадр на стыке и в конце ролика.
func TestComposeOffGridBoundaries(t *testing.T) {
	for _, kind := range []projects.ClipKind{projects.ClipImage, projects.ClipVideo} {
		for _, startB := range []int64{300300, 301000, 301500, 300000} {
			t.Run(fmt.Sprintf("%s-%d", kind, startB), func(t *testing.T) {
				doc, assets := composeDoc(t)
				if kind == projects.ClipVideo {
					dir := t.TempDir()
					for _, id := range []string{"red", "blue"} {
						mp4 := filepath.Join(dir, id+".mp4")
						if o, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i",
							"color=c="+id+":s=64x48:r=30:d=12", "-pix_fmt", "yuv420p", mp4).CombinedOutput(); err != nil {
							t.Skipf("ffmpeg: %s %s", err, o)
						}
						assets[id] = &store.Asset{ID: id, Path: mp4, Kind: "video", HasVideo: true,
							DurTicks: 720000, DurTimescale: 60000}
					}
				}
				mk := func(id, asset string, start, dur int64) projects.Clip {
					return projects.Clip{ID: id, Kind: kind, Name: id,
						Range:    timeline.Range{Start: T(start), Dur: T(dur)},
						SourceIn: T(0), Speed: "1/1", AssetID: asset,
						Transform: projects.Transform{Fit: projects.FitAuto, Anchor: [2]int{1, 1},
							Offset: [2]string{"0/1", "0/1"}, Scale: "1/1"},
						Opacity: 1, Gain: 1}
				}
				doc.Sequences[0].Tracks[0].Clips = []projects.Clip{
					mk("A", "red", 0, startB), mk("B", "blue", startB, 180000), mk("C", "red", startB+180000, 120000)}
				end := startB + 300000
				tmp := t.TempDir()
				out := filepath.Join(tmp, "seg.mp4")
				ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
				defer cancel()
				if _, err := RenderMP4(ctx, "", doc, &doc.Sequences[0], Spec{
					Width: 64, Height: 48, FPS: 30, From: 0, To: end, OutW: 64, Assets: assets, TmpDir: tmp,
				}, out, nil); err != nil {
					t.Fatalf("сегмент: %s", err)
				}
				raw, err := exec.Command("ffmpeg", "-v", "error", "-i", out, "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				const fs = 64 * 48 * 3
				n := len(raw) / fs
				if n == 0 {
					t.Fatal("в сегменте нет кадров")
				}
				for i := 0; i < n; i++ {
					p := i*fs + (24*64+32)*3
					r, b := int(raw[p]), int(raw[p+2])
					// Кадр i стоит на i/30 с и показывает клип, в чьё время попадает.
					tick := int64(i) * 2000
					want := "red"
					if tick >= startB && tick < startB+180000 {
						want = "blue"
					}
					got := "пусто"
					switch {
					case r > 150 && b < 100:
						got = "red"
					case b > 150 && r < 100:
						got = "blue"
					}
					if got != want {
						t.Fatalf("кадр %d (%.3f с): %s, ждали %s", i, float64(i)/30, got, want)
					}
				}
			})
		}
	}
}
