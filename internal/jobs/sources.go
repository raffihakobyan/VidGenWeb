package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"vidgen-web/internal/media"
	"vidgen-web/internal/sources"
	"vidgen-web/internal/store"
)

// Виды задач источников (§12, §15).
const (
	KindSourceSearch = "source.search"
	KindSourceFetch  = "source.fetch"
	KindLinkInsert   = "link.insert"
)

// SourceDeps — зависимости источников.
type SourceDeps struct {
	Store      *store.Store
	Importer   *media.Importer
	SourcesDir string
	FFmpeg     string
}

// NewSourceSearchHandler: source.search {plugin, query, license?, limit?, base?}.
func NewSourceSearchHandler(d SourceDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			Plugin  string `json:"plugin"`
			Query   string `json:"query"`
			License string `json:"license"`
			Limit   int    `json:"limit"`
			Base    string `json:"base"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil {
			return "", 0, fmt.Errorf("параметры: %w", err)
		}
		if strings.TrimSpace(p.Query) == "" {
			return "", 0, fmt.Errorf("пустой запрос")
		}
		plug, ok := sources.Get(p.Plugin)
		if !ok {
			return "", 0, fmt.Errorf("неизвестный источник: %s", p.Plugin)
		}
		base := p.Base
		if base == "" && p.Plugin == "searxng" {
			if v, _ := d.Store.GetKV("searxng_url"); v != "" {
				base = v
			}
		}
		jc.Progress(0.2, "поиск…")
		hits, err := plug.Search(ctx, base, p.Query, p.License, p.Limit)
		if err != nil {
			return "", 0, err
		}
		jc.Logf("найдено: %d", len(hits))
		jc.Progress(1, "готово")
		out, _ := json.Marshal(map[string]any{"hits": hits})
		return string(out), 0, nil
	}
}

// NewSourceFetchHandler: source.fetch {url, title?, author?, license?, source?}.
func NewSourceFetchHandler(d SourceDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			URL     string `json:"url"`
			Title   string `json:"title"`
			Author  string `json:"author"`
			License string `json:"license"`
			Source  string `json:"source"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.URL == "" {
			return "", 0, fmt.Errorf("нужен url")
		}
		if p.Source == "" {
			p.Source = "web"
		}
		jc.Progress(0.1, "скачивание…")
		raw, err := downloadFile(ctx, p.URL)
		if err != nil {
			return "", 0, err
		}
		ext := sniffExt(p.URL, raw)
		_ = os.MkdirAll(d.SourcesDir, 0o755)
		name := fmt.Sprintf("src-%s%s", media.NewID()[:12], ext)
		path := filepath.Join(d.SourcesDir, name)
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			return "", 0, err
		}
		asset, _, err := d.Importer.Import(path, nil)
		if err != nil {
			_ = os.Remove(path)
			return "", 0, fmt.Errorf("файл не похож на медиа: %w", err)
		}
		if p.Title != "" {
			asset.Name = p.Title
		}
		id, _, err := d.Store.UpsertAsset(asset)
		if err != nil {
			return "", 0, err
		}
		today := time.Now().Format("2006-01-02")
		_ = d.Store.SetAttribution(id, p.Source, p.Author, p.License, today)
		media.Derive(ctx, d.Importer, d.Store, id, jc.TmpDir, jc.Logf)
		jc.Progress(1, "готово")
		out, _ := json.Marshal(map[string]any{"assetId": id})
		return string(out), 0, nil
	}
}

// downloadFile качает файл (до 100 МБ, 120 с).
func downloadFile(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "VidGenWeb/1.0")
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("скачать: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("скачать: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("пустой ответ")
	}
	return raw, nil
}

// sniffExt угадывает расширение по URL и magic.
func sniffExt(url string, raw []byte) string {
	if i := strings.LastIndex(url, "."); i >= 0 {
		ext := strings.ToLower(url[i:])
		if len(ext) <= 5 {
			switch ext {
			case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".mp4", ".mov", ".mp3", ".wav", ".ogg":
				return ext
			}
		}
	}
	if len(raw) > 4 {
		switch {
		case raw[0] == 0xFF && raw[1] == 0xD8:
			return ".jpg"
		case string(raw[1:4]) == "PNG":
			return ".png"
		case string(raw[:4]) == "RIFF":
			return ".wav"
		case string(raw[:3]) == "ID3" || (raw[0] == 0xFF && raw[1]&0xE0 == 0xE0):
			return ".mp3"
		}
	}
	return ".bin"
}

