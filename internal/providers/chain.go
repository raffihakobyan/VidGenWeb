package providers

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"vidgen-web/internal/logx"
	"vidgen-web/internal/store"
)

// Attempt — попытка в цепочке (для лога задачи и рецепта).
type Attempt struct {
	RecordID   string  `json:"recordId"`
	RecordName string  `json:"recordName"`
	Model      string  `json:"model"`
	OK         bool    `json:"ok"`
	Error      string  `json:"error,omitempty"`
	Cost       float64 `json:"cost,omitempty"`
}

// Usage — расход вызова для цены.
type Usage struct {
	InputTokens  int
	OutputTokens int
	Chars        int
	Images       int
	AudioMin     float64
}

// CostFor считает цену вызова по тарифу записи.
func CostFor(rec *store.ProviderRecord, u Usage) float64 {
	if rec.Price == 0 {
		return 0
	}
	out := rec.PriceOut
	if out == 0 {
		out = rec.Price
	}
	switch rec.PriceUnit {
	case store.UnitTokens:
		return float64(u.InputTokens)/1000*rec.Price + float64(u.OutputTokens)/1000*out
	case store.UnitMTokens:
		return float64(u.InputTokens)/1_000_000*rec.Price + float64(u.OutputTokens)/1_000_000*out
	case store.UnitChars:
		return float64(u.Chars) / 1000 * rec.Price
	case store.UnitImage:
		return float64(u.Images) * rec.Price
	case store.UnitAudio:
		return u.AudioMin * rec.Price
	case store.UnitReq:
		return rec.Price
	}
	return 0
}

// CostAudioMin досчитывает цену audio_min по реальной длительности
// (цепочка для синтеза её не знает — там 0).
func CostAudioMin(st *store.Store, trail []Attempt, durMin float64) float64 {
	var total float64
	for _, a := range trail {
		if !a.OK {
			continue
		}
		rec, err := st.GetRecord(a.RecordID)
		if err != nil || rec.PriceUnit != store.UnitAudio {
			continue
		}
		total += durMin * rec.Price
	}
	return total
}

// progressKey — прогресс в контексте (без гонок между задачами).
type progressKey struct{}

// WithProgress кладёт прогресс в контекст.
func WithProgress(ctx context.Context, p ProgressFunc) context.Context {
	return context.WithValue(ctx, progressKey{}, p)
}

func progressFrom(ctx context.Context) ProgressFunc {
	if p, ok := ctx.Value(progressKey{}).(ProgressFunc); ok {
		return p
	}
	return nil
}

// shared — общее состояние цепочки (отказы/отдых переживают вызовы).
type shared struct {
	mu        sync.Mutex
	fails     map[string]int
	restUntil map[string]time.Time
}

// Chain — цепочка резерва по записям одной модальности (§6.3).
// Экземпляр — на один вызов (след не гоняется), rest-state — общий.
type Chain struct {
	kind    string
	recs    []*store.ProviderRecord
	keys    Keystore
	shared  *shared
	log     *slog.Logger
	OnEvent func(msg string) // в лог задачи (переключения)

	trail []Attempt
}

// NewChain строит цепочку (записи уже отфильтрованы и упорядочены).
func NewChain(kind string, recs []*store.ProviderRecord, keys Keystore, logger *slog.Logger) *Chain {
	return &Chain{kind: kind, recs: recs, keys: keys,
		shared: &shared{fails: map[string]int{}, restUntil: map[string]time.Time{}},
		log:    logx.With(logger, logx.SubProvider)}
}

// fork клонирует цепочку на вызов с общим rest-state.
func (c *Chain) fork() *Chain {
	return &Chain{kind: c.kind, recs: c.recs, keys: c.keys,
		shared: c.shared, log: c.log, OnEvent: c.OnEvent}
}

// Trail возвращает след этого вызова.
func (c *Chain) Trail() []Attempt {
	return append([]Attempt{}, c.trail...)
}

// Resting сообщает, отдыхает ли запись и до когда.
func (c *Chain) Resting(id string) (time.Time, bool) {
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	until, ok := c.shared.restUntil[id]
	if !ok || time.Now().After(until) {
		return time.Time{}, false
	}
	return until, true
}

// Fails возвращает счётчик отказов.
func (c *Chain) Fails(id string) int {
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	return c.shared.fails[id]
}

// Records возвращает записи цепочки.
func (c *Chain) Records() []*store.ProviderRecord { return c.recs }

func (c *Chain) emit(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	c.log.Info(msg)
	if c.OnEvent != nil {
		c.OnEvent(msg)
	}
}

