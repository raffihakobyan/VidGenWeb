package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"vidgen-web/internal/store"
)

var elevenPermRe = regexp.MustCompile(`missing the permission ([a-z_]+)`)

// elevenFail различает неверный ключ и нехватку прав (missing_permissions).
func elevenFail(c *Call, status int, data []byte, header http.Header) *CallError {
	if status == 401 && bytes.Contains(data, []byte("missing_permissions")) {
		perm := ""
		if m := elevenPermRe.FindSubmatch(data); m != nil {
			perm = string(m[1])
		}
		msg := "ключу не хватает прав"
		if perm != "" {
			msg += ": " + perm
		}
		msg += ". Выдайте в настройках ключа: ElevenLabs → API Keys → Permissions."
		return &CallError{Status: status, Code: "permissions", Message: msg}
	}
	return c.fail(status, data, header)
}

// eleven — ElevenLabs TTS (§6.2): ключ в xi-api-key (из настроек записи).
func init() {
	RegisterDialect(store.DialectEleven, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &eleven{rec: rec, key: key}
	})
}

type eleven struct {
	rec *store.ProviderRecord
	key string
}

// SynthesizeSpeech вызывает /v1/text-to-speech/{voice_id}.
func (e *eleven) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	if req.Voice == "" {
		return nil, fmt.Errorf("не указан голос (voice_id)")
	}
	model := req.Model
	if model == "" && len(e.rec.Models) > 0 {
		model = e.rec.Models[0]
	}
	if model == "" {
		model = "eleven_multilingual_v2"
	}
	body := map[string]any{"text": req.Text, "model_id": model}
	if e.rec.Extra["stability"] != "" || e.rec.Extra["similarity"] != "" {
		vs := map[string]any{}
		if v := e.rec.Extra["stability"]; v != "" {
			vs["stability"] = v
		}
		if v := e.rec.Extra["similarity"]; v != "" {
			vs["similarity_boost"] = v
		}
		body["voice_settings"] = vs
	}
	format := req.Format
	if format == "mp3" {
		format = "mp3_44100_128" // короткое имя модалки → точный id Eleven
	}
	if format == "" {
		format = e.rec.Extra["output_format"]
	}
	url := joinURL(e.rec.BaseURL, "/v1/text-to-speech/"+req.Voice)
	if format != "" {
		url += "?output_format=" + format
	}
	c := NewCall(ctx, e.rec, e.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(url, body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, elevenFail(c, status, data, header)
	}
	if len(data) < 100 {
		return nil, fmt.Errorf("подозрительно короткий ответ речи (%d байт)", len(data))
	}
	return data, nil
}

// Voice — голос провайдера. Category у Eleven: premade|cloned|generated|professional.
type Voice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
}

// ListVoices читает /v1/voices постранично (page_size=100, до 5 страниц).
// Без пагинации API отдаёт только первую страницу (дефолт — 10 + дефолтные).
func (e *eleven) ListVoices(ctx context.Context) ([]Voice, error) {
	c := NewCall(ctx, e.rec, e.key, TimeoutPoll)
	var out []Voice
	token := ""
	for page := 0; page < 5; page++ {
		u := joinURL(e.rec.BaseURL, "/v1/voices") + "?page_size=100"
		if token != "" {
			u += "&next_page_token=" + url.QueryEscape(token)
		}
		var v struct {
			Voices []struct {
				ID       string `json:"voice_id"`
				Name     string `json:"name"`
				Category string `json:"category"`
			} `json:"voices"`
			HasMore   bool    `json:"has_more"`
			NextToken *string `json:"next_page_token"`
		}
		status, data, header, err := c.GetJSON(u, &v)
		if err != nil {
			return nil, netErr(ctx, err)
		}
		if status/100 != 2 {
			return nil, elevenFail(c, status, data, header)
		}
		for _, vc := range v.Voices {
			out = append(out, Voice{ID: vc.ID, Name: vc.Name, Category: vc.Category})
		}
		if !v.HasMore || v.NextToken == nil || *v.NextToken == "" {
			break
		}
		token = *v.NextToken
	}
	return out, nil
}

