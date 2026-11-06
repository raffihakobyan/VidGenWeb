// Package pipeline — конвейеры генерации (§11): Тема → проект.
// Шаги подключаемые (§21.3): новый шаг — тип с входом/параметрами/выходом/хешем.
// Кэш шагов по SHA-256 входов; прогон переживает рестарт; отмена хранит сделанное.
package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
)

// Шаги конвейера (порядок фиксирован, шаги скипабельны).
const (
	SScript   = "script"
	SFact     = "factcheck"
	SScenes   = "scenes"
	SVoice    = "voiceover"
	SPrompts  = "prompts"
	SImages   = "images"
	SMusic    = "music"
	SAssembly = "assembly"
)

// Order — порядок шагов.
var Order = []string{SScript, SFact, SScenes, SVoice, SPrompts, SImages, SMusic, SAssembly}

// Output — вывод шага.
type Output struct {
	Data      map[string]any
	Cost      float64
	Trail     []providers.Attempt
	CacheKeys []string
	Warnings  []string
}

// Ctx — контекст шага.
type Ctx struct {
	Context    context.Context
	Store      *store.Store
	Registry   *providers.Registry
	Projects   *projects.Service
	Importer   *media.Importer
	FFmpeg     string
	DerivedDir string
	TmpDir     string
	Run        *store.Run
	Prior      map[string]map[string]any
	Params     map[string]any
	Step       map[string]any // переопределения шага
	Progress   func(p float64, msg string)
	Logf       func(format string, args ...any)
}

// Step — шаг конвейера.
type Step interface {
	ID() string
	// Needs — обязательные предшественники (должны быть done/cached/awaiting).
	Needs() []string
	// CacheKey — ключ кэша ("" — не кэшировать).
	CacheKey(ctx *Ctx) string
	// Run выполняет шаг.
	Run(ctx *Ctx) (*Output, error)
}

// KeyOf считает ключ кэша из частей (JSON каноничен — ключи сортируются).
func KeyOf(stepID string, v any) string {
	raw, _ := json.Marshal(v)
	h := sha256.New()
	h.Write([]byte(stepID + "\x00"))
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// --- чтение параметров ---

// PMap достаёт вложенный map.
func PMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

// PString читает строку (def — по умолчанию).
func PString(m map[string]any, key, def string) string {
	if v, ok := m[key].(string); ok && v != "" {
		return v
	}
	return def
}

// PFloat читает число.
func PFloat(m map[string]any, key string, def float64) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return def
}

// PInt читает целое.
func PInt(m map[string]any, key string, def int) int {
	return int(PFloat(m, key, float64(def)))
}

// PBool читает флаг.
func PBool(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}

// StepConfig возвращает конфиг шага (params.steps[id]).
func StepConfig(params map[string]any, stepID string) map[string]any {
	return PMap(PMap(params, "steps"), stepID)
}

// Executor — исполнитель прогонов.
type Executor struct {
	Store      *store.Store
	Registry   *providers.Registry
	Projects   *projects.Service
	Importer   *media.Importer
	FFmpeg     string
	DerivedDir string
	Steps      map[string]Step
}

// NewExecutor собирает исполнитель со всеми шагами.
func NewExecutor(st *store.Store, reg *providers.Registry, svc *projects.Service, im *media.Importer, ffmpeg, derived string) *Executor {
	e := &Executor{Store: st, Registry: reg, Projects: svc, Importer: im,
		FFmpeg: ffmpeg, DerivedDir: derived, Steps: map[string]Step{}}
	for _, s := range []Step{
		&stepScript{}, &stepFact{}, &stepScenes{}, &stepVoice{},
		&stepPrompts{}, &stepImages{}, &stepMusic{}, &stepAssembly{},
	} {
		e.Steps[s.ID()] = s
	}
	return e
}

// priorOutputs собирает выводы принятых шагов.
func (e *Executor) priorOutputs(runID string) (map[string]map[string]any, error) {
	rows, err := e.Store.GetSteps(runID)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, r := range rows {
		if r.State == store.StepDone || r.State == store.StepCached || r.State == store.StepAwaiting {
			out[r.StepID] = r.Output
		}
	}
	return out, nil
}

