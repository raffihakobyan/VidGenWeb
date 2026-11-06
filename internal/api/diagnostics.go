package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"vidgen-web/internal/config"
	"vidgen-web/internal/store"
)

// diagFile — файл в архиве диагностики.
type diagFile struct {
	Name string
	Data []byte
}

// collectDiagnostics собирает архив (ключей нет никогда, пути обезличены).
func (s *Server) collectDiagnostics() ([]diagFile, error) {
	home, _ := os.UserHomeDir()
	san := func(b []byte) []byte {
		if home == "" {
			return b
		}
		return []byte(strings.ReplaceAll(string(b), home, "~"))
	}
	var out []diagFile
	// Версия и окружение.
	ver, _ := json.MarshalIndent(map[string]any{
		"version": config.Version, "os": runtime.GOOS, "arch": runtime.GOARCH,
		"time":   time.Now().UTC().Format(time.RFC3339),
		"ffmpeg": s.ffmpeg, "ytdlp": s.ytdlp,
	}, "", "  ")
	out = append(out, diagFile{"version.json", ver})
	// Логи (обезличенные).
	logDir := filepath.Dir(s.cfg.LogPath())
	if entries, err := os.ReadDir(logDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(logDir, e.Name()))
			if err != nil {
				continue
			}
			if len(raw) > 1<<20 {
				raw = raw[len(raw)-(1<<20):]
			}
			out = append(out, diagFile{"logs/" + e.Name(), san(raw)})
		}
	}
	// Задачи без параметров (там бывают промпты и пути).
	if jobs, _, err := s.store.ListJobsFiltered(store.JobFilter{}, 100, 0); err == nil {
		type jobView struct {
			ID       string  `json:"id"`
			Kind     string  `json:"kind"`
			State    string  `json:"state"`
			Progress float64 `json:"progress"`
			Message  string  `json:"message"`
			Cost     float64 `json:"cost"`
		}
		var views []jobView
		for _, j := range jobs {
			views = append(views, jobView{j.ID, j.Kind, j.State, j.Progress,
				string(san([]byte(j.Message))), j.Cost})
		}
		raw, _ := json.MarshalIndent(views, "", " ")
		out = append(out, diagFile{"jobs.json", raw})
	}
	// Записи провайдеров (без ключей — только факты наличия).
	if recs, err := s.store.ListRecords(""); err == nil {
		var views []map[string]any
		for _, r := range recs {
			views = append(views, map[string]any{
				"id": r.ID, "name": r.Name, "kind": r.Kind, "dialect": r.Dialect,
				"models": r.Models, "enabled": r.Enabled, "hasKey": s.keys.Has(r.ID),
			})
		}
		raw, _ := json.MarshalIndent(views, "", " ")
		out = append(out, diagFile{"providers.json", raw})
	}
	// Проекты (список, без документов).
	if prjs, err := s.projectsSvc.List(); err == nil {
		raw, _ := json.MarshalIndent(prjs, "", " ")
		out = append(out, diagFile{"projects.json", san(raw)})
	}
	return out, nil
}

// previewDiagnostics показывает содержимое будущего архива.
func (s *Server) previewDiagnostics(w http.ResponseWriter, r *http.Request) {
	files, err := s.collectDiagnostics()
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не собрать диагностику.", "Попробуйте ещё раз.", err.Error())
		return
	}
	var items []map[string]any
	for _, f := range files {
		items = append(items, map[string]any{"name": f.Name, "size": len(f.Data)})
	}
	if items == nil {
		items = []map[string]any{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// exportDiagnostics отдаёт zip-архив.
func (s *Server) exportDiagnostics(w http.ResponseWriter, r *http.Request) {
	files, err := s.collectDiagnostics()
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не собрать диагностику.", "Попробуйте ещё раз.", err.Error())
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		fw, err := zw.Create(f.Name)
		if err != nil {
			continue
		}
		_, _ = fw.Write(f.Data)
	}
	_ = zw.Close()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="vidgen-diagnostics.zip"`)
	_, _ = w.Write(buf.Bytes())
}
