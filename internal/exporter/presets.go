// Package exporter — экспорт (§13): пресеты, предполётка, очередь.
// Граф — общий с превью (internal/preview), но всегда из оригиналов,
// с двухпроходной нормализацией и детерминированными флагами.
package exporter

// Preset — запись таблицы пресетов (§13, §21.5: новый пресет — строка).
type Preset struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Width      int     `json:"width"`      // 0 — ширина проекта
	Height     int     `json:"height"`     // 0 — высота проекта
	VideoCodec string  `json:"videoCodec"` // h264|hevc|prores|none
	AudioCodec string  `json:"audioCodec"` // aac|pcm
	Container  string  `json:"container"`  // mp4|mov|m4a
	PixelBase  float64 `json:"pixelBase"`  // бит/пкс (база 0.2, HEVC ×0.6)
	LufsTarget float64 `json:"lufsTarget"`
	LufsOff    bool    `json:"lufsOff"`
	LimitSec   int64   `json:"limitSec"` // 0 — без лимита
}

// BitrateFloor — пол битрейта, бит/с.
const BitrateFloor = 200_000

// Presets — стартовый набор (§13).
var Presets = []Preset{
	{ID: "shorts", Name: "Shorts 1080×1920", Width: 1080, Height: 1920,
		VideoCodec: "h264", AudioCodec: "aac", Container: "mp4",
		PixelBase: 0.2, LufsTarget: -14, LimitSec: 180},
	{ID: "tiktok", Name: "TikTok 1080×1920", Width: 1080, Height: 1920,
		VideoCodec: "h264", AudioCodec: "aac", Container: "mp4",
		PixelBase: 0.2, LufsTarget: -13, LimitSec: 600},
	{ID: "reels", Name: "Reels 1080×1920", Width: 1080, Height: 1920,
		VideoCodec: "h264", AudioCodec: "aac", Container: "mp4",
		PixelBase: 0.2, LufsTarget: -14, LimitSec: 180},
	{ID: "youtube1080", Name: "YouTube 1080p", Width: 1920, Height: 1080,
		VideoCodec: "h264", AudioCodec: "aac", Container: "mp4",
		PixelBase: 0.2, LufsTarget: -14, LimitSec: 43200},
	{ID: "youtube4k", Name: "YouTube 4K", Width: 3840, Height: 2160,
		VideoCodec: "hevc", AudioCodec: "aac", Container: "mp4",
		PixelBase: 0.2, LufsTarget: -14, LimitSec: 43200},
	{ID: "master", Name: "Мастер (ProRes + PCM)", Width: 0, Height: 0,
		VideoCodec: "prores", AudioCodec: "pcm", Container: "mov",
		LufsOff: true},
	{ID: "master-h264", Name: "Мастер (H.264 HQ + PCM)", Width: 0, Height: 0,
		VideoCodec: "h264", AudioCodec: "pcm", Container: "mov",
		PixelBase: 1.0, LufsOff: true},
	{ID: "audio", Name: "Только звук (m4a)", Width: 0, Height: 0,
		VideoCodec: "none", AudioCodec: "aac", Container: "m4a",
		LufsTarget: -14},
}

// ByID ищет пресет.
func ByID(id string) *Preset {
	for i := range Presets {
		if Presets[i].ID == id {
			return &Presets[i]
		}
	}
	return nil
}

// Bitrate считает видеобитрейт (§13): пиксели × fps × база, HEVC ×0.6, пол.
// Возвращает 0 для prores/none.
func (p *Preset) Bitrate(w, h, fps int) int64 {
	if p.VideoCodec == "prores" || p.VideoCodec == "none" {
		return 0
	}
	base := p.PixelBase
	if base <= 0 {
		base = 0.2
	}
	if p.VideoCodec == "hevc" {
		base *= 0.6
	}
	br := int64(float64(w) * float64(h) * float64(fps) * base)
	if br < BitrateFloor {
		br = BitrateFloor
	}
	return br
}
