package transcript

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// command is a /v2/ API command's entry (or Gordon's own start command's), on a task of a configured
// project only (the fresh task's: the command names no project). A
// one-word `/gordon` comment is its comment's entry instead. An ask or
// a fan-out is the owner's message (owner_message, detail "ask" or
// "fan-out", body its text), whatever its outcome.
func command(cfg profile.Config, ev event.Event, st route.State) store.Transcript {
	if st.Task == nil || st.Task.ID != ev.Command.Task {
		return store.Transcript{}
	}
	if _, ok := cfg.Project(st.Task.ProjectID); !ok {
		return store.Transcript{}
	}
	e := store.TranscriptEntry{TaskID: st.Task.ID, Source: store.SourceGordon, Kind: store.KindCommand,
		Key: ev.RequestKey, Detail: CommandDetail(*ev.Command)}
	if slices.Contains(event.MessageCommands, ev.Command.Name) {
		// The owner's message, as the prompt and the thread read it.
		e.Kind, e.Author, e.Body = store.KindOwnerMessage, cfg.Policy.VikunjaOwner, ev.Command.Text
	}
	return store.Transcript{Entries: []store.TranscriptEntry{e}}
}

// flagValues name a set-flag's value in its entry.
var flagValues = map[bool]string{true: "on", false: "off"}

// CommandDetail is a command entry's detail: the command and its
// arguments, "start claude-opus", "set-relation blocked_by 12",
// "set-relation remove related 12", "set-flag local on",
// "set-fix-suggestions off", a chain step's
// "start claude-opus chain 12", "retract comment 9001", "ask". A
// comment's or an ask's text and a subtask's title stay out: the reply is its own entry, the
// subtask its subtask event.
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
	if c.FixSuggestions != nil {
		parts = append(parts, flagValues[*c.FixSuggestions])
	}
	if c.Comment != 0 {
		parts = append(parts, "comment", strconv.FormatInt(c.Comment, 10))
	}
	return strings.Join(parts, " ")
}
