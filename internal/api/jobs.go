package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/net/websocket"
	"vidgen-web/internal/media"
)

func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind     string         `json:"kind"`
		Params   map[string]any `json:"params"`
		Priority int            `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Kind == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно указать вид задачи.", "Передайте {kind, params}.", "")
		return
	}
	if !s.runner.Known(body.Kind) {
		s.writeErr(w, r, http.StatusBadRequest, "unknown_kind",
			"Вид задач «"+body.Kind+"» пока не поддерживается.",
			"Доступен: media.import. Остальные — в следующих этапах.", "")
		return
	}
	params, _ := json.Marshal(body.Params)
	job, err := s.store.CreateJobFull(media.NewID(), body.Kind, string(params), body.Priority, "")
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.store.GetJob(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Задача не найдена.", "Обновите очередь.", "")
		return
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, job)
}

func (s *Server) getJobLog(w http.ResponseWriter, r *http.Request) {
	l, err := s.store.GetJobLog(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Задача не найдена.", "Обновите очередь.", "")
		return
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать лог.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"log": l})
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	ok, err := s.store.RequestCancel(r.PathValue("id"))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не отменить задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	if !ok {
		s.writeErr(w, r, http.StatusConflict, "not_cancellable",
			"Задача уже завершена.", "Отмена нужна только идущим.", "")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RetryJob(r.PathValue("id")); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не вернуть задачу в очередь.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func queryInt(r *http.Request, key string, def int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || v <= 0 {
		return def
	}
	return v
}

// jobsStream — WS прогресса: приветствие + события hub (§12).
func (s *Server) jobsStream(ws *websocket.Conn) {
	defer ws.Close()
	ch, unsub := s.hub.Subscribe()
	defer unsub()
	_ = websocket.JSON.Send(ws, map[string]any{"state": "hello", "message": "канал прогресса открыт"})
	done := make(chan struct{})
	go func() {
		var v any
		defer close(done)
		for {
			if err := websocket.JSON.Receive(ws, &v); err != nil {
				return
			}
			_ = websocket.JSON.Send(ws, map[string]any{"state": "pong"})
		}
	}()
	for {
		select {
		case ev := <-ch:
			// Дедлайн только на запись: общий SetDeadline ограничивал и чтение,
			// и сокет рвался через 10 с тишины после каждого события.
			_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := websocket.JSON.Send(ws, ev); err != nil {
				return
			}
		case <-done:
			return
		}
	}
}
