package transcript

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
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

// RefAskForOwner is the ref of the entry of an owner's command an ask
// Session sent on the owner's behalf (event.Event.Ask), the entry's
// author its agent: never read as the owner's own.
const RefAskForOwner = "ask-for-owner"

// MessageRefPrefix starts the ref of a Gordon-owned message's entry (a do
// command's): the message's id follows, which a retract names.
const MessageRefPrefix = "message/"

// TitleOnlyCreationRef marks the synthetic first ask of a task created
// without a description. It is thread display metadata and is excluded from
// prompts.
const TitleOnlyCreationRef = "creation/title-only"

// MessageRef is the ref of the entry of Gordon-owned message id.
func MessageRef(id int64) string { return MessageRefPrefix + strconv.FormatInt(id, 10) }

// IsAskRelay reports whether ref is the ref of an entry an ask sent for
// the owner: RefAskForOwner, or for a do RefAskForOwner, "/" and the
// message's ref (MessageRef), which a retract names and the web app
// follows.
func IsAskRelay(ref string) bool {
	return ref == RefAskForOwner || strings.HasPrefix(ref, RefAskForOwner+"/")
}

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
// project or the global chat task only (the fresh task's: the command names no project). A
// one-word `/gordon` comment is its comment's entry instead. An ask, a
// fan-out, a do, a note or a plan-now with a text is the owner's message
// (owner_message, detail "ask", "fan-out", "do", "note" or "plan-now",
// body its text; a do's ref
// names the message), an ask's command for the owner the ask's agent's
// (ref RefAskForOwner, a do's followed by "/" and the message's:
// IsAskRelay),
// whatever its outcome. A command that did nothing adds a notice saying
// why (refusal; none for an agent's), and its verdict whatever its task:
// the inbox row of a command with no entry (a create-task, a command on
// a task no configured project holds), or of an agent's, says why.
func command(cfg profile.Config, ev event.Event, st route.State, dec route.Decision) store.Transcript {
	t := commandEntries(cfg, ev, st, dec)
	if v, reason, ok := rowVerdict(ev, dec); ok {
		t.Verdict = v + " " + reason
	}
	return t
}

// commandEntries are the entries of command.
func commandEntries(cfg profile.Config, ev event.Event, st route.State, dec route.Decision) store.Transcript {
	if ev.Command.Name == event.CommandCreateTask {
		return branch(cfg, ev, dec)
	}
	if st.Task == nil || st.Task.ID != ev.Command.Task {
		return store.Transcript{}
	}
	if _, ok := cfg.Project(st.Task.ProjectID); !ok && st.Task.Origin != event.OriginGlobalChat {
		return store.Transcript{}
	}
	e := store.TranscriptEntry{TaskID: st.Task.ID, Source: store.SourceGordon, Kind: store.KindCommand,
		Key: ev.RequestKey, Detail: CommandDetail(*ev.Command)}
	if slices.Contains(event.OwnerMessageCommands, ev.Command.Name) || planNowMessage(*ev.Command) {
		// The owner's message, as the prompt and the thread read it.
		e.Kind, e.Author, e.Body = store.KindOwnerMessage, cfg.Policy.Owner, ev.Command.Text
		if ev.Synthetic == store.SyntheticNewTaskTitleOnly {
			e.Ref = TitleOnlyCreationRef
		}
		if ev.Command.Name == event.CommandDo && ev.InboxID > 0 {
			e.Ref = MessageRef(ev.InboxID)
		}
	}
	if ev.Command.Name == event.CommandEdit {
		// An agent's edit: its author is who changed the task.
		e.Author = ev.Command.Author
	}
	if ev.Ask != "" {
		// Sent by an ask for the owner, not the owner's own: its agent and
		// the ask's ref say so, a do's still naming its message.
		e.Author, e.Ref = ev.Ask, askRef(e.Ref)
	}
	entries := []store.TranscriptEntry{e}
	if m, ok := relationMirror(ev, e, dec); ok {
		entries = append(entries, m)
	}
	if n, ok := refusal(cfg, ev, st.Task.ID, dec); ok {
		entries = append(entries, n)
	}
	return store.Transcript{Entries: entries}
}

