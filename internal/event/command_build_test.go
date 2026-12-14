package event_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandCancelBuild(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"web-c-1","command":"cancel-build","build":"push-0a1b2c3d4e5f-708c91"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != event.CommandGlobal || ev.DeliveryKey != "command/global/web-c-1" ||
		ev.RequestKey != ev.DeliveryKey || ev.Vikunja != nil || ev.Command.Build != "push-0a1b2c3d4e5f-708c91" ||
		ev.Action != string(event.CommandCancelBuild) {
		t.Fatalf("event %+v, want one global cancel-build", ev)
	}
}

func TestCommandCancelBuildIsAWebCommand(t *testing.T) {
	c := event.CommandCancelBuild
	if !slices.Contains(event.WebCommands, c) || !slices.Contains(event.CommandNames, c) ||
		slices.Contains(event.WordCommands, c) || slices.Contains(event.AgentCommands, c) {
		t.Fatalf("cancel-build: web %v, names %v, word %v, agent %v", event.WebCommands, event.CommandNames,
			event.WordCommands, event.AgentCommands)
	}
}

func TestMaxBuildIDLengthIsABuildRequestID(t *testing.T) {
	if event.MaxBuildIDLength != buildrequest.MaxIDLength {
		t.Fatalf("MaxBuildIDLength = %d, want buildrequest.MaxIDLength %d", event.MaxBuildIDLength, buildrequest.MaxIDLength)
	}
}

func TestCommandCancelBuildValidation(t *testing.T) {
	longest := strings.Repeat("a", event.MaxBuildIDLength)
	for _, id := range []string{"a", "b-1", longest} {
		if err := (event.Command{Key: "k", Name: event.CommandCancelBuild, Build: id}).Validate(); err != nil {
			t.Errorf("build %q: Validate = %v, want nil", id, err)
		}
	}
	const badBuild = "build must be 1 to 30 of a-z 0-9 -"
	for name, tc := range map[string]struct {
		c    event.Command
		part string
	}{
		"no key":       {event.Command{Name: event.CommandCancelBuild, Build: "b-1"}, "idempotency key"},
		"no build":     {event.Command{Key: "k", Name: event.CommandCancelBuild}, badBuild},
		"too long":     {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: longest + "a"}, badBuild},
		"uppercase":    {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: "B-1"}, badBuild},
		"hyphen first": {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: "-b"}, badBuild},
		"hyphen last":  {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: "b-"}, badBuild},
		"task":         {event.Command{Key: "k", Task: 5, Name: event.CommandCancelBuild, Build: "b-1"}, "names no task or project"},
		"project":      {event.Command{Key: "k", Project: "p", Name: event.CommandCancelBuild, Build: "b-1"}, "names no task or project"},
		"text":         {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: "b-1", Text: "x"}, "takes only its build"},
		"agent":        {event.Command{Key: "k", Name: event.CommandCancelBuild, Build: "b-1", Agent: "claude"}, "takes only its build"},
		"build on another command": {event.Command{Key: "k", Name: event.CommandChat, Text: "x", Build: "b-1"},
			"only cancel-build takes a build"},
		"build on a task command": {event.Command{Key: "k", Task: 5, Name: event.CommandStart, Build: "b-1"},
			"only cancel-build takes a build"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.c.Validate()
			if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), tc.part) {
				t.Fatalf("Validate = %v, want ErrMalformed containing %q", err, tc.part)
			}
		})
	}
}
