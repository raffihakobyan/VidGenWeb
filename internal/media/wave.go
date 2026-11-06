package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Параметры волны громкости (§5: пирамида детализации).
const (
	WaveRate     = 8000 // Гц моно для анализа
	WaveMinBase  = 200  // минимум корзин базы
	WaveMaxBase  = 8000 // максимум корзин базы
	WaveMinLevel = 64   // мельче этого уровень не строим
)

// Wave — пирамида пиков: levels[0] — база, дальше — укрупнение вдвое.
// Значения [min, max] в диапазоне -1000..1000.
// DurTicks — длительность исходника в базовых тиках: фронт маппит
// корзины на окно клипа (sourceIn/трим/скорость), а не тянет весь файл.
type Wave struct {
	Rate     int        `json:"rate"`
	DurTicks int64      `json:"durTicks"`
	Levels   [][][2]int `json:"levels"`
}

// MakeWaveform строит волну аудиодорожки. Без аудио — ("", nil).
func (im *Importer) MakeWaveform(ctx context.Context, src, assetID string, durSec float64, hasAudio bool) (string, error) {
	if !hasAudio {
		return "", nil
	}
	ffmpeg := im.FFmpegPath
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-v", "error", "-i", src, "-map", "a:0?", "-ac", "1", "-ar",
		fmt.Sprint(WaveRate), "-f", "s16le", "-")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("декодировать звук: %w", err)
	}
	raw := out.Bytes()
	n := len(raw) / 2
	if n == 0 {
		return "", nil
	}
	base := int(durSec * 20)
	if base < WaveMinBase {
		base = WaveMinBase
	}
	if base > WaveMaxBase {
		base = WaveMaxBase
	}
	if base > n {
		base = n
	}
	lvl := make([][2]int, base)
	for i := range lvl {
		lo, hi := int64(1<<30), int64(-1<<30)
		from := i * n / base
		to := (i + 1) * n / base
		if to <= from {
			to = from + 1
		}
		for k := from; k < to && k < n; k++ {
			v := int64(int16(binary.LittleEndian.Uint16(raw[k*2:])))
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
		lvl[i] = [2]int{int(lo * 1000 / 32768), int(hi * 1000 / 32768)}
	}
	w := &Wave{Rate: WaveRate, DurTicks: int64(durSec * 60000), Levels: [][][2]int{lvl}}
	for len(lvl) >= WaveMinLevel*2 {
		next := make([][2]int, (len(lvl)+1)/2)
		for i := range next {
			a, b := lvl[i*2], lvl[i*2]
			if i*2+1 < len(lvl) {
				b = lvl[i*2+1]
			}
			lo := min(a[0], b[0])
			hi := max(a[1], b[1])
			next[i] = [2]int{lo, hi}
		}
		w.Levels = append(w.Levels, next)
		lvl = next
	}
	dir, err := im.assetDir(assetID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "wave.json")
	data, err := json.Marshal(w)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}
