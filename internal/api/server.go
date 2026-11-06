// Package api — тонкие REST-обработчики (§1: логики нет, только граница).
// Контракт: docs/API-v1.md. Ошибки — словами + действие (§18).
package api

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/websocket"
	"vidgen-web/internal/config"
	"vidgen-web/internal/jobs"
	"vidgen-web/internal/logx"
	"vidgen-web/internal/media"
	"vidgen-web/internal/projects"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/services"
	"vidgen-web/internal/store"
	"vidgen-web/internal/web"
)

// Deps — зависимости HTTP-слоя.
type Deps struct {
	Config        *config.Config
	Logger        *slog.Logger
	Store         *store.Store
	Token         string
	FFmpegVersion string
	YtDlpVersion  string
	KeyringStatus string
	FFmpegPath    string
	PreviewDir    string
	JobsDir       string
	ExportsDir    string
	Hub           *jobs.Hub
	Runner        *jobs.Runner
	Projects      *projects.Service
	Importer      *media.Importer
	Providers     *providers.Registry
	Keys          providers.Keystore
	Services      *services.Manager
}

// Server — собранный HTTP-слой.
type Server struct {
	cfg         *config.Config
	log         *slog.Logger
	store       *store.Store
	token       string
	ffmpeg      string
	ytdlp       string
	keyring     string
	ffmpegPath  string
	previewDir  string
	jobsDir     string
	exportsDir  string
	hub         *jobs.Hub
	runner      *jobs.Runner
	projectsSvc *projects.Service
	importer    *media.Importer
	providers   *providers.Registry
	keys        providers.Keystore
	services    *services.Manager
	handler     http.Handler
}

// New собирает сервер: роуты, auth, CORS, раздача фронта.
func New(d Deps) *Server {
	s := &Server{
		cfg: d.Config, log: logx.With(d.Logger, logx.SubAPI), store: d.Store,
		token: d.Token, ffmpeg: d.FFmpegVersion, ytdlp: d.YtDlpVersion, keyring: d.KeyringStatus, ffmpegPath: d.FFmpegPath,
		previewDir: d.PreviewDir, jobsDir: d.JobsDir, exportsDir: d.ExportsDir,
		hub: d.Hub, runner: d.Runner,
		projectsSvc: d.Projects, importer: d.Importer,
		providers: d.Providers, keys: d.Keys,
		services: d.Services,
	}
	mux := http.NewServeMux()
	s.routes(mux)
	var h http.Handler = mux
	h = s.cors(h)
	h = s.auth(h)
	h = s.requestLog(h)
	s.handler = h
	return s
}

