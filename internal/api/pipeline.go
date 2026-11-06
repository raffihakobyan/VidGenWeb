package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"vidgen-web/internal/jobs"
	"vidgen-web/internal/media"
	"vidgen-web/internal/pipeline"
	"vidgen-web/internal/recipes"
	"vidgen-web/internal/store"
)

// createRun: {mode: auto|step, topic?, params?} → прогон (+задача для auto).
func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Mode   string         `json:"mode"`
		Topic  string         `json:"topic"`
		Params map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело.", "Передайте {mode, topic?, params?}.", "")
		return
	}
	if b.Mode != "auto" && b.Mode != "step" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Режим: auto или step.", "Выберите режим.", "")
		return
	}
	if b.Params == nil {
		b.Params = map[string]any{}
	}
	if b.Topic != "" {
		b.Params["topic"] = b.Topic
	}
	if _, ok := b.Params["topic"]; !ok {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужна тема.", "Укажите topic.", "")
		return
	}
	run, err := s.store.CreateRun(media.NewID(), b.Mode, b.Params)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не создать прогон.", "Попробуйте ещё раз.", err.Error())
		return
	}
	if b.Mode == "auto" {
		params, _ := json.Marshal(map[string]any{"runId": run.ID})
		if _, err := s.store.CreateJob(media.NewID(), jobs.KindPipeAuto, string(params)); err != nil {
			s.writeErr(w, r, http.StatusInternalServerError, "db_error",
				"Не поставить задачу.", "Попробуйте ещё раз.", err.Error())
			return
		}
		s.runner.Notify()
	}
	s.writeJSON(w, http.StatusCreated, run)
}

// createBatch: {topics[] | csv, params} → пакетный прогон + задача.
func (s *Server) createBatch(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Topics []string       `json:"topics"`
		CSV    string         `json:"csv"`
		Params map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело.", "Передайте {topics|csv, params?}.", "")
		return
	}
	topics := b.Topics
	if len(topics) == 0 && b.CSV != "" {
		topics = parseTopicsCSV(b.CSV)
	}
	var clean []string
	for _, t := range topics {
		if t = strings.TrimSpace(t); t != "" {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Пустой список тем.", "Добавьте хотя бы одну тему.", "")
		return
	}
	if b.Params == nil {
		b.Params = map[string]any{}
	}
	run, err := s.store.CreateRun(media.NewID(), "batch", b.Params)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не создать пакет.", "Попробуйте ещё раз.", err.Error())
		return
	}
	params, _ := json.Marshal(map[string]any{"runId": run.ID, "topics": clean, "params": b.Params})
	if _, err := s.store.CreateJob(media.NewID(), jobs.KindPipeBatch, string(params)); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, run)
}

// parseTopicsCSV: первая колонка или колонка topic/title; без заголовка — строки.
func parseTopicsCSV(data string) []string {
	var out []string
	lines := strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n")
	start := 0
	topicCol := 0
	if len(lines) > 0 {
		head := strings.Split(lines[0], ",")
		for i, h := range head {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "topic" || h == "title" || h == "тема" {
				topicCol = i
				start = 1
				break
			}
		}
	}
	for _, ln := range lines[start:] {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		cols := strings.Split(ln, ",")
		if topicCol < len(cols) {
			out = append(out, strings.TrimSpace(cols[topicCol]))
		} else {
			out = append(out, strings.TrimSpace(ln))
		}
	}
	return out
}

// listRuns: ?limit=.
func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.store.ListRuns(queryInt(r, "limit", 30))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать прогоны.", "Попробуйте обновить.", err.Error())
		return
	}
	if runs == nil {
		runs = []*store.Run{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

// getRun: прогон + шаги.
func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.store.GetRun(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Прогон не найден.", "Обновите список.", "")
		return
	}
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать прогон.", "Попробуйте ещё раз.", err.Error())
		return
	}
	steps, _ := s.store.GetSteps(run.ID)
	byID := map[string]*store.StepRow{}
	for _, st := range steps {
		byID[st.StepID] = st
	}
	// Полный порядок с пустыми pending.
	var ordered []any
	for _, sid := range pipeline.Order {
		if st, ok := byID[sid]; ok {
			ordered = append(ordered, st)
		} else {
			ordered = append(ordered, map[string]any{"stepId": sid, "state": store.StepPending})
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"run": run, "steps": ordered})
}

