package subrender

import (
	"image"
	"image/color"
	"math"
)

// Контур и утолщение слова — через поле расстояний до знака: один проход по
// спрайту вместо сотен наложений маски по кругу. На экспорте 1080×1920
// подготовка минуты речи шла около минуты; с полем расстояний — секунды.

const edtInf = 1e20

// distField — для каждой точки маски расстояние (px) до ближайшей точки знака;
// внутри знака — 0. Полупрозрачный край знака даёт долю пикселя, так что
// контур получается сглаженным.
func distField(mask *image.Alpha) []float32 {
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	n := w
	if h > n {
		n = h
	}
	grid := make([]float64, w*h)
	for y := 0; y < h; y++ {
		row := mask.Pix[y*mask.Stride : y*mask.Stride+w]
		for x, a := range row {
			switch {
			case a == 0:
				grid[y*w+x] = edtInf
			case a < 255:
				d := 0.5 - float64(a)/255
				if d > 0 {
					grid[y*w+x] = d * d
				}
			}
		}
	}
	f := make([]float64, n)
	d := make([]float64, n)
	v := make([]int, n)
	z := make([]float64, n+1)
	// По столбцам, затем по строкам (Felzenszwalb — Huttenlocher).
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			f[y] = grid[y*w+x]
		}
		edt1d(f, d, v, z, h)
		for y := 0; y < h; y++ {
			grid[y*w+x] = d[y]
		}
	}
	out := make([]float32, w*h)
	for y := 0; y < h; y++ {
		copy(f, grid[y*w:y*w+w])
		edt1d(f, d, v, z, w)
		for x := 0; x < w; x++ {
			out[y*w+x] = float32(math.Sqrt(d[x]))
		}
	}
	return out
}

// edt1d — одномерное преобразование расстояний: d[q] = min_p ((q-p)² + f[p]).
func edt1d(f, d []float64, v []int, z []float64, n int) {
	if n == 0 {
		return
	}
	k := 0
	v[0] = 0
	z[0], z[1] = -edtInf, edtInf
	// Точка пересечения парабол с вершинами в p и q.
	sep := func(q, p int) float64 {
		return ((f[q] + float64(q*q)) - (f[p] + float64(p*p))) / float64(2*q-2*p)
	}
	for q := 1; q < n; q++ {
		s := sep(q, v[k])
		for s <= z[k] { // z[0] = −∞, ниже нуля k не уходит
			k--
			s = sep(q, v[k])
		}
		k++
		v[k] = q
		z[k], z[k+1] = s, edtInf
	}
	k = 0
	for q := 0; q < n; q++ {
		for z[k+1] < float64(q) {
			k++
		}
		p := v[k]
		d[q] = float64((q-p)*(q-p)) + f[p]
	}
}

// paintNear красит цветом c всё, что ближе radius к знаку (край сглажен).
func paintNear(img *image.RGBA, dist []float32, c color.NRGBA, radius float64) {
	if radius <= 0 || c.A == 0 {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	lim := float32(radius + 0.5)
	sa := float64(c.A) / 255
	for y := 0; y < h; y++ {
		pix := img.Pix[y*img.Stride : y*img.Stride+w*4]
		row := dist[y*w : y*w+w]
		for x, dv := range row {
			if dv >= lim {
				continue
			}
			cov := float64(lim - dv)
			if cov > 1 {
				cov = 1
			}
			a := sa * cov
			i := x * 4
			pix[i+0] = uint8(float64(c.R)*a + float64(pix[i+0])*(1-a) + 0.5)
			pix[i+1] = uint8(float64(c.G)*a + float64(pix[i+1])*(1-a) + 0.5)
			pix[i+2] = uint8(float64(c.B)*a + float64(pix[i+2])*(1-a) + 0.5)
			pix[i+3] = uint8(255*a + float64(pix[i+3])*(1-a) + 0.5)
		}
	}
}
