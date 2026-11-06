package media

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RunFFmpeg выполняет ffmpeg с текстовым прогрессом.
// durSec — длительность входа (0 — прогресс неопределённый, шлём пульс).
// progress(p 0..1). Отмена — через ctx (процесс убивается).
func RunFFmpeg(ctx context.Context, ffmpegPath string, tmpDir string, args []string, durSec float64, progress func(float64)) error {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	progFile := filepath.Join(tmpDir, "progress.txt")
	full := append([]string{"-y", "-v", "error", "-progress", progFile, "-nostats"}, args...)
	cmd := exec.CommandContext(ctx, ffmpegPath, full...)
	if out, err := cmd.CombinedOutput(); err != nil {
		// При отмене — тихая ошибка отмены.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg: %s", firstLine(strings.TrimSpace(string(out))))
	}
	if progress != nil {
		progress(1)
	}
	return nil
}

// RunFFmpegLive — то же, но с живым прогрессом из -progress файла.
// Опрос файла каждые 300 мс параллельно с ожиданием процесса.
func RunFFmpegLive(ctx context.Context, ffmpegPath string, tmpDir string, args []string, durSec float64, progress func(float64)) error {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	progFile := filepath.Join(tmpDir, "progress.txt")
	_ = os.Remove(progFile)
	full := append([]string{"-y", "-v", "error", "-progress", progFile, "-nostats"}, args...)
	cmd := exec.CommandContext(ctx, ffmpegPath, full...)
	var combined strings.Builder
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("запустить ffmpeg: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	report := func() {
		if progress == nil {
			return
		}
		if durSec > 0 {
			if ms, ok := readProgressMS(progFile); ok {
				p := float64(ms) / 1000 / durSec
				if p > 1 {
					p = 1
				}
				progress(p)
			}
		}
	}
	for {
		select {
		case err := <-done:
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("ffmpeg: %s", firstLine(strings.TrimSpace(combined.String())))
			}
			if progress != nil {
				progress(1)
			}
			return nil
		case <-tick.C:
			report()
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return ctx.Err()
		}
	}
}

// readProgressMS читает последний out_time_ms из -progress файла.
func readProgressMS(path string) (int64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	var last int64
	var found bool
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "out_time_ms="); ok {
			if ms, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && ms > 0 {
				last, found = ms, true
			}
		}
		if strings.TrimSpace(line) == "progress=end" {
			found = true
			last = 1 << 62
		}
	}
	return last, found
}
