package api

import (
	"net/http"

	"vidgen-web/internal/services"
)

// listServices отдаёт статусы сервисов.
func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	items := s.services.Statuses()
	if items == nil {
		items = []services.Status{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// startService запускает сервис (асинхронно — первый старт тянет образ).
func (s *Server) startService(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	st, err := s.services.Status(id)
	if err != nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Сервис не найден.", "Обновите список.", "")
		return
	}
	if st.Running {
		s.writeJSON(w, http.StatusOK, st)
		return
	}
	go func() {
		if _, err := s.services.Start(id); err != nil {
			s.services.SetError(id, err.Error())
		} else {
			s.services.SetError(id, "")
		}
	}()
	s.writeJSON(w, http.StatusAccepted, map[string]any{"starting": true})
}

// stopService останавливает сервис.
func (s *Server) stopService(w http.ResponseWriter, r *http.Request) {
	if err := s.services.Stop(r.PathValue("id")); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не остановить.", "Попробуйте ещё раз.", err.Error())
		return
	}
	st, _ := s.services.Status(r.PathValue("id"))
	s.writeJSON(w, http.StatusOK, st)
}
