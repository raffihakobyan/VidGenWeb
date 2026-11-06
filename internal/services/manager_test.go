package services

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// dummyProc — тестовый процесс (слушает порт).
type dummyProc struct {
	port int
	ln   net.Listener
}

func (d *dummyProc) WaitHealthy(ctx context.Context) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", d.port), time.Second)
		if err == nil {
			_ = c.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("не дождались")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (d *dummyProc) Stop() error { return d.ln.Close() }
func (d *dummyProc) PID() int    { return 0 }

func dummyDef(port int) *Def {
	return &Def{
		ID: "dummy", Name: "Dummy", DefaultPort: port, Warmup: 10 * time.Second,
		Start: func(ctx context.Context, p int, _ string, _ *slog.Logger) (Proc, error) {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
			if err != nil {
				return nil, err
			}
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					_ = c.Close()
				}
			}()
			return &dummyProc{port: p, ln: ln}, nil
		},
	}
}

func TestStartStop(t *testing.T) {
	m := NewManager(t.TempDir(), slog.Default())
	m.Register(dummyDef(18231))
	st, err := m.Start("dummy")
	if err != nil || !st.Running || st.Port != 18231 {
		t.Fatalf("start: %+v %v", st, err)
	}
	// Повторный старт — тот же.
	st2, err := m.Start("dummy")
	if err != nil || st2.Port != 18231 {
		t.Fatalf("restart: %+v %v", st2, err)
	}
	if err := m.Stop("dummy"); err != nil {
		t.Fatal(err)
	}
	st3, _ := m.Status("dummy")
	if st3.Running {
		t.Fatal("не остановлен")
	}
}

func TestAutoPort(t *testing.T) {
	m := NewManager(t.TempDir(), slog.Default())
	m.Register(dummyDef(18232))
	// Занять дефолтный порт.
	occupy, err := net.Listen("tcp", "127.0.0.1:18232")
	if err != nil {
		t.Fatal(err)
	}
	defer occupy.Close()
	st, err := m.Start("dummy")
	if err != nil || !st.Running || st.Port == 18232 {
		t.Fatalf("автопорт: %+v %v", st, err)
	}
	t.Logf("выбран порт %d", st.Port)
	_ = m.Stop("dummy")
}

func TestStopAll(t *testing.T) {
	m := NewManager(t.TempDir(), slog.Default())
	m.Register(dummyDef(18234))
	if _, err := m.Start("dummy"); err != nil {
		t.Fatal(err)
	}
	m.StopAll()
	if st, _ := m.Status("dummy"); st.Running {
		t.Fatal("StopAll не остановил")
	}
}

func TestUnknown(t *testing.T) {
	m := NewManager(t.TempDir(), slog.Default())
	if _, err := m.Start("nope"); err == nil {
		t.Fatal("неизвестный сервис")
	}
}

var _ = http.MethodGet
