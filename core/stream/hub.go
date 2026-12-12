// Package stream coordinates live SSE subscribers. The hub carries no events: it only
// signals "this room changed", and each subscriber reads seq > lastSent from the database,
// so delivery is always in seq order (a broadcast racing a commit can't reorder it).
// It also tracks presence: a machine counts as present while it has at least one open
// stream, and goes away only after a grace period, so a monitor restart doesn't churn.
package stream

import (
	"sync"
	"time"
)

// PresenceFunc is told when a machine is gone past the grace period (present=false) and
// when one that was gone comes back (present=true).
type PresenceFunc func(room, machine string, present bool)

type Hub struct {
	mu       sync.Mutex
	rooms    map[string]*room
	grace    time.Duration
	presence PresenceFunc
	closed   chan struct{}
}

type room struct {
	changed chan struct{}
	conns   map[string]int
	timers  map[string]*time.Timer
	away    map[string]bool
	subs    map[*Subscription]struct{}
}

// Subscription is one open stream.
type Subscription struct {
	Room, Machine string
	// Done closes when the stream must end: kicked (ban), room deleted, or shutdown.
	Done   chan struct{}
	Reason string // why Done closed: "kicked", "deleted" or "shutdown"
	once   sync.Once
}

func (s *Subscription) end(reason string) {
	s.once.Do(func() {
		s.Reason = reason
		close(s.Done)
	})
}

func NewHub(grace time.Duration, presence PresenceFunc) *Hub {
	return &Hub{rooms: map[string]*room{}, grace: grace, presence: presence, closed: make(chan struct{})}
}

func (h *Hub) room(key string) *room {
	r, ok := h.rooms[key]
	if !ok {
		r = &room{changed: make(chan struct{}), conns: map[string]int{}, timers: map[string]*time.Timer{}, away: map[string]bool{}, subs: map[*Subscription]struct{}{}}
		h.rooms[key] = r
	}
	return r
}

// Changed returns a channel that closes on the room's next Notify. Grab it before reading
// the database, so a commit between the read and the wait isn't missed.
func (h *Hub) Changed(key string) <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.room(key).changed
}

// Notify wakes every subscriber of the room.
func (h *Hub) Notify(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.room(key)
	close(r.changed)
	r.changed = make(chan struct{})
}

// Subscribe registers an open stream. Call Unsubscribe when it ends.
func (h *Hub) Subscribe(key, machine string) *Subscription {
	h.mu.Lock()
	r := h.room(key)
	sub := &Subscription{Room: key, Machine: machine, Done: make(chan struct{})}
	r.subs[sub] = struct{}{}
	r.conns[machine]++
	returned := false
	if t, ok := r.timers[machine]; ok {
		t.Stop()
		delete(r.timers, machine)
	}
	if r.away[machine] {
		delete(r.away, machine)
		returned = true
	}
	select {
	case <-h.closed:
		sub.end("shutdown")
	default:
	}
	h.mu.Unlock()
	if returned && h.presence != nil {
		h.presence(key, machine, true)
	}
	return sub
}

func (h *Hub) Unsubscribe(sub *Subscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.room(sub.Room)
	delete(r.subs, sub)
	r.conns[sub.Machine]--
	if r.conns[sub.Machine] > 0 {
		return
	}
	delete(r.conns, sub.Machine)
	// Kicked machines are reported by the ban itself; shutdown isn't a departure.
	if sub.Reason == "kicked" || sub.Reason == "deleted" || sub.Reason == "shutdown" {
		return
	}
	machine := sub.Machine
	r.timers[machine] = time.AfterFunc(h.grace, func() {
		h.mu.Lock()
		rr := h.room(sub.Room)
		if rr.conns[machine] > 0 {
			h.mu.Unlock()
			return
		}
		delete(rr.timers, machine)
		rr.away[machine] = true
		h.mu.Unlock()
		if h.presence != nil {
			h.presence(sub.Room, machine, false)
		}
	})
}

// Present reports whether the machine has an open stream (or is inside its grace period).
func (h *Hub) Present(key, machine string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.room(key)
	return r.conns[machine] > 0 || r.timers[machine] != nil
}

// HasLive reports whether anyone is connected to the room (the janitor skips such rooms).
func (h *Hub) HasLive(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.rooms[key]
	return ok && len(r.subs) > 0
}

// Kick ends every stream the machine has open in the room (a ban).
func (h *Hub) Kick(key, machine string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.room(key)
	for sub := range r.subs {
		if sub.Machine == machine {
			sub.end("kicked")
		}
	}
	if t, ok := r.timers[machine]; ok {
		t.Stop()
		delete(r.timers, machine)
	}
	delete(r.away, machine)
}

// CloseRoom ends every stream in the room (deletion) and forgets it.
func (h *Hub) CloseRoom(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.room(key)
	for sub := range r.subs {
		sub.end("deleted")
	}
	for _, t := range r.timers {
		t.Stop()
	}
	delete(h.rooms, key)
}

// Close ends every stream (server shutdown); new subscriptions end immediately.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.closed:
		return
	default:
		close(h.closed)
	}
	for _, r := range h.rooms {
		for sub := range r.subs {
			sub.end("shutdown")
		}
		for _, t := range r.timers {
			t.Stop()
		}
	}
}
