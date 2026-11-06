package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"vidgen-web/internal/store"
)

// predictions — асинхронный диалект (§6.2): задача + опрос.
func init() {
	RegisterDialect(store.DialectPredict, func(rec *store.ProviderRecord, key string, progress ProgressFunc) Provider {
		return &predictions{rec: rec, key: key, progress: progress}
	})
}

type predictions struct {
	rec      *store.ProviderRecord
	key      string
	progress ProgressFunc
}

// GenerateText через predictions.
func (p *predictions) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	model := req.Model
	if model == "" && len(p.rec.Models) > 0 {
		model = p.rec.Models[0]
	}
	input := map[string]any{"prompt": req.Prompt}
	if req.System != "" {
		input["system"] = req.System
	}
	var out any
	err := p.run(ctx, model, input, &out)
	if err != nil {
		return TextResult{}, err
	}
	text, ok := outputString(out)
	if !ok {
		return TextResult{}, fmt.Errorf("неожиданный вывод predictions")
	}
	return TextResult{Text: text}, nil
}

// GenerateImage через predictions.
func (p *predictions) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(p.rec.Models) > 0 {
		model = p.rec.Models[0]
	}
	input := map[string]any{"prompt": req.Prompt, "num_outputs": 1}
	if req.Negative != "" {
		input["negative_prompt"] = req.Negative
	}
	if req.Width > 0 {
		input["width"] = req.Width
	}
	if req.Height > 0 {
		input["height"] = req.Height
	}
	if req.Seed != 0 {
		input["seed"] = req.Seed
	}
	var out any
	if err := p.run(ctx, model, input, &out); err != nil {
		return nil, err
	}
	url, b64, ok := outputURL(out)
	if !ok {
		return nil, fmt.Errorf("в выводе predictions нет картинки")
	}
	if b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("битый base64 картинки")
		}
		return raw, nil
	}
	c := NewCall(ctx, p.rec, p.key, TimeoutPoll)
	return c.GetBytes(url)
}

// SynthesizeSpeech не поддерживается.
func (p *predictions) SynthesizeSpeech(_ context.Context, _ SpeechRequest) ([]byte, error) {
	return nil, Unsupported("диалект predictions: речь не поддерживается")
}

// Transcribe не поддерживается.
func (p *predictions) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("диалект predictions: распознавание не поддерживается")
}

// ListModels не поддерживается (ручной ввод).
func (p *predictions) ListModels(_ context.Context) ([]string, error) {
	return nil, fmt.Errorf("список моделей: впишите вручную")
}

// run отправляет задачу и ждёт результат.
func (p *predictions) run(ctx context.Context, model string, input map[string]any, out any) error {
	if model == "" {
		return fmt.Errorf("не указана модель (запись %s)", p.rec.Name)
	}
	c := NewCall(ctx, p.rec, p.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(joinURL(p.rec.BaseURL, "/predictions"),
		map[string]any{"model": model, "input": input})
	if err != nil {
		return netErr(ctx, err)
	}
	if status/100 != 2 {
		return c.fail(status, data, header)
	}
	var sub struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Output any    `json:"output"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(data, &sub); err != nil || sub.ID == "" {
		// Возможно, синхронный ответ с выводом сразу.
		var syncOut any
		if jerr := json.Unmarshal(data, &syncOut); jerr == nil {
			if m, ok := syncOut.(map[string]any); ok {
				if o, has := m["output"]; has {
					return decodeOut(o, out)
				}
			}
		}
		return fmt.Errorf("неожиданный ответ predictions")
	}
	if isTerminalOK(sub.Status) && sub.Output != nil {
		return decodeOut(sub.Output, out)
	}
	if isTerminalFail(sub.Status) {
		return fmt.Errorf("задача отклонена: %s", cut(sub.Error, 200))
	}
	getURL := joinURL(p.rec.BaseURL, "/predictions/"+sub.ID)
	c2 := NewCall(ctx, p.rec, p.key, TimeoutPoll)
	var last any
	err = pollStatus(ctx, p.progress, func() (bool, bool, string, error) {
		var cur struct {
			Status string `json:"status"`
			Output any    `json:"output"`
			Error  string `json:"error"`
		}
		st, d, _, err := c2.GetJSON(getURL, &cur)
		if err != nil {
			return false, false, "", netErr(ctx, err)
		}
		if st/100 != 2 {
			return false, false, "", c2.fail(st, d, nil)
		}
		last = cur.Output
		if isTerminalOK(cur.Status) {
			return true, false, "", nil
		}
		if isTerminalFail(cur.Status) {
			return false, true, cur.Error, nil
		}
		return false, false, "", nil
	})
	if err != nil {
		return err
	}
	return decodeOut(last, out)
}

func decodeOut(src, dst any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return err
	}
	// dst — *any: просто присвоить.
	if p, ok := dst.(*any); ok {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		*p = v
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func isTerminalOK(s string) bool {
	return s == "succeeded" || s == "completed" || s == "success"
}

func isTerminalFail(s string) bool {
	return s == "failed" || s == "canceled" || s == "cancelled" || s == "error"
}
