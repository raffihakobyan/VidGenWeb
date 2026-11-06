package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"vidgen-web/internal/logx"
	"vidgen-web/internal/store"
)

// Классы ресурсов (§12, упрощённые: без GPU/ANE).
const (
	ClassCPU     = "cpu"     // ½ ядер
	ClassNetwork = "network" // 4
	ClassDisk    = "disk"    // 2
)

// MaxAttempts — попыток выполнения задачи (первая + повторы).
const MaxAttempts = 3

// ClassFor отображает вид задачи на класс ресурсов.
func ClassFor(kind string) string {
	switch {
	case hasPrefix(kind, "media.import"), hasPrefix(kind, "link.insert"):
		return ClassDisk
	case hasPrefix(kind, "export"), hasPrefix(kind, "media.proxy"):
		return ClassCPU
	default:
		return ClassNetwork
	}
}

func hasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}

// Ctx — контекст выполнения задачи для обработчика.
type Ctx struct {
	Job      *store.Job
	Store    *store.Store
	TmpDir   string // job-<uuid>: удаляется при любом исходе
	Log      *slog.Logger
	ctx      context.Context
	store_   *store.Store
	lastPush time.Time
	hub      *Hub
}

// Progress сообщает прогресс (throttle 300 мс, финал — всегда).
func (c *Ctx) Progress(p float64, msg string) {
	now := time.Now()
	if p < 1 && now.Sub(c.lastPush) < 300*time.Millisecond {
		return
	}
	c.lastPush = now
	_ = c.store_.TouchProgress(c.Job.ID, p, msg)
	c.hub.Broadcast(Event{JobID: c.Job.ID, State: store.JobRunning, Progress: p, Message: msg})
}

// Logf пишет строку в лог задачи.
func (c *Ctx) Logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	c.Log.Info(line)
	_ = c.store_.AppendLog(c.Job.ID, line)
}

// Cancelled проверяет cooperative-отмену.
func (c *Ctx) Cancelled() bool {
	select {
	case <-c.ctx.Done():
		return true
	default:
		return c.store_.CancelRequested(c.Job.ID)
	}
}

// Handler выполняет задачу: (resultJSON, cost, err).
// Ошибка, обёрнутая в Retryable, — повтор с backoff; отмена — через Ctx.Cancelled.
type Handler func(ctx context.Context, jc *Ctx) (result string, cost float64, err error)

// RetryableError — повторимая ошибка.
type RetryableError struct{ Err error }

func (e *RetryableError) Error() string { return e.Err.Error() }

// Retryable помечает ошибку как повторимую.
func Retryable(err error) error { return &RetryableError{Err: err} }

// Runner — исполнитель очереди.
type Runner struct {
	store    *store.Store
	hub      *Hub
	log      *slog.Logger
	jobsDir  string
	handlers map[string]Handler
	sems     map[string]chan struct{}
	wake     chan struct{}
	stop     chan struct{}
	wg       sync.WaitGroup
	paused   atomic.Bool
	stopping atomic.Bool
	mu       sync.Mutex
	cancels  map[string]context.CancelFunc // идущие задачи
}

// NewRunner создаёт исполнителя.
func NewRunner(st *store.Store, hub *Hub, logger *slog.Logger, jobsDir string) *Runner {
	cpu := runtime.NumCPU() / 2
	if cpu < 1 {
		cpu = 1
	}
	return &Runner{
		store:    st,
		hub:      hub,
		log:      logx.With(logger, logx.SubJobs),
		jobsDir:  jobsDir,
		handlers: map[string]Handler{},
		sems: map[string]chan struct{}{
			ClassCPU:     make(chan struct{}, cpu),
			ClassNetwork: make(chan struct{}, 4),
			ClassDisk:    make(chan struct{}, 2),
		},
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}, 1),
		cancels: map[string]context.CancelFunc{},
	}
}

// Register привязывает обработчик к виду задач.
func (r *Runner) Register(kind string, h Handler) { r.handlers[kind] = h }

// Known — вид задач зарегистрирован.
func (r *Runner) Known(kind string) bool {
	_, ok := r.handlers[kind]
	return ok
}

// Notify будит опрос (вызывать после постановки задачи).
func (r *Runner) Notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// SetPaused ставит очередь на паузу (идущие продолжают).
func (r *Runner) SetPaused(p bool) { r.paused.Store(p) }

// Start запускает опрос очереди.
func (r *Runner) Start() {
	r.wg.Add(1)
	go r.loop()
}

// Stop останавливает опрос и ждёт идущих (до 30 с).
func (r *Runner) Stop() {
	select {
	case r.stop <- struct{}{}:
	default:
	}
	// Идущим — отмена контекста: ffmpeg и yt-dlp без неё дорабатывают до
	// конца и держат выход. Их задачи остаются «идущими» в базе и при
	// следующем старте честно станут «прерванными».
	r.stopping.Store(true)
	r.mu.Lock()
	for _, cancel := range r.cancels {
		cancel()
	}
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		r.log.Warn("остановка: не все задачи завершились за 30 с")
	}
}

