package transcript

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Message details: an owner_message entry of a message sent through
// Gordon says which responder it was sent to.
const (
	DetailAsk = "ask"
	DetailDo  = "do"
)

// MessageRefPrefix starts the ref of a Gordon-owned message's entry (a do
// command's): the message's id follows, which a retract names.
const MessageRefPrefix = "message/"

// MessageRef is the ref of the entry of Gordon-owned message id.
func MessageRef(id int64) string { return MessageRefPrefix + strconv.FormatInt(id, 10) }

// A refusal's verdicts, the first word of its notice's detail: the
// command was refused, or changed nothing because the task was already
// as it asked.
const (
	VerdictRefused   = "refused"
	VerdictUnchanged = "unchanged"
)

// RefusalKeySuffix ends the key of a command's refusal notice, after the
// command's request key.
const RefusalKeySuffix = "/refused"

// command is a /v2/ API command's entry (or Gordon's own start command's), on a task of a configured
// project only (the fresh task's: the command names no project). A
// one-word `/gordon` comment is its comment's entry instead. An ask, a
// fan-out or a do is the owner's message (owner_message, detail "ask",
// "fan-out" or "do", body its text; a do's ref names the message),
// whatever its outcome. A command that did nothing adds a notice saying
// why (refusal).
func command(cfg profile.Config, ev event.Event, st route.State, dec route.Decision) store.Transcript {
	if ev.Command.Name == event.CommandCreateTask {
		return branch(cfg, ev, dec)
	}
	if st.Task == nil || st.Task.ID != ev.Command.Task {
		return store.Transcript{}
	}
	if _, ok := cfg.Project(st.Task.ProjectID); !ok {
		return store.Transcript{}
	}
	e := store.TranscriptEntry{TaskID: st.Task.ID, Source: store.SourceGordon, Kind: store.KindCommand,
		Key: ev.RequestKey, Detail: CommandDetail(*ev.Command)}
	if slices.Contains(event.MessageCommands, ev.Command.Name) || ev.Command.Name == event.CommandDo {
		// The owner's message, as the prompt and the thread read it.
		e.Kind, e.Author, e.Body = store.KindOwnerMessage, cfg.Policy.VikunjaOwner, ev.Command.Text
		if ev.Command.Name == event.CommandDo && ev.InboxID > 0 {
			e.Ref = MessageRef(ev.InboxID)
		}
	}
	entries := []store.TranscriptEntry{e}
	if n, ok := refusal(cfg, ev, st.Task.ID, dec); ok {
		entries = append(entries, n)
	}
	return store.Transcript{Entries: entries}
}

// refusal is the notice of a command the decision did nothing for: a
// command sent through Gordon has no Vikunja comment an unanswered notice
// could answer, so its thread says why itself. Its detail is the verdict
// and the decision's reason ("refused no-open-pull-request", "unchanged
// auto-merge-set"), its body the sentence. A command that acted or
// dispatched, and a delivery decided again (a redelivery, a request
// already handled), add none; nor does a command the owner did not send
// (Gordon's own, an agent's), whose sender reads no thread for it.
func refusal(cfg profile.Config, ev event.Event, task int64, dec route.Decision) (store.TranscriptEntry, bool) {
	outcome, reason := dec.Outcome, dec.Reason
	if len(dec.Families) > 0 {
		outcome, reason = dec.Families[0].Outcome, dec.Families[0].Reason
	}
	verdict, did := VerdictRefused, "was refused"
	switch key := ev.Command.Key; {
	case strings.HasPrefix(key, event.SyntheticKeyPrefix) || strings.HasPrefix(key, event.AgentKeyPrefix):
		return store.TranscriptEntry{}, false
	case outcome == "" || outcome == route.Act || outcome == route.Dispatch || outcome == route.Retry:
		return store.TranscriptEntry{}, false
	case len(dec.Families) == 0 && outcome == route.Duplicate:
		return store.TranscriptEntry{}, false
	case outcome == route.Duplicate:
		verdict, did = VerdictUnchanged, "changed nothing"
	}
	if reason == "" {
		reason = string(outcome)
	}
	name := string(ev.Command.Name)
	return store.TranscriptEntry{TaskID: task, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: cfg.Policy.VikunjaServiceUser, Key: ev.RequestKey + RefusalKeySuffix,
		Detail: verdict + " " + reason, Body: fmt.Sprintf("%s %s: %s", name, did, reason)}, true
}

// flagValues name a set-flag's value in its entry.
var flagValues = map[bool]string{true: "on", false: "off"}

// CommandDetail is a command entry's detail: the command and its
// arguments, "start claude-opus", "set-relation blocked_by 12",
// "set-relation remove related 12", "set-flag local on", a chain step's
// "start claude-opus chain 12", "retract comment 9001", "retract message
// 12", "ask", "do". A comment's, an ask's or a do's text and a subtask's
// title stay out: the reply is its own entry, the subtask its subtask
// event.
func CommandDetail(c event.Command) string {
	parts := []string{string(c.Name)}
	if c.Agent != "" {
		parts = append(parts, c.Agent)
	}
	if c.Chain != 0 {
		parts = append(parts, "chain", strconv.FormatInt(c.Chain, 10))
	}
	if r := c.Relation; r != nil {
		if r.Remove {
			parts = append(parts, "remove")
		}
		parts = append(parts, string(r.Kind), strconv.FormatInt(r.Other, 10))
	}
	if f := c.Flag; f != nil {
		parts = append(parts, string(f.Name), flagValues[f.Set])
	}
	if c.Comment != 0 {
		parts = append(parts, "comment", strconv.FormatInt(c.Comment, 10))
	}
	if c.Message != 0 {
		parts = append(parts, "message", strconv.FormatInt(c.Message, 10))
	}
	return strings.Join(parts, " ")
}