// Handler возвращает собранный обработчик.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes(mux *http.ServeMux) {
	// Служебные.
	mux.HandleFunc("GET /api/v1/health", s.health)
	// Задачи.
	mux.HandleFunc("GET /api/v1/jobs", s.listJobs)
	mux.HandleFunc("POST /api/v1/jobs", s.createJob)
	mux.Handle("GET /api/v1/jobs/stream", websocket.Handler(s.jobsStream))
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.getJob)
	mux.HandleFunc("DELETE /api/v1/jobs/{id}", s.cancelJob)
	mux.HandleFunc("GET /api/v1/jobs/{id}/log", s.getJobLog)
	mux.HandleFunc("POST /api/v1/jobs/{id}/retry", s.retryJob)
	// Проекты.
	mux.HandleFunc("GET /api/v1/projects", s.listProjects)
	mux.HandleFunc("POST /api/v1/projects", s.createProject)
	mux.HandleFunc("GET /api/v1/projects/{id}", s.getProject)
	mux.HandleFunc("DELETE /api/v1/projects/{id}", s.deleteProject)
	mux.HandleFunc("GET /api/v1/projects/{id}/document", s.getDocument)
	mux.HandleFunc("POST /api/v1/projects/{id}/commands", s.applyCommand)
	mux.HandleFunc("POST /api/v1/projects/{id}/undo", s.undoProject)
	mux.HandleFunc("POST /api/v1/projects/{id}/redo", s.redoProject)
	mux.HandleFunc("GET /api/v1/projects/{id}/preview/frame", s.previewFrame)
	mux.HandleFunc("POST /api/v1/projects/{id}/preview/render", s.previewRender)
	mux.HandleFunc("GET /api/v1/projects/{id}/preview/file", s.previewFile)
	mux.HandleFunc("POST /api/v1/projects/{id}/subtitles/import", s.subtitleImport)
	mux.HandleFunc("GET /api/v1/projects/{id}/subtitles/export", s.subtitleExport)
	mux.HandleFunc("GET /api/v1/projects/{id}/subtitles/glyphs", s.subtitleGlyphs)
	mux.HandleFunc("GET /api/v1/fonts", s.listFonts)
	mux.HandleFunc("GET /api/v1/dict", s.listDict)
	mux.HandleFunc("POST /api/v1/dict", s.setDict)
	mux.HandleFunc("DELETE /api/v1/dict", s.deleteDict)
	// Конвейер.
	mux.HandleFunc("POST /api/v1/pipeline/runs", s.createRun)
	mux.HandleFunc("POST /api/v1/pipeline/batch", s.createBatch)
	mux.HandleFunc("GET /api/v1/pipeline/runs", s.listRuns)
	mux.HandleFunc("GET /api/v1/pipeline/runs/{id}", s.getRun)
	mux.HandleFunc("DELETE /api/v1/pipeline/runs/{id}", s.cancelRun)
	mux.HandleFunc("PATCH /api/v1/pipeline/runs/{id}/params", s.patchRunParams)
	mux.HandleFunc("POST /api/v1/pipeline/runs/{id}/continue", s.continueRun)
	mux.HandleFunc("POST /api/v1/pipeline/runs/{id}/steps/{step}/run", s.runStepJob)
	mux.HandleFunc("POST /api/v1/pipeline/runs/{id}/steps/{step}/approve", s.approveStep)
	mux.HandleFunc("PUT /api/v1/pipeline/runs/{id}/steps/{step}/output", s.editStepOutput)
	mux.HandleFunc("POST /api/v1/pipeline/runs/{id}/steps/{step}/pick-variant", s.pickVariant)
	mux.HandleFunc("POST /api/v1/pipeline/runs/{id}/steps/{step}/invalidate", s.invalidateStep)
	// Рецепты.
	mux.HandleFunc("GET /api/v1/recipes", s.listRecipes)
	mux.HandleFunc("GET /api/v1/projects/{id}/report", s.projectReport)
	// Источники и инструменты.
	mux.HandleFunc("GET /api/v1/sources/plugins", s.listSourcePlugins)
	mux.HandleFunc("POST /api/v1/sources/search", s.searchSources)
	mux.HandleFunc("POST /api/v1/sources/fetch", s.fetchSource)
	mux.HandleFunc("POST /api/v1/sources/ytdlp", s.fetchLink)
	mux.HandleFunc("POST /api/v1/tools/ytdlp/update", s.updateYtdlp)
	mux.HandleFunc("GET /api/v1/settings", s.getSettings)
	mux.HandleFunc("PUT /api/v1/settings", s.putSettings)
	mux.HandleFunc("GET /api/v1/services", s.listServices)
	mux.HandleFunc("POST /api/v1/services/{id}/start", s.startService)
	mux.HandleFunc("POST /api/v1/services/{id}/stop", s.stopService)
	mux.HandleFunc("GET /api/v1/diagnostics/preview", s.previewDiagnostics)
	mux.HandleFunc("POST /api/v1/diagnostics/export", s.exportDiagnostics)
	// Экспорт.
	mux.HandleFunc("GET /api/v1/fx", s.listFx)
	mux.HandleFunc("GET /api/v1/exports/presets", s.listPresets)
	mux.HandleFunc("POST /api/v1/exports/preflight", s.preflightExport)
	mux.HandleFunc("POST /api/v1/exports", s.createExport)
	mux.HandleFunc("GET /api/v1/exports/file", s.exportFile)
	// Библиотека.
	mux.HandleFunc("GET /api/v1/library", s.listAssets)
	mux.HandleFunc("POST /api/v1/library", s.importAsset)
	mux.HandleFunc("GET /api/v1/library/tags", s.listTags)
	mux.HandleFunc("GET /api/v1/library/{id}", s.getAsset)
	mux.HandleFunc("PATCH /api/v1/library/{id}", s.patchAsset)
	mux.HandleFunc("DELETE /api/v1/library/{id}", s.deleteAsset)
	mux.HandleFunc("POST /api/v1/library/{id}/relink", s.relinkAsset)
	mux.HandleFunc("GET /api/v1/library/{id}/file", s.assetFile)
	// Провайдеры.
	mux.HandleFunc("GET /api/v1/providers", s.listProviders)
	mux.HandleFunc("POST /api/v1/providers", s.createProvider)
	mux.HandleFunc("PUT /api/v1/providers/{id}", s.updateProvider)
	mux.HandleFunc("DELETE /api/v1/providers/{id}", s.deleteProvider)
	mux.HandleFunc("PUT /api/v1/providers/{id}/key", s.setProviderKey)
	mux.HandleFunc("DELETE /api/v1/providers/{id}/key", s.deleteProviderKey)
	mux.HandleFunc("POST /api/v1/providers/{id}/check", s.checkProvider)
	mux.HandleFunc("GET /api/v1/providers/{id}/voices", s.listVoices)
	mux.HandleFunc("POST /api/v1/providers/{id}/voices", s.createVoice)
	mux.HandleFunc("POST /api/v1/providers/{id}/voices/transcribe", s.transcribeSample)
	// Остальное по контракту — заглушки с честным 501.
	mux.HandleFunc("/api/v1/pipeline/", s.notImplemented("конвейер — W4"))

	mux.HandleFunc("/api/v1/recipes", s.notImplemented("рецепты — W4"))

	// Неизвестный адрес API — честный 404 в конверте ошибки. Без этого запрос
	// проваливался в SPA-фолбэк и получал 200 с index.html: клиент «успешно»
	// читал HTML вместо JSON (так старая сборка «отвечала» на новые адреса).
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Нет такого адреса API.", "Обновите страницу: фронт и сервер разных версий.", "")
	})
	// Фронт — последним (SPA-фолбэк и токен внутри).
	mux.Handle("/", web.Handler(s.token))
}

