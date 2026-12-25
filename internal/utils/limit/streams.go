package limit

import (
	"context"
	"slices"
	"sync"
)

// Streams bounds the streams of one radio that run at once. A new stream is never refused: it stops the oldest
// one. A radio that lost its connection starts again before the server notices that the old one is dead, so
// refusing would lock it out.
type Streams struct {
	max int

	mu      sync.Mutex
	running map[int][]*stream // by radio, oldest first
}

type stream struct {
	cancel context.CancelFunc
}

// NewStreams allows max streams per radio.
func NewStreams(max int) *Streams {
	return &Streams{max: max, running: map[int][]*stream{}}
}

// Start registers a stream of radio. The returned context ends when the stream is stopped by a newer one. The
// caller calls done when the stream is over.
func (s *Streams) Start(ctx context.Context, radio int) (streamCtx context.Context, done func()) {
	streamCtx, cancel := context.WithCancel(ctx)
	st := &stream{cancel: cancel}

	s.mu.Lock()
	defer s.mu.Unlock()
	list := append(s.running[radio], st)
	for len(list) > s.max {
		list[0].cancel()
		list = slices.Delete(list, 0, 1)
	}
	s.running[radio] = list

	return streamCtx, func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		list := slices.DeleteFunc(s.running[radio], func(o *stream) bool { return o == st })
		if len(list) == 0 {
			delete(s.running, radio)
		} else {
			s.running[radio] = list
		}
	}
}
