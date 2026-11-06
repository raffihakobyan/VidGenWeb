// Package providers — API-провайдеры ИИ (§6): записи, диалекты,
// цепочка резерва. Локальных моделей нет — только сеть.
// Ключ — только в keyring ОС, в структурах его нет.
package providers

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Provider — единый интерфейс (§6.2). Вызывающий код диалекта не знает.
type Provider interface {
	GenerateText(ctx context.Context, req TextRequest) (TextResult, error)
	GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error)
	SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error)
	Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error)
}

// TextRequest — генерация текста.
type TextRequest struct {
	Model       string
	System      string
	Prompt      string
	Temperature float64 // 0 = по умолчанию провайдера
	MaxTokens   int     // 0 = по умолчанию
}

// TextResult — текст + расход для цены.
type TextResult struct {
	Text         string
	InputTokens  int
	OutputTokens int
}

// ImageRequest — генерация картинки.
type ImageRequest struct {
	Model    string
	Prompt   string
	Negative string // негативный промпт (где поддерживается)
	Width    int    // 0 = по умолчанию провайдера
	Height   int
	Seed     int64 // 0 = случайный; фиксированный seed проекта — из вызывающего
	Extra    map[string]string
}

// SpeechRequest — синтез речи.
type SpeechRequest struct {
	Model    string
	Voice    string
	Language string // hy|ru|en
	Text     string
	Rate     float64 // 0 = 1.0
	Format   string  // "" = mp3
	// Extra — разовые overrides поверх Extra записи
	// (elevenLabs: stability, similarity_boost, output_format…).
	Extra map[string]string
}

// TranscribeRequest — распознавание.
type TranscribeRequest struct {
	Model       string
	Audio       []byte // файл целиком
	Filename    string
	Language    string  // "" = авто
	DurationMin float64 // длительность для цены audio_min (0 = неизвестна)
}

// Word — слово с таймингами (секунды).
type Word struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Conf  float64 `json:"conf,omitempty"`
}

// Transcript — распознанный текст.
type Transcript struct {
	Text  string `json:"text"`
	Words []Word `json:"words,omitempty"`
}

// CallError — классифицированная ошибка вызова (§6.3).
type CallError struct {
	Status     int           // HTTP-статус (0 — сеть/прочее)
	Code       string        // auth|content|rate|server|gateway|network|timeout|unsupported|badshape
	Message    string        // словами
	RetryAfter time.Duration // из Retry-After (тела или заголовка)
}

func (e *CallError) Error() string { return e.Message }

// Классификация повторной попытки у того же провайдера (§6.3).
func (e *CallError) SameRetry() bool {
	if e.Status == 429 || (e.Status >= 500 && e.Status <= 599) {
		return true
	}
	return e.Code == "gateway"
}

// IsGateway — шлюзовые 408/504/524 (1 повтор).
func (e *CallError) IsGateway() bool {
	return e.Status == 408 || e.Status == 504 || e.Status == 524
}

func authErr(msg string) *CallError {
	return &CallError{Status: 401, Code: "auth", Message: msg}
}

func contentErr(msg string) *CallError {
	return &CallError{Code: "content", Message: msg}
}

// Unsupported — модальность не поддерживается диалектом.
func Unsupported(what string) *CallError {
	return &CallError{Code: "unsupported", Message: what}
}

// classifyHTTP разбирает неуспешный статус.
func classifyHTTP(status int, bodySnippet string, retryAfter time.Duration) *CallError {
	msg := fmt.Sprintf("провайдер ответил %d", status)
	if bodySnippet != "" {
		msg += ": " + bodySnippet
	}
	switch {
	case status == 401 || status == 403:
		return &CallError{Status: status, Code: "auth", Message: "ключ отклонён (401/403). Проверьте ключ записи."}
	case status == 404:
		return &CallError{Status: status, Code: "badshape", Message: "ручка не найдена (404). Проверьте base URL и имя модели."}
	case status == 408 || status == 504 || status == 524:
		return &CallError{Status: status, Code: "gateway", Message: msg, RetryAfter: retryAfter}
	case status == 429:
		return &CallError{Status: status, Code: "rate", Message: "превышен лимит запросов (429).", RetryAfter: retryAfter}
	case status >= 500:
		return &CallError{Status: status, Code: "server", Message: msg, RetryAfter: retryAfter}
	default:
		return &CallError{Status: status, Code: "badrequest", Message: msg}
	}
}

// mergeModels объединяет существующие и предлагаемые модели без дубликатов.
func mergeModels(existing, suggested []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range existing {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, m := range suggested {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}
