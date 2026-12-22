package intake

import (
	"context"
	"testing"
	"time"
)

// testBudget is a byte budget the slot tests without bytes never reach.
const testBudget = 1 << 20

func TestSlotsBoundTotalAndPeer(t *testing.T) {
	const total = 8
	s := NewSlots(total, testBudget)
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	per := total / PeerShares
	for range per {
		if !s.Acquire(context.Background(), "a", 0) {
			t.Fatal("peer a refused within its share")
		}
	}
	if s.Acquire(expired, "a", 0) {
		t.Fatal("peer a took more than its share")
	}
	for _, p := range []string{"b", "c", "d"} {
		for range per {
			if !s.Acquire(context.Background(), p, 0) {
				t.Fatalf("peer %s refused within its share", p)
			}
		}
	}
	if s.Acquire(expired, "e", 0) {
		t.Fatal("a new peer took a slot over the total")
	}
	s.Release("b", 0)
	if !s.Acquire(context.Background(), "e", 0) {
		t.Fatal("freed slot not available")
	}
}

// waitUntil polls cond; the slots expose no event for a queued waiter.
func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(time.Millisecond)
	}
}

// acquireAsync waits for a slot in a goroutine; the test's cleanup
// cancels a waiter still queued and joins it.
func acquireAsync(t *testing.T, s *Slots, peer string, bytes int64) chan bool {
	got := make(chan bool, 1)
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		got <- s.Acquire(ctx, peer, bytes)
	}()
	return got
}

func TestSlotsWaiterWakesOnRelease(t *testing.T) {
	s := NewSlots(1, testBudget)
	s.Acquire(context.Background(), "a", 0)
	got := acquireAsync(t, s, "b", 0)
	waitUntil(t, func() bool { return s.waiting() == 1 })
	s.Release("a", 0)
	if !<-got {
		t.Fatal("waiter not woken by the release")
	}
	if s.inUse != 1 || s.held["b"] != 1 {
		t.Fatalf("slot not handed to the waiter: in use %d, held %v", s.inUse, s.held)
	}
}

func TestSlotsReleaseWakesOnlyAWaiterWithRoom(t *testing.T) {
	s := NewSlots(8, testBudget) // two per peer
	for _, p := range []string{"a", "a", "b", "b", "c", "c", "d", "d"} {
		s.Acquire(context.Background(), p, 0)
	}
	full := acquireAsync(t, s, "a", 0) // a is at its share whatever is released
	waitUntil(t, func() bool { return s.waiting() == 1 })
	other := acquireAsync(t, s, "e", 0)
	waitUntil(t, func() bool { return s.waiting() == 2 })
	s.Release("b", 0)
	if !<-other {
		t.Fatal("the waiter with room was not granted the slot")
	}
	select {
	case <-full:
		t.Fatal("a waiter at its share was woken")
	default:
	}
	if s.waiting() != 1 {
		t.Fatalf("%d waiters, want only peer a's", s.waiting())
	}
}

func TestSlotsCancelledWaiterLeavesTheQueue(t *testing.T) {
	s := NewSlots(1, testBudget)
	s.Acquire(context.Background(), "a", 0)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() { got <- s.Acquire(ctx, "b", 0) }()
	waitUntil(t, func() bool { return s.waiting() == 1 })
	cancel()
	if <-got {
		t.Fatal("cancelled waiter got a slot")
	}
	s.Release("a", 0)
	if s.waiting() != 0 || s.inUse != 0 {
		t.Fatalf("cancelled waiter kept: %d waiting, %d in use", s.waiting(), s.inUse)
	}
}

func TestSlotsEndedContextTakesNoFreeSlot(t *testing.T) {
	s := NewSlots(4, testBudget)
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if s.Acquire(ended, "a", 0) || s.inUse != 0 {
		t.Fatalf("an ended context took a free slot (%d in use)", s.inUse)
	}
}

func TestSlotsMinimumOnePerPeer(t *testing.T) {
	s := NewSlots(2, testBudget) // 2/PeerShares rounds to 0
	if !s.Acquire(context.Background(), "a", 0) {
		t.Fatal("peer refused its single slot")
	}
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	if s.Acquire(expired, "a", 0) {
		t.Fatal("peer took a second slot")
	}
}

func TestSlotsBoundBytes(t *testing.T) {
	const budget = 100
	s := NewSlots(8, budget)
	if !s.Acquire(context.Background(), "a", 60) {
		t.Fatal("refused within the budget")
	}
	// A live context: only the budget can keep this one waiting.
	over := acquireAsync(t, s, "b", 41)
	waitUntil(t, func() bool { return s.waiting() == 1 })
	if s.inBytes != 60 || s.inUse != 1 {
		t.Fatalf("over-budget request took room: %d bytes, %d slots in use; want 60, 1", s.inBytes, s.inUse)
	}
	if !s.Acquire(context.Background(), "c", 40) {
		t.Fatal("refused the budget's last bytes")
	}
	s.Release("c", 40)
	if s.waiting() != 1 {
		t.Fatal("over-budget waiter granted with 60 of 100 bytes held")
	}
	s.Release("a", 60)
	if !<-over || s.inBytes != 41 || s.inUse != 1 {
		t.Fatalf("release left %d bytes, %d slots in use; want the waiter's 41, 1", s.inBytes, s.inUse)
	}
	if !s.Acquire(context.Background(), "c", budget-41) {
		t.Fatal("released bytes not available")
	}
}

func TestSlotsReleaseWakesEveryWaiterThatFits(t *testing.T) {
	s := NewSlots(8, 100)
	s.Acquire(context.Background(), "a", 100)
	first := acquireAsync(t, s, "b", 30)
	waitUntil(t, func() bool { return s.waiting() == 1 })
	second := acquireAsync(t, s, "c", 30)
	waitUntil(t, func() bool { return s.waiting() == 2 })
	s.Release("a", 100)
	if !<-first || !<-second {
		t.Fatal("a waiter that fits the freed bytes was not woken")
	}
	if s.waiting() != 0 || s.inBytes != 60 || s.inUse != 2 {
		t.Fatalf("%d waiting, %d bytes, %d slots in use; want 0, 60, 2", s.waiting(), s.inBytes, s.inUse)
	}
}

func TestSlotsLargeWaiterLetsSmallerOnesThrough(t *testing.T) {
	s := NewSlots(8, 100)
	s.Acquire(context.Background(), "a", 50)
	large := acquireAsync(t, s, "b", 80)
	waitUntil(t, func() bool { return s.waiting() == 1 })
	if !s.Acquire(context.Background(), "c", 50) {
		t.Fatal("a request that fits waited behind one that does not")
	}
	s.Release("a", 50)
	if s.waiting() != 1 || s.inBytes != 50 {
		t.Fatalf("%d waiting, %d bytes in use; want the large waiter still queued, 50", s.waiting(), s.inBytes)
	}
	s.Release("c", 50)
	if !<-large || s.inBytes != 80 {
		t.Fatalf("waiter not granted once its bytes were free (%d bytes in use)", s.inBytes)
	}
}
