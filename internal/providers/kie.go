package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"vidgen-web/internal/store"
)

// kie — kie.ai Market API (https://docs.kie.ai):
// POST /api/v1/jobs/createTask {model, input} → taskId,
// GET /api/v1/jobs/recordInfo?taskId= → state + resultJson-строка.
// Важно: статус — в теле (code), не только в HTTP.
func init() {
	RegisterDialect(store.DialectKie, func(rec *store.ProviderRecord, key string, progress ProgressFunc) Provider {
		return &kie{rec: rec, key: key, progress: progress}
	})
}

type kie struct {
	rec      *store.ProviderRecord
	key      string
	progress ProgressFunc
}

// kieResp — общий конверт kie.
type kieResp struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

// kieErr отображает body-код на CallError.
func kieErr(code int, msg string) *CallError {
	if msg == "" {
		msg = "kie.ai отклонил запрос"
	}
	switch code {
	case 401:
		return &CallError{Status: 401, Code: "auth", Message: "ключ kie.ai отклонён — проверьте ключ"}
	case 402:
		return &CallError{Status: 402, Code: "auth",
			Message: "на балансе kie.ai не хватает кредитов — пополните счёт"}
	case 404:
		return &CallError{Status: 404, Code: "badshape",
			Message: "kie.ai: модель или ручка не найдена — проверьте id модели"}
	case 422:
		return &CallError{Status: 422, Code: "badrequest",
			Message: fmt.Sprintf("kie.ai не принял параметры: %s", cut(msg, 180))}
	case 429:
		return &CallError{Status: 429, Code: "rate",
			Message: "kie.ai: превышен лимит запросов (429)"}
	case 455:
		return &CallError{Status: 503, Code: "server",
			Message: "kie.ai на обслуживании — повтор"}
	default:
		return &CallError{Status: 500, Code: "server",
			Message: fmt.Sprintf("kie.ai: %s", cut(msg, 180))}
	}
}

func (k *kie) model(req string) (string, error) {
	model := req
	if model == "" && len(k.rec.Models) > 0 {
		model = k.rec.Models[0]
	}
	if model == "" {
		return "", fmt.Errorf("не указана модель (запись %s) — выберите в настройках", k.rec.Name)
	}
	return model, nil
}

// renderInput строит input: input_json-шаблон из Extra или сборка по умолчанию.
func (k *kie) renderInput(fallback map[string]any, text, prompt, voice string) (map[string]any, error) {
	tpl := k.rec.Extra["input_json"]
	if tpl == "" {
		out := map[string]any{}
		for key, val := range fallback {
			out[key] = val
		}
		for key, val := range k.rec.Extra {
			if key == "input_json" {
				continue
			}
			if _, has := out[key]; !has {
				out[key] = autoNum(val)
			}
		}
		return out, nil
	}
	// Подстановки {text}, {prompt}, {voice} с JSON-экранированием.
	out := tpl
	out = strings.ReplaceAll(out, "{text}", jsonEscape(text))
	out = strings.ReplaceAll(out, "{prompt}", jsonEscape(prompt))
	out = strings.ReplaceAll(out, "{voice}", jsonEscape(voice))
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		return nil, fmt.Errorf("Extra input_json — битый JSON: %w", err)
	}
	return m, nil
}

// jsonEscape экранирует строку для подстановки в JSON-шаблон.
func jsonEscape(s string) string {
	q, _ := json.Marshal(s)
	if len(q) >= 2 {
		return string(q[1 : len(q)-1])
	}
	return ""
}

// autoNum превращает "30"/"2.5"/"true" в числа/bool, остальное — строки.
func autoNum(s string) any {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	return s
}

