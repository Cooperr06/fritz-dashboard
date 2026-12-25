package collector

import (
	"sync"
)

// Event represents a server-sent event broadcast to subscribed browsers.
type Event struct {
	Type string
	Data []byte
}

// Hub is a non-blocking pub/sub broker for SSE clients.
type Hub struct {
	mu       sync.RWMutex
	subs     map[chan Event]struct{}
	closed   bool
	activity chan struct{}
}

// NewHub constructs an empty SSE broadcast hub.
func NewHub() *Hub {
	return &Hub{
		subs:     make(map[chan Event]struct{}),
		activity: make(chan struct{}, 1),
	}
}

// ActivityChan returns a channel signalled whenever the subscriber count
// transitions between idle (0) and active (>0).
func (h *Hub) ActivityChan() <-chan struct{} {
	return h.activity
}

func (h *Hub) signalActivity() {
	select {
	case h.activity <- struct{}{}:
	default:
	}
}

// Subscribe registers a buffered event channel and returns an unsubscribe cleanup function.
// If the hub has already been closed, Subscribe returns an already-closed channel.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	wasIdle := len(h.subs) == 0
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	if wasIdle {
		h.signalActivity()
	}

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			h.mu.Lock()
			_, ok := h.subs[ch]
			if ok {
				delete(h.subs, ch)
				close(ch)
			}
			nowIdle := ok && len(h.subs) == 0
			h.mu.Unlock()
			if nowIdle {
				h.signalActivity()
			}
		})
	}
	return ch, unsub
}

// Close closes all active subscriber channels, clears the subscriber map,
// and causes future Subscribe calls to return an already-closed channel.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	hadSubs := len(h.subs) > 0
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
	h.mu.Unlock()
	if hadSubs {
		h.signalActivity()
	}
}

// Publish sends an event to all subscribers without blocking on slow consumers.
func (h *Hub) Publish(ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return
	}
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			// Drop event for stalled subscriber so collector never blocks.
		}
	}
}

// SubscriberCount returns the number of active SSE subscribers.
func (h *Hub) SubscriberCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs)
}
