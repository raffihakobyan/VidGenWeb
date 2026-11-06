package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"vidgen-web/internal/projects"
)

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	items, err := s.projectsSvc.List()
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не прочитать список проектов.", "Попробуйте обновить.", err.Error())
		return
	}
	if items == nil {
		items = []projects.ListItem{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string `json:"name"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		FPS    int    `json:"fps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Передайте {name, width?, height?, fps?}.", "")
		return
	}
	o, err := s.projectsSvc.Create(body.Name, body.Width, body.Height, body.FPS)
	if err != nil {
		var ce *projects.CommandError
		if errors.As(err, &ce) {
			s.writeErr(w, r, http.StatusUnprocessableEntity, "command", ce.Message, ce.Action, ce.Details)
			return
		}
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не создать проект.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusCreated, o.Doc)
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, o.Doc.Project)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.projectsSvc.Delete(r.PathValue("id")); err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request) {
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, o.Doc)
}

func (s *Server) applyCommand(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно имя команды.", "Передайте {name, args?}.", "")
		return
	}
	if body.Args == nil {
		body.Args = map[string]any{}
	}
	doc, err := s.projectsSvc.ApplyCommand(r.PathValue("id"), body.Name, body.Args)
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, doc)
}

func (s *Server) undoProject(w http.ResponseWriter, r *http.Request) {
	doc, err := s.projectsSvc.Undo(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, doc)
}

func (s *Server) redoProject(w http.ResponseWriter, r *http.Request) {
	doc, err := s.projectsSvc.Redo(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, doc)
}

// writeCommandErr отображает ошибку команды: 422 словами, остальное — 500.
func (s *Server) writeCommandErr(w http.ResponseWriter, r *http.Request, err error) {
	var ce *projects.CommandError
	if errors.As(err, &ce) {
		s.writeErr(w, r, http.StatusUnprocessableEntity, "command", ce.Message, ce.Action, ce.Details)
		return
	}
	s.writeErr(w, r, http.StatusInternalServerError, "internal",
		"Не выполнить операцию.", "Попробуйте ещё раз.", err.Error())
}
