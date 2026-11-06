// Package jobs — очередь задач: классы ресурсов, отмена, персистентность (§12).
package jobs

import "sync"

// Event — событие прогресса для WS (docs/API-v1.md).
type Event struct {
	JobID    string  `json:"jobId,omitempty"`
	State    string  `json:"state"`
	Progress float64 `json:"progress,omitempty"`
	Message  string  `json:"message,omitempty"`
	Cost     float64 `json:"cost,omitempty"`
}

// Hub — широковещатель событий подписчикам WS.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// NewHub создаёт пустой hub.
func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

// Subscribe подписывает (буфер 32, медленные не тормозят остальных).
func (h *Hub) Subscribe() (chan Event, func()) {
	ch := make(chan Event, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Broadcast рассылает событие (неблокирующе).
func (h *Hub) Broadcast(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
