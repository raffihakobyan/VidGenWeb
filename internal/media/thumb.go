package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// ThumbWidth — ширина миниатюры (пропорции сохраняются).
const ThumbWidth = 320

// ThumbnailDir возвращает папку производных ассета (создаёт).
func (im *Importer) assetDir(assetID string) (string, error) {
	d := filepath.Join(im.DerivedDir, assetID)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	return d, nil
}

// MakeThumbnail снимает кадр (середина клипа) и ужимает до ThumbWidth.
// Аудио — миниатюр нет ("", nil).
func (im *Importer) MakeThumbnail(ctx context.Context, tmpDir, src, assetID string, durSec float64, kind string) (string, error) {
	if kind == "audio" {
		return "", nil
	}
	dir, err := im.assetDir(assetID)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "thumb.jpg")
	var args []string
	if kind == "image" {
		// -ss до -i для картинки пропускает единственный кадр (0 frames decoded).
		args = []string{
			"-i", src,
			"-frames:v", "1",
			"-vf", fmt.Sprintf("scale=%d:-1", ThumbWidth),
			"-q:v", "4",
			dst,
		}
	} else {
		mid := durSec / 2
		if mid <= 0 {
			mid = 0
		}
		args = []string{
			"-ss", fmt.Sprintf("%.3f", mid),
			"-i", src,
			"-frames:v", "1",
			"-vf", fmt.Sprintf("scale=%d:-1", ThumbWidth),
			"-q:v", "4",
			dst,
		}
	}
	if err := RunFFmpeg(ctx, im.FFmpegPath, tmpDir, args, 0, nil); err != nil {
		return "", fmt.Errorf("миниатюра: %w", err)
	}
	return dst, nil
}
