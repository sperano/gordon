package transcript

import (
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Notes a rendered prompt transcript starts with when it is not the
// task's whole history.
const (
	// NoteUnavailable replaces the transcript when it could not be read.
	NoteUnavailable = "The transcript could not be read when this run was prepared: " +
		"read it with the gordon MCP server's read_transcript tool."
	// NoteNotStarted: the task's creation is not recorded, so its
	// earlier comments predate the transcript.
	NoteNotStarted = "The transcript starts after this task was created: comments posted " +
		"before Gordon recorded transcripts are only on the Vikunja task."
	// NoteEarlier: older entries were left out for size.
	NoteEarlier = "Earlier entries are left out for size: read them with the gordon MCP " +
		"server's read_transcript tool."
	// NoteEmpty stands for a transcript with no entry to quote.
	NoteEmpty = "(no entries)"
)

// promptTime is how an entry's time reads in a prompt.
const promptTime = "2006-01-02 15:04 UTC"

// entrySeparator separates two rendered entries.
const entrySeparator = "\n\n"

// Prompt renders the end of a task's transcript for a run's prompt,
// oldest first: each entry a header line (time, who, what, where) and its
// body. It keeps the newest entries whose rendering fits in maxBytes
// (unbounded when not positive), with a note when it left any out or the
// transcript lacks the task's creation.
func Prompt(t store.RecentTranscript, maxBytes int) string {
	kept, earlier := fit(t.Entries, maxBytes)
	var parts []string
	if !t.Started {
		parts = append(parts, NoteNotStarted)
	}
	if earlier || t.Earlier {
		parts = append(parts, NoteEarlier)
	}
	if len(kept) == 0 {
		parts = append(parts, NoteEmpty)
	}
	return strings.Join(append(parts, kept...), entrySeparator)
}

// fit renders entries and keeps the newest ones that fit in maxBytes,
// oldest first; earlier reports that it left an older one out.
func fit(entries []store.TranscriptRecord, maxBytes int) (kept []string, earlier bool) {
	size, first := 0, len(entries)
	rendered := make([]string, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		rendered[i] = Entry(entries[i])
		size += len(rendered[i])
		if i < len(entries)-1 {
			size += len(entrySeparator)
		}
		if maxBytes > 0 && size > maxBytes {
			break
		}
		first = i
	}
	return rendered[first:], first > 0
}

// Entry renders one transcript entry: a header line (its time, what it
// is and, for a message or a pull request event, its URL in angle
// brackets), then its body when it has one. A run's ref (its Task name)
// and a subtask's (its id) are part of what it is.
func Entry(e store.TranscriptRecord) string {
	head, body := describe(e)
	head = "[" + e.At.UTC().Format(promptTime) + "] " + head
	if e.Ref != "" && e.Kind != store.KindRunEvent && e.Kind != store.KindSubtaskEvent {
		head += " <" + e.Ref + ">"
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return head
	}
	return head + ":\n" + body
}

// describe is an entry's header, without its time and ref, and the body
// it quotes.
func describe(e store.TranscriptRecord) (head, body string) {
	who := e.Author
	if who == "" {
		who = "unknown"
	}
	switch e.Kind {
	case store.KindTaskCreated:
		// The prompt quotes the task's current description; the one it
		// was created with may be stale.
		return fmt.Sprintf("%s created the task %q", who, e.Detail), ""
	case store.KindOwnerMessage:
		return who + " (owner)", e.Body
	case store.KindAgentReply:
		return who + " (agent)", e.Body
	case store.KindNotice:
		return who + " (Gordon notice)", e.Body
	case store.KindComment:
		return who, e.Body
	case store.KindReviewVerdict:
		return fmt.Sprintf("%s review, verdict %s", who, e.Detail), e.Body
	case store.KindPREvent:
		return fmt.Sprintf("pull request %s by %s", e.Detail, who), e.Body
	case store.KindRunEvent:
		return fmt.Sprintf("run %s (%s) %s", e.Ref, who, e.Detail), e.Body
	case store.KindSubtaskEvent:
		return fmt.Sprintf("subtask %s %q %s", e.Ref, e.Body, e.Detail), ""
	case store.KindCommand:
		if e.Author == "" {
			return fmt.Sprintf("command %q", e.Detail), e.Body
		}
		return fmt.Sprintf("%s sent the command %q", who, e.Detail), e.Body
	}
	return fmt.Sprintf("%s %s %s", who, e.Kind, e.Detail), e.Body
}
