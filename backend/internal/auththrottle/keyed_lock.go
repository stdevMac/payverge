package auththrottle

import (
	"context"
	"sync"
)

type lockKey struct{ principal, kind string }

// keyedLock is one mutex per key. An entry exists only while someone holds or
// waits for it, so the map cannot grow with the number of principals seen. The
// zero value is ready to use.
type keyedLock struct {
	mu      sync.Mutex
	entries map[lockKey]*lockEntry
}

type lockEntry struct {
	held chan struct{} // capacity 1; full while the key is held
	refs int           // holder plus waiters, guarded by keyedLock.mu
}

// lock waits until key is free or ctx ends.
func (l *keyedLock) lock(ctx context.Context, key lockKey) (unlock func(), err error) {
	l.mu.Lock()
	e := l.entries[key]
	if e == nil {
		e = &lockEntry{held: make(chan struct{}, 1)}
		if l.entries == nil {
			l.entries = map[lockKey]*lockEntry{}
		}
		l.entries[key] = e
	}
	e.refs++
	l.mu.Unlock()

	select {
	case e.held <- struct{}{}:
		return func() {
			<-e.held
			l.leave(key, e)
		}, nil
	case <-ctx.Done():
		l.leave(key, e)
		return nil, ctx.Err()
	}
}

func (l *keyedLock) leave(key lockKey, e *lockEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e.refs--; e.refs == 0 {
		delete(l.entries, key)
	}
}
