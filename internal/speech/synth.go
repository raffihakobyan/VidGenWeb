package speech

import (
	"context"
	"os"
	"path/filepath"

	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
)

// VoiceParams — параметры синтеза.
type VoiceParams struct {
	Model  string
	Voice  string
	Lang   string
	Rate   float64
	Format string // "" = mp3
	Extra  map[string]string
}

// SynthDeps — зависимости синтеза.
type SynthDeps struct {
	Chain     *providers.Chain
	Store     *store.Store
	SpeechDir string
}

// SynthOne синтезирует кусок с кэшем. Возвращает путь, цену, след.
func SynthOne(ctx context.Context, d SynthDeps, vp VoiceParams, text, dictHash string,
	logf func(string, ...any), progress func(float64, string)) (string, float64, []providers.Attempt, error) {
	format := vp.Format
	if format == "" {
		format = "mp3"
	}
	// Модель или голос «по умолчанию» — у каждой записи провайдера свои:
	// в ключ идёт, чьи именно. С названными моделью и голосом ключ прежний.
	scope := ""
	if (vp.Model == "" || vp.Voice == "") && d.Chain != nil {
		scope = d.Chain.SpeechScope()
	}
	key := CacheKey(text, vp.Model, vp.Voice, vp.Lang, vp.Rate, format, dictHash, vp.Extra, scope)
	if cached, ok := d.Store.CacheGet(key); ok {
		if _, err := os.Stat(cached); err == nil {
			if logf != nil {
				logf("кэш речи: хит")
			}
			return cached, 0, []providers.Attempt{{RecordName: "кэш", Model: vp.Model, OK: true}}, nil
		}
	}
	if progress != nil {
		ctx = providers.WithProgress(ctx, progress)
	}
	audio, err := d.Chain.SynthesizeSpeech(ctx, providers.SpeechRequest{
		Model: vp.Model, Voice: vp.Voice, Language: vp.Lang,
		Text: text, Rate: vp.Rate, Format: format, Extra: vp.Extra,
	})
	trail := d.Chain.Trail()
	if err != nil {
		return "", 0, trail, err
	}
	_ = os.MkdirAll(d.SpeechDir, 0o755)
	path := filepath.Join(d.SpeechDir, key+"."+format)
	if err := os.WriteFile(path, audio, 0o644); err != nil {
		return "", 0, trail, err
	}
	_ = d.Store.CachePut(key, path)
	var cost float64
	for _, a := range trail {
		if a.OK {
			cost += a.Cost
		}
	}
	return path, cost, trail, nil
}
