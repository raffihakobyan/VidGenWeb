package store

import (
	"database/sql"
	"strings"
	"time"
)

// Job — строка таблицы jobs (§12).
type Job struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	State      string  `json:"state"`
	Params     string  `json:"params"`
	Progress   float64 `json:"progress"`
	Message    string  `json:"message"`
	Cost       float64 `json:"cost"`
	Priority   int     `json:"priority"`
	DependsOn  string  `json:"dependsOn,omitempty"`
	Result     string  `json:"result,omitempty"`
	CreatedAt  string  `json:"createdAt"`
	UpdatedAt  string  `json:"updatedAt"`
	StartedAt  *string `json:"startedAt,omitempty"`
	FinishedAt *string `json:"finishedAt,omitempty"`
}

const jobCols = `id, kind, state, params, progress, message, cost, priority,
	depends_on, result, created_at, updated_at, started_at, finished_at`

func scanJob(rows interface{ Scan(...any) error }) (*Job, error) {
	j := &Job{}
	err := rows.Scan(&j.ID, &j.Kind, &j.State, &j.Params, &j.Progress,
		&j.Message, &j.Cost, &j.Priority, &j.DependsOn, &j.Result,
		&j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt)
	return j, err
}

func nowStr() string { return time.Now().UTC().Format(time.RFC3339) }

// CreateJob ставит задачу в очередь.
func (s *Store) CreateJob(id, kind, params string) (*Job, error) {
	return s.CreateJobFull(id, kind, params, 0, "")
}

// CreateJobFull — с приоритетом и зависимостями (id через запятую).
func (s *Store) CreateJobFull(id, kind, params string, priority int, dependsOn string) (*Job, error) {
	now := nowStr()
	_, err := s.DB.Exec(
		`INSERT INTO jobs (id, kind, state, params, priority, depends_on, created_at, updated_at)
		 VALUES (?,?,?,?,?,?,?,?)`,
		id, kind, JobQueued, params, priority, dependsOn, now, now)
	if err != nil {
		return nil, err
	}
	return s.GetJob(id)
}

// GetJob возвращает задачу по id.
func (s *Store) GetJob(id string) (*Job, error) {
	return scanJob(s.DB.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id=?`, id))
}

// GetJobLog возвращает лог задачи.
func (s *Store) GetJobLog(id string) (string, error) {
	var l string
	err := s.DB.QueryRow(`SELECT log FROM jobs WHERE id=?`, id).Scan(&l)
	return l, err
}

// ListJobs возвращает задачи (новые первые). Совместимость с W0.
func (s *Store) ListJobs(limit, offset int) ([]*Job, error) {
	out, _, err := s.ListJobsFiltered(JobFilter{}, limit, offset)
	return out, err
}

// JobFilter — фильтр списка задач.
type JobFilter struct {
	State string
	Kind  string
}

// ListJobsFiltered — список + общее число.
func (s *Store) ListJobsFiltered(f JobFilter, limit, offset int) ([]*Job, int, error) {
	where := "1=1"
	var args []any
	if f.State != "" {
		where += " AND state=?"
		args = append(args, f.State)
	}
	if f.Kind != "" {
		where += " AND kind=?"
		args = append(args, f.Kind)
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM jobs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query(`SELECT `+jobCols+` FROM jobs WHERE `+where+
		` ORDER BY created_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, j)
	}
	return out, total, rows.Err()
}

// ClaimNext атомарно забирает следующую задачу с выполненными зависимостями.
// Порядок: приоритет, затем старые первые. Нет подходящей — (nil, nil).
func (s *Store) ClaimNext() (*Job, error) { return s.ClaimNextWhere(nil) }

