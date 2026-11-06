package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"strconv"

	"vidgen-web/internal/jobs"
	"vidgen-web/internal/media"
	"vidgen-web/internal/store"
)

func (s *Server) listAssets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset := 0
	if v, err := strconv.Atoi(q.Get("offset")); err == nil && v > 0 {
		offset = v
	}
	items, total, err := s.store.ListAssets(
		q.Get("q"), q.Get("tag"), q.Get("kind"),
		queryInt(r, "limit", 50), offset)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать библиотеку.", "Попробуйте обновить.", err.Error())
		return
	}
	if items == nil {
		items = []*store.Asset{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) importAsset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно указать путь к файлу.", "Передайте {path}.", "")
		return
	}
	if !s.cfg.WithinRoots(body.Path) {
		s.writeErr(w, r, http.StatusConflict, "outside_roots",
			"Путь вне разрешённых корней.", "Выберите файл внутри разрешённых папок.", "")
		return
	}
	if st, err := os.Stat(body.Path); err != nil || st.IsDir() {
		s.writeErr(w, r, http.StatusBadRequest, "bad_path",
			"Файл не найден или это папка.", "Проверьте путь.", "")
		return
	}
	params, _ := json.Marshal(map[string]any{"path": body.Path})
	job, err := s.store.CreateJob(media.NewID(), jobs.KindMediaImport, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить импорт.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

func (s *Server) getAsset(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAsset(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден в библиотеке.", "Обновите список.", "")
		return
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать карточку.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, a)
}

func (s *Server) patchAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name    *string  `json:"name"`
		Tags    []string `json:"tags"`
		HasTags bool
	}
	raw := map[string]any{}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Передайте {name?, tags?}.", "")
		return
	}
	if v, ok := raw["name"].(string); ok {
		body.Name = &v
	}
	if v, ok := raw["tags"].([]any); ok {
		body.HasTags = true
		for _, t := range v {
			if str, ok := t.(string); ok {
				body.Tags = append(body.Tags, str)
			}
		}
	}
	if _, err := s.store.GetAsset(id); err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден в библиотеке.", "Обновите список.", "")
		return
	}
	if body.Name != nil {
		_ = s.store.RenameAsset(id, *body.Name)
	}
	if body.HasTags {
		_ = s.store.SetTags(id, body.Tags)
	}
	a, _ := s.store.GetAsset(id)
	s.writeJSON(w, http.StatusOK, a)
}

func (s *Server) deleteAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a, err := s.store.GetAsset(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден в библиотеке.", "Обновите список.", "")
		return
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать карточку.", "Попробуйте ещё раз.", err.Error())
		return
	}
	// Производные (прокси/миниатюры/волны) — наши, удаляем; оригинал не трогаем.
	for _, p := range []string{a.ProxyPath, a.ThumbPath, a.WavePath} {
		if p != "" {
			_ = os.Remove(p)
		}
	}
	if err := s.store.DeleteAsset(id); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не удалить запись.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) relinkAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Path  string `json:"path"`
		Force bool   `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно указать новый путь.", "Передайте {path}.", "")
		return
	}
	a, err := s.store.GetAsset(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден в библиотеке.", "Обновите список.", "")
		return
	}
	if !s.cfg.WithinRoots(body.Path) {
		s.writeErr(w, r, http.StatusConflict, "outside_roots",
			"Путь вне разрешённых корней.", "Выберите файл внутри разрешённых папок.", "")
		return
	}
	if media.VerifyHash(body.Path, a.SHA256) {
		// Совпал хеш — тихо восстановлен (§5).
		_ = s.store.RepointAsset(id, body.Path)
		updated, _ := s.store.GetAsset(id)
		s.writeJSON(w, http.StatusOK, map[string]any{"asset": updated, "relinked": "quiet"})
		return
	}
	if !body.Force {
		s.writeErr(w, r, http.StatusConflict, "hash_mismatch",
			"Это другой файл (хеш не совпал).",
			"Проверьте путь или подтвердите замену с force=true.", "")
		return
	}
	// Замена с подтверждением: перезондировать и обновить запись.
	fresh, _, err := s.importer.Import(body.Path, nil)
	if err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "probe_failed",
			"Не прочитать файл: "+err.Error(), "Выберите другой файл.", "")
		return
	}
	// Тот же файл уже записан под другим id — заменять нечем: раньше запись
	// сначала удалялась, а вставка тихо уходила в дедуп, и клипы теряли исходник.
	if other := s.store.AssetIDBySHA(fresh.SHA256); other != "" && other != id {
		s.writeErr(w, r, http.StatusConflict, "duplicate",
			"Этот файл уже есть в библиотеке под другой записью.",
			"Используйте существующую запись.", "")
		return
	}
	if err := s.store.ReplaceAssetFile(id, fresh); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не обновить запись.", "Попробуйте ещё раз.", err.Error())
		return
	}
	// Миниатюра и волна — от нового файла, в фоне.
	go func() {
		tmp, err := os.MkdirTemp(s.jobsDir, "relink-")
		if err != nil {
			return
		}
		defer os.RemoveAll(tmp)
		media.Derive(context.Background(), s.importer, s.store, id, tmp, func(string, ...any) {})
	}()
	updated, _ := s.store.GetAsset(id)
	s.writeJSON(w, http.StatusOK, map[string]any{"asset": updated, "relinked": "forced"})
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// assetFile отдаёт файл ассета: ?kind=original|proxy|thumb|wave.
// Оригинал — только внутри разрешённых корней; нет файла — 404 с relink-подсказкой.
func (s *Server) assetFile(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAsset(r.PathValue("id"))
	if err != nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Файл не найден в библиотеке.", "Обновите список.", "")
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "original"
	}
	var path string
	switch kind {
	case "thumb":
		path = a.ThumbPath
		if path == "" || !fileExists(path) {
			// Самолечение: миниатюра не пережила старые баги —
			// пересоздать на лету и запомнить.
			durSec := 0.0
			if a.DurTimescale > 0 {
				durSec = float64(a.DurTicks) / float64(a.DurTimescale)
			}
			if p, err := s.importer.MakeThumbnail(r.Context(), os.TempDir(), a.Path, a.ID, durSec, a.Kind); err == nil && p != "" {
				_ = s.store.SetAssetDerived(a.ID, a.ProxyPath, p, a.WavePath)
				path = p
			}
		}
	case "wave":
		path = a.WavePath
	case "proxy":
		path = a.ProxyPath
		if path == "" {
			s.writeErr(w, r, http.StatusNotFound, "no_proxy",
				"Прокси для этого файла нет.", "Оригинал лёгкий — прокси не нужен.", "")
			return
		}
	default:
		path = a.Path
		if !s.cfg.WithinRoots(path) {
			s.writeErr(w, r, http.StatusConflict, "outside_roots",
				"Файл вне разрешённых корней.", "Перепривяжите файл.", "")
			return
		}
		if _, err := os.Stat(path); err != nil {
			_ = s.store.SetAssetMissing(a.ID, true)
			s.writeErr(w, r, http.StatusNotFound, "file_missing",
				"Файл переехал или удалён.", "Перепривяжите его в библиотеке.", "")
			return
		}
	}
	if path == "" {
		s.writeErr(w, r, http.StatusNotFound, "not_built",
			"Производный файл ещё не готов.", "Дождитесь завершения импорта.", "")
		return
	}
	http.ServeFile(w, r, path)
}

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.store.ListAllTags()
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать теги.", "Попробуйте обновить.", err.Error())
		return
	}
	if tags == nil {
		tags = []store.TagCount{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": tags})
}
