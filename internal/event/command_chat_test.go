package event_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandChat(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"web-chat-1","command":"chat","text":"what changed?"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != event.CommandGlobal || ev.DeliveryKey != "command/global/web-chat-1" ||
		ev.RequestKey != ev.DeliveryKey || ev.Vikunja != nil || ev.Command.Text != "what changed?" {
		t.Fatalf("event %+v, want one global chat command", ev)
	}
}

func TestCommandChatValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		c    event.Command
		part string
	}{
		"blank": {event.Command{Key: "k", Name: event.CommandChat}, "text is required"},
		"task":  {event.Command{Key: "k", Task: 5, Name: event.CommandChat, Text: "x"}, "names no task"},
		"agent": {event.Command{Key: "k", Name: event.CommandChat, Text: "x", Agent: "claude"}, "takes only its text"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.c.Validate()
			if !errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), tc.part) {
				t.Fatalf("Validate = %v, want ErrMalformed containing %q", err, tc.part)
			}
		})
	}
}