// run — общий цикл: перебор записей, повторы, отдых.
// extraOver — разовые overrides поверх Extra записи (id/слот/цены не меняются).
func (c *Chain) run(ctx context.Context, op string, extraOver map[string]string,
	fn func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error),
) ([]Attempt, error) {
	var trail []Attempt
	var skipped []string
	for _, rec := range c.recs {
		if ctx.Err() != nil {
			return trail, &CallError{Code: "cancelled", Message: "отменено."}
		}
		if until, resting := c.Resting(rec.ID); resting {
			trail = append(trail, Attempt{RecordID: rec.ID, RecordName: rec.Name,
				Error: fmt.Sprintf("отдыхает до %s", until.Format("15:04:05"))})
			continue
		}
		key, err := GetKey(c.keys, rec)
		if err != nil {
			// Без ключа — молча мимо следа (нечего показать), имена — в лог.
			skipped = append(skipped, rec.Name)
			continue
		}
		if len(extraOver) > 0 {
			cp := *rec
			merged := make(map[string]string, len(rec.Extra)+len(extraOver))
			for k, v := range rec.Extra {
				merged[k] = v
			}
			for k, v := range extraOver {
				merged[k] = v
			}
			cp.Extra = merged
			rec = &cp
		}
		p, err := ForRecord(rec, key, progressFrom(ctx))
		if err != nil {
			trail = append(trail, Attempt{RecordID: rec.ID, RecordName: rec.Name, Error: err.Error()})
			continue
		}
		usage, model, err := c.attemptSame(ctx, rec, p, fn)
		if err == nil {
			cost := CostFor(rec, usage)
			trail = append(trail, Attempt{RecordID: rec.ID, RecordName: rec.Name,
				Model: model, OK: true, Cost: cost})
			c.resetFails(rec.ID)
			c.setTrail(trail)
			return trail, nil
		}
		if ce, ok := err.(*CallError); ok && (ce.Code == "unsupported" || ce.Code == "badshape" || ce.Code == "badrequest") {
			// Конфигурационная ошибка — к следующей без счётчика отдыха.
			trail = append(trail, Attempt{RecordID: rec.ID, RecordName: rec.Name, Error: ce.Message})
			c.emit("запись «%s» не подошла (%s %s): %s", rec.Name, op, rec.Dialect, ce.Message)
			continue
		}
		msg := err.Error()
		if ce, ok := err.(*CallError); ok {
			msg = ce.Message
		}
		trail = append(trail, Attempt{RecordID: rec.ID, RecordName: rec.Name, Error: msg})
		c.emit("запись «%s» отказала (%s): %s", rec.Name, op, msg)
		c.addFail(rec)
	}
	if len(skipped) > 0 {
		c.emit("без ключа пропущены: %s", strings.Join(skipped, ", "))
	}
	c.setTrail(trail)
	return trail, c.exhausted(op, trail, skipped)
}

// attemptSame выполняет вызов с повторами у того же провайдера (§6.3).
func (c *Chain) attemptSame(ctx context.Context, rec *store.ProviderRecord, p Provider,
	fn func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error),
) (Usage, string, error) {
	var last error
	for attempt := 0; attempt < MaxAttemptsSame; attempt++ {
		usage, model, err := fn(ctx, p, rec)
		if err == nil {
			return usage, model, nil
		}
		last = err
		ce, ok := err.(*CallError)
		if !ok {
			return usage, model, err // локальная ошибка — сразу дальше
		}
		if !ce.SameRetry() {
			return usage, model, err // 401/403/контент/сеть — сразу к следующему
		}
		maxSame := MaxAttemptsSame
		if ce.IsGateway() {
			maxSame = 2 // 1 повтор для шлюзовых
		}
		if attempt+1 >= maxSame {
			return usage, model, err
		}
		wait := ce.RetryAfter
		if wait <= 0 {
			wait = time.Duration(1<<attempt) * time.Second
		}
		if wait > BackoffCap {
			wait = BackoffCap
		}
		c.emit("запись «%s»: повтор через %s (попытка %d)", rec.Name, wait, attempt+2)
		select {
		case <-ctx.Done():
			return usage, model, netErr(ctx, ctx.Err())
		case <-time.After(wait):
		}
	}
	return Usage{}, "", last
}

func (c *Chain) addFail(rec *store.ProviderRecord) {
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	c.shared.fails[rec.ID]++
	if c.shared.fails[rec.ID] >= RestAfterFails {
		c.shared.restUntil[rec.ID] = time.Now().Add(RestDuration)
		c.shared.fails[rec.ID] = 0
	}
}

func (c *Chain) resetFails(id string) {
	c.shared.mu.Lock()
	defer c.shared.mu.Unlock()
	c.shared.fails[id] = 0
	delete(c.shared.restUntil, id)
}

func (c *Chain) setTrail(t []Attempt) {
	c.trail = append([]Attempt{}, t...)
}

