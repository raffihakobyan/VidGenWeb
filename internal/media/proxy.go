package media

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Политика прокси (решение W1): автоматически для тяжёлых —
// 4K и выше, либо H.264/HEVC с битрейтом выше порога.
const ProxyBitrateThreshold = 20_000_000 // 20 Мбит/с

// NeedsProxy — нужен ли прокси для этого файла.
func NeedsProxy(info *Info) bool {
	if info == nil || info.Kind != "video" {
		return false
	}
	if info.Width >= 3840 || info.Height >= 2160 {
		return true
	}
	c := strings.ToLower(info.VideoCodec)
	if (c == "h264" || c == "avc" || c == "hevc" || c == "h265") && info.BitRate > ProxyBitrateThreshold {
		return true
	}
	return false
}

// MakeProxy собирает прокси 720p H.264 (экспорт всегда из оригинала, §5).
func (im *Importer) MakeProxy(ctx context.Context, tmpDir, src, assetID string, durSec float64, progress func(float64)) (string, error) {
	dir, err := im.assetDir(assetID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "proxy.mp4")
	args := []string{
		"-i", src,
		"-vf", "scale=-2:720",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-b:a", "128k",
		"-movflags", "+faststart",
		dst,
	}
	if err := RunFFmpegLive(ctx, im.FFmpegPath, tmpDir, args, durSec, progress); err != nil {
		return "", fmt.Errorf("прокси: %w", err)
	}
	return dst, nil
}
