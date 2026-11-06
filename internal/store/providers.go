package store

import (
	"encoding/json"
	"time"
)

// Виды записей (§6.1): text|image|speech|transcription.
const (
	ProvText          = "text"
	ProvImage         = "image"
	ProvSpeech        = "speech"
	ProvTranscription = "transcription"
)

// Диалекты (§6.2 + расширения W3: atlas, huggingface, cloudflare).
const (
	DialectOpenAI    = "openAICompatible"
	DialectPredict   = "predictions"
	DialectGemini    = "gemini"
	DialectAnthropic = "anthropic"
	DialectInworld   = "inworld"
	DialectEleven    = "elevenLabs"
	DialectFish      = "fishAudio"
	DialectBoson     = "boson"
	DialectAtlas     = "atlas"
	DialectHF        = "huggingface"
	DialectCF        = "cloudflare"
	DialectKie       = "kie"
)

// Единицы цены.
const (
	UnitTokens  = "1k_tokens" // цена за 1K токенов (price=in, priceOut=out)
	UnitMTokens = "1m_tokens" // цена за 1M токенов (price=in, priceOut=out)
	UnitChars   = "1k_chars"  // за 1K символов
	UnitImage   = "image"     // за картинку
	UnitAudio   = "audio_min" // за минуту аудио
	UnitReq     = "request"   // за запрос
)

// ProviderRecord — запись провайдера (§6.1). Ключа здесь нет — он в keyring.
type ProviderRecord struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	BaseURL     string            `json:"baseUrl"`
	Kind        string            `json:"kind"`
	Dialect     string            `json:"dialect"`
	Models      []string          `json:"models"`
	PriceUnit   string            `json:"priceUnit"`
	Price       float64           `json:"price"`
	PriceOut    float64           `json:"priceOut,omitempty"`
	Currency    string            `json:"currency"`
	Headers     map[string]string `json:"headers,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
	AuthHeader  string            `json:"authHeader,omitempty"` // "" = Authorization
	AuthPrefix  string            `json:"authPrefix,omitempty"` // "" = Bearer "{key}", "-" = голый ключ
	KeySlot     string            `json:"keySlot,omitempty"`    // общий слот ключа ("" = свой)
	PreferOrder int               `json:"preferOrder"`
	Enabled     bool              `json:"enabled"`
	HasKey      bool              `json:"hasKey"` // ключ есть в keyring (вычисляется)
	CreatedAt   string            `json:"createdAt"`
	UpdatedAt   string            `json:"updatedAt"`
}

const providerSchema = `
CREATE TABLE IF NOT EXISTS provider_records (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	base_url TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	dialect TEXT NOT NULL,
	models_json TEXT NOT NULL DEFAULT '[]',
	price_unit TEXT NOT NULL DEFAULT '',
	price REAL NOT NULL DEFAULT 0,
	price_out REAL NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'USD',
	headers_json TEXT NOT NULL DEFAULT '{}',
	extra_json TEXT NOT NULL DEFAULT '{}',
	auth_header TEXT NOT NULL DEFAULT '',
	auth_prefix TEXT NOT NULL DEFAULT '',
	key_slot TEXT NOT NULL DEFAULT '',
	prefer_order INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`

func scanRecord(rows interface{ Scan(...any) error }) (*ProviderRecord, error) {
	r := &ProviderRecord{}
	var models, headers, extra string
	var enabled int
	err := rows.Scan(&r.ID, &r.Name, &r.BaseURL, &r.Kind, &r.Dialect,
		&models, &r.PriceUnit, &r.Price, &r.PriceOut, &r.Currency,
		&headers, &extra, &r.AuthHeader, &r.AuthPrefix, &r.KeySlot,
		&r.PreferOrder, &enabled, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled != 0
	_ = json.Unmarshal([]byte(models), &r.Models)
	_ = json.Unmarshal([]byte(headers), &r.Headers)
	_ = json.Unmarshal([]byte(extra), &r.Extra)
	if r.Models == nil {
		r.Models = []string{}
	}
	return r, nil
}

// CreateRecord вставляет запись.
func (s *Store) CreateRecord(r *ProviderRecord) error {
	now := time.Now().UTC().Format(time.RFC3339)
	models, _ := json.Marshal(r.Models)
	headers, _ := json.Marshal(r.Headers)
	extra, _ := json.Marshal(r.Extra)
	_, err := s.DB.Exec(`INSERT INTO provider_records
		(id, name, base_url, kind, dialect, models_json, price_unit, price, price_out,
		 currency, headers_json, extra_json, auth_header, auth_prefix, key_slot, prefer_order,
		 enabled, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.Name, r.BaseURL, r.Kind, r.Dialect, string(models),
		r.PriceUnit, r.Price, r.PriceOut, r.Currency,
		string(headers), string(extra), r.AuthHeader, r.AuthPrefix, r.KeySlot,
		r.PreferOrder, boolInt(r.Enabled), now, now)
	return err
}

// UpdateRecord обновляет запись целиком.
func (s *Store) UpdateRecord(r *ProviderRecord) error {
	models, _ := json.Marshal(r.Models)
	headers, _ := json.Marshal(r.Headers)
	extra, _ := json.Marshal(r.Extra)
	_, err := s.DB.Exec(`UPDATE provider_records SET name=?, base_url=?, kind=?,
		dialect=?, models_json=?, price_unit=?, price=?, price_out=?, currency=?,
		headers_json=?, extra_json=?, auth_header=?, auth_prefix=?, key_slot=?, prefer_order=?,
		enabled=?, updated_at=? WHERE id=?`,
		r.Name, r.BaseURL, r.Kind, r.Dialect, string(models),
		r.PriceUnit, r.Price, r.PriceOut, r.Currency,
		string(headers), string(extra), r.AuthHeader, r.AuthPrefix, r.KeySlot,
		r.PreferOrder, boolInt(r.Enabled), nowStr(), r.ID)
	return err
}

// GetRecord возвращает запись.
func (s *Store) GetRecord(id string) (*ProviderRecord, error) {
	return scanRecord(s.DB.QueryRow(`SELECT id, name, base_url, kind, dialect,
		models_json, price_unit, price, price_out, currency, headers_json, extra_json,
		auth_header, auth_prefix, key_slot, prefer_order, enabled, created_at, updated_at
		FROM provider_records WHERE id=?`, id))
}

// ListRecords возвращает записи (по порядку предпочтения).
func (s *Store) ListRecords(kind string) ([]*ProviderRecord, error) {
	q := `SELECT id, name, base_url, kind, dialect,
		models_json, price_unit, price, price_out, currency, headers_json, extra_json,
		auth_header, auth_prefix, key_slot, prefer_order, enabled, created_at, updated_at
		FROM provider_records`
	var rows interface {
		Next() bool
		Scan(...any) error
		Close() error
		Err() error
	}
	var err error
	if kind != "" {
		rows, err = s.DB.Query(q+` WHERE kind=? ORDER BY prefer_order, name`, kind)
	} else {
		rows, err = s.DB.Query(q + ` ORDER BY kind, prefer_order, name`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ProviderRecord
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRecord удаляет запись.
func (s *Store) DeleteRecord(id string) error {
	_, err := s.DB.Exec(`DELETE FROM provider_records WHERE id=?`, id)
	return err
}

// CountRecords считает записи.
func (s *Store) CountRecords() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM provider_records`).Scan(&n)
	return n, err
}