// NewLinkInsertHandler: link.insert — yt-dlp (§15).
// {url, mode: video|audio|section, quality?: best|720|480, fromSec?, toSec?}.
func NewLinkInsertHandler(d SourceDeps) Handler {
	return func(ctx context.Context, jc *Ctx) (string, float64, error) {
		var p struct {
			URL     string  `json:"url"`
			Mode    string  `json:"mode"`
			Quality string  `json:"quality"`
			FromSec float64 `json:"fromSec"`
			ToSec   float64 `json:"toSec"`
		}
		if err := json.Unmarshal([]byte(jc.Job.Params), &p); err != nil || p.URL == "" {
			return "", 0, fmt.Errorf("нужен url")
		}
		if p.Mode == "" {
			p.Mode = "video"
		}
		bin, err := ytdlpBin(d.Store)
		if err != nil {
			return "", 0, err
		}
		// Метаданные (имя/автор/дата) — без скачивания.
		metaCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		metaOut, _ := exec.CommandContext(metaCtx, bin, "--no-playlist", "--skip-download",
			"--print", "%(uploader)s|%(title)s|%(upload_date)s", p.URL).CombinedOutput()
		uploader, title, date := "", p.URL, ""
		if parts := strings.SplitN(strings.TrimSpace(string(metaOut)), "|", 3); len(parts) == 3 {
			uploader, title, date = parts[0], parts[1], parts[2]
		}
		if uploader == "NA" {
			uploader = ""
		}
		if title == "" || title == "NA" {
			title = p.URL
		}
		args := []string{"--no-playlist", "--restrict-filenames",
			"-o", filepath.Join(jc.TmpDir, "%(title).60s-%(id)s.%(ext)s")}
		switch p.Mode {
		case "audio":
			args = append(args, "-x", "--audio-format", "mp3")
		case "section":
			if p.ToSec <= p.FromSec {
				return "", 0, fmt.Errorf("отрезок: toSec должно быть больше fromSec")
			}
			args = append(args,
				"--download-sections", fmt.Sprintf("*%s-%s", fmtSec(p.FromSec), fmtSec(p.ToSec)),
				"--force-keyframes-at-cuts")
			fallthrough
		case "video":
			h := "1080"
			if p.Quality == "720" {
				h = "720"
			} else if p.Quality == "480" {
				h = "480"
			}
			args = append(args, "-f", fmt.Sprintf("bv*[height<=%s]+ba/b[height<=%s]/b", h, h),
				"--merge-output-format", "mp4")
		default:
			return "", 0, fmt.Errorf("режим: video, audio или section")
		}
		args = append(args, "--newline", "--progress", p.URL)
		jc.Logf("yt-dlp: %s", title)
		if err := runYtdlp(ctx, bin, args, func(f float64) { jc.Progress(f, "скачивание…") }); err != nil {
			if ctx.Err() != nil || jc.Cancelled() {
				return "", 0, fmt.Errorf("отменена")
			}
			return "", 0, fmt.Errorf("yt-dlp: %w", err)
		}
		// Импорт скачанного.
		entries, err := os.ReadDir(jc.TmpDir)
		if err != nil {
			return "", 0, err
		}
		var ids []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".ytdl") ||
				strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".txt") {
				continue
			}
			// Из временной папки задачи — в постоянную: папку задачи runner
			// удаляет сразу после задачи, и ассет остался бы без файла.
			_ = os.MkdirAll(d.SourcesDir, 0o755)
			path := filepath.Join(d.SourcesDir, jc.Job.ID[:8]+"-"+name)
			if err := moveFile(filepath.Join(jc.TmpDir, name), path); err != nil {
				return "", 0, fmt.Errorf("сохранить скачанное: %w", err)
			}
			asset, _, err := d.Importer.Import(path, nil)
			if err != nil {
				jc.Logf("пропуск %s: %s", name, err)
				continue
			}
			id, _, err := d.Store.UpsertAsset(asset)
			if err != nil {
				return "", 0, err
			}
			_ = d.Store.SetAttribution(id, p.URL, uploader, "see source", date)
			media.Derive(ctx, d.Importer, d.Store, id, jc.TmpDir, jc.Logf)
			ids = append(ids, id)
		}
		if len(ids) == 0 {
			return "", 0, fmt.Errorf("yt-dlp ничего не скачал")
		}
		jc.Progress(1, "готово")
		out, _ := json.Marshal(map[string]any{"assetIds": ids, "title": title})
		return string(out), 0, nil
	}
}

// ytdlpBin находит бинарник: настройка → PATH.
func ytdlpBin(st *store.Store) (string, error) {
	if v, _ := st.GetKV("ytdlp_path"); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v, nil
		}
		return "", fmt.Errorf("yt-dlp по пути из настроек не найден: %s", v)
	}
	if p, err := exec.LookPath("yt-dlp"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("yt-dlp не найден. Установите (brew install yt-dlp) или укажите путь в настройках")
}

// fmtSec форматирует секунды для --download-sections.
func fmtSec(sec float64) string {
	h := int(sec) / 3600
	m := (int(sec) % 3600) / 60
	s := sec - float64(h*3600+m*60)
	return fmt.Sprintf("%02d:%02d:%05.2f", h, m, s)
}

// runYtdlp выполняет yt-dlp с прогрессом из stdout ([download] NN%).
func runYtdlp(ctx context.Context, bin string, args []string, progress func(float64)) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	var lastErr string
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "[download]") && strings.Contains(line, "%") {
			// [download]  42.0% of ...
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				pct := strings.TrimSuffix(fields[1], "%")
				if f, err := strconv.ParseFloat(pct, 64); err == nil {
					progress(f / 100)
				}
			}
		} else if strings.HasPrefix(line, "ERROR") {
			lastErr = line
		}
	}
	if err := cmd.Wait(); err != nil {
		if lastErr != "" {
			return fmt.Errorf("%s", strings.TrimPrefix(lastErr, "ERROR: "))
		}
		return err
	}
	return nil
}

// moveFile переносит файл; между разными томами — копией с удалением.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}
