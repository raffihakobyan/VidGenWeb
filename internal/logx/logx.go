// Package logx — структурные логи (§18): уровень, подсистема, id задачи.
// Границы операций, не каждый цикл. Секретов в логах нет — никогда.
package logx

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Subsystems — значения поля "sub".
	SubAPI      = "api"
	SubJobs     = "jobs"
	SubProjects = "projects"
	SubMedia    = "media"
	SubProvider = "provider"
	SubPipeline = "pipeline"
	SubExport   = "export"
	SubStore    = "store"
)

// sensitiveKeys — ключи полей, которые вырезаются из логов.
var sensitiveKeys = []string{"key", "token", "secret", "password", "authorization"}

// mask вычищает чувствительные атрибуты из записи.
func mask(groups []string, a slog.Attr) slog.Attr {
	k := strings.ToLower(a.Key)
	for _, s := range sensitiveKeys {
		if strings.Contains(k, s) {
			return slog.String(a.Key, "***")
		}
	}
	return a
}

// rotateIfNeeded: если файл больше maxBytes — сдвигает в .1 (простая ротация W0).
func rotateIfNeeded(path string, maxBytes int64) {
	st, err := os.Stat(path)
	if err != nil || st.Size() < maxBytes {
		return
	}
	_ = os.Rename(path, path+".1")
}

// Open создаёт логгер: JSON в файл (+stderr в debug).
func Open(path, level string, maxBytes int64, debugStderr bool) (*slog.Logger, func() error, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, nil, err
	}
	rotateIfNeeded(path, maxBytes)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, err
	}
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	var w io.Writer = f
	if debugStderr || lvl == slog.LevelDebug {
		w = io.MultiWriter(f, os.Stderr)
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lvl, ReplaceAttr: mask})
	return slog.New(h), f.Close, nil
}

// With возвращает логгер подсистемы: log.With("sub", ...).
func With(l *slog.Logger, sub string) *slog.Logger {
	return l.With("sub", sub)
}

// Job возвращает логгер с id задачи.
func Job(l *slog.Logger, jobID string) *slog.Logger {
	return l.With("job", jobID)
}