func (c *Chain) exhausted(op string, trail []Attempt, skipped []string) error {
	if len(trail) == 0 {
		if len(skipped) == 1 && len(c.recs) == 1 {
			return fmt.Errorf("в запись «%s» не вписан ключ — добавьте в настройках", skipped[0])
		}
		if len(skipped) > 0 {
			return fmt.Errorf("для «%s» нет записей с ключами (без ключа: %s) — впишите ключ в настройках",
				op, strings.Join(skipped, ", "))
		}
		return fmt.Errorf("нет записей провайдеров для «%s» — добавьте запись в настройках", op)
	}
	var parts []string
	for _, a := range trail {
		parts = append(parts, fmt.Sprintf("«%s»: %s", a.RecordName, a.Error))
	}
	return fmt.Errorf("все записи отказали (%s): %s", op, strings.Join(parts, " / "))
}

// GenerateText — текст через цепочку.
func (c *Chain) GenerateText(ctx context.Context, req TextRequest) (TextResult, error) {
	var result TextResult
	_, err := c.run(ctx, "текст", nil, func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error) {
		r, err := p.GenerateText(ctx, withModel(req, rec))
		if err != nil {
			return Usage{}, effectiveModel(req.Model, rec), err
		}
		result = r
		return Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens}, effectiveModel(req.Model, rec), nil
	})
	return result, err
}

// GenerateImage — картинка через цепочку.
func (c *Chain) GenerateImage(ctx context.Context, req ImageRequest) ([]byte, error) {
	var raw []byte
	_, err := c.run(ctx, "картинка", req.Extra, func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error) {
		r, err := p.GenerateImage(ctx, withImageModel(req, rec))
		if err != nil {
			return Usage{}, effectiveModel(req.Model, rec), err
		}
		raw = r
		return Usage{Images: 1}, effectiveModel(req.Model, rec), nil
	})
	return raw, err
}

// SynthesizeSpeech — речь через цепочку.
func (c *Chain) SynthesizeSpeech(ctx context.Context, req SpeechRequest) ([]byte, error) {
	var raw []byte
	chars := len([]rune(req.Text))
	_, err := c.run(ctx, "речь", req.Extra, func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error) {
		r, err := p.SynthesizeSpeech(ctx, withSpeechDefaults(req, rec))
		if err != nil {
			return Usage{}, effectiveModel(req.Model, rec), err
		}
		raw = r
		return Usage{Chars: chars}, effectiveModel(req.Model, rec), nil
	})
	return raw, err
}

// Transcribe — распознавание через цепочку.
func (c *Chain) Transcribe(ctx context.Context, req TranscribeRequest) (Transcript, error) {
	var tr Transcript
	_, err := c.run(ctx, "распознавание", nil, func(ctx context.Context, p Provider, rec *store.ProviderRecord) (Usage, string, error) {
		r, err := p.Transcribe(ctx, withTranscribeModel(req, rec))
		if err != nil {
			return Usage{}, effectiveModel(req.Model, rec), err
		}
		tr = r
		return Usage{AudioMin: req.DurationMin}, effectiveModel(req.Model, rec), nil
	})
	return tr, err
}

func effectiveModel(req string, rec *store.ProviderRecord) string {
	if req != "" {
		return req
	}
	if len(rec.Models) > 0 {
		return rec.Models[0]
	}
	return ""
}

func withModel(req TextRequest, rec *store.ProviderRecord) TextRequest {
	if req.Model == "" {
		req.Model = effectiveModel("", rec)
	}
	return req
}

func withImageModel(req ImageRequest, rec *store.ProviderRecord) ImageRequest {
	if req.Model == "" {
		req.Model = effectiveModel("", rec)
	}
	return req
}

func withSpeechDefaults(req SpeechRequest, rec *store.ProviderRecord) SpeechRequest {
	if req.Model == "" {
		req.Model = effectiveModel("", rec)
	}
	if req.Voice == "" {
		req.Voice = rec.Extra["voice"]
	}
	return req
}

// SpeechScope — чьи умолчания подставятся в синтез без названной модели или
// голоса: первая запись цепочки, её модель и голос. Нужен кэшу речи: «по
// умолчанию» у каждой записи своё, и после смены записи кэш отдавал бы
// прежний голос.
func (c *Chain) SpeechScope() string {
	if len(c.recs) == 0 {
		return ""
	}
	rec := c.recs[0]
	def := withSpeechDefaults(SpeechRequest{}, rec)
	return rec.ID + "|" + def.Model + "|" + def.Voice
}

func withTranscribeModel(req TranscribeRequest, rec *store.ProviderRecord) TranscribeRequest {
	if req.Model == "" {
		req.Model = effectiveModel("", rec)
	}
	return req
}