// runStepJob ставит задачу одного шага.
func (s *Server) runStepJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var b struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	run, err := s.store.GetRun(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Прогон не найден.", "Обновите список.", "")
		return
	}
	_ = run
	params, _ := json.Marshal(map[string]any{
		"runId": id, "stepId": r.PathValue("step"), "force": b.Force})
	job, err := s.store.CreateJob(media.NewID(), jobs.KindPipeStep, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить шаг.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

// continueRun продолжает авто-прогон после падения/паузы.
func (s *Server) continueRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetRun(id); err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Прогон не найден.", "Обновите список.", "")
		return
	}
	params, _ := json.Marshal(map[string]any{"runId": id})
	job, err := s.store.CreateJob(media.NewID(), jobs.KindPipeAuto, string(params))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не поставить задачу.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.runner.Notify()
	s.writeJSON(w, http.StatusCreated, job)
}

// approveStep принимает шаг (awaiting → done).
func (s *Server) approveStep(w http.ResponseWriter, r *http.Request) {
	id, step := r.PathValue("id"), r.PathValue("step")
	steps, err := s.store.GetSteps(id)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать шаги.", "Попробуйте ещё раз.", err.Error())
		return
	}
	for _, st := range steps {
		if st.StepID == step {
			if st.State != store.StepAwaiting && st.State != store.StepDone && st.State != store.StepCached {
				s.writeErr(w, r, http.StatusConflict, "not_ready",
					"Шаг ещё не выполнен.", "Дождитесь выполнения.", "")
				return
			}
			st.State = store.StepDone
			_ = s.store.UpsertStep(id, st)
			// Все 8 шагов приняты — прогон завершён.
			steps, _ = s.store.GetSteps(id)
			byID := map[string]*store.StepRow{}
			for _, o := range steps {
				byID[o.StepID] = o
			}
			allDone, total := true, 0.0
			var projectID string
			for _, sid := range pipeline.Order {
				o, ok := byID[sid]
				if !ok || (o.State != store.StepDone && o.State != store.StepCached && o.State != store.StepSkipped) {
					allDone = false
					continue
				}
				total += o.Cost
				if sid == pipeline.SAssembly {
					if pid, ok := o.Output["projectId"].(string); ok {
						projectID = pid
					}
				}
			}
			if allDone {
				_ = s.store.SetRunState(id, store.RunDone, "", map[string]any{
					"cost": total, "projectId": projectID,
				})
			} else {
				_ = s.store.SetRunState(id, store.RunRunning, step, nil)
			}
			s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
	}
	s.writeErr(w, r, http.StatusNotFound, "not_found",
		"Шаг не найден.", "Обновите прогон.", "")
}

// editStepOutput заменяет вывод шага и сбрасывает следующие.
func (s *Server) editStepOutput(w http.ResponseWriter, r *http.Request) {
	id, step := r.PathValue("id"), r.PathValue("step")
	var b struct {
		Output map[string]any `json:"output"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.Output == nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужен output.", "Передайте {output}.", "")
		return
	}
	steps, _ := s.store.GetSteps(id)
	found := false
	for _, st := range steps {
		if st.StepID == step {
			st.State, st.Output, st.Error = store.StepDone, b.Output, ""
			_ = s.store.UpsertStep(id, st)
			found = true
		}
	}
	if !found {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Шаг не найден.", "Обновите прогон.", "")
		return
	}
	s.staleDownstream(id, step)
	_ = s.store.SetRunState(id, store.RunRunning, step, nil)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// pickVariant выбирает вариант картинки сцены.
func (s *Server) pickVariant(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var b struct {
		SceneID string `json:"sceneId"`
		Variant int    `json:"variant"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.SceneID == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужны sceneId и variant.", "Проверьте параметры.", "")
		return
	}
	steps, _ := s.store.GetSteps(id)
	for _, st := range steps {
		if st.StepID != pipeline.SImages {
			continue
		}
		raw, _ := st.Output["scenes"].([]any)
		for _, item := range raw {
			m, _ := item.(map[string]any)
			if m["id"] == b.SceneID {
				vars, _ := m["variants"].([]any)
				if b.Variant < 0 || b.Variant >= len(vars) {
					s.writeErr(w, r, http.StatusBadRequest, "bad_request",
						"Нет такого варианта.", "Обновите шаг.", "")
					return
				}
				m["picked"] = float64(b.Variant)
				_ = s.store.UpsertStep(id, st)
				s.staleDownstream(id, pipeline.SImages)
				s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
				return
			}
		}
	}
	s.writeErr(w, r, http.StatusNotFound, "not_found",
		"Сцена не найдена.", "Обновите прогон.", "")
}

