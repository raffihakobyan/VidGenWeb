package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"vidgen-web/internal/store"
)

// openAI — OpenAI-совместимый диалект (§6.2): sync text/image/speech/transcribe.
func init() {
	RegisterDialect(store.DialectOpenAI, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &openAI{rec: rec, key: key}
	})
}

type openAI struct {
	rec *store.ProviderRecord
	key string
}

func (o *openAI) textURL() string { return joinURL(o.rec.BaseURL, "/chat/completions") }

// GenerateText вызывает /chat/completions.
func (o *openAI) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	return openAIText(ctx, o.rec, o.key, o.textURL(), req)
}

func openAIText(ctx context.Context, rec *store.ProviderRecord, key, url string, req TextRequest) (TextResult, error) {
	model := req.Model
	if model == "" && len(rec.Models) > 0 {
		model = rec.Models[0]
	}
	if model == "" {
		return TextResult{}, fmt.Errorf("не указана модель (запись %s)", rec.Name)
	}
	msgs := []map[string]string{}
	if req.System != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": req.System})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.Prompt})
	body := map[string]any{"model": model, "messages": msgs}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	c := NewCall(ctx, rec, key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(url, body)
	if err != nil {
		return TextResult{}, netErr(ctx, err)
	}
	if status/100 != 2 {
		ce := c.fail(status, data, header)
		if status == 400 && isContentRefusal(data) {
			return TextResult{}, contentErr("провайдер отклонил запрос (контент-фильтр). Измените текст.")
		}
		return TextResult{}, ce
	}
	var v struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &v); err != nil || len(v.Choices) == 0 {
		return TextResult{}, fmt.Errorf("неожиданный ответ chat/completions")
	}
	ch := v.Choices[0]
	if ch.FinishReason == "content_filter" {
		return TextResult{}, contentErr("провайдер отклонил ответ (контент-фильтр). Измените текст.")
	}
	return TextResult{
		Text:         openAIContent(ch.Message.Content),
		InputTokens:  v.Usage.PromptTokens,
		OutputTokens: v.Usage.CompletionTokens,
	}, nil
}

// openAIContent раскрывает content: строку или [{text}].
func openAIContent(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var b strings.Builder
		for _, p := range t {
			if m, ok := p.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

func isContentRefusal(data []byte) bool {
	var v map[string]any
	if json.Unmarshal(data, &v) != nil {
		return false
	}
	e, _ := v["error"].(map[string]any)
	code, _ := e["code"].(string)
	code = strings.ToLower(code)
	return strings.Contains(code, "content") || strings.Contains(code, "moderation") ||
		strings.Contains(code, "safety") || strings.Contains(code, "policy")
}

// GenerateImage вызывает /images/generations.
func (o *openAI) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(o.rec.Models) > 0 {
		model = o.rec.Models[0]
	}
	body := map[string]any{"model": model, "prompt": req.Prompt, "n": 1}
	if req.Width > 0 && req.Height > 0 {
		body["size"] = fmt.Sprintf("%dx%d", req.Width, req.Height)
	}
	c := NewCall(ctx, o.rec, o.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(joinURL(o.rec.BaseURL, "/images/generations"), body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		if status == 400 && isContentRefusal(data) {
			return nil, contentErr("провайдер отклонил промпт (контент-фильтр). Измените описание.")
		}
		return nil, c.fail(status, data, header)
	}
	var v struct {
		Data []struct {
			B64 string `json:"b64_json"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &v); err != nil || len(v.Data) == 0 {
		return nil, fmt.Errorf("неожиданный ответ images/generations")
	}
	d := v.Data[0]
	if d.B64 != "" {
		raw, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil {
			return nil, fmt.Errorf("битый base64 картинки")
		}
		return raw, nil
	}
	if d.URL != "" {
		c2 := NewCall(ctx, o.rec, o.key, TimeoutPoll)
		return c2.GetBytes(d.URL)
	}
	return nil, fmt.Errorf("в ответе нет картинки")
}

// SynthesizeSpeech вызывает /audio/speech.
func (o *openAI) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(o.rec.Models) > 0 {
		model = o.rec.Models[0]
	}
	format := req.Format
	if format == "" {
		format = "mp3"
	}
	body := map[string]any{"model": model, "input": req.Text, "voice": req.Voice,
		"response_format": format}
	if req.Rate > 0 && req.Rate != 1 {
		body["speed"] = req.Rate
	}
	c := NewCall(ctx, o.rec, o.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(joinURL(o.rec.BaseURL, "/audio/speech"), body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	if len(data) < 100 {
		return nil, fmt.Errorf("подозрительно короткий ответ речи (%d байт)", len(data))
	}
	return data, nil
}

// Transcribe вызывает /audio/transcriptions (verbose_json со словами).
func (o *openAI) Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error) {
	model := req.Model
	if model == "" && len(o.rec.Models) > 0 {
		model = o.rec.Models[0]
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", req.Filename)
	if err != nil {
		return Transcript{}, err
	}
	if _, err := fw.Write(req.Audio); err != nil {
		return Transcript{}, err
	}
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "verbose_json")
	if req.Language != "" {
		_ = mw.WriteField("language", req.Language)
	}
	_ = mw.Close()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		joinURL(o.rec.BaseURL, "/audio/transcriptions"), &buf)
	if err != nil {
		return Transcript{}, err
	}
	c := NewCall(ctx, o.rec, o.key, TimeoutTranscribe)
	c.setHeaders(httpReq, false)
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.Client.Do(httpReq)
	if err != nil {
		return Transcript{}, netErr(ctx, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		return Transcript{}, c.fail(resp.StatusCode, data, resp.Header)
	}
	var v struct {
		Text  string `json:"text"`
		Words []struct {
			Word  string  `json:"word"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"words"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return Transcript{}, fmt.Errorf("неожиданный ответ transcriptions")
	}
	tr := Transcript{Text: strings.TrimSpace(v.Text)}
	for _, wd := range v.Words {
		tr.Words = append(tr.Words, Word{Word: wd.Word, Start: wd.Start, End: wd.End})
	}
	return tr, nil
}

// ListModels читает /models.
func (o *openAI) ListModels(ctx context.Context) ([]string, error) {
	c := NewCall(ctx, o.rec, o.key, TimeoutPoll)
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	status, data, header, err := c.GetJSON(joinURL(o.rec.BaseURL, "/models"), &v)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	var out []string
	for _, m := range v.Data {
		out = append(out, m.ID)
	}
	return out, nil
}

// netErr различает отмену/таймаут контекста и сеть.
func netErr(ctx context.Context, err error) *CallError {
	if ctx.Err() == context.DeadlineExceeded {
		return &CallError{Code: "timeout", Message: "провайдер не ответил вовремя."}
	}
	if ctx.Err() != nil {
		return &CallError{Code: "cancelled", Message: "отменено."}
	}
	return &CallError{Code: "network", Message: fmt.Sprintf("сеть: %s", shortNetErr(err))}
}

func shortNetErr(err error) string {
	s := err.Error()
	if strings.Contains(s, "connection refused") {
		return "соединение отклонено — проверьте base URL"
	}
	if strings.Contains(s, "no such host") || strings.Contains(s, "DNS") {
		return "имя хоста не разрешается — проверьте base URL и сеть"
	}
	if strings.Contains(s, "timeout") || strings.Contains(s, "deadline") {
		return "превышено время ожидания"
	}
	if strings.Contains(s, "certificate") || strings.Contains(s, "tls") {
		return "ошибка TLS-сертификата"
	}
	return cut(s, 160)
}
