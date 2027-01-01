package event

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// ReplanKeyPrefix starts the idempotency key of the plan-now Gordon
// queues once a planning request's Session moved its misfiled task to
// another project: the task is planned again by the new project's
// Session. A digest of the move-task action's key follows, so one move
// re-plans once.
const ReplanKeyPrefix = SyntheticKeyPrefix + "replan-"

// replanKeyDigestBytes is how much of the move action key's SHA-256 a
// re-plan's key carries: 128 bits, hex-encoded.
const replanKeyDigestBytes = 16

// ReplanCommand is the plan-now Gordon queues on task once the move-task
// action moveKey, sent by a planning request's Session, moved it: the
// owner's text of that request goes with it.
func ReplanCommand(task int64, moveKey, text string) Command {
	sum := sha256.Sum256([]byte(moveKey))
	return Command{Key: ReplanKeyPrefix + hex.EncodeToString(sum[:replanKeyDigestBytes]), Task: task,
		Name: CommandPlanNow, Text: text}
}

// IsReplanKey reports the key of a plan-now Gordon queued to re-plan a
// moved task (ReplanCommand).
func IsReplanKey(key string) bool { return strings.HasPrefix(key, ReplanKeyPrefix) }
