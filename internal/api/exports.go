package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"vidgen-web/internal/exporter"
	"vidgen-web/internal/jobs"
	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
)

// listPresets отдаёт таблицу пресетов.
func (s *Server) listPresets(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{"items": exporter.Presets})
}

type exportBody struct {
	ProjectID string `json:"projectId"`
	SeqID     string `json:"seqId"`
	Preset    string `json:"preset"`
	From      int64  `json:"fromTicks"`
	To        int64  `json:"toTicks"`
	OutPath   string `json:"outPath"`
	Title     string `json:"title"`
	Cover     *bool  `json:"cover"`
	CoverAt   *int64 `json:"coverAt"`
}

func (s *Server) resolveExport(b *exportBody) (*exporter.Preset, string) {
	preset := exporter.ByID(b.Preset)
	if preset == nil {
		return nil, "Неизвестный пресет: " + b.Preset
	}
	return preset, ""
}

// preflightExport считает предполётку без запуска.
func (s *Server) preflightExport(w http.ResponseWriter, r *http.Request) {
	var b exportBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.ProjectID == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужны projectId и preset.", "Проверьте параметры.", "")
		return
	}
	preset, msg := s.resolveExport(&b)
	if preset == nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", msg, "Выберите пресет.", "")
		return
	}
	o, err := s.projectsSvc.Open(b.ProjectID)
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	seq := seqByID(o.Doc, b.SeqID)
	if seq == nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Секвенция не найдена.", "Обновите документ.", "")
		return
	}
	from, to := b.From, b.To
	if to <= from {
		to = seqEndTicks(seq)
	}
	assets, err := allAssetsMap(s.store)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать библиотеку.", "Попробуйте ещё раз.", err.Error())
		return
	}
	out := b.OutPath
	if out == "" {
		out = filepath.Join(s.exportsDir, "probe."+preset.Container)
	}
	s.writeJSON(w, http.StatusOK, exporter.Preflight(o.Doc, seq, preset, from, to, assets, out))
}

// createExport ставит экспорт в очередь.
func (s *Server) createExport(w http.ResponseWriter, r *http.Request) {
	var b exportBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.ProjectID == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужны projectId и preset.", "Проверьте параметры.", "")
		return
	}
	preset, msg := s.resolveExport(&b)
	if preset == nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", msg, "Выберите пресет.", "")
		return
	}
	if b.OutPath != "" && !s.cfg.WithinRoots(b.OutPath) {
		s.writeErr(w, r, http.StatusConflict, "outside_roots",
			"Путь вывода вне разрешённых корней.", "Выберите папку внутри разрешённых.", "")
		return
	}
	if _, err := s.projectsSvc.Open(b.ProjectID); err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Проект не найден.", "Обновите список.", "")
		return
	}
	params, _ := json.Marshal(map[string]any{
		"projectId": b.ProjectID, "seqId": b.SeqID, "preset": preset.ID,
		"fromTicks": b.From, "toTicks": b.To, "outPath": b.OutPath,
		"title": b.Title, "cover": b.Cover, "coverAt": b.CoverAt,
	})
	job, err := s.store.CreateJob(media.NewID(), jobs.KindExport, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить экспорт.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

func seqEndTicks(seq *projects.Sequence) int64 {
	var end int64
	for i := range seq.Tracks {
		for _, c := range seq.Tracks[i].Clips {
			e := c.Range.Start.Ticks*60000/int64(c.Range.Start.Timescale) +
				c.Range.Dur.Ticks*60000/int64(c.Range.Dur.Timescale)
			if e > end {
				end = e
			}
		}
	}
	return end
}

// exportFile отдаёт готовый файл (для скачивания из UI).
func (s *Server) exportFile(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" || !s.cfg.WithinRoots(path) {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверный путь.", "Экспортируйте заново.", "")
		return
	}
	if _, err := os.Stat(path); err != nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден.", "Возможно, его удалили.", "")
		return
	}
	http.ServeFile(w, r, path)
}
