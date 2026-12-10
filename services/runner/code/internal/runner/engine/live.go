package engine

import (
	"sync"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// liveBuffer is how many live events one reader may fall behind by. A reader
// further behind misses the newest: they are previews, and the finished call
// they preview is recorded in full (agent.LiveToolInputEvent).
const liveBuffer = 64

// liveReaders fans live events (agent.Live) out to the readers following the
// conversation now. Nothing of them is journaled, saved or replayed: a reader
// that is not listening when one is said never hears it.
type liveReaders struct {
	mu      sync.Mutex
	readers map[chan agent.Event]struct{}
	closed  bool
}

// Live follows the conversation's live events until stop is called or the
// engine closes (the channel is then closed). Only what is said after the
// call is delivered.
func (e *Engine) Live() (events <-chan agent.Event, stop func()) {
	l := &e.live
	ch := make(chan agent.Event, liveBuffer)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		close(ch)
		return ch, func() {}
	}
	if l.readers == nil {
		l.readers = map[chan agent.Event]struct{}{}
	}
	l.readers[ch] = struct{}{}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if _, ok := l.readers[ch]; ok {
				delete(l.readers, ch)
				close(ch)
			}
		})
	}
}

// say hands ev to every reader with room for it, never waiting on one.
func (l *liveReaders) say(ev agent.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ch := range l.readers {
		select {
		case ch <- ev:
		default:
		}
	}
}

// close ends every reader's channel; later readers get a closed one.
func (l *liveReaders) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	for ch := range l.readers {
		close(ch)
	}
	l.readers = nil
}
