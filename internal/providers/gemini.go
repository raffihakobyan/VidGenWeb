package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"vidgen-web/internal/store"
)

// gemini — диалект Google AI (§6.2/§6.4).
// Ключ — в query ?key= (так устроен сам Google; в логи URL не попадают).
func init() {
	RegisterDialect(store.DialectGemini, func(rec *store.ProviderRecord, key string, _ ProgressFunc) Provider {
		return &gemini{rec: rec, key: key}
	})
}

type gemini struct {
	rec *store.ProviderRecord
	key string
}

func (g *gemini) keyed(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return joinURL(g.rec.BaseURL, path) + sep + "key=" + g.key
}

func geminiModel(rec *store.ProviderRecord, req string) (string, error) {
	model := req
	if model == "" && len(rec.Models) > 0 {
		model = rec.Models[0]
	}
	if model == "" {
		return "", fmt.Errorf("не указана модель (запись %s)", rec.Name)
	}
	return strings.TrimPrefix(model, "models/"), nil
}

// GenerateText вызывает :generateContent.
func (g *gemini) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	model, err := geminiModel(g.rec, req.Model)
	if err != nil {
		return TextResult{}, err
	}
	parts := []map[string]string{}
	if req.System != "" {
		parts = append(parts, map[string]string{"text": req.System + "\n\n" + req.Prompt})
	} else {
		parts = append(parts, map[string]string{"text": req.Prompt})
	}
	body := map[string]any{"contents": []map[string]any{{"parts": parts}}}
	gen := map[string]any{}
	if req.Temperature > 0 {
		gen["temperature"] = req.Temperature
	}
	if req.MaxTokens > 0 {
		gen["maxOutputTokens"] = req.MaxTokens
	}
	if len(gen) > 0 {
		body["generationConfig"] = gen
	}
	c := NewCall(ctx, g.rec, g.key, TimeoutTextImage)
	status, data, header, err := c.PostJSON(
		g.keyed("/v1beta/models/"+model+":generateContent"), body)
	if err != nil {
		return TextResult{}, netErr(ctx, err)
	}
	if status/100 != 2 {
		if status == 400 && isContentRefusal(data) {
			return TextResult{}, contentErr("Gemini отклонил запрос (фильтр). Измените текст.")
		}
		return TextResult{}, c.fail(status, data, header)
	}
	var v struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Usage struct {
			PromptTokens     int `json:"promptTokenCount"`
			CandidatesTokens int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return TextResult{}, fmt.Errorf("неожиданный ответ Gemini")
	}
	if v.PromptFeedback.BlockReason != "" {
		return TextResult{}, contentErr(fmt.Sprintf("Gemini заблокировал запрос (%s). Измените текст.",
			v.PromptFeedback.BlockReason))
	}
	if len(v.Candidates) == 0 {
		return TextResult{}, fmt.Errorf("Gemini вернул пусто")
	}
	if v.Candidates[0].FinishReason == "SAFETY" {
		return TextResult{}, contentErr("Gemini заблокировал ответ (фильтр). Измените текст.")
	}
	var b strings.Builder
	for _, p := range v.Candidates[0].Content.Parts {
		b.WriteString(p.Text)
	}
	return TextResult{Text: b.String(),
		InputTokens: v.Usage.PromptTokens, OutputTokens: v.Usage.CandidatesTokens}, nil
}

// geminiLang — язык в код Gemini (best-effort; Extra languageCode важнее).
func geminiLang(rec *store.ProviderRecord, lang string) string {
	if v := rec.Extra["languageCode"]; v != "" {
		return v
	}
	switch strings.ToLower(lang) {
	case "hy":
		return "hy-AM"
	case "ru":
		return "ru-RU"
	case "en":
		return "en-US"
	}
	return ""
}