// submit ставит задачу, возвращает taskId.
func (k *kie) submit(ctx context.Context, model string, input map[string]any) (string, error) {
	c := NewCall(ctx, k.rec, k.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(joinURL(k.rec.BaseURL, "/api/v1/jobs/createTask"),
		map[string]any{"model": model, "input": input})
	if err != nil {
		return "", netErr(ctx, err)
	}
	if status/100 != 2 {
		return "", c.fail(status, data, header)
	}
	var v kieResp
	if err := json.Unmarshal(data, &v); err != nil {
		return "", fmt.Errorf("неожиданный ответ kie.ai")
	}
	if v.Code != 200 {
		return "", kieErr(v.Code, v.Msg)
	}
	var d struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal(v.Data, &d); err != nil || d.TaskID == "" {
		return "", fmt.Errorf("kie.ai не вернул taskId")
	}
	return d.TaskID, nil
}

// wait опрашивает задачу до терминала, возвращает resultUrls.
func (k *kie) wait(ctx context.Context, taskID string) ([]string, error) {
	getURL := joinURL(k.rec.BaseURL, "/api/v1/jobs/recordInfo?taskId="+taskID)
	c := NewCall(ctx, k.rec, k.key, TimeoutPoll)
	var urls []string
	err := pollStatus(ctx, k.progress, func() (bool, bool, string, error) {
		var v struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				State      string `json:"state"`
				ResultJSON string `json:"resultJson"`
				FailCode   string `json:"failCode"`
				FailMsg    string `json:"failMsg"`
			} `json:"data"`
		}
		st, d, _, err := c.GetJSON(getURL, &v)
		if err != nil {
			return false, false, "", netErr(ctx, err)
		}
		if st/100 != 2 {
			return false, false, "", c.fail(st, d, nil)
		}
		if v.Code != 200 {
			return false, false, "", kieErr(v.Code, v.Msg)
		}
		switch v.Data.State {
		case "success":
			var r struct {
				URLs []string `json:"resultUrls"`
			}
			if v.Data.ResultJSON != "" {
				_ = json.Unmarshal([]byte(v.Data.ResultJSON), &r)
			}
			urls = r.URLs
			return true, false, "", nil
		case "fail":
			msg := v.Data.FailMsg
			if msg == "" {
				msg = "генерация не удалась"
			}
			return false, true, msg, nil
		default:
			// waiting/queuing/generating — ждём.
			return false, false, "", nil
		}
	})
	return urls, err
}

// download скачивает первый URL (ссылки kie протухают — сразу локально).
func (k *kie) download(ctx context.Context, urls []string, what string) ([]byte, error) {
	if len(urls) == 0 {
		return nil, fmt.Errorf("kie.ai вернул пустой результат (%s)", what)
	}
	c := NewCall(ctx, k.rec, k.key, TimeoutPoll)
	raw, err := c.GetBytes(urls[0])
	if err != nil {
		return nil, fmt.Errorf("скачать результат kie.ai: %w", err)
	}
	return raw, nil
}

