package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"path/filepath"
	"strconv"
	"strings"

	"vidgen-web/internal/store"
)

// atlas — Atlas Cloud (https://atlascloud.ai/docs):
// LLM — OpenAI-формат на {base}/v1, аудио — async generateAudio + poll.
func init() {
	RegisterDialect(store.DialectAtlas, func(rec *store.ProviderRecord, key string, progress ProgressFunc) Provider {
		return &atlas{rec: rec, key: key, progress: progress}
	})
}

type atlas struct {
	rec      *store.ProviderRecord
	key      string
	progress ProgressFunc
}

// GenerateText — OpenAI-формат на /v1/chat/completions.
func (a *atlas) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	return openAIText(ctx, a.rec, a.key, joinURL(a.rec.BaseURL, "/v1/chat/completions"), req)
}

// GenerateImage — async generateImage, результат — URL картинки.
func (a *atlas) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(a.rec.Models) > 0 {
		model = a.rec.Models[0]
	}
	if model == "" {
		return nil, fmt.Errorf("не указана модель (запись %s)", a.rec.Name)
	}
	body := map[string]any{"model": model, "prompt": req.Prompt}
	// Размер: ideogram — пресет image_size, остальные — строка "WxH
	// (по их ComfyUI-нодам; тарификатор без размера отвечает 400).
	if req.Width > 0 && req.Height > 0 {
		if strings.HasPrefix(model, "ideogram/") {
			body["image_size"] = atlasSize(req.Width, req.Height)
		} else {
			body["size"] = fmt.Sprintf("%dx%d", req.Width, req.Height)
		}
	}
	if req.Seed != 0 {
		body["seed"] = req.Seed
	}
	if req.Negative != "" {
		body["negative_prompt"] = req.Negative
	}
	mergeExtra(body, a.rec.Extra)
	id, err := a.submitTo(ctx, "/api/v1/model/generateImage", body)
	if err != nil {
		return nil, err
	}
	out, _, err := a.wait(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 || !isURL(out[0]) {
		return nil, fmt.Errorf("Atlas вернул не ссылку на картинку")
	}
	c := NewCall(ctx, a.rec, a.key, TimeoutPoll)
	return c.GetBytes(out[0])
}

// SynthesizeSpeech — async generateAudio, результат — URL файла.
func (a *atlas) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model := req.Model
	if model == "" && len(a.rec.Models) > 0 {
		model = a.rec.Models[0]
	}
	if model == "" {
		return nil, fmt.Errorf("не указана модель (запись %s)", a.rec.Name)
	}
	body := map[string]any{"model": model, "text": req.Text, "format": "mp3"}
	mergeExtra(body, a.rec.Extra)
	id, err := a.submit(ctx, body)
	if err != nil {
		return nil, err
	}
	out, _, err := a.wait(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 || !isURL(out[0]) {
		return nil, fmt.Errorf("Atlas вернул не ссылку на аудио")
	}
	c := NewCall(ctx, a.rec, a.key, TimeoutPoll)
	return c.GetBytes(out[0])
}

// Transcribe — async generateAudio, результат — текст + stt_result.
func (a *atlas) Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error) {
	model := req.Model
	if model == "" && len(a.rec.Models) > 0 {
		model = a.rec.Models[0]
	}
	if model == "" {
		return Transcript{}, fmt.Errorf("не указана модель (запись %s)", a.rec.Name)
	}
	field := a.rec.Extra["audioField"]
	if field == "" {
		field = "audio_url" // seed-asr; для xai впишите Extra audioField=audio
	}
	mt := mime.TypeByExtension(filepath.Ext(req.Filename))
	if mt == "" {
		mt = "audio/mpeg"
	}
	dataURI := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(req.Audio)
	lc, err := atlasASRLang(model, req.Language)
	if err != nil {
		return Transcript{}, err
	}
	body := map[string]any{"model": model, field: dataURI}
	if lc != "" {
		body["language"] = lc
	}
	mergeExtra(body, a.rec.Extra)
	delete(body, "audioField")
	id, err := a.submit(ctx, body)
	if err != nil {
		return Transcript{}, err
	}
	out, stt, err := a.wait(ctx, id)
	if err != nil {
		return Transcript{}, err
	}
	tr := Transcript{}
	if stt.Text != "" {
		tr.Text = stt.Text
		tr.Words = stt.Words
	} else if len(out) > 0 {
		tr.Text = out[0]
	}
	if tr.Text == "" {
		return Transcript{}, fmt.Errorf("Atlas вернул пустую расшифровку")
	}
	return tr, nil
}

// atlasASRLang — код языка для seed-asr (ru → ru-RU). Без языка модель
// сама различает только китайский и английский. Армянский она не умеет
// вовсе: даже с hy-AM отдаёт английские слова без ошибки (проверено
// 2026-10), поэтому отказ — цепочка уйдёт к следующей записи. Другим
// моделям Atlas поле не шлём: лишнее поле роняет валидацию.
func atlasASRLang(model, lang string) (string, error) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" || !strings.Contains(model, "seed-asr") {
		return "", nil
	}
	switch {
	case lang == "hy" || strings.HasPrefix(lang, "hy-"):
		return "", Unsupported("seed-asr не распознаёт армянский — нужен другой сервис (например, ElevenLabs Scribe)")
	case strings.Contains(lang, "-"):
		return lang, nil
	case lang == "ru":
		return "ru-RU", nil
	case lang == "en":
		return "en-US", nil
	}
	return lang, nil
}

