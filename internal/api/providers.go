package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vidgen-web/internal/media"
	"vidgen-web/internal/providers"
	"vidgen-web/internal/store"
)

var validKinds = map[string]bool{
	store.ProvText: true, store.ProvImage: true,
	store.ProvSpeech: true, store.ProvTranscription: true,
}

// validDialects строится из реестра (единый источник — п.21.1).
func validDialect(id string) bool {
	for _, d := range providers.Dialects() {
		if d == id {
			return true
		}
	}
	return false
}

var validUnits = map[string]bool{
	"": true, store.UnitTokens: true, store.UnitMTokens: true, store.UnitChars: true,
	store.UnitImage: true, store.UnitAudio: true, store.UnitReq: true,
}

// providerJSON — запись + состояние (ключа наружу нет никогда).
func (s *Server) providerJSON(r *store.ProviderRecord) map[string]any {
	ch := s.providers.PeekFor(r.Kind)
	m := map[string]any{
		"id": r.ID, "name": r.Name, "baseUrl": r.BaseURL, "kind": r.Kind,
		"dialect": r.Dialect, "models": r.Models, "priceUnit": r.PriceUnit,
		"price": r.Price, "priceOut": r.PriceOut, "currency": r.Currency,
		"headers": r.Headers, "extra": r.Extra,
		"authHeader": r.AuthHeader, "authPrefix": r.AuthPrefix,
		"keySlot": r.KeySlot, "keyShared": s.countSlot(r),
		"preferOrder": r.PreferOrder, "enabled": r.Enabled,
		"hasKey":    providers.HasKey(s.keys, r),
		"createdAt": r.CreatedAt, "updatedAt": r.UpdatedAt,
		"fails": ch.Fails(r.ID),
	}
	if until, resting := ch.Resting(r.ID); resting {
		m["restUntil"] = until.Format(time.RFC3339)
	}
	return m
}

// countSlot считает записи с тем же слотом ключа.
func (s *Server) countSlot(r *store.ProviderRecord) int {
	slot := providers.SlotOf(r)
	all, err := s.store.ListRecords("")
	if err != nil {
		return 1
	}
	n := 0
	for _, o := range all {
		if providers.SlotOf(o) == slot {
			n++
		}
	}
	return n
}

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	recs, err := s.store.ListRecords(r.URL.Query().Get("kind"))
	if err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не прочитать записи.", "Попробуйте обновить.", err.Error())
		return
	}
	items := make([]map[string]any, 0, len(recs))
	for _, rec := range recs {
		items = append(items, s.providerJSON(rec))
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type providerBody struct {
	Name        string            `json:"name"`
	BaseURL     string            `json:"baseUrl"`
	Kind        string            `json:"kind"`
	Dialect     string            `json:"dialect"`
	Models      []string          `json:"models"`
	PriceUnit   string            `json:"priceUnit"`
	Price       float64           `json:"price"`
	PriceOut    float64           `json:"priceOut"`
	Currency    string            `json:"currency"`
	Headers     map[string]string `json:"headers"`
	Extra       map[string]string `json:"extra"`
	AuthHeader  string            `json:"authHeader"`
	AuthPrefix  string            `json:"authPrefix"`
	KeySlot     string            `json:"keySlot"`
	PreferOrder int               `json:"preferOrder"`
	Enabled     *bool             `json:"enabled"`
}

func validateProvider(b *providerBody) string {
	if strings.TrimSpace(b.Name) == "" {
		return "Нужно название записи."
	}
	if !validKinds[b.Kind] {
		return "Вид: text, image, speech или transcription."
	}
	if !validDialect(b.Dialect) {
		return "Неизвестный диалект."
	}
	if !validUnits[b.PriceUnit] {
		return "Единица цены: 1k_tokens, 1m_tokens, 1k_chars, image, audio_min, request."
	}
	if b.Price < 0 || b.PriceOut < 0 {
		return "Цена не может быть отрицательной."
	}
	return ""
}

func (s *Server) createProvider(w http.ResponseWriter, r *http.Request) {
	var b providerBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Проверьте поля записи.", "")
		return
	}
	if msg := validateProvider(&b); msg != "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", msg, "Исправьте поле.", "")
		return
	}
	rec := &store.ProviderRecord{
		ID: media.NewID(), Name: strings.TrimSpace(b.Name), BaseURL: strings.TrimSpace(b.BaseURL),
		Kind: b.Kind, Dialect: b.Dialect, Models: b.Models,
		PriceUnit: b.PriceUnit, Price: b.Price, PriceOut: b.PriceOut,
		Currency: orUSD(b.Currency), Headers: b.Headers, Extra: b.Extra,
		AuthHeader: b.AuthHeader, AuthPrefix: b.AuthPrefix, KeySlot: strings.TrimSpace(b.KeySlot),
		PreferOrder: b.PreferOrder, Enabled: true,
	}
	if b.Enabled != nil {
		rec.Enabled = *b.Enabled
	}
	if rec.Models == nil {
		rec.Models = []string{}
	}
	if err := s.store.CreateRecord(rec); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не создать запись.", "Попробуйте ещё раз.", err.Error())
		return
	}
	_ = s.providers.Refresh()
	saved, _ := s.store.GetRecord(rec.ID)
	s.writeJSON(w, http.StatusCreated, s.providerJSON(saved))
}

