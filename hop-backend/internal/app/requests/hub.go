package requests

import "sync"

// Hub wakes the calls that wait on a key: a device's work poll
// ("device:<id>") when a run is allowed for it, an asker's call that waits
// for a request's outcome ("request:<id>"), or a run that waits for its
// device to open a poll ("poll:<id>"). What a woken call does comes from the
// database, which the first two also read on a short tick. It knows the polls
// of this process only, so hop runs as one server process.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[string]map[chan struct{}]struct{}{}} }

// Subscribe returns a channel that receives when key is woken. Unsubscribe
// it when done.
func (h *Hub) Subscribe(key string) chan struct{} {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[key] == nil {
		h.subs[key] = map[chan struct{}]struct{}{}
	}
	h.subs[key][ch] = struct{}{}
	return ch
}

func (h *Hub) Unsubscribe(key string, ch chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs[key], ch)
	if len(h.subs[key]) == 0 {
		delete(h.subs, key)
	}
}

// Waits says whether someone waits on key.
func (h *Hub) Waits(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[key]) > 0
}

// Wake wakes every waiter on key. A waiter that was already woken stays so.
func (h *Hub) Wake(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
