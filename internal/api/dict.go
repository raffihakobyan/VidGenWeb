package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"vidgen-web/internal/store"
)

// listDict отдаёт глобальный словарь произношений (§7).
func (s *Server) listDict(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListDict()
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать словарь.", "Попробуйте обновить.", err.Error())
		return
	}
	if items == nil {
		items = []store.DictEntry{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// setDict пишет замену {lang, match, replace}.
func (s *Server) setDict(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Lang    string `json:"lang"`
		Match   string `json:"match"`
		Replace string `json:"replace"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || strings.TrimSpace(b.Match) == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно совпадение.", "Передайте {lang?, match, replace}.", "")
		return
	}
	if b.Lang != "" && b.Lang != "hy" && b.Lang != "ru" && b.Lang != "en" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Язык: hy, ru, en или пусто.", "Исправьте поле.", "")
		return
	}
	if err := s.store.SetDict(b.Lang, strings.TrimSpace(b.Match), b.Replace); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не сохранить.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// deleteDict удаляет замену ?lang=&match=.
func (s *Server) deleteDict(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := s.store.DeleteDict(q.Get("lang"), q.Get("match")); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не удалить.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
