package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"vidgen-web/internal/media"
	"vidgen-web/internal/preview"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/store"
)

// frameTimeout — потолок синхронного рендера кадра.
const frameTimeout = 120 * time.Second

// previewFrame отдаёт JPEG-кадр: ?t={ticks}&w={px}.
// Детерминирован: кадр — функция (документ, время).
func (s *Server) previewFrame(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ticks, err := strconv.ParseInt(q.Get("t"), 10, 64)
	if err != nil || ticks < 0 {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно время кадра.", "Передайте ?t={тики}.", "")
		return
	}
	width := 540
	if v, err := strconv.Atoi(q.Get("w")); err == nil && v > 0 {
		width = v
	}
	if width > 1920 {
		width = 1920
	}
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	seq := seqByID(o.Doc, q.Get("seqId"))
	if seq == nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Секвенция не найдена.", "Обновите документ.", "")
		return
	}
	assets, err := allAssetsMap(s.store)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать библиотеку.", "Попробуйте ещё раз.", err.Error())
		return
	}
	tmp, err := os.MkdirTemp(s.jobsDir, "frame-")
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Нет временной папки.", "Проверьте место на диске.", err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(r.Context(), frameTimeout)
	defer cancel()
	jpg, warns, err := preview.RenderFrame(ctx, s.ffmpegPath, o.Doc, seq, ticks,
		width, assets, true, tmp)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "render_failed",
			"Кадр не собрался: "+shortErr(err), "Попробуйте другой момент.", err.Error())
		return
	}
	for i, wn := range warns {
		w.Header().Add("X-Preview-Warning", wn)
		_ = i
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// Кадр — живой вид изменяемого документа: никакого кэша.
	// Иначе браузер отдаёт протухший JPEG после правок (тот же URL).
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(jpg)
}

// previewRender ставит задачу рендера сегмента.
func (s *Server) previewRender(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SeqID string `json:"seqId"`
		From  int64  `json:"fromTicks"`
		To    int64  `json:"toTicks"`
		Width int    `json:"width"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Передайте {seqId?, fromTicks?, toTicks?, width?}.", "")
		return
	}
	params, _ := json.Marshal(map[string]any{
		"projectId": r.PathValue("id"), "seqId": body.SeqID,
		"fromTicks": body.From, "toTicks": body.To, "width": body.Width,
	})
	job, err := s.store.CreateJob(media.NewID(), preview.KindPreviewRender, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить рендер.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

var keyRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

// previewFile отдаёт готовый сегмент ?key=.
func (s *Server) previewFile(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if !keyRe.MatchString(key) {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверный ключ сегмента.", "Запустите рендер заново.", "")
		return
	}
	path := filepath.Join(s.previewDir, key+".mp4")
	if _, err := os.Stat(path); err != nil {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Сегмент не готов или вычищен из кэша.", "Запустите рендер заново.", "")
		return
	}
	http.ServeFile(w, r, path)
}

func seqByID(doc *projects.Document, seqID string) *projects.Sequence {
	for i := range doc.Sequences {
		if seqID == "" || doc.Sequences[i].ID == seqID {
			return &doc.Sequences[i]
		}
	}
	return nil
}

func allAssetsMap(st *store.Store) (map[string]*store.Asset, error) {
	items, _, err := st.ListAssets("", "", "", 10000, 0)
	if err != nil {
		return nil, err
	}
	m := make(map[string]*store.Asset, len(items))
	for _, a := range items {
		m[a.ID] = a
	}
	return m, nil
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 160 {
		s = s[:157] + "…"
	}
	return s
}