// ClaimNextWhere забирает первую готовую задачу, вид которой принимает accept
// (nil — любую). Исполнитель так пропускает задачи классов без свободных
// слотов: очередь экспортов не должна держать сетевую задачу, и наоборот.
func (s *Store) ClaimNextWhere(accept func(kind string) bool) (*Job, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+jobCols+` FROM jobs
		WHERE state=? ORDER BY priority DESC, created_at ASC`, JobQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pick *Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		if (accept == nil || accept(j.Kind)) && depsDone(tx, j.DependsOn) {
			pick = j
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if pick == nil {
		return nil, nil
	}
	now := nowStr()
	if _, err := tx.Exec(`UPDATE jobs SET state=?, started_at=?, updated_at=?
		WHERE id=? AND state=?`, JobRunning, now, now, pick.ID, JobQueued); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	pick.State = JobRunning
	return pick, nil
}

// depsDone — все зависимости в done.
func depsDone(tx *sql.Tx, dependsOn string) bool {
	dependsOn = strings.TrimSpace(dependsOn)
	if dependsOn == "" {
		return true
	}
	for _, id := range strings.Split(dependsOn, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		var st string
		if err := tx.QueryRow(`SELECT state FROM jobs WHERE id=?`, id).Scan(&st); err != nil || st != JobDone {
			return false
		}
	}
	return true
}

// TouchProgress обновляет прогресс и сообщение (throttle — на вызывающем).
func (s *Store) TouchProgress(id string, progress float64, message string) error {
	_, err := s.DB.Exec(`UPDATE jobs SET progress=?, message=?, updated_at=?
		WHERE id=?`, progress, message, nowStr(), id)
	return err
}

// AppendLog дописывает строку в лог задачи (храним хвост ~64 КБ).
func (s *Store) AppendLog(id, line string) error {
	if !strings.HasSuffix(line, "\n") {
		line += "\n"
	}
	_, err := s.DB.Exec(`UPDATE jobs SET log=substr(log || ?, -65536), updated_at=?
		WHERE id=?`, line, nowStr(), id)
	return err
}

// AddCost прибавляет стоимость.
func (s *Store) AddCost(id string, cost float64) error {
	_, err := s.DB.Exec(`UPDATE jobs SET cost=cost+?, updated_at=? WHERE id=?`,
		cost, nowStr(), id)
	return err
}

// Finish завершает задачу: done/failed/cancelled + результат.
func (s *Store) Finish(id, state, result, message string) error {
	now := nowStr()
	_, err := s.DB.Exec(`UPDATE jobs SET state=?, result=?, message=?,
		progress=CASE WHEN ?= 'done' THEN 1 ELSE progress END,
		updated_at=?, finished_at=? WHERE id=?`,
		state, result, message, state, now, now, id)
	return err
}

// RequestCancel просит отмены: queued → сразу cancelled; running/paused — флаг.
func (s *Store) RequestCancel(id string) (bool, error) {
	now := nowStr()
	res, err := s.DB.Exec(`UPDATE jobs SET state=?, message=?, updated_at=?, finished_at=?
		WHERE id=? AND state IN ('queued','paused')`,
		JobCancelled, "отменена пользователем", now, now, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	res, err = s.DB.Exec(`UPDATE jobs SET cancel_req=1, updated_at=? WHERE id=? AND state=?`,
		now, id, JobRunning)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CancelRequested — проверяет флаг отмены (workers опрашивают).
func (s *Store) CancelRequested(id string) bool {
	var f int
	if err := s.DB.QueryRow(`SELECT cancel_req FROM jobs WHERE id=?`, id).Scan(&f); err != nil {
		return false
	}
	return f != 0
}

// RetryFailed возвращает задачу в очередь (повтор с backoff — на runner).
func (s *Store) RetryJob(id string) error {
	_, err := s.DB.Exec(`UPDATE jobs SET state=?, progress=0, message=?,
		cancel_req=0, updated_at=?, finished_at=NULL WHERE id=? AND state IN ('failed','cancelled','interrupted')`,
		JobQueued, "возвращена в очередь", nowStr(), id)
	return err
}
