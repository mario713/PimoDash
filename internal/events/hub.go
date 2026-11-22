package events

import "sync"

type Hub[T any] struct {
	mu     sync.Mutex
	buffer int
	subs   map[*Subscription[T]]struct{}
	closed bool
}

type Subscription[T any] struct {
	hub        *Hub[T]
	ch         chan T
	overflowed bool
}

func NewHub[T any](buffer int) *Hub[T] {
	if buffer < 1 {
		panic("events: buffer must be at least 1")
	}
	return &Hub[T]{buffer: buffer, subs: make(map[*Subscription[T]]struct{})}
}

func (h *Hub[T]) Subscribe() *Subscription[T] {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &Subscription[T]{hub: h, ch: make(chan T, h.buffer)}
	if h.closed {
		close(s.ch)
		return s
	}
	h.subs[s] = struct{}{}
	return s
}

func (h *Hub[T]) Publish(v T) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.ch <- v:
		default:
			s.overflowed = true
			delete(h.subs, s)
			close(s.ch)
		}
	}
}

func (h *Hub[T]) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for s := range h.subs {
		delete(h.subs, s)
		close(s.ch)
	}
}

func (s *Subscription[T]) C() <-chan T {
	return s.ch
}

func (s *Subscription[T]) Overflowed() bool {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.overflowed
}

func (s *Subscription[T]) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if _, ok := s.hub.subs[s]; !ok {
		return
	}
	delete(s.hub.subs, s)
	close(s.ch)
}
