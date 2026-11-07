// Package events is a small in-process pub/sub bus used to push
// "thumbnail ready" and "folder changed" notifications to SSE clients.
package events

import "sync"

// subscriberBuffer is the per-subscriber channel capacity.
const subscriberBuffer = 64

// Event is a single notification. Types used in Phase 1: "thumb", "dir", "scan".
type Event struct {
	Type string
	Data any
}

// Bus fans events out to all subscribers. Publish never blocks.
type Bus struct {
	mu   sync.RWMutex
	subs map[*chan Event]struct{}
}

func NewBus() *Bus {
	return &Bus{subs: make(map[*chan Event]struct{})}
}

// Publish delivers e to every subscriber. If a subscriber's buffer is full
// the event is dropped for that subscriber only.
func (b *Bus) Publish(e Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		select {
		case *s <- e:
		default:
		}
	}
}

// Subscribe returns a receive channel and an idempotent unsubscribe func
// that removes the subscription and closes the channel.
func (b *Bus) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, subscriberBuffer)
	key := &ch
	b.mu.Lock()
	b.subs[key] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, key)
			close(ch)
			b.mu.Unlock()
		})
	}
}
