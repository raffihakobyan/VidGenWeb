package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"vidgen-web/internal/media"
	"vidgen-web/internal/pipeline"
)

// Виды задач конвейера.
const (
	KindPipeAuto  = "pipeline.auto"
	KindPipeStep  = "pipeline.step"
	KindPipeBatch = "pipeline.batch"
	// KindExport — задача экспорта (обработчик в internal/exporter).
	KindExport = "export"
)

// PipeDeps — зависимости конвейерных обработчиков.
type PipeDeps struct {
	Exec *pipeline.Executor
}

// NewPipeAutoHandler: pipeline.auto {runId} — все шаги подряд.
func NewPipeAutoHandler(d PipeDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			RunID string `json:"runId"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.RunID == "" {
			return "", 0, fmt.Errorf("в задаче нет runId")
		}
		err := d.Exec.RunAuto(p.RunID, jc.TmpDir, jc.Cancelled,
			func(f float64, msg string) { jc.Progress(f, msg) },
			func(format string, args ...any) { jc.Logf(format, args...) })
		if err != nil {
			if jc.Cancelled() {
				return "", 0, fmt.Errorf("отменена")
			}
			return "", 0, err
		}
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"runId": p.RunID})
		return string(res), 0, nil
	}
}

// NewPipeStepHandler: pipeline.step {runId, stepId, force?} — один шаг.
// Пошаговый режим после шага встаёт на awaiting (приёмка).
func NewPipeStepHandler(d PipeDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			RunID  string `json:"runId"`
			StepID string `json:"stepId"`
			Force  bool   `json:"force"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.RunID == "" || p.StepID == "" {
			return "", 0, fmt.Errorf("нужны runId и stepId")
		}
		row, err := d.Exec.RunStep(p.RunID, p.StepID, jc.TmpDir, p.Force,
			func(f float64, msg string) { jc.Progress(f, msg) },
			func(format string, args ...any) { jc.Logf(format, args...) })
		if err != nil {
			return "", 0, err
		}
		// Пошаговый режим: встать на приёмку.
		run, _ := d.Exec.Store.GetRun(p.RunID)
		if run != nil && run.Mode == "step" && (row.State == "done" || row.State == "cached") {
			_ = d.Exec.Store.SetRunState(p.RunID, "awaiting", p.StepID, nil)
		}
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"runId": p.RunID, "stepId": p.StepID, "state": row.State})
		return string(res), 0, nil
	}
}

// NewPipeBatchHandler: pipeline.batch {topics[], params} — темы строго подряд.
// Параллельность пачки — 1. Рендер в пакете не запускается никогда.
func NewPipeBatchHandler(d PipeDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			RunID  string         `json:"runId"`
			Topics []string       `json:"topics"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.RunID == "" {
			return "", 0, fmt.Errorf("в задаче нет runId")
		}
		if len(p.Topics) == 0 {
			return "", 0, fmt.Errorf("пустой список тем")
		}
		var items []map[string]any
		save := func(state string) {
			_ = d.Exec.Store.SetRunState(p.RunID, state, "", map[string]any{"items": items})
		}
		for i, topic := range p.Topics {
			if jc.Cancelled() {
				save("cancelled")
				return "", 0, fmt.Errorf("отменена")
			}
			jc.Progress(float64(i)/float64(len(p.Topics)), fmt.Sprintf("тема %d/%d…", i+1, len(p.Topics)))
			params := map[string]any{}
			for k, v := range p.Params {
				params[k] = v
			}
			params["topic"] = topic
			child, err := d.Exec.Store.CreateRun(media.NewID(), "auto", params)
			if err != nil {
				items = append(items, map[string]any{"topic": topic, "state": "failed", "error": err.Error()})
				save("running")
				continue
			}
			jc.Logf("тема %d/%d: %s", i+1, len(p.Topics), topic)
			err = d.Exec.RunAuto(child.ID, jc.TmpDir, jc.Cancelled,
				func(f float64, msg string) {
					jc.Progress((float64(i)+f)/float64(len(p.Topics)), msg)
				},
				func(format string, args ...any) { jc.Logf(format, args...) })
			item := map[string]any{"topic": topic, "runId": child.ID}
			if err != nil {
				// Потеря сети посреди пачки — явный пропуск, не битый проект (§24).
				item["state"] = "failed"
				item["error"] = err.Error()
				jc.Logf("тема пропущена: %s", err)
			} else {
				item["state"] = "done"
				if cr, err := d.Exec.Store.GetRun(child.ID); err == nil {
					if pid, ok := cr.Result["projectId"].(string); ok {
						item["projectId"] = pid
					}
				}
			}
			items = append(items, item)
			save("running")
		}
		save("done")
		jc.Progress(1, "готово")
		res, _ := json.Marshal(map[string]any{"runId": p.RunID, "items": items})
		return string(res), 0, nil
	}
}
