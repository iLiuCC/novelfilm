package media

import (
	"sync"

	"novelfilm/internal/domain"
)

// EventBus distributes real-time StudioEvents to SSE subscribers without blocking producers.
type EventBus struct {
	mu   sync.RWMutex
	subs map[int]chan domain.StudioEvent
	next int
}

// NewEventBus creates a new studio event bus.
func NewEventBus() *EventBus {
	return &EventBus{
		subs: make(map[int]chan domain.StudioEvent),
	}
}

// Subscribe registers a listener and returns an event channel plus an unsubscribe function.
func (b *EventBus) Subscribe() (<-chan domain.StudioEvent, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.next
	b.next++
	ch := make(chan domain.StudioEvent, 64)
	b.subs[id] = ch

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if c, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(c)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

// Publish broadcasts an event to all current subscribers. Slow listeners drop events instead of blocking.
func (b *EventBus) Publish(ev domain.StudioEvent) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}
