package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"time"

	"vidgen-web/internal/jobs"
	"vidgen-web/internal/media"
	"vidgen-web/internal/sources"
)

// listSourcePlugins перечисляет источники.
func (s *Server) listSourcePlugins(w http.ResponseWriter, r *http.Request) {
	var items []map[string]any
	for _, p := range sources.List() {
		items = append(items, map[string]any{"id": p.ID(), "kinds": p.Kinds()})
	}
	if items == nil {
		items = []map[string]any{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// searchSources ставит поиск в очередь.
func (s *Server) searchSources(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Plugin  string `json:"plugin"`
		Query   string `json:"query"`
		License string `json:"license"`
		Limit   int    `json:"limit"`
		Base    string `json:"base"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.Query == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужны plugin и query.", "Проверьте параметры.", "")
		return
	}
	if _, ok := sources.Get(b.Plugin); !ok {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неизвестный источник: "+b.Plugin, "Выберите из списка.", "")
		return
	}
	params, _ := json.Marshal(map[string]any{
		"plugin": b.Plugin, "query": b.Query,
		"license": b.License, "limit": b.Limit, "base": b.Base,
	})
	job, err := s.store.CreateJob(media.NewID(), jobs.KindSourceSearch, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить поиск.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

// fetchSource ставит скачивание в очередь.
func (s *Server) fetchSource(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Author  string `json:"author"`
		License string `json:"license"`
		Source  string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.URL == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужен url.", "Проверьте параметры.", "")
		return
	}
	params, _ := json.Marshal(b)
	job, err := s.store.CreateJob(media.NewID(), jobs.KindSourceFetch, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить скачивание.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

// fetchLink ставит yt-dlp задачу.
func (s *Server) fetchLink(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL     string  `json:"url"`
		Mode    string  `json:"mode"`
		Quality string  `json:"quality"`
		FromSec float64 `json:"fromSec"`
		ToSec   float64 `json:"toSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.URL == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужен url.", "Вставьте ссылку.", "")
		return
	}
	params, _ := json.Marshal(b)
	job, err := s.store.CreateJob(media.NewID(), jobs.KindLinkInsert, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

// updateYtdlp обновляет yt-dlp отдельно от приложения (§15).
func (s *Server) updateYtdlp(w http.ResponseWriter, r *http.Request) {
	bin := ""
	if v, _ := s.store.GetKV("ytdlp_path"); v != "" {
		bin = v
	} else if p, err := exec.LookPath("yt-dlp"); err == nil {
		bin = p
	}
	if bin == "" {
		s.writeErr(w, r, http.StatusConflict, "not_found",
			"yt-dlp не найден.", "Установите его или укажите путь в настройках.", "")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-U").CombinedOutput()
	if len(out) > 4096 {
		out = out[:4096]
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "update_failed",
			"Не обновить yt-dlp: "+string(out), "Обновите вручную: yt-dlp -U.", "")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"output": string(out)})
}

// settingsKeys — разрешённые ключи настроек.
var settingsKeys = []string{"searxng_url", "ytdlp_path", "services.autostart"}

// getSettings отдаёт настройки.
func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{}
	for _, k := range settingsKeys {
		if v, _ := s.store.GetKV(k); v != "" {
			out[k] = v
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// putSettings сохраняет настройки (только известные ключи).
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Items map[string]string `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело.", "Передайте {items}.", "")
		return
	}
	allowed := map[string]bool{}
	for _, k := range settingsKeys {
		allowed[k] = true
	}
	for k, v := range b.Items {
		if !allowed[k] {
			s.writeErr(w, r, http.StatusBadRequest, "bad_request",
				"Неизвестная настройка: "+k, "Проверьте имя.", "")
			return
		}
		_ = s.store.SetKV(k, v)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
