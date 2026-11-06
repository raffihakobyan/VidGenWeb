package store

import (
	"encoding/json"
	"time"
)

// Состояния прогона и шагов (§11).
const (
	RunRunning   = "running"
	RunAwaiting  = "awaiting" // пошаговый режим ждёт решения
	RunDone      = "done"
	RunFailed    = "failed"
	RunCancelled = "cancelled"

	StepPending  = "pending"
	StepRunning  = "running"
	StepDone     = "done"
	StepCached   = "cached" // взято из кэша
	StepFailed   = "failed"
	StepSkipped  = "skipped"
	StepAwaiting = "awaiting" // выполнен, ждёт приёмки (пошаговый)
)

const pipelineSchema = `
CREATE TABLE IF NOT EXISTS pipeline_runs (
	id TEXT PRIMARY KEY,
	mode TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'running',
	params_json TEXT NOT NULL DEFAULT '{}',
	current TEXT NOT NULL DEFAULT '',
	result_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS pipeline_steps (
	run_id TEXT NOT NULL,
	step_id TEXT NOT NULL,
	state TEXT NOT NULL DEFAULT 'pending',
	output_json TEXT NOT NULL DEFAULT '{}',
	cache_keys TEXT NOT NULL DEFAULT '[]',
	cost REAL NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (run_id, step_id)
);
CREATE TABLE IF NOT EXISTS pipeline_cache (
	key TEXT PRIMARY KEY,
	output_json TEXT NOT NULL,
	created_at TEXT NOT NULL
);
`

// Run — прогон конвейера.
type Run struct {
	ID        string         `json:"id"`
	Mode      string         `json:"mode"` // auto|step|batch-item
	State     string         `json:"state"`
	Params    map[string]any `json:"params"`
	Current   string         `json:"current"`
	Result    map[string]any `json:"result"`
	CreatedAt string         `json:"createdAt"`
	UpdatedAt string         `json:"updatedAt"`
}

// StepRow — состояние шага.
type StepRow struct {
	RunID     string         `json:"-"`
	StepID    string         `json:"stepId"`
	State     string         `json:"state"`
	Output    map[string]any `json:"output"`
	CacheKeys []string       `json:"cacheKeys,omitempty"`
	Cost      float64        `json:"cost"`
	Attempts  int            `json:"attempts"`
	Error     string         `json:"error,omitempty"`
	UpdatedAt string         `json:"updatedAt"`
}

// CreateRun создаёт прогон.
func (s *Store) CreateRun(id, mode string, params map[string]any) (*Run, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	pj, _ := json.Marshal(params)
	_, err := s.DB.Exec(`INSERT INTO pipeline_runs (id, mode, state, params_json, result_json, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?)`, id, mode, RunRunning, string(pj), "{}", now, now)
	if err != nil {
		return nil, err
	}
	return s.GetRun(id)
}

