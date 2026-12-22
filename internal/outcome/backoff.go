package outcome

import "time"

// Backoff is a capped exponential retry delay.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}

// Delay is the wait before the attempt after attempt (1-based):
// Base, 2·Base, 4·Base, ... capped at Max.
func (b Backoff) Delay(attempt int) time.Duration {
	d := b.Base
	for i := 1; i < attempt && d < b.Max; i++ {
		if d > b.Max/2 {
			return b.Max // doubling would pass the cap (or overflow)
		}
		d *= 2
	}
	return min(d, b.Max)
}
