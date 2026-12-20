package notice

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Queued is the kind of the notice on a task whose run Gordon
// holds back from Kelos.
const Queued = "queued"

// Why Gordon holds a run back: its variant's concurrency limit is full,
// another unfinished Task holds its branch in its Workspace, or another
// run of its task answers first (one responder per task).
const (
	HoldLimit  = "limit"
	HoldBranch = "branch"
	HoldTask   = "task"
)

// holdSep separates a hold detail's fields; no Task, variant or branch
// name contains it (git refuses ':' in a ref).
const holdSep = ":"

// Hold is why a run's submission is deferred.
type Hold struct {
	// Run is the held run's Task name.
	Run    string
	Reason string
	// Variant, Running and Limit describe a full variant limit; Account
	// is the subscription account the limit counts the variant's runs
	// of, "" for a run of no account (one budget per variant).
	Variant        string
	Account        string
	Running, Limit int
	// Branch and Holder are a held branch and the Task holding it; for a
	// task hold, Holder is the run of the task that answers first.
	Branch, Holder string
	// Retractable is a task hold of a follow-up, an owner's message the
	// retract command takes back; a held agent run is not one.
	Retractable bool
}

// retractable ends a retractable task hold's detail.
const retractable = "retract"

// ErrHold is a hold detail that names no hold.
var ErrHold = errors.New("bad hold detail")

// Key names the hold: the run, the reason and, for a full limit, the
// variant and its limit, the running count left out (a run held again
// for the same reason, however many Tasks its variant runs, is the same
// hold, and its notice is posted once); for a held branch, the branch
// and the Task holding it; for a task hold, nothing more: a queued
// message waiting behind one run, then behind the next queued before it,
// is one hold, and its notice is posted once.
func (h Hold) Key() string {
	switch h.Reason {
	case HoldBranch:
		return strings.Join([]string{h.Run, HoldBranch, h.Branch, h.Holder}, holdSep)
	case HoldTask:
		return strings.Join([]string{h.Run, HoldTask}, holdSep)
	}
	return strings.Join([]string{h.Run, HoldLimit, h.Variant, strconv.Itoa(h.Limit)}, holdSep)
}

// Detail is the hold as a notice action's detail, read by ParseHold.
func (h Hold) Detail() string {
	switch h.Reason {
	case HoldBranch:
		return h.Key()
	case HoldTask:
		if h.Retractable {
			return strings.Join([]string{h.Key(), h.Holder, retractable}, holdSep)
		}
		return h.Key() + holdSep + h.Holder
	}
	if h.Account != "" {
		return strings.Join([]string{h.Key(), strconv.Itoa(h.Running), h.Account}, holdSep)
	}
	return h.Key() + holdSep + strconv.Itoa(h.Running)
}

// Message is the hold in a log line or a deferral reason.
func (h Hold) Message() string {
	switch h.Reason {
	case HoldBranch:
		return fmt.Sprintf("branch %s held by %s", h.Branch, h.Holder)
	case HoldTask:
		return fmt.Sprintf("task answered first by %s", h.Holder)
	}
	if h.Account != "" {
		return fmt.Sprintf("variant %s on account %s runs %d of %d", h.Variant, h.Account, h.Running, h.Limit)
	}
	return fmt.Sprintf("variant %s runs %d of %d", h.Variant, h.Running, h.Limit)
}

// ParseHold reads a hold detail (Hold.Detail).
func ParseHold(detail string) (Hold, error) {
	f := strings.Split(detail, holdSep)
	bad := fmt.Errorf("%w: %q", ErrHold, detail)
	if len(f) < 3 || len(f) > 6 || f[0] == "" {
		return Hold{}, bad
	}
	switch h := (Hold{Run: f[0], Reason: f[1]}); {
	case h.Reason == HoldTask && (len(f) == 3 || len(f) == 4 && f[3] == retractable) && f[2] != "":
		h.Holder, h.Retractable = f[2], len(f) == 4
		return h, nil
	case h.Reason == HoldBranch && len(f) == 4 && f[2] != "" && f[3] != "":
		h.Branch, h.Holder = f[2], f[3]
		return h, nil
	case h.Reason == HoldLimit && (len(f) == 5 || len(f) == 6 && f[5] != "") && f[2] != "":
		var err1, err2 error
		h.Variant = f[2]
		if len(f) == 6 {
			h.Account = f[5]
		}
		h.Limit, err1 = strconv.Atoi(f[3])
		h.Running, err2 = strconv.Atoi(f[4])
		if err1 != nil || err2 != nil {
			return Hold{}, bad
		}
		return h, nil
	}
	return Hold{}, bad
}

// QueuedText is the notice of a held run: why it waits, and that it
// starts by itself; a retractable task hold's also names the comment
// (the owner's trigger and RetractWord) that takes the message back until
// then.
func QueuedText(trigger string, h Hold) string {
	var why, after string
	switch h.Reason {
	case HoldBranch:
		why = fmt.Sprintf("BRANCH %s IS HELD BY KELOS TASK %s", code(h.Branch), code(h.Holder))
	case HoldTask:
		why = fmt.Sprintf("THIS TASK IS ANSWERED BY KELOS TASK %s FIRST", code(h.Holder))
		if h.Retractable {
			after = fmt.Sprintf(" %s TAKES IT BACK UNTIL THEN.", code(trigger+" "+RetractWord))
		}
	default:
		runner := code(h.Variant)
		if h.Account != "" {
			runner += " ON ACCOUNT " + code(h.Account)
		}
		why = fmt.Sprintf("%s ALREADY RUNS %d OF ITS %d", runner, h.Running, h.Limit)
	}
	return fmt.Sprintf("HOLD YOUR HORSES. KELOS TASK %s WAITS IN LINE: %s. IT STARTS BY ITSELF "+
		"ONCE THAT CLEARS.%s", code(h.Run), why, after)
}

// RetractWord is the word command that takes back the task's queued
// messages (event.CommandRetract).
const RetractWord = "retract"