func orUSD(c string) string {
	if c == "" {
		return "USD"
	}
	return c
}

func (s *Server) updateProvider(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetRecord(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	var b providerBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Проверьте поля записи.", "")
		return
	}
	if msg := validateProvider(&b); msg != "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", msg, "Исправьте поле.", "")
		return
	}
	rec.Name, rec.BaseURL, rec.Kind, rec.Dialect = strings.TrimSpace(b.Name), strings.TrimSpace(b.BaseURL), b.Kind, b.Dialect
	rec.KeySlot = strings.TrimSpace(b.KeySlot)
	rec.Models = b.Models
	if rec.Models == nil {
		rec.Models = []string{}
	}
	rec.PriceUnit, rec.Price, rec.PriceOut = b.PriceUnit, b.Price, b.PriceOut
	rec.Currency = orUSD(b.Currency)
	rec.Headers, rec.Extra = b.Headers, b.Extra
	rec.AuthHeader, rec.AuthPrefix = b.AuthHeader, b.AuthPrefix
	rec.PreferOrder = b.PreferOrder
	if b.Enabled != nil {
		rec.Enabled = *b.Enabled
	}
	if err := s.store.UpdateRecord(rec); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не сохранить запись.", "Попробуйте ещё раз.", err.Error())
		return
	}
	_ = s.providers.Refresh()
	saved, _ := s.store.GetRecord(rec.ID)
	s.writeJSON(w, http.StatusOK, s.providerJSON(saved))
}

func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.store.GetRecord(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	// Ключ стираем, только если слот больше никто не делит.
	_ = s.keys.Delete(id) // legacy-вход
	if s.countSlot(rec) <= 1 {
		_ = s.keys.Delete(providers.SlotOf(rec))
	}
	if err := s.store.DeleteRecord(id); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "db_error",
			"Не удалить запись.", "Попробуйте ещё раз.", err.Error())
		return
	}
	_ = s.providers.Refresh()
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// setProviderKey сохраняет ключ в keyring (пустой — стирает).
// Тело никогда не логируется (логгер пишет только метод+путь).
func (s *Server) setProviderKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.store.GetRecord(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	var b struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Неверное тело запроса.", "Передайте {key}.", "")
		return
	}
	// Пустой ключ отклонить: стирание — только явным DELETE.
	// Иначе случайный повторный Save по пустой форме сносит ключ.
	if b.Key == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Пустой ключ не сохраняется.", "Вставьте ключ или нажмите «Стереть».", "")
		return
	}
	if err := s.keys.Set(providers.SlotOf(rec), b.Key); err != nil {
		s.writeErr(w, r, http.StatusInternalServerError, "keyring",
			"Keyring недоступен: "+err.Error(), "Проверьте связку ключей ОС.", "")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hasKey": true})
}