// RunStep выполняет один шаг (с кэшем и персистентностью).
// force — мимо кэша. Возвращает строку шага.
func (e *Executor) RunStep(runID, stepID, tmpDir string, force bool,
	progress func(float64, string), logf func(string, ...any)) (*store.StepRow, error) {
	run, err := e.Store.GetRun(runID)
	if err != nil {
		return nil, err
	}
	step, ok := e.Steps[stepID]
	if !ok {
		return nil, fmt.Errorf("неизвестный шаг: %s", stepID)
	}
	prior, err := e.priorOutputs(runID)
	if err != nil {
		return nil, err
	}
	for _, need := range step.Needs() {
		if _, ok := prior[need]; !ok {
			return nil, fmt.Errorf("шаг %s требует сначала %s", stepID, need)
		}
	}
	cfg := StepConfig(run.Params, stepID)
	if PBool(cfg, "skip", false) {
		row := &store.StepRow{StepID: stepID, State: store.StepSkipped, Output: map[string]any{}}
		_ = e.Store.UpsertStep(runID, row)
		return row, nil
	}
	ctx := &Ctx{
		Context: context.Background(), Store: e.Store, Registry: e.Registry,
		Projects: e.Projects, Importer: e.Importer, FFmpeg: e.FFmpeg,
		DerivedDir: e.DerivedDir, TmpDir: tmpDir, Run: run,
		Prior: prior, Params: run.Params, Step: cfg,
		Progress: progress, Logf: logf,
	}
	// Кэш.
	if !force {
		if key := step.CacheKey(ctx); key != "" {
			if cached, hit := e.Store.StepCacheGet(key); hit {
				logf("шаг %s: взято из кэша", stepID)
				row := &store.StepRow{StepID: stepID, State: store.StepCached,
					Output: cached, CacheKeys: []string{key}}
				_ = e.Store.UpsertStep(runID, row)
				return row, nil
			}
		}
	}
	_ = e.Store.UpsertStep(runID, &store.StepRow{StepID: stepID, State: store.StepRunning})
	out, err := step.Run(ctx)
	if err != nil {
		row := &store.StepRow{StepID: stepID, State: store.StepFailed, Error: err.Error()}
		_ = e.Store.UpsertStep(runID, row)
		return row, err
	}
	if key := step.CacheKey(ctx); key != "" {
		_ = e.Store.StepCachePut(key, out.Data)
		out.CacheKeys = append(out.CacheKeys, key)
	}
	trailRaw, _ := json.Marshal(out.Trail)
	_ = trailRaw
	row := &store.StepRow{StepID: stepID, State: store.StepDone,
		Output: out.Data, CacheKeys: out.CacheKeys, Cost: out.Cost}
	// След — внутрь вывода (для рецептов и UI).
	if len(out.Trail) > 0 {
		var arr []any
		raw, _ := json.Marshal(out.Trail)
		_ = json.Unmarshal(raw, &arr)
		row.Output["_trail"] = arr
	}
	if len(out.Warnings) > 0 {
		row.Output["_warnings"] = out.Warnings
	}
	_ = e.Store.UpsertStep(runID, row)
	return row, nil
}

// RunAuto выполняет все нескipped-шаги подряд (возобновляет готовые).
// shouldCancel проверяется между шагами.
func (e *Executor) RunAuto(runID, tmpDir string, shouldCancel func() bool,
	progress func(float64, string), logf func(string, ...any)) error {
	_ = e.Store.SetRunState(runID, store.RunRunning, "", nil)
	var totalCost float64
	var warnings []string
	for i, stepID := range Order {
		if shouldCancel() {
			_ = e.Store.SetRunState(runID, store.RunCancelled, stepID, nil)
			return fmt.Errorf("отменено")
		}
		_ = e.Store.SetRunState(runID, store.RunRunning, stepID, nil)
		base := float64(i) / float64(len(Order))
		row, err := e.RunStep(runID, stepID, tmpDir, false,
			func(p float64, msg string) {
				progress(base+p/float64(len(Order)), fmt.Sprintf("%s: %s", stepID, msg))
			}, logf)
		if err != nil {
			_ = e.Store.SetRunState(runID, store.RunFailed, stepID, nil)
			return fmt.Errorf("шаг %s: %w", stepID, err)
		}
		totalCost += row.Cost
		if ws, ok := row.Output["_warnings"].([]any); ok {
			for _, w := range ws {
				if s, ok := w.(string); ok {
					warnings = append(warnings, stepID+": "+s)
				}
			}
		}
		progress(float64(i+1)/float64(len(Order)), fmt.Sprintf("%s: готово", stepID))
	}
	result := map[string]any{
		"cost": totalCost, "warnings": warnings,
		"finishedAt": time.Now().UTC().Format(time.RFC3339),
	}
	if rows, err := e.Store.GetSteps(runID); err == nil {
		for _, r := range rows {
			if r.StepID == SAssembly {
				if pid, ok := r.Output["projectId"].(string); ok {
					result["projectId"] = pid
				}
			}
		}
	}
	_ = e.Store.SetRunState(runID, store.RunDone, "", result)
	return nil
}
