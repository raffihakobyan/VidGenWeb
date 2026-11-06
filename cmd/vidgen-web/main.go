// VidGen Web — локальный бэкенд видеоредактора (WEB-TZ §1).
// Слушает только 127.0.0.1, раздаёт фронт, REST API и WS прогресса.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"vidgen-web/internal/api"
	"vidgen-web/internal/config"
	"vidgen-web/internal/exporter"
	"vidgen-web/internal/jobs"
	"vidgen-web/internal/logx"
	"vidgen-web/internal/media"
	"vidgen-web/internal/pipeline"
	"vidgen-web/internal/preview"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/services"
	"vidgen-web/internal/store"
	"vidgen-web/internal/timeline"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка: "+err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Default()
	flag.StringVar(&cfg.DataDir, "data", cfg.DataDir, "каталог данных приложения")
	flag.IntVar(&cfg.Port, "port", cfg.Port, "порт на 127.0.0.1")
	flag.StringVar(&cfg.LogLevel, "loglevel", cfg.LogLevel, "уровень логов: debug|info|warn|error")
	flag.StringVar(&cfg.FFmpegPath, "ffmpeg", "", "путь к ffmpeg (по умолчанию — искать в PATH)")
	roots := flag.String("roots", "", "разрешённые корни проектов/медиа через запятую (§17)")
	flag.Parse()
	if *roots != "" {
		for _, r := range strings.Split(*roots, ",") {
			if r = strings.TrimSpace(r); r != "" {
				cfg.Roots = append(cfg.Roots, r)
			}
		}
	}

	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	token, err := cfg.LoadOrCreateToken()
	if err != nil {
		return err
	}
	logger, closeLog, err := logx.Open(cfg.LogPath(), cfg.LogLevel, config.LogMaxBytes, false)
	if err != nil {
		return fmt.Errorf("открыть лог: %w", err)
	}
	defer closeLog()

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()

	if n, err := st.MarkInterrupted(); err != nil {
		logger.Error("пометить прерванные задачи", "err", err)
	} else if n > 0 {
		logger.Info("восстановление очереди", "interrupted", n)
	}
	if n, err := st.MarkRunsInterrupted(); err != nil {
		logger.Error("пометить прерванные прогоны конвейера", "err", err)
	} else if n > 0 {
		logger.Info("восстановление конвейера", "interrupted", n)
	}
	// Временные папки задач переживают только падение или kill: живых задач
	// при старте нет, значит всё в каталоге — мусор (§12, §24).
	if entries, err := os.ReadDir(cfg.JobsDir()); err == nil {
		for _, e := range entries {
			_ = os.RemoveAll(filepath.Join(cfg.JobsDir(), e.Name()))
		}
	}
	if n, err := st.PurgeHistory(); err != nil {
		logger.Error("чистка истории задач", "err", err)
	} else if n > 0 {
		logger.Info("чистка истории задач", "removed", n)
	}

	ffmpegVer := detectFFmpeg(cfg.FFmpegPath)
	ytdlpVer := detectYtDlp()
	services.CleanupStale()
	svcMgr := services.NewManager(cfg.DataDir, logger)
	defer svcMgr.StopAll() // после runner.Stop (LIFO): сначала очередь, потом сервисы
	svcMgr.OnStart(func(id string, port int) {
		if id == "searxng" {
			_ = st.SetKV("searxng_url", fmt.Sprintf("http://127.0.0.1:%d", port))
		}
	})
	hub := jobs.NewHub()
	runner := jobs.NewRunner(st, hub, logger, cfg.JobsDir())
	importer := &media.Importer{
		FFProbePath: ffprobePath(cfg.FFmpegPath),
		FFmpegPath:  cfg.FFmpegPath,
		DerivedDir:  cfg.DerivedDir(),
	}
	runner.Register(jobs.KindMediaImport,
		jobs.NewImportHandler(st, importer, cfg.WithinRoots, runner.Notify))
	runner.Register(jobs.KindMediaProxy, jobs.NewProxyHandler(st, importer))
	projectsSvc := projects.NewService(cfg.ProjectsDir(), logger)
	keys := providers.OSKeyring{}
	keyringStatus := probeKeyring(keys, logger)
	if err := providers.SeedPresets(st); err != nil {
		logger.Error("пресеты провайдеров", "err", err)
	}
	providers.MigrateSlotKeys(st, keys)
	provReg := providers.NewRegistry(st, keys, logger)
	if err := provReg.Refresh(); err != nil {
		return fmt.Errorf("реестр провайдеров: %w", err)
	}
	runner.Register(preview.KindPreviewRender,
		preview.NewRenderHandler(st, projectsSvc, cfg.FFmpegPath, cfg.PreviewDir(), true))
	genDeps := jobs.GenDeps{Store: st, Registry: provReg, Projects: projectsSvc,
		Importer: importer, FFmpeg: cfg.FFmpegPath, DerivedDir: cfg.DerivedDir()}
	runner.Register(jobs.KindVoiceover, jobs.NewVoiceoverHandler(genDeps))
	runner.Register(jobs.KindImageGen, jobs.NewImageHandler(genDeps))
	runner.Register(jobs.KindTranscribe, jobs.NewTranscribeHandler(genDeps))
	pipeExec := pipeline.NewExecutor(st, provReg, projectsSvc, importer, cfg.FFmpegPath, cfg.DerivedDir())
	pipeDeps := jobs.PipeDeps{Exec: pipeExec}
	runner.Register(jobs.KindPipeAuto, jobs.NewPipeAutoHandler(pipeDeps))
	runner.Register(jobs.KindPipeStep, jobs.NewPipeStepHandler(pipeDeps))
	runner.Register(jobs.KindPipeBatch, jobs.NewPipeBatchHandler(pipeDeps))
	runner.Register(jobs.KindExport, exporter.NewExportHandler(exporter.ExportDeps{
		Store: st, Projects: projectsSvc, FFmpeg: cfg.FFmpegPath,
		ExportsDir: cfg.ExportsDir(), Allowed: cfg.WithinRoots,
	}))
	srcDeps := jobs.SourceDeps{Store: st, Importer: importer,
		SourcesDir: filepath.Join(cfg.DerivedDir(), "sources"), FFmpeg: cfg.FFmpegPath}
	runner.Register(jobs.KindSourceSearch, jobs.NewSourceSearchHandler(srcDeps))
	runner.Register(jobs.KindSourceFetch, jobs.NewSourceFetchHandler(srcDeps))
	runner.Register(jobs.KindLinkInsert, jobs.NewLinkInsertHandler(srcDeps))
	runner.Start()
	defer runner.Stop()
	projectsSvc.Resolver = func(assetID string) (projects.MediaInfo, bool) {
		a, err := st.GetAsset(assetID)
		if err != nil {
			return projects.MediaInfo{}, false
		}
		return projects.MediaInfo{
			Kind:   a.Kind,
			Dur:    timeline.At(a.DurTicks, a.DurTimescale),
			HasDur: a.Kind != "image",
		}, true
	}

	logger.Info("старт", "version", config.Version,
		"addr", fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		"data", cfg.DataDir, "ffmpeg", ffmpegVer)
	// Баннер в консоль: сервер foreground-процесс, молчание похоже на зависание.
	fmt.Printf("VidGen Web %s — открыт http://127.0.0.1:%d\n", config.Version, cfg.Port)
	fmt.Printf("Данные: %s | лог: %s | ffmpeg: %s\n", cfg.DataDir, cfg.LogPath(), nonEmpty(ffmpegVer, "НЕ НАЙДЕН"))
	fmt.Println("Остановка: Ctrl+C")

	srv := &http.Server{
		Addr: fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		Handler: api.New(api.Deps{
			Config: cfg, Logger: logger, Store: st, Token: token,
			FFmpegVersion: ffmpegVer, YtDlpVersion: ytdlpVer, FFmpegPath: cfg.FFmpegPath,
			PreviewDir: cfg.PreviewDir(), JobsDir: cfg.JobsDir(),
			ExportsDir: cfg.ExportsDir(),
			Hub:        hub, Runner: runner,
			Projects: projectsSvc, Importer: importer,
			Providers: provReg, Keys: keys, Services: svcMgr,
			KeyringStatus: keyringStatus,
		}).Handler(),
	}

	// Автозапуск сервисов из настроек.
	if v, _ := st.GetKV("services.autostart"); v != "" {
		for _, id := range strings.Split(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				go func() {
					if _, err := svcMgr.Start(id); err != nil {
						logger.Warn("автозапуск сервиса", "service", id, "err", err)
					}
				}()
			}
		}
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return fmt.Errorf("http-сервер: %w", err)
		}
	case <-stop:
		logger.Info("остановка по сигналу")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			return fmt.Errorf("остановить сервер: %w", err)
		}
	}
	logger.Info("остановлен")
	return nil
}

