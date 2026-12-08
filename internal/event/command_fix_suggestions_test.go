package event_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestParseCommandSetFixSuggestions(t *testing.T) {
	for _, on := range []bool{false, true} {
		body := `{"key":"k-1","task":5,"command":"set-fix-suggestions","fix_suggestions":` + map[bool]string{
			false: "false", true: "true"}[on] + `}`
		ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Body: []byte(body)})
		if err != nil {
			t.Fatal(err)
		}
		want := &event.Command{Key: "k-1", Task: 5, Name: event.CommandSetFixSuggestions, FixSuggestions: &on}
		if !reflect.DeepEqual(ev.Command, want) {
			t.Errorf("command %+v, want %+v", ev.Command, want)
		}
	}
}

// TestSetFixSuggestionsIsTheOwners: the web app and the /v2/ API send it,
// an agent never does, and a one-word comment cannot (it takes a value).
func TestSetFixSuggestionsIsTheOwners(t *testing.T) {
	c := event.CommandSetFixSuggestions
	if !slices.Contains(event.WebCommands, c) || slices.Contains(event.AgentCommands, c) ||
		slices.Contains(event.WordCommands, c) {
		t.Errorf("set-fix-suggestions: web %v, agent %v, word %v", event.WebCommands, event.AgentCommands,
			event.WordCommands)
	}
}

func TestSetFixSuggestionsValidate(t *testing.T) {
	on := true
	with := func(f func(*event.Command)) event.Command {
		c := event.Command{Key: "k", Task: 5, Name: event.CommandSetFixSuggestions, FixSuggestions: &on}
		f(&c)
		return c
	}
	cases := []struct {
		name string
		c    event.Command
		want string
	}{
		{"on", with(func(*event.Command) {}), ""},
		{"no value", with(func(c *event.Command) { c.FixSuggestions = nil }), "set-fix-suggestions needs fix_suggestions"},
		{"with an agent", with(func(c *event.Command) { c.Agent = "claude-opus" }), "takes only fix_suggestions"},
		{"with a text", with(func(c *event.Command) { c.Text = "x" }), "takes only fix_suggestions"},
		{"with a flag", with(func(c *event.Command) { c.Flag = &event.CommandFlag{Name: event.FlagLocal} }),
			"takes only fix_suggestions"},
		{"with a relation", with(func(c *event.Command) {
			c.Relation = &event.CommandRelation{Kind: event.RelationRelated, Other: 7}
		}), "takes only fix_suggestions"},
		{"with a comment", with(func(c *event.Command) { c.Comment = 9 }), "only retract takes a comment"},
		{"value on another command", with(func(c *event.Command) { c.Name = event.CommandCancel }),
			"only set-fix-suggestions takes fix_suggestions"},
		{"value on set-flag", with(func(c *event.Command) {
			c.Name, c.Flag = event.CommandSetFlag, &event.CommandFlag{Name: event.FlagLocal}
		}), "only set-fix-suggestions takes fix_suggestions"},
	}
	for _, c := range cases {
		err := c.c.Validate()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v, want valid", c.name, err)
		case c.want != "" && (!errors.Is(err, event.ErrMalformed) || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