// deleteProviderKey стирает ключ записи (явное действие).
// Общий слот стирается целиком — фронт предупреждает заранее.
func (s *Server) deleteProviderKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.store.GetRecord(id)
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	_ = s.keys.Delete(providers.SlotOf(rec))
	_ = s.keys.Delete(id) // legacy-вход
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hasKey": false})
}

// listVoices отдаёт голоса записи (диалекты с VoiceLister).
func (s *Server) listVoices(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetRecord(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	key, err := providers.GetKey(s.keys, rec)
	if err != nil || key == "" {
		s.writeErr(w, r, http.StatusConflict, "no_key",
			"Нет ключа.", "Впишите ключ записи.", "")
		return
	}
	p, err := providers.ForRecord(rec, key, nil)
	if err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", err.Error(), "", "")
		return
	}
	vl, ok := p.(providers.VoiceLister)
	if !ok {
		// Не ошибка: у диалекта просто нет списка, голос вписывают вручную.
		// Интерфейс спрашивает голоса у каждой записи речи — отказ 400 сыпал
		// ошибками в консоль при каждом открытии панели.
		s.writeJSON(w, http.StatusOK, map[string]any{"items": []providers.Voice{}, "unsupported": true})
		return
	}
	resp := map[string]any{}
	if ex, ok := p.(providers.VoiceListerEx); ok {
		voices, offline, _ := ex.ListVoicesEx(r.Context())
		if voices == nil {
			voices = []providers.Voice{}
		}
		resp["items"] = voices
		resp["offline"] = offline
		s.writeJSON(w, http.StatusOK, resp)
		return
	}
	voices, err := vl.ListVoices(r.Context())
	if err != nil {
		s.writeErr(w, r, http.StatusBadGateway, "upstream",
			"Не получить голоса: "+err.Error(), "Проверьте ключ.", "")
		return
	}
	if voices == nil {
		voices = []providers.Voice{}
	}
	resp["items"] = voices
	s.writeJSON(w, http.StatusOK, resp)
}

// Лимиты образца для клонирования голоса.
const (
	voiceSampleMaxBytes = 10 << 20 // 10 МБ
	voiceSampleMinSec   = 5        // короче — плохое клонирование
)

// recordWithKey загружает запись и ключ (общее начало голосовых ручек).
func (s *Server) recordWithKey(w http.ResponseWriter, r *http.Request) (*store.ProviderRecord, string, bool) {
	rec, err := s.store.GetRecord(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return nil, "", false
	}
	key, err := providers.GetKey(s.keys, rec)
	if err != nil || key == "" {
		s.writeErr(w, r, http.StatusConflict, "no_key",
			"Нет ключа.", "Впишите ключ записи.", "")
		return nil, "", false
	}
	return rec, key, true
}

// readSampleFile читает образец из multipart (поле file, до 10 МБ).
func readSampleFile(w http.ResponseWriter, r *http.Request, s *Server) (filename string, data []byte, ok bool) {
	if err := r.ParseMultipartForm(voiceSampleMaxBytes + (1 << 20)); err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Не прочитать загрузку.", "Файл — до 10 МБ.", "")
		return "", nil, false
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нет файла.", "Приложите аудио (mp3/wav/m4a/ogg).", "")
		return "", nil, false
	}
	defer f.Close()
	if hdr.Size > voiceSampleMaxBytes {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Файл больше 10 МБ.", "Обрежьте или ужмите образец.", "")
		return "", nil, false
	}
	data, err = io.ReadAll(io.LimitReader(f, voiceSampleMaxBytes+1))
	if err != nil || len(data) == 0 {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Пустой файл.", "Приложите аудио с речью.", "")
		return "", nil, false
	}
	return hdr.Filename, data, true
}