func (r *Runner) loop() {
	defer r.wg.Done()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-r.wake:
			r.pump()
		case <-tick.C:
			r.pump()
		}
	}
}

// pump забирает по одной задаче, пока есть свободные слоты.
func (r *Runner) pump() {
	if r.paused.Load() {
		return
	}
	for {
		// Берём только задачи классов со свободным слотом: раньше первая
		// задача занятого класса останавливала всю очередь (и мигала
		// «идёт»/«ждёт» каждые полсекунды), хотя слоты других классов пустовали.
		// Слоты занимает только pump, поэтому свободный не исчезнет до захвата.
		job, err := r.store.ClaimNextWhere(func(kind string) bool {
			sem := r.sems[ClassFor(kind)]
			return len(sem) < cap(sem)
		})
		if err != nil {
			r.log.Error("забрать задачу", "err", err)
			return
		}
		if job == nil {
			return
		}
		sem := r.sems[ClassFor(job.Kind)]
		sem <- struct{}{}
		r.wg.Add(1)
		go r.run(job, sem)
	}
}

func (r *Runner) run(job *store.Job, sem chan struct{}) {
	defer r.wg.Done()
	defer func() { <-sem }()
	tmp := filepath.Join(r.jobsDir, "job-"+job.ID)
	_ = os.MkdirAll(tmp, 0o755)
	// Временная папка удаляется при любом исходе (§12).
	defer os.RemoveAll(tmp)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.mu.Lock()
	r.cancels[job.ID] = cancel
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.cancels, job.ID)
		r.mu.Unlock()
	}()
	// Отмена пользователем — флаг в базе. Обработчики смотрят на ctx (через
	// него же убиваются ffmpeg и yt-dlp), поэтому флаг переводим в отмену
	// контекста: без этого «Отменить» отвечало ok, а процесс шёл до конца.
	go func() {
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if r.store.CancelRequested(job.ID) {
					cancel()
					return
				}
			}
		}
	}()
	jc := &Ctx{Job: job, Store: r.store, TmpDir: tmp,
		Log: logx.Job(r.log, job.ID), ctx: ctx, store_: r.store, hub: r.hub}
	jc.Logf("старт: %s", job.Kind)
	r.hub.Broadcast(Event{JobID: job.ID, State: store.JobRunning, Message: job.Kind})

	h, ok := r.handlers[job.Kind]
	if !ok {
		// Неизвестный вид — сразу провал словами, без повторов.
		msg := fmt.Sprintf("неизвестный вид задачи: %s", job.Kind)
		jc.Logf("%s", msg)
		_ = r.store.Finish(job.ID, store.JobFailed, "", msg)
		r.hub.Broadcast(Event{JobID: job.ID, State: store.JobFailed, Message: msg})
		return
	}
	result, cost, err := h(ctx, jc)
	if r.stopping.Load() && err != nil {
		jc.Logf("прервана остановкой сервера")
		return // останется «идущей» — старт сервера пометит прерванной
	}
	if jc.Cancelled() && err != nil {
		msg := "отменена пользователем"
		jc.Logf("%s", msg)
		_ = r.store.Finish(job.ID, store.JobCancelled, "", msg)
		r.hub.Broadcast(Event{JobID: job.ID, State: store.JobCancelled, Message: msg})
		return
	}
	if err != nil {
		if _, ok := err.(*RetryableError); ok && jobAttempts(r.store, job.ID) < MaxAttempts {
			n := jobAttempts(r.store, job.ID) + 1
			setAttempts(r.store, job.ID, n)
			backoff := time.Duration(n*n) * 2 * time.Second
			jc.Logf("попытка %d/%d не удалась (%s), повтор через %s", n, MaxAttempts, err, backoff)
			r.hub.Broadcast(Event{JobID: job.ID, State: store.JobQueued,
				Message: fmt.Sprintf("повтор через %s", backoff)})
			go func() {
				time.Sleep(backoff)
				_ = r.store.RetryJob(job.ID)
				r.Notify()
			}()
			return
		}
		jc.Logf("провал: %s", err)
		_ = r.store.Finish(job.ID, store.JobFailed, "", err.Error())
		r.hub.Broadcast(Event{JobID: job.ID, State: store.JobFailed, Message: err.Error()})
		return
	}
	if cost > 0 {
		_ = r.store.AddCost(job.ID, cost)
	}
	jc.Logf("готово")
	_ = r.store.Finish(job.ID, store.JobDone, result, "")
	r.hub.Broadcast(Event{JobID: job.ID, State: store.JobDone, Progress: 1, Cost: cost})
}

// attempts — счётчик попыток в колонке params? Нет: отдельная колонка.
func jobAttempts(st *store.Store, id string) int {
	var n int
	_ = st.DB.QueryRow(`SELECT attempts FROM jobs WHERE id=?`, id).Scan(&n)
	return n
}

func setAttempts(st *store.Store, id string, n int) {
	_, _ = st.DB.Exec(`UPDATE jobs SET attempts=? WHERE id=?`, n, id)
}
