// Package fx — каталог эффектов и переходов (§16).
// Эффект — декларативный дескриптор (id + числа); здесь — таблица
// соответствия дескриптор → ffmpeg-фильтры. Неизвестный дескриптор
// пропускается без поломки (второй возврат false).
//
// Примечание: превью рендерит бэкенд (эффекты запекаются в кадр),
// отдельной CSS/Canvas-таблицы фронту не нужно.
package fx

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Param — числовой параметр эффекта.
type Param struct {
	Name              string
	Default, Min, Max float64
}

// Effect — запись каталога. Filter получает числа эффекта и множитель
// пикселей k: радиусы и размеры заданы в пикселях кадра проекта, а рисуем и
// в уменьшенное превью, и в экспорт другого размера — без k размытие в
// превью 540p было вдвое сильнее, чем в готовом 1080p.
type Effect struct {
	ID     string
	Params []Param
	Filter func(p map[string]float64, k float64) string
}

func num(p map[string]float64, e Effect, name string) float64 {
	for _, d := range e.Params {
		if d.Name == name {
			v, ok := p[name]
			if !ok {
				return d.Default
			}
			if v < d.Min {
				v = d.Min
			}
			if v > d.Max {
				v = d.Max
			}
			return v
		}
	}
	return 0
}

var (
	catalog = map[string]Effect{}
	order   []string // порядок регистрации — он же порядок в интерфейсе
)

func reg(e Effect) {
	catalog[e.ID] = e
	order = append(order, e.ID)
}

func init() {
	reg(Effect{ID: "mono", Filter: func(map[string]float64, float64) string { return "hue=s=0" }})
	reg(Effect{ID: "sepia", Filter: func(map[string]float64, float64) string {
		return "colorchannelmixer=.393:.769:.189:0:.349:.686:.168:0:.272:.534:.131"
	}})
	reg(Effect{ID: "vintage", Filter: func(map[string]float64, float64) string {
		return "curves=vintage,vignette=angle=PI/6"
	}})
	reg(Effect{ID: "cinematic", Filter: func(map[string]float64, float64) string {
		return "colorbalance=rs=-0.1:gs=0.05:bs=0.15:rm=-0.05:bm=0.1,eq=contrast=1.1:saturation=1.15,vignette=angle=PI/6"
	}})
	reg(Effect{ID: "warmth",
		Params: []Param{{"amount", 0.5, 0, 1}},
		Filter: func(p map[string]float64, k float64) string {
			a := num(p, catalog["warmth"], "amount") * 0.3
			return fmt.Sprintf("colorbalance=rs=%g:gs=%g:bs=%g", a, a*0.5, -a)
		}})
	reg(Effect{ID: "blur",
		Params: []Param{{"radius", 5, 0, 20}},
		Filter: func(p map[string]float64, k float64) string {
			return fmt.Sprintf("gblur=sigma=%s", fnum(num(p, catalog["blur"], "radius")/2*k))
		}})
	reg(Effect{ID: "glow",
		Params: []Param{{"amount", 0.5, 0, 1}},
		Filter: func(p map[string]float64, k float64) string {
			a := num(p, catalog["glow"], "amount")
			return fmt.Sprintf("eq=brightness=%g:saturation=1.2,gblur=sigma=%s", a*0.08, fnum(k))
		}})
	reg(Effect{ID: "vignette",
		Params: []Param{{"amount", 0.6, 0, 1}},
		Filter: func(p map[string]float64, k float64) string {
			a := num(p, catalog["vignette"], "amount")
			return fmt.Sprintf("vignette=angle=%g", 3.14159/8+a*(3.14159/3-3.14159/8))
		}})
	reg(Effect{ID: "sharpen",
		Params: []Param{{"amount", 0.5, 0, 1}},
		Filter: func(p map[string]float64, k float64) string {
			a := num(p, catalog["sharpen"], "amount")
			return fmt.Sprintf("unsharp=5:5:%g:5:5:0", 0.5+a)
		}})
	reg(Effect{ID: "grain",
		Params: []Param{{"amount", 0.3, 0, 1}},
		Filter: func(p map[string]float64, k float64) string {
			a := num(p, catalog["grain"], "amount")
			return fmt.Sprintf("noise=alls=%g:allf=t", 4+a*10)
		}})
	reg(Effect{ID: "chromatic",
		Params: []Param{{"amount", 3, 0, 10}},
		Filter: func(p map[string]float64, k float64) string {
			// Сдвиг каналов — целые пиксели.
			a := int(math.Round(num(p, catalog["chromatic"], "amount") * k))
			return fmt.Sprintf("rgbashift=rh=%d:bh=%d", -a, a)
		}})
	reg(Effect{ID: "pixelate",
		Params: []Param{{"size", 16, 2, 64}},
		Filter: func(p map[string]float64, k float64) string {
			// pixelize держит размер кадра. Пара scale туда-обратно не годилась:
			// во втором scale iw/ih — уже уменьшенные, и клип оставался крошечным.
			s := int(math.Round(num(p, catalog["pixelate"], "size") * k))
			if s < 2 {
				s = 2
			}
			return fmt.Sprintf("pixelize=w=%d:h=%d", s, s)
		}})
}

// fnum печатает число для ffmpeg без экспоненты (её фильтры не понимают).
func fnum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// VideoFilter возвращает ffmpeg-цепочку эффекта в пикселях кадра проекта.
// ok=false — пропустить.
func VideoFilter(id string, params map[string]float64) (chain string, ok bool) {
	return VideoFilterAt(id, params, 1)
}

// VideoFilterAt — то же для выхода, который в k раз крупнее кадра проекта.
func VideoFilterAt(id string, params map[string]float64, k float64) (chain string, ok bool) {
	e, found := catalog[id]
	if !found {
		return "", false
	}
	if k <= 0 {
		k = 1
	}
	return e.Filter(params, k), true
}

// Chain собирает цепочку эффектов клипа (неизвестные пропускаются);
// k — во сколько раз выход крупнее кадра проекта.
func Chain(ids []string, params []map[string]float64, k float64) string {
	var parts []string
	for i, id := range ids {
		var p map[string]float64
		if i < len(params) {
			p = params[i]
		}
		if f, ok := VideoFilterAt(id, p, k); ok && f != "" {
			parts = append(parts, f)
		}
	}
	return strings.Join(parts, ",")
}

// List возвращает id всех эффектов каталога (в порядке каталога).
func List() []string {
	return append([]string(nil), order...)
}

// Lookup возвращает запись каталога.
func Lookup(id string) (Effect, bool) {
	e, ok := catalog[id]
	return e, ok
}

// Transitions — известные переходы (§16).
var Transitions = []string{"dissolve", "fade", "wipe", "slide", "push", "zoom", "blur"}

// ValidTransition — тип перехода известен.
func ValidTransition(t string) bool {
	for _, k := range Transitions {
		if k == t {
			return true
		}
	}
	return false
}
