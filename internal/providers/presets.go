package providers

import (
	"vidgen-web/internal/store"
)

// SeedPresets вставляет недостающие стартовые пресеты (§6.1).
// Идемпотентно по id: новые пресеты появляются и у старых баз.
// Цены нулевые (тарифы меняются) — пользователь вписывает свои;
// поле модели — настраиваемое, хардкода id в логике нет.
func SeedPresets(st *store.Store) error {
	existing, err := st.ListRecords("")
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, r := range existing {
		have[r.ID] = true
	}
	presets := []*store.ProviderRecord{
		// --- текст ---
		{ID: "preset-atlas-text", Name: "Atlas Cloud (текст)", BaseURL: "https://api.atlascloud.ai",
			Kind: store.ProvText, Dialect: store.DialectAtlas, KeySlot: "atlas",
			Models:      []string{"deepseek-ai/DeepSeek-V3.2-Exp", "google/gemini-2.5-flash", "openai/gpt-4.1-mini", "anthropic/claude-sonnet-4.5-20250929"},
			PreferOrder: 0, Enabled: true},
		{ID: "preset-together", Name: "Together (текст)", BaseURL: "https://api.together.xyz/v1",
			Kind: store.ProvText, Dialect: store.DialectOpenAI, PreferOrder: 1, Enabled: true},
		{ID: "preset-gemini-text", Name: "Gemini (текст)", BaseURL: "https://generativelanguage.googleapis.com",
			Kind: store.ProvText, Dialect: store.DialectGemini, Models: []string{"gemini-2.5-flash"},
			AuthPrefix: "none", PreferOrder: 2, Enabled: true},
		{ID: "preset-anthropic", Name: "Anthropic (текст)", BaseURL: "https://api.anthropic.com",
			Kind: store.ProvText, Dialect: store.DialectAnthropic,
			Models:     []string{"claude-3-7-sonnet-20250219", "claude-3-5-sonnet-20241022", "claude-3-5-haiku-20241022"},
			AuthHeader: "x-api-key", AuthPrefix: "-",
			PreferOrder: 3, Enabled: true},
		{ID: "preset-hf-text", Name: "HuggingFace (текст)", BaseURL: "https://router.huggingface.co/hf-inference",
			Kind: store.ProvText, Dialect: store.DialectHF, PreferOrder: 4, Enabled: true},
		{ID: "preset-cf-text", Name: "Cloudflare (текст, впишите account id)", BaseURL: "https://api.cloudflare.com/client/v4/accounts/ACCOUNT_ID",
			Kind: store.ProvText, Dialect: store.DialectCF, PreferOrder: 5, Enabled: true},
		{ID: "preset-router", Name: "Свой роутер (текст)", BaseURL: "http://127.0.0.1:11434/v1",
			Kind: store.ProvText, Dialect: store.DialectOpenAI, PreferOrder: 6, Enabled: true},
		// --- картинки ---
		{ID: "preset-together-img", Name: "Together (картинки)", BaseURL: "https://api.together.xyz/v1",
			Kind: store.ProvImage, Dialect: store.DialectOpenAI, PreferOrder: 0, Enabled: true},
		{ID: "preset-hf-img", Name: "HuggingFace (картинки)", BaseURL: "https://router.huggingface.co/hf-inference",
			Kind: store.ProvImage, Dialect: store.DialectHF, PreferOrder: 1, Enabled: true},
		{ID: "preset-cf-img", Name: "Cloudflare (картинки, впишите account id)", BaseURL: "https://api.cloudflare.com/client/v4/accounts/ACCOUNT_ID",
			Kind: store.ProvImage, Dialect: store.DialectCF, PreferOrder: 2, Enabled: true},
		{ID: "preset-kie-img", Name: "kie.ai (картинки)", BaseURL: "https://api.kie.ai",
			Kind: store.ProvImage, Dialect: store.DialectKie, KeySlot: "kie",
			Models:    []string{"seedream/4.5-text-to-image", "seedream/5-lite-text-to-image", "seedream/5-pro-text-to-image", "bytedance/seedream-v4-text-to-image", "ideogram/v3-text-to-image", "grok-imagine/text-to-image", "qwen/text-to-image", "google/imagen4"},
			PriceUnit: store.UnitImage, PreferOrder: 3, Enabled: true},
		{ID: "preset-atlas-img", Name: "Atlas Cloud (картинки)", BaseURL: "https://api.atlascloud.ai",
			Kind: store.ProvImage, Dialect: store.DialectAtlas, KeySlot: "atlas",
			Models:    []string{"ideogram/v4/turbo/text-to-image", "bytedance/seedream-v4.5", "bytedance/seedream-v4", "seedream-3.0", "black-forest-labs/flux-schnell", "alibaba/qwen-image/text-to-image-max", "google/nano-banana-2/text-to-image"},
			PriceUnit: store.UnitImage, PreferOrder: 4, Enabled: true},
		// --- речь ---
		{ID: "preset-eleven", Name: "ElevenLabs (речь)", BaseURL: "https://api.elevenlabs.io",
			Kind: store.ProvSpeech, Dialect: store.DialectEleven,
			Models:     []string{"eleven_multilingual_v2"},
			AuthHeader: "xi-api-key", AuthPrefix: "-",
			PriceUnit: store.UnitChars, PreferOrder: 0, Enabled: true},
		{ID: "preset-fish", Name: "Fish Audio (речь)", BaseURL: "https://api.fish.audio",
			Kind: store.ProvSpeech, Dialect: store.DialectFish,
			PriceUnit: store.UnitChars, PreferOrder: 1, Enabled: true},
		{ID: "preset-boson", Name: "Boson (речь)", BaseURL: "https://api.boson.ai",
			Kind: store.ProvSpeech, Dialect: store.DialectBoson,
			Models:    []string{"higgs-tts-3"},
			PriceUnit: store.UnitChars, PreferOrder: 2, Enabled: true},
		{ID: "preset-gemini-tts", Name: "Gemini TTS (речь)", BaseURL: "https://generativelanguage.googleapis.com",
			Kind: store.ProvSpeech, Dialect: store.DialectGemini,
			// Проверенные id TTS-моделей (docs AI Studio, WEB-TZ §25 п.2).
			Models: []string{
				"gemini-3.8-flash-tts",
				"gemini-3.8-flash-lite-tts",
				"gemini-3.1-flash-tts-preview",
				"gemini-2.5-pro-preview-tts",
				"gemini-2.5-flash-preview-tts",
			},
			AuthPrefix: "none",
			PriceUnit:  store.UnitChars, PreferOrder: 3, Enabled: true},
		{ID: "preset-atlas-tts", Name: "Atlas Cloud (речь)", BaseURL: "https://api.atlascloud.ai",
			Kind: store.ProvSpeech, Dialect: store.DialectAtlas, KeySlot: "atlas",
			Models:    []string{"bytedance/seed-audio-1.0"},
			PriceUnit: store.UnitChars, PreferOrder: 4, Enabled: true},
		{ID: "preset-inworld", Name: "Inworld (речь, непроверен)", BaseURL: "https://api.inworld.ai",
			Kind: store.ProvSpeech, Dialect: store.DialectInworld,
			AuthPrefix: "Basic ",
			PriceUnit:  store.UnitChars, PreferOrder: 5, Enabled: false},
		{ID: "preset-router-tts", Name: "Свой TTS (речь)", BaseURL: "",
			Kind: store.ProvSpeech, Dialect: store.DialectOpenAI,
			PriceUnit: store.UnitChars, PreferOrder: 6, Enabled: false},
		{ID: "preset-kie-tts", Name: "kie.ai (речь)", BaseURL: "https://api.kie.ai",
			Kind: store.ProvSpeech, Dialect: store.DialectKie, KeySlot: "kie",
			Models:    []string{"google/gemini-3-8-flash-tts", "elevenlabs/text-to-speech-multilingual-v2", "elevenlabs/text-to-speech-turbo-2-5"},
			PriceUnit: store.UnitChars, PreferOrder: 7, Enabled: true},
		// --- распознавание ---
		{ID: "preset-atlas-stt", Name: "Atlas Cloud (распознавание)", BaseURL: "https://api.atlascloud.ai",
			Kind: store.ProvTranscription, Dialect: store.DialectAtlas, KeySlot: "atlas",
			Models:    []string{"bytedance/seed-asr-2.0", "xai/stt-v1"},
			PriceUnit: store.UnitAudio, PreferOrder: 0, Enabled: true},
		{ID: "preset-router-stt", Name: "Свой STT (распознавание)", BaseURL: "",
			Kind: store.ProvTranscription, Dialect: store.DialectOpenAI,
			PriceUnit: store.UnitAudio, PreferOrder: 1, Enabled: false},
		{ID: "preset-eleven-stt", Name: "ElevenLabs Scribe (распознавание)", BaseURL: "https://api.elevenlabs.io",
			Kind: store.ProvTranscription, Dialect: store.DialectEleven,
			Models:     []string{"scribe_v2"},
			AuthHeader: "xi-api-key", AuthPrefix: "-",
			PriceUnit: store.UnitAudio, PreferOrder: 2, Enabled: true},
	}
	for _, p := range presets {
		if have[p.ID] {
			// Бэкфилл слота и моделей существующим пресетам.
			if cur, err := st.GetRecord(p.ID); err == nil {
				changed := false
				if p.KeySlot != "" && cur.KeySlot == "" {
					cur.KeySlot = p.KeySlot
					changed = true
				}
				if len(cur.Models) == 0 && len(p.Models) > 0 {
					cur.Models = p.Models
					changed = true
				}
				if changed {
					_ = st.UpdateRecord(cur)
				}
			}
			continue
		}
		if p.Currency == "" {
			p.Currency = "USD"
		}
		if p.Models == nil {
			p.Models = []string{}
		}
		if err := st.CreateRecord(p); err != nil {
			return err
		}
	}
	return nil
}

// MigrateSlotKeys переносит ключи, записанные до слотов, в общий слот:
// если у слота ключа нет, а у одной из записей есть legacy-вход — копирует.
// Вызывать при старте после SeedPresets.
func MigrateSlotKeys(st *store.Store, keys Keystore) {
	all, err := st.ListRecords("")
	if err != nil {
		return
	}
	bySlot := map[string][]*store.ProviderRecord{}
	for _, r := range all {
		if r.KeySlot != "" {
			bySlot[r.KeySlot] = append(bySlot[r.KeySlot], r)
		}
	}
	for slot, recs := range bySlot {
		if keys.Has(slot) {
			continue
		}
		for _, r := range recs {
			if v, err := keys.Get(r.ID); err == nil && v != "" {
				_ = keys.Set(slot, v)
				break
			}
		}
	}
}