// atlasSize отображает пропорции на пресет ideogram.
func atlasSize(w, h int) string {
	if w == h {
		return "square_hd"
	}
	if h > w {
		if float64(h)/float64(w) >= 1.5 {
			return "portrait_9_16"
		}
		return "portrait_3_4"
	}
	if float64(w)/float64(h) >= 1.5 {
		return "landscape_16_9"
	}
	return "landscape_4_3"
}

func mergeExtra(body map[string]any, extra map[string]string) {
	for k, v := range extra {
		if _, has := body[k]; !has {
			body[k] = v
		}
	}
}

// submit ставит аудио-задачу, возвращает prediction id.
func (a *atlas) submit(ctx context.Context, body map[string]any) (string, error) {
	return a.submitTo(ctx, "/api/v1/model/generateAudio", body)
}

// submitTo ставит задачу на произвольный endpoint.
func (a *atlas) submitTo(ctx context.Context, path string, body map[string]any) (string, error) {
	c := NewCall(ctx, a.rec, a.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(joinURL(a.rec.BaseURL, path), body)
	if err != nil {
		return "", netErr(ctx, err)
	}
	if status/100 != 2 {
		return "", c.fail(status, data, header)
	}
	var v struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &v); err != nil || v.Data.ID == "" {
		return "", fmt.Errorf("неожиданный ответ Atlas")
	}
	return v.Data.ID, nil
}

type atlasSTT struct {
	Text  string
	Words []Word
}

// wait опрашивает prediction до терминала.
func (a *atlas) wait(ctx context.Context, id string) ([]string, atlasSTT, error) {
	getURL := joinURL(a.rec.BaseURL, "/api/v1/model/prediction/"+id)
	c := NewCall(ctx, a.rec, a.key, TimeoutPoll)
	var outputs []string
	var stt atlasSTT
	err := pollStatus(ctx, a.progress, func() (bool, bool, string, error) {
		var cur struct {
			Data struct {
				Status  string   `json:"status"`
				Outputs []string `json:"outputs"`
				Error   string   `json:"error"`
				STT     struct {
					Text  string `json:"text"`
					Words []struct {
						Text  string  `json:"text"`
						Start float64 `json:"start"`
						End   float64 `json:"end"`
					} `json:"words"`
				} `json:"stt_result"`
			} `json:"data"`
		}
		st, d, _, err := c.GetJSON(getURL, &cur)
		if err != nil {
			return false, false, "", netErr(ctx, err)
		}
		if st/100 != 2 {
			return false, false, "", c.fail(st, d, nil)
		}
		outputs = cur.Data.Outputs
		stt.Text = cur.Data.STT.Text
		stt.Words = nil
		for _, wd := range cur.Data.STT.Words {
			stt.Words = append(stt.Words, Word{Word: wd.Text, Start: wd.Start, End: wd.End})
		}
		if isTerminalOK(cur.Data.Status) {
			return true, false, "", nil
		}
		if isTerminalFail(cur.Data.Status) {
			return false, true, cur.Data.Error, nil
		}
		return false, false, "", nil
	})
	return outputs, stt, err
}

var atlasCuratedImages = []string{
	"ideogram/v4/turbo/text-to-image",
	"bytedance/seedream-v4.5",
	"bytedance/seedream-v4",
	"seedream-3.0",
	"black-forest-labs/flux-schnell",
	"black-forest-labs/flux-dev",
	"alibaba/qwen-image/text-to-image-max",
	"google/nano-banana-2/text-to-image",
	"z-image/turbo",
}

var atlasCuratedSpeech = []string{
	"bytedance/seed-audio-1.0",
}

var atlasCuratedTranscription = []string{
	"bytedance/seed-asr-2.0",
	"xai/stt-v1",
}

// Balance проверяет ключ через /public/v1/balance и возвращает баланс.
func (a *atlas) Balance(ctx context.Context) (string, error) {
	c := NewCall(ctx, a.rec, a.key, TimeoutPoll)
	var v struct {
		Available struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"available"`
		Value    string `json:"value"`
		Currency string `json:"currency"`
	}
	status, data, header, err := c.GetJSON(joinURL(a.rec.BaseURL, "/public/v1/balance"), &v)
	if err != nil {
		return "", netErr(ctx, err)
	}
	if status/100 != 2 {
		return "", c.fail(status, data, header)
	}
	valStr := v.Available.Value
	curStr := v.Available.Currency
	if valStr == "" {
		valStr = v.Value
		curStr = v.Currency
	}
	cur := strings.ToUpper(curStr)
	if cur == "" {
		cur = "USD"
	}
	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		if valStr == "" {
			return "OK", nil
		}
		return valStr + " " + cur, nil
	}
	return fmt.Sprintf("$%.2f %s", val, cur), nil
}

// ListModels отдаёт динамический список для текста или подборку для медиа.
func (a *atlas) ListModels(ctx context.Context) ([]string, error) {
	switch a.rec.Kind {
	case store.ProvText:
		c := NewCall(ctx, a.rec, a.key, TimeoutPoll)
		var v struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		status, data, header, err := c.GetJSON(joinURL(a.rec.BaseURL, "/v1/models"), &v)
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
	case store.ProvImage:
		return mergeModels(a.rec.Models, atlasCuratedImages), nil
	case store.ProvSpeech:
		return mergeModels(a.rec.Models, atlasCuratedSpeech), nil
	case store.ProvTranscription:
		return mergeModels(a.rec.Models, atlasCuratedTranscription), nil
	default:
		return a.rec.Models, nil
	}
}