// GenerateImage — задача с prompt (+image_size/seed, с фолбэком при 422).
func (k *kie) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model, err := k.model(req.Model)
	if err != nil {
		return nil, err
	}
	fallback := map[string]any{"prompt": req.Prompt}
	if req.Negative != "" {
		fallback["negative_prompt"] = req.Negative
	}
	if req.Width > 0 && req.Height > 0 {
		// Семейства seedream 4.5/5, grok и imagen ждут aspect_ratio,
		// остальные (v4, ideogram, qwen) — image_size (docs.kie.ai).
		if kieAspectFamily(model) {
			fallback["aspect_ratio"] = kieAspect(req.Width, req.Height)
		} else {
			fallback["image_size"] = kieSize(req.Width, req.Height)
		}
	}
	if req.Seed != 0 {
		fallback["seed"] = req.Seed
	}
	input, err := k.renderInput(fallback, "", req.Prompt, "")
	if err != nil {
		return nil, err
	}
	id, err := k.submit(ctx, model, input)
	if err != nil {
		// 422 — возможно, модель не знает image_size/seed: повторить минимально.
		if ce, ok := err.(*CallError); ok && ce.Status == 422 && k.rec.Extra["input_json"] == "" {
			minimal, merr := k.renderInput(map[string]any{"prompt": req.Prompt}, "", req.Prompt, "")
			if merr == nil {
				id, err = k.submit(ctx, model, minimal)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	urls, err := k.wait(ctx, id)
	if err != nil {
		return nil, err
	}
	return k.download(ctx, urls, "картинка")
}

// kieSize отображает пропорции на image_size kie.
func kieSize(w, h int) string {
	if w == h {
		return "square_hd"
	}
	if h > w {
		if float64(h)/float64(w) >= 1.5 {
			return "portrait_16_9"
		}
		return "portrait_4_3"
	}
	if float64(w)/float64(h) >= 1.5 {
		return "landscape_16_9"
	}
	return "landscape_4_3"
}

// kieAspectFamily — модели с aspect_ratio вместо image_size.
func kieAspectFamily(model string) bool {
	return strings.Contains(model, "seedream/4.5") ||
		strings.Contains(model, "seedream/5-") ||
		strings.HasPrefix(model, "grok-imagine/") ||
		strings.HasPrefix(model, "google/imagen")
}

// kieAspect отображает пропорции на ближайший aspect_ratio ("9:16"…).
func kieAspect(w, h int) string {
	type ratio struct {
		name string
		v    float64
	}
	table := []ratio{
		{"1:1", 1}, {"3:2", 1.5}, {"4:3", 4.0 / 3.0}, {"16:9", 16.0 / 9.0},
		{"2:3", 2.0 / 3.0}, {"3:4", 3.0 / 4.0}, {"9:16", 9.0 / 16.0},
	}
	r := float64(w) / float64(h)
	best := table[0]
	for _, c := range table[1:] {
		if math.Abs(r-c.v) < math.Abs(r-best.v) {
			best = c
		}
	}
	return best.name
}

// SynthesizeSpeech — задача с text/voice (+скорость при наличии).
func (k *kie) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model, err := k.model(req.Model)
	if err != nil {
		return nil, err
	}
	voice := req.Voice
	if voice == "" {
		voice = k.rec.Extra["voice"]
	}
	fallback := map[string]any{"text": req.Text}
	if voice != "" {
		fallback["voice"] = voice
	}
	if req.Rate >= 0.7 && req.Rate <= 1.2 && req.Rate != 1 {
		fallback["speed"] = req.Rate
	}
	// Google-модели kie ждут диалоговый формат (docs.kie.ai).
	if strings.HasPrefix(model, "google/") {
		if voice == "" {
			return nil, fmt.Errorf("kie.ai: для модели %s нужен голос — выберите в настройках озвучки", model)
		}
		fallback = map[string]any{
			"temperature": 1,
			"speakers": []any{map[string]any{
				"speaker_id": "Speaker 1", "voice_name": voice,
			}},
			"dialogue_turns": []any{map[string]any{
				"speaker_id": "Speaker 1", "text": req.Text,
			}},
		}
	}
	input, err := k.renderInput(fallback, req.Text, "", voice)
	if err != nil {
		return nil, err
	}
	id, err := k.submit(ctx, model, input)
	if err != nil {
		return nil, err
	}
	urls, err := k.wait(ctx, id)
	if err != nil {
		return nil, err
	}
	return k.download(ctx, urls, "речь")
}

// GenerateText не поддерживается (чат-модели kie — вне W3).
func (k *kie) GenerateText(_ context.Context, _ TextRequest) (TextResult, error) {
	return TextResult{}, Unsupported("kie.ai: текст не подключён — картинки и речь")
}

// Transcribe не поддерживается.
func (k *kie) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("kie.ai: распознавание не подключено — картинки и речь")
}

// Проверены по docs.kie.ai (примеры запросов). flux/z-image/nano-banana
// исключены: точные id/назначение не подтверждены — добавляются вручную.
var kieCuratedImages = []string{
	"seedream/4.5-text-to-image",
	"seedream/5-lite-text-to-image",
	"seedream/5-pro-text-to-image",
	"bytedance/seedream-v4-text-to-image",
	"ideogram/v3-text-to-image",
	"grok-imagine/text-to-image",
	"qwen/text-to-image",
	"google/imagen4",
}

var kieCuratedSpeech = []string{
	"google/gemini-3-8-flash-tts",
	"elevenlabs/text-to-speech-multilingual-v2",
	"elevenlabs/text-to-speech-turbo-2-5",
	"google/gemini-3-1-flash-tts",
	"google/gemini-2-5-pro-tts",
}

// ListModels отдаёт модели для картинок или речи.
func (k *kie) ListModels(_ context.Context) ([]string, error) {
	switch k.rec.Kind {
	case store.ProvImage:
		return mergeModels(k.rec.Models, kieCuratedImages), nil
	case store.ProvSpeech:
		return mergeModels(k.rec.Models, kieCuratedSpeech), nil
	default:
		return k.rec.Models, nil
	}
}

// Credits возвращает остаток кредитов (для Check).
// data у kie — число с точкой (80.0), поэтому float64.
func (k *kie) Credits(ctx context.Context) (int, error) {
	c := NewCall(ctx, k.rec, k.key, TimeoutPoll)
	var v struct {
		Code int     `json:"code"`
		Msg  string  `json:"msg"`
		Data float64 `json:"data"`
	}
	status, data, _, err := c.GetJSON(joinURL(k.rec.BaseURL, "/api/v1/chat/credit"), &v)
	if err != nil {
		return 0, netErr(ctx, err)
	}
	if status/100 != 2 {
		return 0, c.fail(status, data, nil)
	}
	if v.Code != 200 {
		return 0, kieErr(v.Code, v.Msg)
	}
	return int(v.Data), nil
}
