package speech

import (
	"context"
	"fmt"
	"os"

	"vidgen-web/internal/media"
)

// Glue склеивает чанки в один mp3 без щелчков (микро-кроссфейды 10 мс).
// Один файл — копируется без перекодирования.
func Glue(ctx context.Context, ffmpegPath, tmpDir string, files []string, out string, progress func(float64)) error {
	if len(files) == 0 {
		return fmt.Errorf("нечего клеить")
	}
	if len(files) == 1 {
		raw, err := os.ReadFile(files[0])
		if err != nil {
			return err
		}
		return os.WriteFile(out, raw, 0o644)
	}
	var args []string
	for _, f := range files {
		args = append(args, "-i", f)
	}
	// Цепочка acrossfade по 10 мс.
	cur := "0:a"
	label := 0
	var chains []string
	for i := 1; i < len(files); i++ {
		label++
		o := fmt.Sprintf("g%d", label)
		chains = append(chains, fmt.Sprintf("[%s][%d:a]acrossfade=d=0.01:curve1=tri:curve2=tri[%s]", cur, i, o))
		cur = o
	}
	args = append(args, "-filter_complex", joinChains(chains),
		"-map", "["+cur+"]", "-c:a", "libmp3lame", "-b:a", "192k", out)
	// Длительность для прогресса неизвестна — пульс.
	return media.RunFFmpeg(ctx, ffmpegPath, tmpDir, args, 0, func(f float64) {
		if progress != nil {
			progress(f)
		}
	})
}

func joinChains(chains []string) string {
	out := ""
	for i, c := range chains {
		if i > 0 {
			out += ";"
		}
		out += c
	}
	return out
}
