package providers

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"vidgen-web/internal/store"
)

// Registry — записи и цепочки по модальностям.
type Registry struct {
	store *store.Store
	keys  Keystore
	log   *slog.Logger

	mu     sync.Mutex
	chains map[string]*Chain
}

// NewRegistry создаёт реестр.
func NewRegistry(st *store.Store, keys Keystore, logger *slog.Logger) *Registry {
	return &Registry{store: st, keys: keys, log: logger, chains: map[string]*Chain{}}
}

// Refresh перестраивает цепочки из базы (после CRUD).
func (r *Registry) Refresh() error {
	kinds := []string{store.ProvText, store.ProvImage, store.ProvSpeech, store.ProvTranscription}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, k := range kinds {
		recs, err := r.store.ListRecords(k)
		if err != nil {
			return err
		}
		var enabled []*store.ProviderRecord
		for _, rec := range recs {
			if rec.Enabled {
				enabled = append(enabled, rec)
			}
		}
		r.chains[k] = NewChain(k, enabled, r.keys, r.log)
	}
	return nil
}

// ChainFor возвращает цепочку модальности.
// Каждый вызов — свежий экземпляр (след свой), rest-state общий.
func (r *Registry) ChainFor(kind string) *Chain {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.chains[kind]
	if !ok {
		c = NewChain(kind, nil, r.keys, r.log)
		r.chains[kind] = c
	}
	return c.fork()
}

// ChainSingle возвращает цепочку из одной записи (без фолбэка).
// Нет записи, выключена или чужая модальность — ошибка словами.
func (r *Registry) ChainSingle(id, kind string) (*Chain, error) {
	rec, err := r.store.GetRecord(id)
	if err != nil {
		return nil, fmt.Errorf("запись не найдена")
	}
	if !rec.Enabled {
		return nil, fmt.Errorf("запись «%s» выключена", rec.Name)
	}
	if rec.Kind != kind {
		return nil, fmt.Errorf("запись «%s» — %s, а нужен %s", rec.Name, rec.Kind, kind)
	}
	c := NewChain(kind, []*store.ProviderRecord{rec}, r.keys, r.log)
	return c, nil
}

// PeekFor возвращает общую цепочку (для статуса отдыха/отказов).
func (r *Registry) PeekFor(kind string) *Chain {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.chains[kind]
	if !ok {
		c = NewChain(kind, nil, r.keys, r.log)
		r.chains[kind] = c
	}
	return c
}

// RecordStatus — состояние записи для API.
type RecordStatus struct {
	ID        string `json:"id"`
	Fails     int    `json:"fails"`
	RestUntil string `json:"restUntil,omitempty"`
}

// Status возвращает состояние всех цепочек.
func (r *Registry) Status() []RecordStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []RecordStatus
	for _, c := range r.chains {
		for _, rec := range c.Records() {
			st := RecordStatus{ID: rec.ID, Fails: c.Fails(rec.ID)}
			if until, resting := c.Resting(rec.ID); resting {
				st.RestUntil = until.Format(time.RFC3339)
			}
			out = append(out, st)
		}
	}
	return out
}