// --- middleware ---

// auth требует Bearer-токен для /api/* (фронт — без токена, он локален).
// Для WS токен можно передать query ?token= (браузер не ставит заголовки в WS).
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		got := ""
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			got = strings.TrimPrefix(h, "Bearer ")
		} else if t := r.URL.Query().Get("token"); t != "" {
			got = t
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			s.writeErr(w, r, http.StatusUnauthorized, "not_authorized",
				"Нет доступа: неверный или отсутствующий токен.",
				"Перезапустите приложение — фронт подхватит токен сам.", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// cors разрешает только localhost (§17).
func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if isLocalRequest(r) && (origin == "" || isLocalOrigin(origin)) {
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			if r.Method == http.MethodOptions {
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		s.writeErr(w, r, http.StatusForbidden, "origin_denied",
			"Запрос отклонён: сервер принимает только локальные источники.",
			"Открывайте редактор с этого же компьютера.", "")
	})
}

// isLocalHost — имя хоста этого компьютера (без порта).
func isLocalHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// isLocalOrigin сверяет хост Origin точно. Сравнение по префиксу пропускало
// http://localhost.evil.tld — а главная страница несёт токен доступа.
func isLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && isLocalHost(u.Hostname())
}

// isLocalRequest — запрос адресован локальному имени. Чужой домен, который
// резолвится в 127.0.0.1 (DNS rebinding), получил бы страницу с токеном
// как «свой» источник: Origin у таких запросов нет вовсе.
func isLocalRequest(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return isLocalHost(strings.Trim(host, "[]"))
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.log.Debug("запрос", "method", r.Method, "path", r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// --- handlers ---

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "version": config.Version, "ffmpeg": s.ffmpeg, "ytdlp": s.ytdlp, "keyring": s.keyring,
	})
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, total, err := s.store.ListJobsFiltered(store.JobFilter{
		State: q.Get("status"), Kind: q.Get("kind"),
	}, queryInt(r, "limit", 50), queryInt(r, "offset", 0))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не удалось прочитать очередь задач.", "Попробуйте обновить страницу.", err.Error())
		return
	}
	if items == nil {
		items = []*store.Job{}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// --- helpers ---

func (s *Server) notImplemented(what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.writeErr(w, r, http.StatusNotImplemented, "not_implemented",
			"Пока недоступно: "+what+".", "Следите за дорожной картой в WEB-TZ §23.", "")
	}
}

// APIError — конверт ошибки по docs/API-v1.md.
type APIError struct {
	Message string `json:"message"`
	Action  string `json:"action,omitempty"`
	Details string `json:"details,omitempty"`
	Code    string `json:"code"`
}

func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, status int, code, message, action, details string) {
	if status >= 500 {
		s.log.Error("ошибка api", "status", status, "code", code, "path", r.URL.Path, "details", details)
	}
	s.writeJSON(w, status, map[string]any{"error": APIError{
		Message: message, Action: action, Details: details, Code: code,
	}})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