// SynthesizeSpeech — Gemini TTS (§6.4): AUDIO-модальность, PCM → WAV.
func (g *gemini) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	model, err := geminiModel(g.rec, req.Model)
	if err != nil {
		return nil, err
	}
	voice := req.Voice
	if voice == "" {
		voice = g.rec.Extra["voice"]
	}
	if voice == "" {
		return nil, fmt.Errorf("не указан голос (запись %s)", g.rec.Name)
	}
	speechCfg := map[string]any{
		"voiceConfig": map[string]any{
			"prebuiltVoiceConfig": map[string]any{"voiceName": voice},
		},
	}
	if lc := geminiLang(g.rec, req.Language); lc != "" {
		speechCfg["languageCode"] = lc
	}
	body := map[string]any{
		"contents": []map[string]any{{"parts": []map[string]string{{"text": req.Text}}}},
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig":       speechCfg,
		},
	}
	c := NewCall(ctx, g.rec, g.key, TimeoutSpeech)
	status, data, header, err := c.PostJSON(
		g.keyed("/v1beta/models/"+model+":generateContent"), body)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	var v struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData struct {
						Data     string `json:"data"`
						MimeType string `json:"mimeType"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(data, &v); err != nil || len(v.Candidates) == 0 ||
		len(v.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("неожиданный ответ Gemini TTS")
	}
	inl := v.Candidates[0].Content.Parts[0].InlineData
	if inl.Data == "" {
		return nil, fmt.Errorf("Gemini TTS вернул пусто")
	}
	raw, err := base64.StdEncoding.DecodeString(inl.Data)
	if err != nil {
		return nil, fmt.Errorf("битый base64 аудио")
	}
	// Сырой PCM (audio/L16) — обернуть в WAV; остальное отдать как есть.
	if strings.Contains(inl.MimeType, "L16") || strings.Contains(inl.MimeType, "pcm") {
		return wavWrap(raw, geminiRate(inl.MimeType)), nil
	}
	return raw, nil
}

func geminiRate(mime string) int {
	// "audio/L16;codec=pcm;rate=24000"
	if i := strings.Index(mime, "rate="); i >= 0 {
		var rate int
		if _, err := fmt.Sscanf(mime[i:], "rate=%d", &rate); err == nil && rate > 0 {
			return rate
		}
	}
	return 24000
}

// wavWrap оборачивает mono 16-bit PCM в WAV.
func wavWrap(pcm []byte, rate int) []byte {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+len(pcm)))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pcm)))
	buf.Write(pcm)
	return buf.Bytes()
}

// GenerateImage не поддерживается.
func (g *gemini) GenerateImage(_ context.Context, _ ImageRequest) ([]byte, error) {
	return nil, Unsupported("диалект gemini: картинки не поддерживаются")
}

// Transcribe не поддерживается.
func (g *gemini) Transcribe(_ context.Context, _ TranscribeRequest) (Transcript, error) {
	return Transcript{}, Unsupported("диалект gemini: распознавание не поддерживается")
}

// ListModels читает /v1beta/models.
func (g *gemini) ListModels(ctx context.Context) ([]string, error) {
	c := NewCall(ctx, g.rec, g.key, TimeoutPoll)
	var v struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	status, data, header, err := c.GetJSON(g.keyed("/v1beta/models"), &v)
	if err != nil {
		return nil, netErr(ctx, err)
	}
	if status/100 != 2 {
		return nil, c.fail(status, data, header)
	}
	var out []string
	for _, m := range v.Models {
		out = append(out, strings.TrimPrefix(m.Name, "models/"))
	}
	return out, nil
}

// geminiPrebuilt — 30 студийных голосов из документации Google.
// Запасной список, если /v1beta/voices недоступен (сеть, старый ключ).
var geminiPrebuilt = []string{
	"Zephyr", "Puck", "Charon", "Kore", "Fenrir", "Leda", "Orus", "Aoede",
	"Callirrhoe", "Autonoe", "Enceladus", "Iapetus", "Umbriel", "Algieba",
	"Despina", "Erinome", "Algenib", "Rasalgethi", "Laomedeia", "Achernar",
	"Alnilam", "Schedar", "Gacrux", "Pulcherrima", "Achird", "Zubenelgenubi",
	"Vindemiatrix", "Sadachbia", "Sadaltager", "Sulafat",
}

// staticGeminiVoices отдаёт 30 пребилдов как подсказки выбора.
func staticGeminiVoices() []Voice {
	out := make([]Voice, 0, len(geminiPrebuilt))
	for _, n := range geminiPrebuilt {
		out = append(out, Voice{ID: n, Name: n, Category: "prebuilt"})
	}
	return out
}

// ListVoices читает /v1beta/voices постранично: пребилды + расширенная
// библиотека + свои (prompted/replicated). При ошибке API — статичные
// 30 пребилдов (см. ListVoicesEx: там же флаг офлайна для фронта).
func (g *gemini) ListVoices(ctx context.Context) ([]Voice, error) {
	voices, _, _ := g.ListVoicesEx(ctx)
	return voices, nil
}

// ListVoicesEx — то же + offline=true при запасном списке.
func (g *gemini) ListVoicesEx(ctx context.Context) ([]Voice, bool, error) {
	c := NewCall(ctx, g.rec, g.key, TimeoutPoll)
	var out []Voice
	token := ""
	for page := 0; page < 3; page++ {
		u := g.keyed("/v1beta/voices") + "&page_size=1000"
		if token != "" {
			u += "&page_token=" + url.QueryEscape(token)
		}
		var v struct {
			Voices []struct {
				ID      string `json:"id"`
				Display string `json:"display_name"`
				Type    string `json:"type"`
			} `json:"voices"`
			Next string `json:"next_page_token"`
		}
		status, data, header, err := c.GetJSON(u, &v)
		if err != nil {
			if len(out) > 0 {
				return out, true, netErr(ctx, err)
			}
			return staticGeminiVoices(), true, netErr(ctx, err)
		}
		if status/100 != 2 {
			apiErr := c.fail(status, data, header)
			if len(out) > 0 {
				return out, true, apiErr
			}
			return staticGeminiVoices(), true, apiErr
		}
		for _, vc := range v.Voices {
			id, name := vc.ID, vc.Display
			if id == "" {
				id = name
			}
			if name == "" {
				name = id
			}
			if id == "" {
				continue
			}
			out = append(out, Voice{ID: id, Name: name, Category: vc.Type})
		}
		if v.Next == "" {
			break
		}
		token = v.Next
	}
	return out, false, nil
}
