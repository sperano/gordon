package intake

import (
	"context"
	"sync"

	"github.com/sperano/gordon/internal/auth"
)

// PeerShares is how many clients (ClientKey) it takes to fill the slots:
// one holds at most total/PeerShares (at least one), as the
// legacy bounded_http.Slots.
const PeerShares = 4

// Slots bounds the requests being read and stored at once: their number,
// in all and per client, and the bytes their declared bodies may take,
// in all and per client. Acquire waits for room until its context ends, so a client
// holding its share delays only its own requests.
type Slots struct {
	mu      sync.Mutex
	total   int
	perPeer int
	inUse   int
	held    map[string]int
	// budget bounds the sum of the declared lengths being read; inBytes
	// is that sum.
	budget  int64
	inBytes int64
	// peerBudget bounds one client's declared lengths: a share of the
	// budget, never below the largest body cap so that any delivery a
	// source admits still fits; peerBytes is each client's sum.
	peerBudget int64
	peerBytes  map[string]int64
	// waiters queue in arrival order; a release hands the room it frees
	// to the waiters that now fit, first come first served, and wakes
	// only those.
	waiters []*waiter
}

type waiter struct {
	peer    string
	bytes   int64
	granted chan struct{}
}

// NewSlots returns total slots sharing a budget of bytes. A request
// declaring more than the budget never gets a slot, so the budget must
// cover the largest body cap (auth.LargestBodyBytes).
func NewSlots(total int, budget int64) *Slots {
	return newSlots(total, budget, int64(auth.LargestBodyBytes()))
}

// newSlots is NewSlots with largest as the largest body cap: one client
// holds at most budget/PeerShares bytes, or largest when that is more,
// and never more than the budget.
func newSlots(total int, budget, largest int64) *Slots {
	return &Slots{total: total, perPeer: max(1, total/PeerShares), held: map[string]int{},
		budget: budget, peerBudget: min(budget, max(budget/PeerShares, largest)), peerBytes: map[string]int64{}}
}

// Acquire takes a slot and bytes of the budget for peer; false when ctx
// ended first (a context already ended takes none).
func (s *Slots) Acquire(ctx context.Context, peer string, bytes int64) bool {
	if ctx.Err() != nil {
		return false
	}
	s.mu.Lock()
	if s.room(peer, bytes) {
		s.take(peer, bytes)
		s.mu.Unlock()
		return true
	}
	w := &waiter{peer: peer, bytes: bytes, granted: make(chan struct{})}
	s.waiters = append(s.waiters, w)
	s.mu.Unlock()
	select {
	case <-w.granted:
		return true
	case <-ctx.Done():
	}
	s.mu.Lock()
	for i, o := range s.waiters {
		if o == w {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			s.mu.Unlock()
			return false
		}
	}
	s.mu.Unlock()
	// Granted while ctx ended: hand the room on.
	s.Release(peer, bytes)
	return false
}

// Release returns peer's slot and bytes, handing the room to the waiters
// that now fit.
func (s *Slots) Release(peer string, bytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inUse--
	s.inBytes -= bytes
	if s.held[peer]--; s.held[peer] <= 0 {
		delete(s.held, peer)
	}
	if s.peerBytes[peer] -= bytes; s.peerBytes[peer] <= 0 {
		delete(s.peerBytes, peer)
	}
	s.grant()
}

// grant wakes every queued waiter that fits, in arrival order; s.mu is
// held.
func (s *Slots) grant() {
	kept := s.waiters[:0]
	for _, w := range s.waiters {
		if !s.room(w.peer, w.bytes) {
			kept = append(kept, w)
			continue
		}
		s.take(w.peer, w.bytes)
		close(w.granted)
	}
	clear(s.waiters[len(kept):])
	s.waiters = kept
}

func (s *Slots) room(peer string, bytes int64) bool {
	return s.inUse < s.total && s.held[peer] < s.perPeer && s.inBytes+bytes <= s.budget &&
		s.peerBytes[peer]+bytes <= s.peerBudget
}

func (s *Slots) take(peer string, bytes int64) {
	s.inUse++
	s.inBytes += bytes
	s.held[peer]++
	s.peerBytes[peer] += bytes
}

// waiting is how many Acquire calls are queued.
func (s *Slots) waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.waiters)
}
