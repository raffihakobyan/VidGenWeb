package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"vidgen-web/internal/store"
)

// inworld — Inworld TTS (best-effort: официальные доки закрыты JS-гейтом,
// форма — по памяти; при расхождении Check покажет честную ошибку).
// POST {base}/tts/v1/voice → {audioContent: base64}.
func init() {
	RegisterDialect(store.DialectInworld, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &inworld{rec: rec, key: key}
	})
}

type inworld struct {
	rec *store.ProviderRecord
	key string
}

// SynthesizeSpeech вызывает tts/v1/voice.
func (w *inworld) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	voice := req.Voice
	if voice == "" {
		voice = w.rec.Extra["voice"]
	}
	if voice == "" {
		return nil, fmt.Errorf("не указан голос (запись %s)", w.rec.Name)
	}
	enc := w.rec.Extra["encoding"]
	if enc == "" {
		enc = "MP3"
	}
	body := map[string]any{
		"text":    req.Text,
		"voiceId": voice,
		"audioConfig": map[string]any{
			"audioEncoding": enc,
			"speakingRate":  req.Rate,
		},
	}
	if req.Rate <= 0 {
		body["audioConfig"].(map[string]any)["speakingRate"] = 1.0
	}
	c := NewCall(ctx, w.rec, w.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(joinURL(w.rec.BaseURL, "/tts/v1/voice"), body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	var v struct {
		Audio string `json:"audioContent"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Audio == "" {
		// Вдруг сырые байты.
		if len(data) > 100 {
			return data, nil
		}
		return nil, fmt.Errorf("неожиданный ответ Inworld TTS")
	}
	raw, err := base64.StdEncoding.DecodeString(v.Audio)
	if err != nil {
		return nil, fmt.Errorf("битый base64 аудио")
	}
	return raw, nil
}

// GenerateText не поддерживается.
func (w *inworld) GenerateText(_ context.Context, _ TextRequest) (TextResult, error) {
	return TextResult{}, Unsupported("Inworld: только речь")
}

// GenerateImage не поддерживается.
func (w *inworld) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("Inworld: только речь")
}

// Transcribe не поддерживается.
func (w *inworld) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("Inworld: только речь")
}

// ListModels: голоса — вручную.
func (w *inworld) ListModels(_ context.Context) ([]string, error) {
	return nil, fmt.Errorf("голоса Inworld впишите вручную")
}
