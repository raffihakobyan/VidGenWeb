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
	"sync"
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

// FilterScriptArgs — аргументы «граф фильтров из файла». ffmpeg 7 ввёл
// `-/filter_complex файл`, а 9 убрал прежний `-filter_complex_script`: на
// ffmpeg 9 весь рендер падал с «Unrecognized option». Старый ключ остаётся
// только для ffmpeg до 7.
func FilterScriptArgs(ffmpegPath, script string) []string {
	if ffmpegMajor(ffmpegPath) < 7 {
		return []string{"-filter_complex_script", script}
	}
	return []string{"-/filter_complex", script}
}

var ffmpegMajors sync.Map // путь → старшая версия (99 — не разобрать: сборка из git, считаем новой)

// ffmpegMajor — старшая версия ffmpeg («ffmpeg version 9.0.2 …», «n7.1»).
func ffmpegMajor(ffmpegPath string) int {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if v, ok := ffmpegMajors.Load(ffmpegPath); ok {
		return v.(int)
	}
	major := 99
	if out, err := exec.Command(ffmpegPath, "-hide_banner", "-version").Output(); err == nil {
		major = parseFFmpegMajor(string(out))
	}
	ffmpegMajors.Store(ffmpegPath, major)
	return major
}

func parseFFmpegMajor(out string) int {
	f := strings.Fields(out)
	for i := 0; i+1 < len(f); i++ {
		if f[i] != "version" {
			continue
		}
		v := strings.TrimPrefix(f[i+1], "n")
		n := 0
		digits := 0
		for _, r := range v {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
			digits++
		}
		if digits > 0 {
			return n
		}
		break
	}
	return 99
}