// planNowMessage reports a plan-now carrying the owner's text (an answer
// to the Session's questions, what to change): its entry is the owner's
// message, as an ask's is, its detail "plan-now". Gordon's re-plan of a
// moved task (event.ReplanCommand) repeats the text the owner sent
// already: its entry stays Gordon's command.
func planNowMessage(c event.Command) bool {
	return c.Name == event.CommandPlanNow && c.Text != "" && !event.IsReplanKey(c.Key)
}

// askRef is the ref of an ask's entry whose own ref is ref: the ask's,
// followed by a message's ref.
func askRef(ref string) string {
	if strings.HasPrefix(ref, MessageRefPrefix) {
		return RefAskForOwner + "/" + ref
	}
	return RefAskForOwner
}

// MirrorKeySuffix ends the key of a set-relation's entry on its other
// task, after the command's request key.
const MirrorKeySuffix = "/other"

// relationMirror is the entry a set-relation that acted adds to its other
// task's thread, so both tasks it relates record it: entry e (the
// command's on its own task) seen from the other side, its detail the
// inverse relation to the command's task ("set-relation blocking 12" for
// task 12's "set-relation blocked_by" it). A refused or unchanged one
// changed nothing on the other task and adds nothing there.
func relationMirror(ev event.Event, e store.TranscriptEntry, dec route.Decision) (store.TranscriptEntry, bool) {
	c := *ev.Command
	if c.Name != event.CommandSetRelation || c.Relation == nil || decisionOutcome(dec) != route.Act {
		return store.TranscriptEntry{}, false
	}
	other, inverse := c.Relation.Other, *c.Relation
	inverse.Kind, inverse.Other = inverse.Kind.Inverse(), c.Task
	c.Relation = &inverse
	e.TaskID, e.Key, e.Detail = other, ev.RequestKey+MirrorKeySuffix, CommandDetail(c)
	return e, true
}

// decisionOutcome is the outcome of the decision's first family, or the
// decision's own without one.
func decisionOutcome(dec route.Decision) route.Outcome {
	if len(dec.Families) > 0 {
		return dec.Families[0].Outcome
	}
	return dec.Outcome
}

// refusal is the notice of a command the decision did nothing for: a
// command sent through Gordon has no comment a notice could answer, so
// its thread says why itself. Its detail is the verdict
// and the decision's reason ("refused no-open-pull-request", "unchanged
// auto-merge-set"), its body the sentence, as literal Markdown.
func refusal(cfg profile.Config, ev event.Event, task int64, dec route.Decision) (store.TranscriptEntry, bool) {
	v, reason, ok := commandVerdict(ev, dec)
	if !ok {
		return store.TranscriptEntry{}, false
	}
	did := "was refused"
	if v == VerdictUnchanged {
		did = "changed nothing"
	}
	name := string(ev.Command.Name)
	return store.TranscriptEntry{TaskID: task, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: cfg.Policy.ServiceUser, Key: ev.RequestKey + RefusalKeySuffix,
		Detail: v + " " + reason, Body: notice.PlainText(fmt.Sprintf("%s %s: %s", name, did, reason))}, true
}

// commandVerdict is the verdict of a command that did nothing
// (rowVerdict) that its thread's refusal notice says: none for an
// agent's command (but an ask's for the owner, whose thread the owner
// reads), whose agent reads it on its inbox row (get_request_status)
// instead.
func commandVerdict(ev event.Event, dec route.Decision) (verdict, reason string, ok bool) {
	if ev.Ask == "" && strings.HasPrefix(ev.Command.Key, event.AgentKeyPrefix) {
		return "", "", false
	}
	return rowVerdict(ev, dec)
}

