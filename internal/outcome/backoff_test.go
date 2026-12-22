package outcome

import (
	"math"
	"testing"
	"time"
)

func TestBackoffDoublesToItsCap(t *testing.T) {
	b := Backoff{Base: 5 * time.Second, Max: time.Minute}
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute, time.Minute}
	for i, w := range want {
		if got := b.Delay(i + 1); got != w {
			t.Errorf("Delay(%d) = %v, want %v", i+1, got, w)
		}
	}
	if got := b.Delay(1000); got != time.Minute {
		t.Errorf("Delay(1000) = %v, want the cap", got)
	}
	huge := Backoff{Base: time.Duration(math.MaxInt64/4 + 1), Max: time.Duration(math.MaxInt64 - 1)}
	if got := huge.Delay(4); got != huge.Max {
		t.Errorf("Delay doubling past MaxInt64 = %v, want the cap %v", got, huge.Max)
	}
}