// nonEmpty возвращает s или fallback, если s пусто.
func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// ffprobePath вычисляет путь к ffprobe: рядом с явным ffmpeg или из PATH ("").
func ffprobePath(ffmpegFlag string) string {
	if ffmpegFlag == "" {
		return ""
	}
	name := "ffprobe"
	if runtime.GOOS == "windows" {
		name = "ffprobe.exe"
	}
	return filepath.Join(filepath.Dir(ffmpegFlag), name)
}

// probeKeyring проверяет связку ключей записью-чтением-удалением.
// Возвращает "ok" или текст ошибки (и в лог — сразу видно проблему с правами).
func probeKeyring(keys providers.Keystore, logger *slog.Logger) string {
	const probeID = "__probe__"
	if err := keys.Set(probeID, "probe"); err != nil {
		logger.Error("keyring недоступен для записи", "err", err)
		return "запись: " + err.Error()
	}
	if _, err := keys.Get(probeID); err != nil {
		logger.Error("keyring недоступен для чтения", "err", err)
		_ = keys.Delete(probeID)
		return "чтение: " + err.Error()
	}
	_ = keys.Delete(probeID)
	return "ok"
}

// detectYtDlp возвращает версию yt-dlp или "".
func detectYtDlp() string {
	out, err := exec.Command("yt-dlp", "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

// detectFFmpeg возвращает версию ffmpeg ("8.1.2") или "" если не найден.
func detectFFmpeg(explicit string) string {
	name := explicit
	if name == "" {
		name = "ffmpeg"
	}
	out, err := exec.Command(name, "-version").Output()
	if err != nil {
		return ""
	}
	// Первая строка: "ffmpeg version 8.1.2 ...".
	line := strings.SplitN(string(out), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) >= 3 && fields[0] == "ffmpeg" && fields[1] == "version" {
		return fields[2]
	}
	return "unknown"
}