// invalidateStep стирает кэш шага и сбрасывает его + следующие.
func (s *Server) invalidateStep(w http.ResponseWriter, r *http.Request) {
	id, step := r.PathValue("id"), r.PathValue("step")
	steps, _ := s.store.GetSteps(id)
	for _, st := range steps {
		if st.StepID == step && len(st.CacheKeys) > 0 {
			_ = s.store.StepCacheDel(st.CacheKeys)
		}
	}
	s.staleDownstream(id, step)
	// Сам шаг — в pending.
	for _, st := range steps {
		if st.StepID == step {
			st.State, st.Output, st.Error = store.StepPending, map[string]any{}, ""
			_ = s.store.UpsertStep(id, st)
		}
	}
	_ = s.store.SetRunState(id, store.RunRunning, step, nil)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// staleDownstream сбрасывает шаги после заданного (выход стёрт, цена оставлена).
func (s *Server) staleDownstream(runID, stepID string) {
	after := false
	steps, _ := s.store.GetSteps(runID)
	byID := map[string]*store.StepRow{}
	for _, st := range steps {
		byID[st.StepID] = st
	}
	for _, sid := range pipeline.Order {
		if sid == stepID {
			after = true
			continue
		}
		if !after {
			continue
		}
		if st, ok := byID[sid]; ok {
			st.State, st.Output, st.Error = store.StepPending, map[string]any{}, ""
			_ = s.store.UpsertStep(runID, st)
		}
	}
}

// patchRunParams обновляет параметры (скипы, модели).
func (s *Server) patchRunParams(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.store.GetRun(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Прогон не найден.", "Обновите список.", "")
		return
	}
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело.", "Передайте поля параметров.", "")
		return
	}
	mergeParams(run.Params, patch)
	if err := s.store.SetRunParams(id, run.Params); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не сохранить.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// mergeParams глубоко сливает steps, остальное — заменой.
func mergeParams(dst, src map[string]any) {
	for k, v := range src {
		if k == "steps" {
			steps, _ := dst["steps"].(map[string]any)
			if steps == nil {
				steps = map[string]any{}
				dst["steps"] = steps
			}
			if sm, ok := v.(map[string]any); ok {
				for sk, sv := range sm {
					if svm, ok := sv.(map[string]any); ok {
						cur, _ := steps[sk].(map[string]any)
						if cur == nil {
							cur = map[string]any{}
						}
						for ck, cv := range svm {
							cur[ck] = cv
						}
						steps[sk] = cur
					} else {
						steps[sk] = sv
					}
				}
			}
			continue
		}
		dst[k] = v
	}
}

// cancelRun отменяет прогон и его задачи (сделанное сохраняется).
func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetRun(id); err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Прогон не найден.", "Обновите список.", "")
		return
	}
	jobsList, _, _ := s.store.ListJobsFiltered(store.JobFilter{}, 200, 0)
	for _, j := range jobsList {
		if j.State != store.JobQueued && j.State != store.JobRunning && j.State != store.JobPaused {
			continue
		}
		var p map[string]any
		if json.Unmarshal([]byte(j.Params), &p) != nil {
			continue
		}
		if rid, _ := p["runId"].(string); rid == id {
			_, _ = s.store.RequestCancel(j.ID)
		}
	}
	_ = s.store.SetRunState(id, store.RunCancelled, "", nil)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// listRecipes отдаёт рецепты проекта (?project=&asset=).
func (s *Server) listRecipes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("project") == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужен проект.", "Укажите ?project=.", "")
		return
	}
	o, err := s.projectsSvc.Open(q.Get("project"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	all, err := recipes.List(o.Dir, r.URL.Query().Get("asset"))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не прочитать рецепты.", "Попробуйте ещё раз.", err.Error())
		return
	}
	if all == nil {
		all = []recipes.Recipe{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": all})
}

// projectReport — «чем и за сколько сделан проект».
func (s *Server) projectReport(w http.ResponseWriter, r *http.Request) {
	o, err := s.projectsSvc.Open(r.PathValue("id"))
	if err != nil {
		s.writeCommandErr(w, r, err)
		return
	}
	rep, err := recipes.Summarize(o.Dir)
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "internal",
			"Не собрать отчёт.", "Попробуйте ещё раз.", err.Error())
		return
	}
	s.writeJSON(w, http.StatusOK, rep)
}
