package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vidgen-web/internal/store"
)

// huggingface — HF Inference router: POST {base}/models/{model} (sync).
// Очередь модели отвечает 503 + estimated_time — ждём и повторяем.
func init() {
	RegisterDialect(store.DialectHF, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &huggingface{rec: rec, key: key}
	})
}

type huggingface struct {
	rec *store.ProviderRecord
	key string
}

func (h *huggingface) url(model string) string {
	return joinURL(h.rec.BaseURL, "/models/"+model)
}

func (h *huggingface) model(req string) (string, error) {
	model := req
	if model == "" && len(h.rec.Models) > 0 {
		model = h.rec.Models[0]
	}
	if model == "" {
		return "", fmt.Errorf("не указана модель (запись %s)", h.rec.Name)
	}
	return model, nil
}

// GenerateText: inputs=prompt → [{generated_text}].
func (h *huggingface) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	model, err := h.model(req.Model)
	if err != nil {
		return TextResult{}, err
	}
	prompt := req.Prompt
	if req.System != "" {
		prompt = req.System + "\n\n" + prompt
	}
	params := map[string]any{}
	if req.Temperature > 0 {
		params["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		params["max_new_tokens"] = req.MaxTokens
	}
	body := map[string]any{"inputs": prompt}
	if len(params) > 0 {
		body["parameters"] = params
	}
	data, err := h.postWithQueue(ctx, model, body, TimeoutTextImage)
	if err != nil {
		return TextResult{}, err
	}
	var arr []struct {
		Generated string `json:"generated_text"`
	}
	if err := json.Unmarshal(data, &arr); err != nil || len(arr) == 0 {
		return TextResult{}, fmt.Errorf("неожиданный ответ HF")
	}
	text := arr[0].Generated
	text = strings.TrimPrefix(text, prompt) // эхо промпта — отрезать
	return TextResult{Text: strings.TrimSpace(text)}, nil
}

// GenerateImage: inputs=prompt → байты картинки.
func (h *huggingface) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model, err := h.model(req.Model)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"inputs": req.Prompt}
	if req.Negative != "" {
		body["parameters"] = map[string]any{"negative_prompt": req.Negative}
	}
	if req.Seed != 0 {
		params, _ := body["parameters"].(map[string]any)
		if params == nil {
			params = map[string]any{}
			body["parameters"] = params
		}
		params["seed"] = req.Seed
	}
	data, ctype, err := h.postRaw(ctx, model, body, TimeoutTextImage)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(ctype, "image/") {
		return nil, fmt.Errorf("HF вернул не картинку: %s", errorSnippet(data))
	}
	return data, nil
}

// SynthesizeSpeech: inputs=text → аудио (best-effort).
func (h *huggingface) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model, err := h.model(req.Model)
	if err != nil {
		return nil, err
	}
	data, ctype, err := h.postRaw(ctx, model,
		map[string]any{"inputs": req.Text}, TimeoutSpeech)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(ctype, "audio/") && !strings.HasPrefix(ctype, "application/octet") {
		return nil, fmt.Errorf("HF вернул не аудио: %s", errorSnippet(data))
	}
	return data, nil
}

// Transcribe: сырые байты → {text, chunks}.
func (h *huggingface) Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error) {
	model, err := h.model(req.Model)
	if err != nil {
		return Transcript{}, err
	}
	data, err := h.postBytesWithQueue(ctx, model, req.Audio, TimeoutTranscribe)
	if err != nil {
		return Transcript{}, err
	}
	var v struct {
		Text   string `json:"text"`
		Chunks []struct {
			Text      string     `json:"text"`
			Timestamp [2]float64 `json:"timestamp"`
		} `json:"chunks"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return Transcript{}, fmt.Errorf("неожиданный ответ HF ASR")
	}
	tr := Transcript{Text: strings.TrimSpace(v.Text)}
	for _, ch := range v.Chunks {
		tr.Words = append(tr.Words, Word{Word: ch.Text, Start: ch.Timestamp[0], End: ch.Timestamp[1]})
	}
	return tr, nil
}

// postWithQueue — JSON POST с ожиданием очереди 503.
func (h *huggingface) postWithQueue(ctx context.Context, model string, body map[string]any, timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(AsyncWaitMax)
	for {
		c := NewCall(ctx, h.rec, h.key, timeout)
		status, data, header, err := c.PostJSON(h.url(model), body)
		if err != nil {
			return nil, netErr(ctx, err)
		}
		if status == 503 {
			wait := parseRetryAfter(header, data)
			if wait <= 0 {
				wait = 10 * time.Second
			}
			if time.Now().Add(wait).After(deadline) {
				return nil, &CallError{Code: "timeout", Message: "модель HF не загрузилась за 5 минут."}
			}
			select {
			case <-ctx.Done():
				return nil, netErr(ctx, ctx.Err())
			case <-time.After(wait):
			}
			continue
		}
		if status/100 != 2 {
			return nil, c.fail(status, data, header)
		}
		return data, nil
	}
}

// postRaw — JSON POST, возврат сырых байтов + content-type.
func (h *huggingface) postRaw(ctx context.Context, model string, body map[string]any, timeout time.Duration) ([]byte, string, error) {
	c := NewCall(ctx, h.rec, h.key, timeout)
	status, data, header, err := c.PostJSON(h.url(model), body)
	if err != nil {
		return nil, "", netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, "", c.fail(status, data, header)
	}
	return data, header.Get("Content-Type"), nil
}

// postBytesWithQueue — POST сырых байтов с очередью.
func (h *huggingface) postBytesWithQueue(ctx context.Context, model string, raw []byte, timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(AsyncWaitMax)
	for {
		c := NewCall(ctx, h.rec, h.key, timeout)
		status, data, header, err := postBytes(c, h.url(model), raw, "audio/mpeg")
		if err != nil {
			return nil, err
		}
		if status == 503 {
			wait := parseRetryAfter(header, data)
			if wait <= 0 {
				wait = 10 * time.Second
			}
			if time.Now().Add(wait).After(deadline) {
				return nil, &CallError{Code: "timeout", Message: "модель HF не загрузилась за 5 минут."}
			}
			select {
			case <-ctx.Done():
				return nil, netErr(ctx, ctx.Err())
			case <-time.After(wait):
			}
			continue
		}
		if status/100 != 2 {
			return nil, c.fail(status, data, header)
		}
		return data, nil
	}
}

// ListModels: hub-id — вручную.
func (h *huggingface) ListModels(_ context.Context) ([]string, error) {
	return nil, fmt.Errorf("hub-id моделей HF впишите вручную (напр. meta-llama/...)")
}
