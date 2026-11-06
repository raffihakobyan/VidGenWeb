package jobs

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vidgen-web/internal/store"
)

// TestCancelCleanup: отмена mid-run не оставляет job-папку.
func TestCancelCleanup(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	jobsDir := filepath.Join(dir, "jobs")
	_ = os.MkdirAll(jobsDir, 0o755)
	r := NewRunner(st, NewHub(), slog.Default(), jobsDir)
	r.Register("sleep", func(ctx context.Context, jc *Ctx) (string, float64, error) {
		// Долгая работа с cooperative-проверками.
		for i := 0; i < 100; i++ {
			if jc.Cancelled() {
				return "", 0, context.Canceled
			}
			time.Sleep(50 * time.Millisecond)
		}
		return "{}", 0, nil
	})
	r.Start()
	defer r.Stop()
	job, err := st.CreateJob("j1", "sleep", "{}")
	if err != nil {
		t.Fatal(err)
	}
	r.Notify()
	// Дождаться старта.
	for i := 0; i < 50; i++ {
		time.Sleep(50 * time.Millisecond)
		if j, _ := st.GetJob(job.ID); j.State == store.JobRunning {
			break
		}
	}
	if ok, _ := st.RequestCancel(job.ID); !ok {
		t.Fatal("не отменилась")
	}
	// Дождаться финала.
	var final string
	for i := 0; i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
		if j, _ := st.GetJob(job.ID); j.State == store.JobCancelled || j.State == store.JobDone {
			final = j.State
			break
		}
	}
	if final != store.JobCancelled {
		t.Fatalf("state=%s", final)
	}
	entries, _ := os.ReadDir(jobsDir)
	if len(entries) != 0 {
		t.Fatalf("мусор: %v", entries)
	}
}

// TestRestartRecovery: running → interrupted после рестарта, очередь жива.
func TestRestartRecovery(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.CreateJob("r1", "export", "{}"); err != nil {
		t.Fatal(err)
	}
	_, _ = st.DB.Exec(`UPDATE jobs SET state='running' WHERE id='r1'`)
	if _, err := st.CreateJob("q1", "export", "{}"); err != nil {
		t.Fatal(err)
	}
	n, err := st.MarkInterrupted()
	if err != nil || n != 1 {
		t.Fatalf("marked=%d err=%v", n, err)
	}
	if j, _ := st.GetJob("r1"); j.State != store.JobInterrupted {
		t.Fatalf("r1=%s", j.State)
	}
	if j, _ := st.GetJob("q1"); j.State != store.JobQueued {
		t.Fatalf("q1=%s", j.State)
	}
	// Следующая задача забирается.
	next, err := st.ClaimNext()
	if err != nil || next == nil || next.ID != "q1" {
		t.Fatalf("claim=%+v %v", next, err)
	}
}
