// Package outcome holds what an action executor tells the outbox about a
// write (Ambiguous, Permanent, Deferred, Cancelled) and the retry Backoff
// between attempts. It is a leaf: an executor marks its errors through
// it without importing the worker that runs it (ghlife still imports the
// worker, for its Executor and Comparison types).
package outcome

import (
	"errors"
	"time"
)

type ambiguousError struct{ err error }

func (e ambiguousError) Error() string { return "ambiguous: " + e.err.Error() }
func (e ambiguousError) Unwrap() error { return e.err }

type permanentError struct{ err error }

func (e permanentError) Error() string { return "permanent: " + e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// deferredError is a write not attempted because the provider is busy
// for it (a limit or a lock outside this process).
type deferredError struct {
	err   error
	limit string
	delay time.Duration
}

func (e deferredError) Error() string { return "deferred: " + e.err.Error() }
func (e deferredError) Unwrap() error { return e.err }

// Deferred marks err as a write not made because the provider cannot
// take it now (a full Kelos concurrency limit, a branch held by another
// Task): the action stays queued with its attempts unchanged, due again
// after delay (the outbox's DeferDelay when <= 0), and limit names the
// deferred_total limit label.
func Deferred(err error, limit string, delay time.Duration) error {
	return deferredError{err: err, limit: limit, delay: delay}
}

// Deferral is what a Deferred error carries.
type Deferral struct {
	// Reason is the error Deferred wrapped.
	Reason error
	// Limit is the deferred_total limit label.
	Limit string
	// Delay is the wait before the action is due again; <= 0 leaves it
	// to the outbox's DeferDelay.
	Delay time.Duration
}

// AsDeferral is the Deferral err, or an error it wraps, carries; false
// for an error that is no deferral.
func AsDeferral(err error) (Deferral, bool) {
	d, ok := errors.AsType[deferredError](err)
	if !ok {
		return Deferral{}, false
	}
	return Deferral{Reason: d.err, Limit: d.limit, Delay: d.delay}, true
}

// DeferredLimit is the limit a Deferred err names, false for an error
// that is no deferral.
func DeferredLimit(err error) (string, bool) {
	d, ok := errors.AsType[deferredError](err)
	return d.limit, ok
}

// cancelledError is a write not made because what it served was stopped
// meanwhile (a run cancelled under the admission lock).
type cancelledError struct{ reason string }

func (e cancelledError) Error() string { return "cancelled: " + e.reason }

// Cancelled reports a write not made, and never to be made, because what
// it served was stopped: the action is done as cancelled, which cancels
// the actions waiting for it.
func Cancelled(reason string) error { return cancelledError{reason} }

// CancelReason is the reason a Cancelled err, or an error it wraps,
// gives; false for an error that is no cancellation.
func CancelReason(err error) (string, bool) {
	c, ok := errors.AsType[cancelledError](err)
	return c.reason, ok
}

// Ambiguous marks err as an outcome that may have applied the write.
func Ambiguous(err error) error { return ambiguousError{err} }

// Permanent marks err as a refusal retrying cannot change.
func Permanent(err error) error { return permanentError{err} }

// IsCancelled reports whether err, or an error it wraps, is Cancelled.
func IsCancelled(err error) bool { return errors.As(err, new(cancelledError)) }

// IsAmbiguous reports an error marked Ambiguous: the write may have applied.
func IsAmbiguous(err error) bool { return errors.As(err, new(ambiguousError)) }

// IsPermanent reports whether err, or an error it wraps, is Permanent.
func IsPermanent(err error) bool { return errors.As(err, new(permanentError)) }