// rowVerdict is what the decision made of a command that did nothing,
// noted on its inbox row: VerdictRefused or VerdictUnchanged and the
// decision's reason (its outcome without one). A command that acted or
// dispatched, and a delivery decided again (a redelivery, a request
// already handled), get none; nor does Gordon's own command, which no
// one reads back, but its re-plan of a moved task (event.ReplanCommand),
// which stands for the owner's plan-now: its refusal says why the task
// is not planned in its new project.
func rowVerdict(ev event.Event, dec route.Decision) (verdict, reason string, ok bool) {
	outcome, reason := dec.Outcome, dec.Reason
	if len(dec.Families) > 0 {
		outcome, reason = dec.Families[0].Outcome, dec.Families[0].Reason
	}
	verdict = VerdictRefused
	switch key := ev.Command.Key; {
	case ev.Ask == "" && strings.HasPrefix(key, event.SyntheticKeyPrefix) && !event.IsReplanKey(key):
		return "", "", false
	case outcome == "" || outcome == route.Act || outcome == route.Dispatch || outcome == route.Retry:
		return "", "", false
	case len(dec.Families) == 0 && outcome == route.Duplicate:
		return "", "", false
	case outcome == route.Duplicate:
		verdict = VerdictUnchanged
	}
	if reason == "" {
		reason = string(outcome)
	}
	return verdict, reason, true
}

// flagValues name a set-flag's value in its entry.
var flagValues = map[bool]string{true: "on", false: "off"}

// CommandDetail is a command entry's detail: the command and its
// arguments, "start claude-opus", "set-relation blocked_by 12",
// "set-relation remove related 12", "set-flag local on",
// "set-fix-suggestions off", "move dummy", "set-resources cores 4-cores
// memory default", "set-account primary", "set-account default",
// "approve-plan revision 3", "edit title priority high", a chain step's
// "start claude-opus chain 12", "retract message 12", "ask", "do". A
// comment's, an ask's or a do's text and a subtask's title stay out: the
// reply is its own entry, the subtask its subtask event.
func CommandDetail(c event.Command) string {
	parts := []string{string(c.Name)}
	if c.Agent != "" {
		parts = append(parts, c.Agent)
	}
	if c.Name == event.CommandMove {
		parts = append(parts, c.Project)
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
	if c.FixSuggestions != nil {
		parts = append(parts, flagValues[*c.FixSuggestions])
	}
	if c.Message != 0 {
		parts = append(parts, "message", strconv.FormatInt(c.Message, 10))
	}
	if r := c.Resources; r != nil {
		parts = append(parts, "cores", choiceDetail(r.Cores), "memory", choiceDetail(r.Memory))
	}
	if c.Account != nil {
		parts = append(parts, choiceDetail(*c.Account))
	}
	if c.Revision != 0 {
		parts = append(parts, "revision", strconv.Itoa(c.Revision))
	}
	if c.Edit != nil {
		parts = append(parts, editDetail(*c.Edit)...)
	}
	return strings.Join(parts, " ")
}

// editDetail names an edit's fields in its detail, in the tool's order:
// its title and description by name only (the description's edit is its
// own entry), its mode, agent, effort and priority with their values,
// "title priority high", "effort default".
func editDetail(e event.CommandEditFields) []string {
	var parts []string
	if e.Title != nil {
		parts = append(parts, "title")
	}
	if e.Description != nil {
		parts = append(parts, "description")
	}
	if e.Mode != nil {
		parts = append(parts, "mode", *e.Mode)
	}
	if e.Agent != nil {
		parts = append(parts, "agent", *e.Agent)
	}
	if e.Effort != nil {
		parts = append(parts, "effort", choiceDetail(*e.Effort))
	}
	if e.Priority != nil {
		parts = append(parts, "priority", *e.Priority)
	}
	return parts
}

// choiceDetail names a set-resources' or a set-account's choice in its
// detail.
func choiceDetail(name string) string {
	if name == "" {
		return route.ChoiceDefault
	}
	return name
}
