package event

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// AskFirstKey is the idempotency key of an ask-first task's first ask
// (CommandNewTask.AskFirst): one per task, as NewTaskStartKey is. The
// router reads it as the ask that asks the Session to answer or plan;
// only Gordon queues it (the API refuses SyntheticKeyPrefix keys).
const AskFirstKey = SyntheticKeyPrefix + "ask-first"

// titleEllipsis ends a title AskFirstTitle cut short.
const titleEllipsis = "…"

// AskFirstTitle is the title of an ask-first task written as free text:
// its first non-blank line, trimmed, cut on a character boundary to at
// most MaxSubtaskTitle bytes, an ellipsis included, when it is longer;
// "" for a text with no non-blank line.
func AskFirstTitle(text string) string {
	line := ""
	for l := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(l); line != "" {
			break
		}
	}
	if len(line) <= MaxSubtaskTitle {
		return line
	}
	cut := MaxSubtaskTitle - len(titleEllipsis)
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return strings.TrimSpace(line[:cut]) + titleEllipsis
}

// validAskFirst checks an ask-first task's fields: it sends its own
// first message (no send) and is a do task (no other mode).
func (n CommandNewTask) validAskFirst() error {
	switch {
	case !n.AskFirst:
		return nil
	case n.Send:
		return fmt.Errorf("%w: an ask-first task sends its own first ask: it takes no send", ErrMalformed)
	case n.Mode != "" && n.Mode != NewTaskDo:
		return fmt.Errorf("%w: an ask-first task is a %s task: mode %q", ErrMalformed, NewTaskDo, n.Mode)
	}
	return nil
}
