// Package services — локальные сервисы программы (§15 и далее).
// Запуск в один клик, свободный порт — автоматически, остановка всех
// при выходе. Новый сервис — файл + Register, без правок общего кода.
package services

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"vidgen-web/internal/logx"
)

// Def — определение сервиса.
type Def struct {
	ID          string
	Name        string
	DefaultPort int
	// Warmup — потолок ожидания готовности.
	Warmup time.Duration
	// Start запускает процесс на порту (ctx — отмена старта).
	// Возвращает управление процессом и проверку готовности.
	Start func(ctx context.Context, port int, dataDir string, log *slog.Logger) (Proc, error)
}

// Proc — запущенный процесс.
type Proc interface {
	// WaitHealthy ждёт готовности (ошибка — не дождались).
	WaitHealthy(ctx context.Context) error
	// Stop останавливает (идемпотентно).
	Stop() error
	// PID для статуса (0 — неизвестно).
	PID() int
}

// Status — состояние сервиса для API.
type Status struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Running  bool   `json:"running"`
	Starting bool   `json:"starting,omitempty"`
	Port     int    `json:"port,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Started  string `json:"startedAt,omitempty"`
	Error    string `json:"error,omitempty"`
}

type running struct {
	proc    Proc
	port    int
	started time.Time
}

// Manager — реестр и жизненный цикл сервисов.
type Manager struct {
	log     *slog.Logger
	dataDir string

	mu       sync.Mutex
	defs     map[string]*Def
	running  map[string]*running
	starting map[string]bool
	errors   map[string]string
	onStart  func(id string, port int) // хук (напр. обновить настройку URL)
}

// defaultDefs — встроенные сервисы (регистрируются из init).
var defaultDefs []*Def

// RegisterDef регистрирует встроенный сервис.
func RegisterDef(d *Def) {
	defaultDefs = append(defaultDefs, d)
}

// NewManager создаёт менеджер со встроенными сервисами.
func NewManager(dataDir string, logger *slog.Logger) *Manager {
	_ = os.MkdirAll(filepath.Join(dataDir, "services"), 0o755)
	m := &Manager{
		log:      logx.With(logger, "services"),
		dataDir:  dataDir,
		defs:     map[string]*Def{},
		running:  map[string]*running{},
		starting: map[string]bool{},
		errors:   map[string]string{},
	}
	for _, d := range defaultDefs {
		m.defs[d.ID] = d
	}
	return m
}

// Register добавляет определение (из init файла сервиса).
func (m *Manager) Register(d *Def) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defs[d.ID] = d
}

// OnStart ставит хук успешного старта.
func (m *Manager) OnStart(fn func(id string, port int)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStart = fn
}

// List перечисляет определения.
func (m *Manager) List() []*Def {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Def
	for _, d := range m.defs {
		out = append(out, d)
	}
	return out
}

// Status возвращает статус сервиса.
func (m *Manager) Status(id string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.defs[id]
	if !ok {
		return Status{}, fmt.Errorf("неизвестный сервис: %s", id)
	}
	st := Status{ID: d.ID, Name: d.Name}
	if r, ok := m.running[id]; ok {
		st.Running, st.Port, st.PID = true, r.port, r.proc.PID()
		st.Started = r.started.UTC().Format(time.RFC3339)
	}
	st.Starting = m.starting[id]
	st.Error = m.errors[id]
	return st, nil
}

// SetError записывает ошибку старта ("" — очистить).
func (m *Manager) SetError(id, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if msg == "" {
		delete(m.errors, id)
	} else {
		m.errors[id] = msg
	}
}

// Statuses — статусы всех.
func (m *Manager) Statuses() []Status {
	m.mu.Lock()
	ids := make([]string, 0, len(m.defs))
	for id := range m.defs {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	var out []Status
	for _, id := range ids {
		st, _ := m.Status(id)
		out = append(out, st)
	}
	return out
}

// LogsDir возвращает папку логов сервисов.
func (m *Manager) LogsDir() string { return filepath.Join(m.dataDir, "services") }

// Start запускает сервис: свободный порт, процесс, ожидание готовности.
// Уже запущен — возвращает текущий статус.
func (m *Manager) Start(id string) (Status, error) {
	m.mu.Lock()
	d, ok := m.defs[id]
	if !ok {
		m.mu.Unlock()
		return Status{}, fmt.Errorf("неизвестный сервис: %s", id)
	}
	if r, ok := m.running[id]; ok {
		st := Status{ID: d.ID, Name: d.Name, Running: true, Port: r.port, PID: r.proc.PID(),
			Started: r.started.UTC().Format(time.RFC3339)}
		m.mu.Unlock()
		return st, nil
	}
	if m.starting[id] {
		m.mu.Unlock()
		return Status{ID: d.ID, Name: d.Name, Starting: true}, nil
	}
	m.starting[id] = true
	delete(m.errors, id)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.starting, id)
		m.mu.Unlock()
	}()

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		port, err := m.freePort(d.DefaultPort + attempt*10)
		if err != nil {
			return Status{}, err
		}
		st, err := m.startOnPort(d, port)
		if err == nil {
			return st, nil
		}
		lastErr = err
		if !isPortBusy(err) {
			return Status{}, err
		}
		m.log.Warn("порт занят, пробую дальше", "service", id, "port", port)
	}
	return Status{}, fmt.Errorf("не нашлось свободного порта: %w", lastErr)
}

func (m *Manager) startOnPort(d *Def, port int) (Status, error) {
	warmup := d.Warmup
	if warmup <= 0 {
		warmup = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), warmup+30*time.Second)
	defer cancel()
	proc, err := d.Start(ctx, port, m.dataDir, m.log)
	if err != nil {
		return Status{}, err
	}
	if err := proc.WaitHealthy(ctx); err != nil {
		_ = proc.Stop()
		return Status{}, fmt.Errorf("%s не стал готов: %w", d.Name, err)
	}
	m.mu.Lock()
	m.running[d.ID] = &running{proc: proc, port: port, started: time.Now()}
	onStart := m.onStart
	m.mu.Unlock()
	m.log.Info("сервис запущен", "service", d.ID, "port", port, "pid", proc.PID())
	if onStart != nil {
		onStart(d.ID, port)
	}
	return m.Status(d.ID)
}

// Stop останавливает сервис (нет — тихо ок).
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	r, ok := m.running[id]
	if ok {
		delete(m.running, id)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}
	if err := r.proc.Stop(); err != nil {
		m.log.Warn("остановка сервиса", "service", id, "err", err)
		return err
	}
	m.log.Info("сервис остановлен", "service", id)
	return nil
}

// StopAll останавливает все (при выходе из программы).
func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.running))
	for id := range m.running {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		_ = m.Stop(id)
	}
}

// freePort ищет свободный порт от base вверх (до +100).
func (m *Manager) freePort(base int) (int, error) {
	for p := base; p < base+100; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		_ = l.Close()
		// Занят ли уже нашим сервисом?
		m.mu.Lock()
		busy := false
		for _, r := range m.running {
			if r.port == p {
				busy = true
				break
			}
		}
		m.mu.Unlock()
		if !busy {
			return p, nil
		}
	}
	return 0, fmt.Errorf("нет свободных портов рядом с %d", base)
}

func isPortBusy(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return contains(s, "already allocated") || contains(s, "address already in use") ||
		contains(s, "port is already")
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// CmdProc — процесс через exec (общее).
type CmdProc struct {
	cmd     *exec.Cmd
	healthy func(ctx context.Context) error
	logFile *os.File
}

// NewCmdProc оборачивает команду; вывод — в лог-файл сервисов.
func NewCmdProc(dataDir, id string, cmd *exec.Cmd, healthy func(ctx context.Context) error) (*CmdProc, error) {
	logPath := filepath.Join(dataDir, "services", id+".log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Start(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &CmdProc{cmd: cmd, healthy: healthy, logFile: f}, nil
}

// WaitHealthy ждёт готовности.
func (p *CmdProc) WaitHealthy(ctx context.Context) error {
	if p.healthy == nil {
		return nil
	}
	return p.healthy(ctx)
}

// Stop убивает процесс.
func (p *CmdProc) Stop() error {
	defer p.logFile.Close()
	if p.cmd.Process == nil {
		return nil
	}
	_ = p.cmd.Process.Kill()
	_, _ = p.cmd.Process.Wait()
	return nil
}

// PID возвращает pid.
func (p *CmdProc) PID() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// PollHTTP ждёт 200 от URL до дедлайна контекста.
func PollHTTP(ctx context.Context, url string, interval time.Duration) error {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	client := &http.Client{Timeout: 10 * time.Second}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode/100 == 2 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
