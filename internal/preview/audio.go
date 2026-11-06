// Package preview — предрасчёт превью (§4.5): детерминированный рендер
// кадра и сегментов через ffmpeg. Кадр — функция (документ, время).
package preview

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"vidgen-web/internal/projects"
)

// EnvelopeExpr строит выражение volume-фильтра из точек огибающей.
// Точки — относительно старта клипа (базовые тики), offSec — сдвиг начала
// потока внутрь клипа (окно рендера). Пусто = константа 1, фильтр не нужен.
func EnvelopeExpr(pts []projects.EnvelopePoint, offSec float64) string {
	if len(pts) == 0 {
		return ""
	}
	type pv struct {
		t, v float64
	}
	arr := make([]pv, 0, len(pts))
	for _, p := range pts {
		arr = append(arr, pv{float64(p.At.Ticks) / float64(p.At.Timescale), p.Value})
	}
	sort.Slice(arr, func(i, j int) bool { return arr[i].t < arr[j].t })
	allOne := true
	for _, p := range arr {
		if math.Abs(p.v-1) > 1e-9 {
			allOne = false
			break
		}
	}
	if allOne {
		return ""
	}
	if len(arr) == 1 {
		return fmt.Sprintf("%g", arr[0].v)
	}
	// V(T) = v0 + Σ slope_i·(clip(T,tᵢ,tᵢ₊₁) − tᵢ), T = t+off.
	var b strings.Builder
	fmt.Fprintf(&b, "%g", arr[0].v)
	timeVar := "t"
	if math.Abs(offSec) > 1e-9 {
		timeVar = fmt.Sprintf("(t+%g)", offSec)
	}
	for i := 0; i+1 < len(arr); i++ {
		dt := arr[i+1].t - arr[i].t
		if dt <= 0 {
			continue
		}
		slope := (arr[i+1].v - arr[i].v) / dt
		if math.Abs(slope) < 1e-12 {
			continue
		}
		fmt.Fprintf(&b, "%+g*(clip(%s,%g,%g)-%g)", slope, timeVar, arr[i].t, arr[i+1].t, arr[i].t)
	}
	return b.String()
}

// AtempoChain строит цепочку atempo для скорости (atempo держит 0.5–2).
func AtempoChain(speed float64) string {
	if speed <= 0 || math.Abs(speed-1) < 1e-9 {
		return ""
	}
	var parts []string
	s := speed
	for s > 2.0 {
		parts = append(parts, "atempo=2")
		s /= 2
	}
	for s < 0.5 {
		parts = append(parts, "atempo=0.5")
		s /= 0.5
	}
	parts = append(parts, fmt.Sprintf("atempo=%g", s))
	return strings.Join(parts, ",")
}

// LimiterChain — лимитер мастера (§9: порог в dBFS).
func LimiterChain(ceilDb float64) string {
	linear := math.Pow(10, ceilDb/20)
	return fmt.Sprintf("alimiter=limit=%g:attack=5:release=50:level=disabled", linear)
}

// LoudnormOnce — одно проходная нормализация для превью.
func LoudnormOnce(targetDb float64) string {
	return fmt.Sprintf("loudnorm=I=%g:TP=-1.5:LRA=11", targetDb)
}

// LoudnormMeasureArgs — первый проход dual-pass (экспорт, W5): пишет JSON.
func LoudnormMeasureArgs(targetDb float64) []string {
	return []string{"-filter:a", fmt.Sprintf("loudnorm=I=%g:TP=-1.5:LRA=11:print_format=json", targetDb),
		"-f", "null", "-"}
}

// LoudnormApply — второй проход dual-pass по измеренным значениям.
func LoudnormApply(targetDb float64, m Measured) string {
	return fmt.Sprintf("loudnorm=I=%g:TP=-1.5:LRA=11:measured_I=%g:measured_TP=%g:measured_LRA=%g:measured_thresh=%g:offset=%g:linear=true",
		targetDb, m.InputI, m.InputTP, m.InputLRA, m.InputThresh, m.TargetOffset)
}

// Measured — итоги первого прохода loudnorm.
type Measured struct {
	InputI       float64 `json:"-"`
	InputTP      float64 `json:"-"`
	InputLRA     float64 `json:"-"`
	InputThresh  float64 `json:"-"`
	TargetOffset float64 `json:"-"`
}

// Silent — замер показал тишину или не дал чисел: нормализовать нечего.
func (m Measured) Silent() bool {
	for _, v := range []float64{m.InputI, m.InputTP, m.InputLRA, m.InputThresh, m.TargetOffset} {
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return true
		}
	}
	return m.InputI <= -69
}

// flexNum читает число или строку ("-inf" → пол -70).
func flexNum(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case string:
		if n == "-inf" || n == "-Inf" {
			return -70
		}
		var f float64
		_, _ = fmt.Sscanf(n, "%g", &f)
		return f
	}
	return 0
}

// UnmarshalJSON терпит строки loudnorm.
func (m *Measured) UnmarshalJSON(data []byte) error {
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	m.InputI = flexNum(v["input_i"])
	m.InputTP = flexNum(v["input_tp"])
	m.InputLRA = flexNum(v["input_lra"])
	m.InputThresh = flexNum(v["input_thresh"])
	m.TargetOffset = flexNum(v["target_offset"])
	return nil
}
