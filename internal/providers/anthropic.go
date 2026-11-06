package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"vidgen-web/internal/store"
)

// anthropic — Messages API (§6.2): ключ в x-api-key + anthropic-version.
func init() {
	RegisterDialect(store.DialectAnthropic, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &anthropic{rec: rec, key: key}
	})
}

type anthropic struct {
	rec *store.ProviderRecord
	key string
}

// GenerateText вызывает /v1/messages.
func (a *anthropic) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	model := req.Model
	if model == "" && len(a.rec.Models) > 0 {
		model = a.rec.Models[0]
	}
	if model == "" {
		return TextResult{}, fmt.Errorf("не указана модель (запись %s)", a.rec.Name)
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	body := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages":   []map[string]string{{"role": "user", "content": req.Prompt}},
	}
	if req.System != "" {
		body["system"] = req.System
	}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	c := NewCall(ctx, a.rec, a.key, TimeoutTextImage)
	// Ключ — из настроек записи (пресет: x-api-key, голый); версия — явно.
	status, data, header, err := c.PostJSONExtra(joinURL(a.rec.BaseURL, "/v1/messages"), body,
		map[string]string{"anthropic-version": "2023-06-01"})
	if err != nil {
		return TextResult{}, netErr(ctx, err)
	}
	if status/100 != 2 {
		if status == 400 && isContentRefusal(data) {
			return TextResult{}, contentErr("Anthropic отклонил запрос. Измените текст.")
		}
		return TextResult{}, c.fail(status, data, header)
	}
	var v struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return TextResult{}, fmt.Errorf("неожиданный ответ Anthropic")
	}
	if v.StopReason == "refusal" {
		return TextResult{}, contentErr("Anthropic отказался отвечать. Измените текст.")
	}
	var b strings.Builder
	for _, p := range v.Content {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return TextResult{Text: b.String(),
		InputTokens: v.Usage.InputTokens, OutputTokens: v.Usage.OutputTokens}, nil
}

// GenerateImage не поддерживается.
func (a *anthropic) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("диалект anthropic: картинки не поддерживаются")
}

// SynthesizeSpeech не поддерживается.
func (a *anthropic) SynthesizeSpeech(_ context.Context, _ SpeechRequest) ([]byte, error) {
	return nil, Unsupported("диалект anthropic: речь не поддерживается")
}

// Transcribe не поддерживается.
func (a *anthropic) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("диалект anthropic: распознавание не поддерживается")
}

var anthropicCuratedModels = []string{
	"claude-3-7-sonnet-20250219",
	"claude-3-5-sonnet-20241022",
	"claude-3-5-haiku-20241022",
}

// ListModels отдаёт рекомендуемые модели Claude.
func (a *anthropic) ListModels(_ context.Context) ([]string, error) {
	return mergeModels(a.rec.Models, anthropicCuratedModels), nil
}
