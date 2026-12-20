package event_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandSetAccount(t *testing.T) {
	ev, err := event.ParseCommand([]byte(`{"key":"k-1","task":5,"command":"set-account","account":"primary"}`))
	if err != nil {
		t.Fatal(err)
	}
	account := "primary"
	want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandSetAccount, Account: &account}
	if !reflect.DeepEqual(ev.Command, want) {
		t.Errorf("command %+v, want %+v", ev.Command, want)
	}
}

// TestSetAccountValidation: set-account takes its account and nothing
// else, printable and bounded ("" for none).
func TestSetAccountValidation(t *testing.T) {
	acct := func(a string) *string { return &a }
	long := strings.Repeat("a", event.MaxChoiceLength)
	const bad = "malformed delivery: account must be empty or at most 64 bytes of printable UTF-8"
	const only = "malformed delivery: set-account takes only its account"
	cases := []struct {
		name string
		c    event.Command
		want string
	}{
		{"account", event.Command{Account: acct("primary")}, ""},
		{"none", event.Command{Account: acct("")}, ""},
		{"longest", event.Command{Account: acct(long)}, ""},
		{"no account", event.Command{}, "malformed delivery: set-account needs an account"},
		{"too long", event.Command{Account: acct(long + "a")}, bad},
		{"newline", event.Command{Account: acct("pri\nmary")}, bad},
		{"invalid UTF-8", event.Command{Account: acct("\xff")}, bad},
		{"with an agent", event.Command{Account: acct(""), Agent: "claude-opus"}, only},
		{"with a text", event.Command{Account: acct(""), Text: "x"}, only},
		{"with resources", event.Command{Account: acct(""), Resources: &event.CommandResources{}},
			"malformed delivery: only set-resources takes resources"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := c.c
			cmd.Key, cmd.Task, cmd.Name = "k", 5, event.CommandSetAccount
			got := ""
			if err := cmd.Validate(); err != nil {
				got = err.Error()
			}
			if got != c.want {
				t.Errorf("Validate = %q, want %q", got, c.want)
			}
		})
	}
}

// TestOnlySetAccountTakesAnAccount: another command carrying an account,
// set-resources and a create-task included, is malformed.
func TestOnlySetAccountTakesAnAccount(t *testing.T) {
	account := "primary"
	for _, c := range []event.Command{
		{Key: "k", Task: 5, Name: event.CommandStart, Account: &account},
		{Key: "k", Task: 5, Name: event.CommandSetResources, Resources: &event.CommandResources{}, Account: &account},
		{Key: "k", Name: event.CommandCreateTask, Project: "dummy", Account: &account,
			NewTask: &event.CommandNewTask{Title: "T"}},
	} {
		err := c.Validate()
		if err == nil || err.Error() != "malformed delivery: only set-account takes an account" {
			t.Errorf("%s: Validate = %v, want only set-account takes an account", c.Name, err)
		}
	}
}

// TestSetAccountIsTheOwners: the web app, the /v2/ API and an ask for the
// owner send it, an agent never does, and a one-word comment cannot.
func TestSetAccountIsTheOwners(t *testing.T) {
	c := event.CommandSetAccount
	if !slices.Contains(event.WebCommands, c) || !slices.Contains(event.AskOwnerCommands, c) ||
		slices.Contains(event.AgentCommands, c) || slices.Contains(event.WordCommands, c) ||
		!slices.Contains(event.CommandNames, c) {
		t.Errorf("set-account: web %v, ask %v, agent %v, word %v", event.WebCommands, event.AskOwnerCommands,
			event.AgentCommands, event.WordCommands)
	}
}