// sampleDurationSec измеряет длительность образца (0 — не удалось).
func (s *Server) sampleDurationSec(data []byte, filename string) float64 {
	tmp, err := os.CreateTemp("", "voice-sample-*"+filepath.Ext(filename))
	if err != nil {
		return 0
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	_ = tmp.Close()
	defer os.Remove(name)
	if werr != nil {
		return 0
	}
	var ffprobe string
	if s.importer != nil {
		ffprobe = s.importer.FFProbePath
	}
	info, err := media.Probe(ffprobe, name)
	if err != nil {
		return 0
	}
	if info.Duration.Timescale == 0 {
		return 0
	}
	return float64(info.Duration.Ticks) / float64(info.Duration.Timescale)
}

// transcribeSample распознаёт образец для клонирования.
// Сначала — диалект той же записи (Eleven scribe), иначе — цепочка распознавания.
func (s *Server) transcribeSample(w http.ResponseWriter, r *http.Request) {
	rec, key, ok := s.recordWithKey(w, r)
	if !ok {
		return
	}
	filename, data, ok := readSampleFile(w, r, s)
	if !ok {
		return
	}
	req := providers.TranscribeRequest{Audio: data, Filename: filename}
	if p, err := providers.ForRecord(rec, key, nil); err == nil {
		if tr, err := p.Transcribe(r.Context(), req); err == nil {
			s.writeJSON(w, http.StatusOK, map[string]any{"text": tr.Text})
			return
		} else {
			var ce *providers.CallError
			if !errors.As(err, &ce) || ce.Code != "unsupported" {
				s.writeErr(w, r, http.StatusBadGateway, "upstream",
					"Не распознать образец: "+err.Error(), "Проверьте файл и ключ.", "")
				return
			}
		}
	}
	ch := s.providers.ChainFor(store.ProvTranscription)
	tr, err := ch.Transcribe(r.Context(), req)
	if err != nil {
		s.writeErr(w, r, http.StatusBadGateway, "upstream",
			"Не распознать образец: "+err.Error(),
			"Добавьте запись распознавания или проверьте ключи.", "")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"text": tr.Text})
}

// createVoice клонирует голос из образца (диалекты с VoiceCloner).
func (s *Server) createVoice(w http.ResponseWriter, r *http.Request) {
	rec, key, ok := s.recordWithKey(w, r)
	if !ok {
		return
	}
	filename, data, ok := readSampleFile(w, r, s)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Нужно имя голоса.", "Назовите голос.", "")
		return
	}
	if d := s.sampleDurationSec(data, filename); d > 0 && d < voiceSampleMinSec {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Образец короче 5 секунд.", "Загрузите 5–15 секунд чистой речи.", "")
		return
	}
	p, err := providers.ForRecord(rec, key, nil)
	if err != nil {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request", err.Error(), "", "")
		return
	}
	vc, ok := p.(providers.VoiceCloner)
	if !ok {
		s.writeErr(w, r, http.StatusBadRequest, "bad_request",
			"Диалект не умеет клонировать голоса.", "Клонирование пока только у ElevenLabs.", "")
		return
	}
	v, err := vc.CreateVoice(r.Context(), providers.CreateVoiceRequest{
		Name:        name,
		Description: strings.TrimSpace(r.FormValue("description")),
		Files:       []providers.VoiceFile{{Filename: filename, Data: data}},
	})
	if err != nil {
		s.writeErr(w, r, http.StatusBadGateway, "upstream",
			"Не создать голос: "+err.Error(), "Проверьте ключ и права.", "")
		return
	}
	s.writeJSON(w, http.StatusCreated, map[string]any{"id": v.ID, "name": v.Name})
}

// checkProvider проверяет запись (дешёвым списочным вызовом).
func (s *Server) checkProvider(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetRecord(r.PathValue("id"))
	if err == sql.ErrNoRows {
		s.writeErr(w, r, http.StatusNotFound, "not_found",
			"Запись не найдена.", "Обновите список.", "")
		return
	}
	key, err := providers.GetKey(s.keys, rec)
	if err != nil || key == "" {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "message": "нет ключа — впишите ключ записи"})
		return
	}
	ctx := r.Context()
	res := providers.Check(ctx, rec, key)
	if res.Ok && len(res.Models) > 0 {
		// Обновить модели из провайдера.
		rec.Models = res.Models
		_ = s.store.UpdateRecord(rec)
		_ = s.providers.Refresh()
	}
	s.writeJSON(w, http.StatusOK, res)
}
