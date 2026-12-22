package outcome

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestErrorClassification(t *testing.T) {
	base := errors.New("x")
	if !IsAmbiguous(Ambiguous(base)) || IsPermanent(Ambiguous(base)) || !errors.Is(Ambiguous(base), base) {
		t.Fatal("Ambiguous misclassified or does not unwrap")
	}
	if !IsPermanent(Permanent(base)) || IsAmbiguous(Permanent(base)) || !errors.Is(Permanent(base), base) {
		t.Fatal("Permanent misclassified or does not unwrap")
	}
	if !IsAmbiguous(fmt.Errorf("w: %w", Ambiguous(base))) || IsPermanent(fmt.Errorf("w: %w", Ambiguous(base))) {
		t.Fatal("wrapped Ambiguous misclassified")
	}
	if !IsPermanent(fmt.Errorf("w: %w", Permanent(base))) || IsAmbiguous(fmt.Errorf("w: %w", Permanent(base))) {
		t.Fatal("wrapped Permanent misclassified")
	}
	if !IsCancelled(fmt.Errorf("w: %w", Cancelled("r"))) || IsCancelled(base) {
		t.Fatal("Cancelled misclassified")
	}
	if IsAmbiguous(base) || IsPermanent(base) {
		t.Fatal("plain error classified")
	}
}

func TestErrorMessagesNameTheKind(t *testing.T) {
	base := errors.New("x")
	for _, c := range []struct {
		err  error
		want string
	}{
		{Ambiguous(base), "ambiguous: x"},
		{Permanent(base), "permanent: x"},
		{Deferred(base, "cap", 0), "deferred: x"},
		{Cancelled("run stopped"), "cancelled: run stopped"},
	} {
		if got := c.err.Error(); got != c.want {
			t.Errorf("Error() = %q, want %q", got, c.want)
		}
	}
}

// TestDeferredLimitNamesTheLimit: a deferral, wrapped or not, tells its
// limit; any other error is no deferral.
func TestDeferredLimitNamesTheLimit(t *testing.T) {
	if l, ok := DeferredLimit(fmt.Errorf("held: %w", Deferred(errors.New("cap"), "cap", 0))); !ok || l != "cap" {
		t.Errorf("DeferredLimit = %q, %v; want cap", l, ok)
	}
	if _, ok := DeferredLimit(errors.New("plain")); ok {
		t.Error("a plain error read as a deferral")
	}
}

// TestAsDeferralCarriesReasonLimitAndDelay: a wrapped deferral gives
// back what Deferred was given; any other error is no deferral.
func TestAsDeferralCarriesReasonLimitAndDelay(t *testing.T) {
	reason := errors.New("branch held")
	d, ok := AsDeferral(fmt.Errorf("w: %w", Deferred(reason, "branch", time.Hour)))
	if !ok || d.Reason != reason || d.Limit != "branch" || d.Delay != time.Hour {
		t.Fatalf("AsDeferral = %+v, %v; want branch held, branch, 1h", d, ok)
	}
	if !errors.Is(Deferred(reason, "branch", 0), reason) {
		t.Error("Deferred does not unwrap to its reason")
	}
	if d, ok := AsDeferral(Permanent(reason)); ok || d != (Deferral{}) {
		t.Errorf("AsDeferral(permanent) = %+v, %v; want no deferral", d, ok)
	}
}

// TestCancelReasonGivesTheReason: a wrapped cancellation gives back its
// reason; any other error is no cancellation.
func TestCancelReasonGivesTheReason(t *testing.T) {
	if r, ok := CancelReason(fmt.Errorf("w: %w", Cancelled("run stopped"))); !ok || r != "run stopped" {
		t.Errorf("CancelReason = %q, %v; want run stopped", r, ok)
	}
	if r, ok := CancelReason(errors.New("plain")); ok || r != "" {
		t.Errorf("CancelReason(plain) = %q, %v; want none", r, ok)
	}
}
