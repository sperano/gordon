package run

import (
	"crypto/sha256"
	"encoding/hex"
)

// planNameKind is a plan run's action word.
const planNameKind = "plan"

// planRequestCodeLength is how many hex digits of the planning request's
// SHA-256 a plan run's name carries: a request key may be as long as any
// command key, too long for a Task name.
const planRequestCodeLength = 8

// PlanRequestCode is the short form of a planning request a plan run's
// name carries: the first hex digits of its SHA-256, so each request of
// a task has its own run, and a redelivered one the same.
func PlanRequestCode(request string) string {
	sum := sha256.Sum256([]byte(request))
	return hex.EncodeToString(sum[:])[:planRequestCodeLength]
}
