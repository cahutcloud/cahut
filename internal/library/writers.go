package library

import (
	"context"
	"sync"
)

// writers gives each upload one writer at a time: a part, a thumbnail, or
// the end of the upload. A phone that lost its connection sends its part
// again while the server still holds the first one: together, they would
// write the same bytes twice.
//
// Whoever is given an upload reads its row again first, for the one before
// may have ended it.
type writers struct {
	mu     sync.Mutex
	writes map[string]chan struct{} // by the hash of the upload; closed when its writer is done
}

// try gives the upload to the caller until it calls release. When another
// one writes, release is nil, and done is closed once that one is done.
func (w *writers) try(hash []byte) (release func(), done <-chan struct{}) {
	key := string(hash)
	w.mu.Lock()
	defer w.mu.Unlock()
	if ch, ok := w.writes[key]; ok {
		return nil, ch
	}
	if w.writes == nil {
		w.writes = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	w.writes[key] = ch
	return func() {
		w.mu.Lock()
		delete(w.writes, key)
		w.mu.Unlock()
		close(ch)
	}, nil
}

// wait gives the upload to the caller once nobody writes in it, unless ctx
// is done before.
func (w *writers) wait(ctx context.Context, hash []byte) (release func(), err error) {
	for {
		release, done := w.try(hash)
		if release != nil {
			return release, nil
		}
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