// CreateVoice клонирует голос: POST /v1/voices/add (multipart).
func (e *eleven) CreateVoice(ctx context.Context, req CreateVoiceRequest) (Voice, error) {
	if len(req.Files) == 0 {
		return Voice{}, fmt.Errorf("нужен хотя бы один образец")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", req.Name)
	if req.Description != "" {
		_ = mw.WriteField("description", req.Description)
	}
	for _, f := range req.Files {
		fw, err := mw.CreateFormFile("files", f.Filename)
		if err != nil {
			return Voice{}, err
		}
		if _, err := fw.Write(f.Data); err != nil {
			return Voice{}, err
		}
	}
	_ = mw.Close()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		joinURL(e.rec.BaseURL, "/v1/voices/add"), &buf)
	if err != nil {
		return Voice{}, err
	}
	c := NewCall(ctx, e.rec, e.key, TimeoutSpeech)
	c.setHeaders(httpReq, false)
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.Client.Do(httpReq)
	if err != nil {
		return Voice{}, netErr(ctx, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return Voice{}, elevenFail(c, resp.StatusCode, data, resp.Header)
	}
	var v struct {
		VoiceID string `json:"voice_id"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.VoiceID == "" {
		return Voice{}, fmt.Errorf("неожиданный ответ voices/add")
	}
	return Voice{ID: v.VoiceID, Name: req.Name}, nil
}

// GenerateText не поддерживается.
func (e *eleven) GenerateText(_ context.Context, _ TextRequest) (TextResult, error) {
	return TextResult{}, Unsupported("ElevenLabs: только речь")
}

// GenerateImage не поддерживается.
func (e *eleven) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("ElevenLabs: только речь")
}

// Transcribe вызывает /v1/speech-to-text (scribe) со словами.
func (e *eleven) Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error) {
	model := req.Model
	if model == "" && len(e.rec.Models) > 0 {
		model = e.rec.Models[0]
	}
	if model == "" {
		model = "scribe_v2"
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
	_ = mw.WriteField("model_id", model)
	_ = mw.WriteField("timestamps_granularity", "word")
	if req.Language != "" {
		_ = mw.WriteField("language_code", req.Language)
	}
	_ = mw.Close()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		joinURL(e.rec.BaseURL, "/v1/speech-to-text"), &buf)
	if err != nil {
		return Transcript{}, err
	}
	c := NewCall(ctx, e.rec, e.key, TimeoutTranscribe)
	c.setHeaders(httpReq, false)
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.Client.Do(httpReq)
	if err != nil {
		return Transcript{}, netErr(ctx, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		return Transcript{}, elevenFail(c, resp.StatusCode, data, resp.Header)
	}
	var v struct {
		Text  string `json:"text"`
		Words []struct {
			Text  string  `json:"text"`
			Type  string  `json:"type"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"words"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return Transcript{}, fmt.Errorf("неожиданный ответ scribe")
	}
	tr := Transcript{Text: strings.TrimSpace(v.Text)}
	for _, wd := range v.Words {
		if wd.Type != "" && wd.Type != "word" {
			continue
		}
		tr.Words = append(tr.Words, Word{Word: wd.Text, Start: wd.Start, End: wd.End})
	}
	return tr, nil
}

// ListModels читает /v1/models.
func (e *eleven) ListModels(ctx context.Context) ([]string, error) {
	c := NewCall(ctx, e.rec, e.key, TimeoutPoll)
	var v []struct {
		ID string `json:"model_id"`
	}
	status, data, header, err := c.GetJSON(joinURL(e.rec.BaseURL, "/v1/models"), &v)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, elevenFail(c, status, data, header)
	}
	var out []string
	for _, m := range v {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out, nil
}
