package services

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// SearXNG в Docker: официальный образ, фиксированное имя контейнера.
const (
	searxngImage     = "searxng/searxng:latest"
	searxngContainer = "vidgen-searxng"
	searxngDefault   = 8888
)

func init() {
	RegisterDef(&Def{
		ID:          "searxng",
		Name:        "SearXNG",
		DefaultPort: searxngDefault,
		Warmup:      3 * time.Minute, // первая загрузка образа
		Start:       startSearxng,
	})
}

func dockerOK(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "docker", "info").Run(); err != nil {
		return fmt.Errorf("Docker недоступен — установите и запустите Docker, затем повторите")
	}
	return nil
}

const searxngSettings = `use_default_settings: true
server:
  secret_key: "vidgen-web-searxng-local"
  limiter: false
search:
  formats:
    - html
    - json
`

func startSearxng(ctx context.Context, port int, dataDir string, log *slog.Logger) (Proc, error) {
	if err := dockerOK(ctx); err != nil {
		return nil, err
	}
	// Прибрать зависший контейнер с прошлых запусков.
	_ = exec.CommandContext(ctx, "docker", "rm", "-f", searxngContainer).Run()

	sxDir := filepath.Join(dataDir, "services", "searxng")
	if err := os.MkdirAll(sxDir, 0o755); err != nil {
		return nil, fmt.Errorf("создать каталог конфигурации: %w", err)
	}
	cfgFile := filepath.Join(sxDir, "settings.yml")
	if err := os.WriteFile(cfgFile, []byte(searxngSettings), 0o644); err != nil {
		return nil, fmt.Errorf("записать settings.yml: %w", err)
	}

	base := fmt.Sprintf("http://127.0.0.1:%d/", port)
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm",
		"--name", searxngContainer,
		"-p", fmt.Sprintf("127.0.0.1:%d:8080", port),
		"-v", fmt.Sprintf("%s:/etc/searxng/settings.yml:ro", cfgFile),
		"-e", "BASE_URL="+base,
		searxngImage)
	proc, err := NewCmdProc(dataDir, "searxng", cmd, func(hctx context.Context) error {
		return PollHTTP(hctx, base+"search?q=test&format=json", 2*time.Second)
	})
	if err != nil {
		return nil, err
	}
	return &dockerProc{CmdProc: proc, container: searxngContainer}, nil
}

// dockerProc — CmdProc + гарантированное удаление контейнера.
type dockerProc struct {
	*CmdProc
	container string
}

// Stop убивает клиента и сносит контейнер.
func (p *dockerProc) Stop() error {
	_ = p.CmdProc.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "docker", "rm", "-f", p.container).Run()
	return nil
}

// CleanupStale сносит зависшие контейнеры программы (при старте).
func CleanupStale() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "docker", "info").Run(); err != nil {
		return
	}
	_ = exec.CommandContext(ctx, "docker", "rm", "-f", searxngContainer).Run()
}
