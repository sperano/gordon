package worker

import "testing"

func TestLimiterFull(t *testing.T) {
	const key = "k"
	var none *Limiter
	if none.Full(key) {
		t.Fatal("a nil Limiter is full, want unbounded")
	}
	unbounded := &Limiter{}
	unbounded.TryAcquire(key)
	if unbounded.Full(key) {
		t.Fatal("an unbounded key is full")
	}
	l := &Limiter{Default: 1}
	if l.Full(key) {
		t.Fatal("an unused key is full")
	}
	l.TryAcquire(key)
	if !l.Full(key) {
		t.Fatal("a key at its limit is not full")
	}
	l.Release(key)
	if l.Full(key) {
		t.Fatal("a released key is still full")
	}
}
