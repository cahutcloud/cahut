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
	writes map[string]*writer // by the hash of the upload
}

// writer is who writes in an upload.
type writer struct {
	done chan struct{} // closed when it is done
	then []func()      // what to run then, before anybody else writes
}

// try gives the upload to the caller until it calls release. When another
// one writes, release is nil, and done is closed once that one is done.
func (w *writers) try(hash []byte) (release func(), done <-chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.take(string(hash))
}

// take is try, for a caller that holds mu.
func (w *writers) take(key string) (release func(), done <-chan struct{}) {
	if other, ok := w.writes[key]; ok {
		return nil, other.done
	}
	if w.writes == nil {
		w.writes = map[string]*writer{}
	}
	me := &writer{done: make(chan struct{})}
	w.writes[key] = me
	return func() {
		w.mu.Lock()
		for len(me.then) > 0 {
			then := me.then
			me.then = nil
			w.mu.Unlock()
			for _, fn := range then {
				fn()
			}
			w.mu.Lock()
		}
		delete(w.writes, key)
		w.mu.Unlock()
		close(me.done)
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

// after runs fn as the one writer of the upload, and never waits: at once
// when nobody writes in it, or else once whoever does is done, whatever
// became of its call.
func (w *writers) after(hash []byte, fn func()) {
	key := string(hash)
	w.mu.Lock()
	if other, ok := w.writes[key]; ok {
		other.then = append(other.then, fn)
		w.mu.Unlock()
		return
	}
	release, _ := w.take(key)
	w.mu.Unlock()
	defer release()
	fn()
}
