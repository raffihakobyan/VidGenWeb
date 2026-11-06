package fx

import (
	"strings"
	"testing"
)

func TestAllEffectsProduceFilters(t *testing.T) {
	for _, id := range List() {
		f, ok := VideoFilter(id, nil)
		if !ok || f == "" {
			t.Fatalf("эффект %s: пусто", id)
		}
		if strings.ContainsAny(f, "[];") {
			t.Fatalf("эффект %s: цепочка не должна содержать ветвлений: %s", id, f)
		}
	}
}

func TestUnknownSkipped(t *testing.T) {
	if _, ok := VideoFilter("nope", nil); ok {
		t.Fatal("неизвестный эффект должен пропускаться")
	}
	if c := Chain([]string{"mono", "nope", "blur"}, nil, 1); !strings.Contains(c, "hue=s=0") ||
		!strings.Contains(c, "gblur") || strings.Contains(c, "nope") {
		t.Fatalf("chain: %s", c)
	}
}

func TestClamping(t *testing.T) {
	f, _ := VideoFilter("blur", map[string]float64{"radius": 999})
	if !strings.Contains(f, "sigma=10") {
		t.Fatalf("clamp: %s", f)
	}
}

// Радиусы и размеры заданы в пикселях кадра проекта: в превью вдвое меньше
// кадра сила размытия тоже вдвое меньше — картинка та же, что в экспорте.
func TestPixelParamsFollowOutputSize(t *testing.T) {
	for id, want := range map[string][2]string{
		"blur":      {"gblur=sigma=2.5", "gblur=sigma=1.25"},
		"pixelate":  {"pixelize=w=16:h=16", "pixelize=w=8:h=8"},
		"chromatic": {"rgbashift=rh=-3:bh=3", "rgbashift=rh=-2:bh=2"},
	} {
		full, _ := VideoFilterAt(id, nil, 1)
		half, _ := VideoFilterAt(id, nil, 0.5)
		if full != want[0] || half != want[1] {
			t.Errorf("%s: %q и %q, ждали %q и %q", id, full, half, want[0], want[1])
		}
	}
	// Мелкое превью не должно ронять pixelize нулевым размером.
	if f, _ := VideoFilterAt("pixelate", map[string]float64{"size": 2}, 0.1); f != "pixelize=w=2:h=2" {
		t.Errorf("pixelate в мелком кадре: %s", f)
	}
	if f, _ := VideoFilterAt("blur", nil, 0); f != "gblur=sigma=2.5" {
		t.Errorf("k=0 читается как 1: %s", f)
	}
}

func TestTransitionsKnown(t *testing.T) {
	for _, tr := range []string{"dissolve", "fade", "wipe", "slide", "push", "zoom", "blur"} {
		if !ValidTransition(tr) {
			t.Fatalf("переход %s неизвестен", tr)
		}
	}
	if ValidTransition("page-curl") {
		t.Fatal("page-curl должен быть неизвестен")
	}
}
