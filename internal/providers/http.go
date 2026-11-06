package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vidgen-web/internal/store"
)

// Таймауты (§6.3).
const (
	TimeoutTextImage  = 180 * time.Second
	TimeoutSpeech     = 120 * time.Second
	TimeoutPoll       = 60 * time.Second
	TimeoutTranscribe = 300 * time.Second
	AsyncWaitMax      = 5 * time.Minute
	MaxAttemptsSame   = 3
	BackoffCap        = 60 * time.Second
	RestAfterFails    = 3
	RestDuration      = 5 * time.Minute
)

// Call — вызов с ключом, таймаутом и контекстом отмены.
type Call struct {
	ctx    context.Context
	Rec    *store.ProviderRecord
	Key    string
	Client *http.Client
}

// NewCall собирает вызов. Контекст прерывает HTTP (отмена задачи).
func NewCall(ctx context.Context, rec *store.ProviderRecord, key string, timeout time.Duration) *Call {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Call{ctx: ctx, Rec: rec, Key: key, Client: &http.Client{Timeout: timeout}}
}

// authValue форматирует ключ: "" → "Bearer {key}", "-" → голый ключ,
// "none" → "" (заголовок не ставится, ключ едет иначе — напр. в query),
// иначе prefix+key.
func authValue(rec *store.ProviderRecord, key string) string {
	switch rec.AuthPrefix {
	case "-":
		return key
	case "none":
		return ""
	case "":
		return "Bearer " + key
	default:
		return rec.AuthPrefix + key
	}
}

// authHeader — имя заголовка ("" = Authorization).
func authHeader(rec *store.ProviderRecord) string {
	if rec.AuthHeader != "" {
		return rec.AuthHeader
	}
	return "Authorization"
}

// setHeaders ставит авторизацию, JSON, User-Agent и доп. заголовки записи.
func (c *Call) setHeaders(req *http.Request, jsonBody bool) {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "VidGenWeb/1.0")
	}
	if v := authValue(c.Rec, c.Key); v != "" {
		req.Header.Set(authHeader(c.Rec), v)
	}
	if jsonBody {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.Rec.Headers {
		req.Header.Set(k, v)
	}
}

// PostJSON отправляет JSON и возвращает статус, тело (до 8 МБ), ошибку сети.
func (c *Call) PostJSON(url string, body any) (int, []byte, http.Header, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, nil, err
	}
	c.setHeaders(req, true)
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, data, resp.Header, err
}

// PostJSONExtra — POST с дополнительными заголовками (поверх записи).
func (c *Call) PostJSONExtra(url string, body any, extra map[string]string) (int, []byte, http.Header, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, nil, err
	}
	c.setHeaders(req, true)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, data, resp.Header, err
}

// GetJSON — GET с разбором JSON-ответа.
func (c *Call) GetJSON(url string, out any) (int, []byte, http.Header, error) {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	c.setHeaders(req, false)
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return 0, nil, nil, err
	}
	if resp.StatusCode/100 == 2 && out != nil {
		if jerr := json.Unmarshal(data, out); jerr != nil {
			return resp.StatusCode, data, resp.Header, jerr
		}
	}
	return resp.StatusCode, data, resp.Header, nil
}

// GetBytes скачивает байты (аудио/картинки по URL).
func (c *Call) GetBytes(url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("скачивание: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// fail строит CallError из неуспешного ответа.
func (c *Call) fail(status int, body []byte, header http.Header) *CallError {
	return classifyHTTP(status, errorSnippet(body), parseRetryAfter(header, body))
}

// errorSnippet вытаскивает message из JSON-ошибки (без ключей — только текст).
func errorSnippet(body []byte) string {
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return firstLine(body, 160)
	}
	if e, ok := v["error"].(map[string]any); ok {
		if m, ok := e["message"].(string); ok {
			return cut(m, 200)
		}
	}
	for _, k := range []string{"message", "detail", "error", "msg"} {
		if m, ok := v[k].(string); ok && m != "" {
			return cut(m, 200)
		}
	}
	return firstLine(body, 160)
}

func cut(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n-1] + "…"
	}
	return s
}

func firstLine(body []byte, n int) string {
	s := string(body)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return cut(strings.TrimSpace(s), n)
}

// parseRetryAfter читает Retry-After из заголовка или тела.
func parseRetryAfter(h http.Header, body []byte) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if d := parseDelay(v); d > 0 {
			return d
		}
	}
	var v map[string]any
	if json.Unmarshal(body, &v) != nil {
		return 0
	}
	for _, k := range []string{"retry_after", "retryAfter", "retry_after_seconds", "estimated_time"} {
		switch n := v[k].(type) {
		case float64:
			if n > 0 {
				return time.Duration(n * float64(time.Second))
			}
		case string:
			if d := parseDelay(n); d > 0 {
				return d
			}
		}
	}
	// HF кладёт estimated_time внутрь error? нет — чаще рядом. Проверено выше.
	return 0
}

func parseDelay(s string) time.Duration {
	s = strings.TrimSpace(s)
	if secs, err := strconv.ParseFloat(s, 64); err == nil && secs > 0 {
		return time.Duration(secs * float64(time.Second))
	}
	if tm, err := http.ParseTime(s); err == nil {
		return time.Until(tm)
	}
	return 0
}

// joinURL склеивает base и path без двойных слэшей.
func joinURL(base, path string) string {
	return strings.TrimSuffix(base, "/") + "/" + strings.TrimPrefix(path, "/")
}
