package providers

import (
	"context"
	"encoding/json"
	"fmt"

	"vidgen-web/internal/store"
)

// fish — Fish Audio TTS (§6.2): POST /v1/tts, Bearer.
func init() {
	RegisterDialect(store.DialectFish, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &fish{rec: rec, key: key}
	})
}

type fish struct {
	rec *store.ProviderRecord
	key string
}

// SynthesizeSpeech вызывает /v1/tts.
func (f *fish) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	format := req.Format
	if format == "" {
		format = "mp3"
	}
	body := map[string]any{"text": req.Text, "format": format}
	if req.Voice != "" {
		body["reference_id"] = req.Voice
	}
	c := NewCall(ctx, f.rec, f.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(joinURL(f.rec.BaseURL, "/v1/tts"), body)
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

// GenerateText не поддерживается.
func (f *fish) GenerateText(_ context.Context, _ TextRequest) (TextResult, error) {
	return TextResult{}, Unsupported("Fish Audio: только речь")
}

// GenerateImage не поддерживается.
func (f *fish) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("Fish Audio: только речь")
}

// Transcribe не поддерживается.
func (f *fish) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("Fish Audio: только речь")
}

// ListModels пробует /v1/models, иначе — вручную.
func (f *fish) ListModels(ctx context.Context) ([]string, error) {
	c := NewCall(ctx, f.rec, f.key, TimeoutPoll)
	var v struct {
		Models []struct {
			ID    string `json:"_id"`
			Title string `json:"title"`
		} `json:"items"`
	}
	status, _, _, err := c.GetJSON(joinURL(f.rec.BaseURL, "/v1/models"), &v)
	if err != nil || status/100 != 2 {
		return nil, fmt.Errorf("список недоступен — впишите reference_id голоса вручную")
	}
	var out []string
	for _, m := range v.Models {
		out = append(out, m.ID)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("список пуст — впишите reference_id голоса вручную")
	}
	return out, nil
}

var _ = json.Marshal