// GetRun возвращает прогон.
// MarkRunsInterrupted переводит прогоны и шаги, оставшиеся «идущими» после
// остановки сервера, в провал с понятной причиной: их задача уже прервана,
// и без этого прогон навсегда висел бы «идёт» без кнопки «продолжить».
func (s *Store) MarkRunsInterrupted() (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.DB.Exec(`UPDATE pipeline_steps SET state=?, error=? WHERE state=?`,
		StepFailed, "сервер был остановлен во время шага", StepRunning); err != nil {
		return 0, err
	}
	res, err := s.DB.Exec(`UPDATE pipeline_runs SET state=?, updated_at=? WHERE state=?`,
		RunFailed, now, RunRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) GetRun(id string) (*Run, error) {
	r := &Run{}
	var pj, rj string
	err := s.DB.QueryRow(`SELECT id, mode, state, params_json, current, result_json, created_at, updated_at
		FROM pipeline_runs WHERE id=?`, id).Scan(
		&r.ID, &r.Mode, &r.State, &pj, &r.Current, &rj, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(pj), &r.Params)
	_ = json.Unmarshal([]byte(rj), &r.Result)
	if r.Params == nil {
		r.Params = map[string]any{}
	}
	if r.Result == nil {
		r.Result = map[string]any{}
	}
	return r, nil
}

// ListRuns возвращает прогоны (новые первые).
func (s *Store) ListRuns(limit int) ([]*Run, error) {
	rows, err := s.DB.Query(`SELECT id, mode, state, params_json, current, result_json, created_at, updated_at
		FROM pipeline_runs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Run
	for rows.Next() {
		r := &Run{}
		var pj, rj string
		if err := rows.Scan(&r.ID, &r.Mode, &r.State, &pj, &r.Current, &rj,
			&r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(pj), &r.Params)
		_ = json.Unmarshal([]byte(rj), &r.Result)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetRunState меняет состояние (и текущий шаг / результат опционально).
func (s *Store) SetRunState(id, state, current string, result map[string]any) error {
	if result != nil {
		rj, _ := json.Marshal(result)
		_, err := s.DB.Exec(`UPDATE pipeline_runs SET state=?, current=?, result_json=?, updated_at=?
			WHERE id=?`, state, current, string(rj), nowStr(), id)
		return err
	}
	_, err := s.DB.Exec(`UPDATE pipeline_runs SET state=?, current=?, updated_at=?
		WHERE id=?`, state, current, nowStr(), id)
	return err
}

// SetRunParams обновляет параметры прогона (переопределения шагов).
func (s *Store) SetRunParams(id string, params map[string]any) error {
	pj, _ := json.Marshal(params)
	_, err := s.DB.Exec(`UPDATE pipeline_runs SET params_json=?, updated_at=? WHERE id=?`,
		string(pj), nowStr(), id)
	return err
}

// UpsertStep пишет состояние шага.
func (s *Store) UpsertStep(runID string, st *StepRow) error {
	oj, _ := json.Marshal(st.Output)
	ck, _ := json.Marshal(st.CacheKeys)
	_, err := s.DB.Exec(`INSERT INTO pipeline_steps
		(run_id, step_id, state, output_json, cache_keys, cost, attempts, error, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(run_id, step_id) DO UPDATE SET
		state=excluded.state, output_json=excluded.output_json, cache_keys=excluded.cache_keys,
		cost=excluded.cost, attempts=excluded.attempts, error=excluded.error,
		updated_at=excluded.updated_at`,
		runID, st.StepID, st.State, string(oj), string(ck),
		st.Cost, st.Attempts, st.Error, nowStr())
	return err
}

// GetSteps возвращает шаги прогона.
func (s *Store) GetSteps(runID string) ([]*StepRow, error) {
	rows, err := s.DB.Query(`SELECT step_id, state, output_json, cache_keys, cost, attempts, error, updated_at
		FROM pipeline_steps WHERE run_id=?`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*StepRow
	for rows.Next() {
		st := &StepRow{RunID: runID}
		var oj, ck string
		if err := rows.Scan(&st.StepID, &st.State, &oj, &ck, &st.Cost, &st.Attempts,
			&st.Error, &st.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(oj), &st.Output)
		_ = json.Unmarshal([]byte(ck), &st.CacheKeys)
		if st.Output == nil {
			st.Output = map[string]any{}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// CacheGet/CachePut — кэш шагов по хешу (§11).
func (s *Store) StepCacheGet(key string) (map[string]any, bool) {
	var raw string
	if err := s.DB.QueryRow(`SELECT output_json FROM pipeline_cache WHERE key=?`, key).Scan(&raw); err != nil {
		return nil, false
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, false
	}
	return out, true
}

// StepCachePut кладёт вывод в кэш (держим 2000 свежих).
func (s *Store) StepCachePut(key string, output map[string]any) error {
	oj, _ := json.Marshal(output)
	_, err := s.DB.Exec(`INSERT INTO pipeline_cache (key, output_json, created_at) VALUES (?,?,?)
		ON CONFLICT(key) DO UPDATE SET output_json=excluded.output_json`,
		key, string(oj), nowStr())
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`DELETE FROM pipeline_cache WHERE key NOT IN
		(SELECT key FROM pipeline_cache ORDER BY created_at DESC LIMIT 2000)`)
	return err
}

// StepCacheDel стирает ключи (инвалидация).
func (s *Store) StepCacheDel(keys []string) error {
	for _, k := range keys {
		if _, err := s.DB.Exec(`DELETE FROM pipeline_cache WHERE key=?`, k); err != nil {
			return err
		}
	}
	return nil
}
