package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"vidgen-web/internal/store"
)

// boson — Boson Higgs TTS (OpenAI-подобная форма + word timestamps).
// Доки: https://docs.boson.ai/models/higgs-tts/overview
func init() {
	RegisterDialect(store.DialectBoson, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &boson{rec: rec, key: key}
	})
}

type boson struct {
	rec *store.ProviderRecord
	key string
}

// SynthesizeSpeech вызывает /v1/audio/speech с timestamps.
func (b *boson) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(b.rec.Models) > 0 {
		model = b.rec.Models[0]
	}
	if model == "" {
		model = "higgs-tts-3"
	}
	format := req.Format
	if format == "" {
		format = "mp3"
	}
	body := map[string]any{
		"model": model, "input": req.Text,
		"response_format": format, "timestamps": true,
	}
	if req.Voice != "" {
		body["voice"] = req.Voice
	}
	if req.Language != "" {
		body["tn_language"] = req.Language
	}
	c := NewCall(ctx, b.rec, b.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(joinURL(b.rec.BaseURL, "/v1/audio/speech"), body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	// С timestamps:true ответ — JSON-конверт.
	var env struct {
		Audio      string `json:"audio"`
		Timestamps []struct {
			Word  string  `json:"word"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"timestamps"`
	}
	if err := json.Unmarshal(data, &env); err != nil || env.Audio == "" {
		// Вдруг провайдер отдал сырые байты — принять.
		if len(data) > 100 {
			return data, nil
		}
		return nil, fmt.Errorf("неожиданный ответ Boson TTS")
	}
	raw, err := base64.StdEncoding.DecodeString(env.Audio)
	if err != nil {
		return nil, fmt.Errorf("битый base64 аудио")
	}
	return raw, nil
}

// GenerateText не поддерживается.
func (b *boson) GenerateText(_ context.Context, _ TextRequest) (TextResult, error) {
	return TextResult{}, Unsupported("Boson: только речь")
}

// GenerateImage не поддерживается.
func (b *boson) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("Boson: только речь")
}

// Transcribe не поддерживается.
func (b *boson) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("Boson: только речь")
}

// ListModels: модель известна из доков.
func (b *boson) ListModels(_ context.Context) ([]string, error) {
	return []string{"higgs-tts-3"}, nil
}
