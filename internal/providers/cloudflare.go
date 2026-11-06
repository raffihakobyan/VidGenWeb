package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"vidgen-web/internal/store"
)

// cloudflare — Workers AI: POST {base}/ai/run/{model}.
// Base включает аккаунт: https://api.cloudflare.com/client/v4/accounts/ID
func init() {
	RegisterDialect(store.DialectCF, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &cloudflare{rec: rec, key: key}
	})
}

type cloudflare struct {
	rec *store.ProviderRecord
	key string
}

func (cf *cloudflare) url(model string) string {
	return joinURL(cf.rec.BaseURL, "/ai/run/"+model)
}

func (cf *cloudflare) model(req string) (string, error) {
	model := req
	if model == "" && len(cf.rec.Models) > 0 {
		model = cf.rec.Models[0]
	}
	if model == "" {
		return "", fmt.Errorf("не указана модель (запись %s)", cf.rec.Name)
	}
	return model, nil
}

// GenerateText: {messages} → result.response.
func (cf *cloudflare) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	model, err := cf.model(req.Model)
	if err != nil {
		return TextResult{}, err
	}
	msgs := []map[string]string{}
	if req.System != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": req.System})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.Prompt})
	body := map[string]any{"messages": msgs}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	c := NewCall(ctx, cf.rec, cf.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(cf.url(model), body)
	if err != nil {
		return TextResult{}, netErr(ctx, err)
	}
	if status/100 != 2 {
		return TextResult{}, c.fail(status, data, header)
	}
	var v struct {
		Success bool `json:"success"`
		Result  struct {
			Response string `json:"response"`
		} `json:"result"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &v); err != nil || !v.Success {
		msg := "Cloudflare отклонил запрос"
		if len(v.Errors) > 0 {
			msg += ": " + v.Errors[0].Message
		}
		return TextResult{}, fmt.Errorf("%s", cut(msg, 200))
	}
	return TextResult{Text: v.Result.Response}, nil
}

// GenerateImage: {prompt} → base64 в result.image (или сырые байты).
func (cf *cloudflare) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model, err := cf.model(req.Model)
	if err != nil {
		return nil, err
	}
	c := NewCall(ctx, cf.rec, cf.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(cf.url(model),
		map[string]any{"prompt": req.Prompt})
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	if strings.HasPrefix(header.Get("Content-Type"), "image/") {
		return data, nil
	}
	var v struct {
		Result struct {
			Image string `json:"image"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &v); err == nil && v.Result.Image != "" {
		raw, err := base64.StdEncoding.DecodeString(v.Result.Image)
		if err != nil {
			return nil, fmt.Errorf("битый base64 картинки")
		}
		return raw, nil
	}
	return nil, fmt.Errorf("неожиданный ответ Cloudflare Images")
}

// SynthesizeSpeech не поддерживается.
func (cf *cloudflare) SynthesizeSpeech(_ context.Context, _ SpeechRequest) ([]byte, error) {
	return nil, Unsupported("Cloudflare: речь не поддерживается")
}

// Transcribe не поддерживается (формат входа уточняется).
func (cf *cloudflare) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("Cloudflare: распознавание пока не поддерживается")
}

// ListModels: id вида @cf/... — вручную.
func (cf *cloudflare) ListModels(_ context.Context) ([]string, error) {
	return nil, fmt.Errorf("id моделей Cloudflare впишите вручную (напр. @cf/meta/...)")
}

// postBytes — POST сырых байтов (для HF ASR).
func postBytes(c *Call, url string, raw []byte, ctype string) (int, []byte, http.Header, error) {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, nil, err
	}
	c.setHeaders(req, false)
	req.Header.Set("Content-Type", ctype)
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp.StatusCode, data, resp.Header, err
}
