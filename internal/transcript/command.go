package transcript

import (
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// command is a /v2/ API command's entry, on a task of a configured
// project only (the fresh task's: the command names no project). A
// one-word `/gordon` comment is its comment's entry instead.
func command(cfg profile.Config, ev event.Event, st route.State) store.Transcript {
	if st.Task == nil || st.Task.ID != ev.Command.Task {
		return store.Transcript{}
	}
	if _, ok := cfg.Project(st.Task.ProjectID); !ok {
		return store.Transcript{}
	}
	e := store.TranscriptEntry{TaskID: st.Task.ID, Source: store.SourceGordon, Kind: store.KindCommand,
		Key: ev.RequestKey, Detail: CommandDetail(*ev.Command)}
	return store.Transcript{Entries: []store.TranscriptEntry{e}}
}

// CommandDetail is a command entry's detail: the command and its
// arguments, "start claude-opus", "set-relation blocked_by 12",
// "set-relation remove related 12".
func CommandDetail(c event.Command) string {
	parts := []string{string(c.Name)}
	if c.Agent != "" {
		parts = append(parts, c.Agent)
	}
	if r := c.Relation; r != nil {
		if r.Remove {
			parts = append(parts, "remove")
		}
		parts = append(parts, string(r.Kind), strconv.FormatInt(r.Other, 10))
	}
	return strings.Join(parts, " ")
}
