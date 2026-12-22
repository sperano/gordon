package event

import (
	"errors"
	"strings"
	"testing"
)

// TestValidCommandKey: 1 to maxLen of CommandKeyPattern's characters.
func TestValidCommandKey(t *testing.T) {
	for _, tc := range []struct {
		key  string
		max  int
		want bool
	}{
		{"aZ0._:~-", 8, true},
		{strings.Repeat("k", 4), 4, true},
		{strings.Repeat("k", 5), 4, false},
		{"", 4, false},
		{"a b", 4, false},
		{"a/b", 4, false},
		{"é", 4, false},
	} {
		if got := ValidCommandKey(tc.key, tc.max); got != tc.want {
			t.Errorf("ValidCommandKey(%q, %d) = %v, want %v", tc.key, tc.max, got, tc.want)
		}
	}
}

// TestAdmitClientCommand: a client's command is refused, byte-exact, for
// another channel's command class first, then another channel's key
// prefix, then Validate's reason; a valid one is admitted.
func TestAdmitClientCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		c    Command
		want string
	}{
		"agent command": {Command{Key: "k", Task: 1, Name: CommandComment, Text: "x"},
			"that command is an agent's or Gordon's own: agents send theirs through Gordon's MCP server"},
		"gordon command": {Command{Key: "k", Task: 1, Name: CommandWake},
			"that command is an agent's or Gordon's own: agents send theirs through Gordon's MCP server"},
		"agent command under a reserved key": {Command{Key: "mcp-x", Task: 1, Name: CommandSetFlag},
			"that command is an agent's or Gordon's own: agents send theirs through Gordon's MCP server"},
		"web-only command": {Command{Key: "web-x", Task: 1, Name: CommandSetMode},
			"that command is the web app's alone: set a task's mode there"},
		"agent key": {Command{Key: "mcp-x", Task: 1, Name: CommandStart},
			"idempotency keys starting with mcp- are reserved for agents' commands"},
		"synthetic key": {Command{Key: "gordon-x", Task: 1, Name: CommandStart},
			"idempotency keys starting with gordon- are reserved for Gordon's own commands"},
		"web key": {Command{Key: "web-x", Task: 1, Name: CommandStart},
			"idempotency keys starting with web- are reserved for the web app's commands"},
		"bad key": {Command{Key: "a b", Task: 1, Name: CommandStart},
			"idempotency key must be 1 to 128 characters of A-Z a-z 0-9 . _ : ~ -"},
		"unknown command": {Command{Key: "k", Task: 1, Name: "nope"}, `unknown command "nope"`},
	} {
		err := AdmitClientCommand(tc.c)
		if err == nil || Reason(err) != tc.want {
			t.Errorf("%s: refusal %v, want %q", name, err, tc.want)
		}
	}
	if err := AdmitClientCommand(Command{Key: "k", Task: 1, Name: CommandStart}); err != nil {
		t.Fatalf("a valid start refused: %v", err)
	}
}

// TestAdmitClientCommandKinds: a class or prefix refusal is a Refusal,
// Validate's an ErrMalformed.
func TestAdmitClientCommandKinds(t *testing.T) {
	var r Refusal
	if err := AdmitClientCommand(Command{Key: "web-x", Task: 1, Name: CommandStart}); !errors.As(err, &r) ||
		r != RefusedWebKey || errors.Is(err, ErrMalformed) {
		t.Errorf("prefix refusal %#v, want RefusedWebKey", err)
	}
	if err := AdmitClientCommand(Command{Key: "k", Name: CommandStart}); !errors.Is(err, ErrMalformed) ||
		errors.As(err, &r) {
		t.Errorf("validation refusal %#v, want ErrMalformed", err)
	}
}

// TestReason: Validate's refusal loses its ErrMalformed prefix; any
// other error reads as is.
func TestReason(t *testing.T) {
	if got := Reason(Command{Key: "k", Name: CommandStart}.Validate()); got != "task must be a positive task id" {
		t.Errorf("Reason = %q", got)
	}
	if got := Reason(errors.New("other: x")); got != "other: x" {
		t.Errorf("Reason = %q", got)
	}
}
