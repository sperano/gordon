package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// testOwnerTool is the ask-only tool the tests register: a note on the
// asked task or the one task_id names, through sendForOwner.
const testOwnerTool = "test_owner_note"

// askAgent is the agent the tests' ask tokens name.
const askAgent = "claude-opus"

type testNoteArgs struct {
	writeArgs
	TaskID int64  `json:"task_id"`
	Text   string `json:"text"`
}

// registerOwnerTool adds testOwnerTool to askOwnerTools for the test.
func registerOwnerTool(t *testing.T) {
	t.Helper()
	saved := askOwnerTools
	t.Cleanup(func() { askOwnerTools = saved })
	askOwnerTools = append(askOwnerTools[:len(askOwnerTools):len(askOwnerTools)], askOwnerTool{
		def: writeTool(testOwnerTool, "Test note", "A test note.", map[string]any{"text": map[string]any{"type": "string"},
			"task_id": map[string]any{"type": "integer"}}),
		run: func(s *Server) runner {
			return func(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
				var a testNoteArgs
				if err := decodeArgs(raw, &a); err != nil {
					return nil, err
				}
				return s.sendForOwner(ctx, testOwnerTool, task, a.TaskID, a.writeArgs,
					event.Command{Name: event.CommandNote, Text: a.Text})
			}
		},
	})
}

// askOwnerFixture is the fixture with an inbox, the test owner tool and
// token.
func askOwnerFixture(t *testing.T, token string) (*fixture, *fakeCommands) {
	t.Helper()
	registerOwnerTool(t)
	f, cmds := withCommands(t)
	f.token = token
	return f, cmds
}

func askAsToken(t *testing.T) string {
	t.Helper()
	token, err := keyring(t).MintAskAs(ownTask, askAgent)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// TestAskSendsTheOwnersCommand: an ask token naming its agent sends the
// owner's command on the asked task, keyed as an ask's and recorded as
// its agent's.
func TestAskSendsTheOwnersCommand(t *testing.T) {
	f, cmds := askOwnerFixture(t, askAsToken(t))
	a := accepted(t, f.call(testOwnerTool, `{"text":"for the record"}`))
	want := event.Command{Key: "mcp-ask-test_owner_note-r1", Task: ownTask, Name: event.CommandNote, Text: "for the record"}
	if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) || !reflect.DeepEqual(cmds.askers, []string{askAgent}) {
		t.Errorf("commands %+v by %v, want %+v by %s", cmds.accepted, cmds.askers, want, askAgent)
	}
	if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) {
		t.Errorf("answer %+v", a)
	}
}

// TestAskOwnersCommandRetriedIsADuplicate: the same request_id sent
// again answers as the first's duplicate and queues nothing more.
func TestAskOwnersCommandRetriedIsADuplicate(t *testing.T) {
	f, cmds := askOwnerFixture(t, askAsToken(t))
	args := `{"text":"n","request_id":"mine"}`
	first := accepted(t, f.call(testOwnerTool, args))
	again := accepted(t, f.call(testOwnerTool, args))
	want := Accepted{TaskID: 7, RequestID: "mine", Note: acceptedNote}
	if first != want {
		t.Errorf("first answer %+v, want %+v", first, want)
	}
	if want.Duplicate = true; again != want {
		t.Errorf("retried answer %+v, want %+v", again, want)
	}
	if len(cmds.accepted) != 1 || cmds.accepted[0].Key != "mcp-ask-test_owner_note-mine" {
		t.Errorf("commands %+v, want the one keyed mcp-ask-test_owner_note-mine", cmds.accepted)
	}
}

// TestAskOwnersCommandKeepsTheAsksScope: the asked task's direct
// relations are reachable; an unrelated task, a second hop's or a missing
// one is refused alike.
func TestAskOwnersCommandKeepsTheAsksScope(t *testing.T) {
	f, cmds := askOwnerFixture(t, askAsToken(t))
	if a := accepted(t, f.call(testOwnerTool, `{"text":"n","task_id":8}`)); a.TaskID != 8 {
		t.Errorf("answer %+v, want task 8", a)
	}
	if len(cmds.accepted) != 1 || cmds.accepted[0].Task != 2074 {
		t.Fatalf("commands %+v, want one on the parent (Vikunja 2074)", cmds.accepted)
	}
	for _, id := range []int64{10, 11, 99} {
		got := f.callError(testOwnerTool, `{"text":"n","task_id":`+strconv.FormatInt(id, 10)+`}`)
		if want := "task " + strconv.FormatInt(id, 10) + " is neither your task nor directly related to it"; got != want {
			t.Errorf("task %d: %q, want %q", id, got, want)
		}
	}
	if len(cmds.accepted) != 1 {
		t.Errorf("commands %+v, want only the parent's", cmds.accepted)
	}
}

// TestOnlyAnAskNamingItsAgentSendsTheOwnersCommands: an ask token without
// its agent is refused by the tool; a run's task token (a reviewer's is
// one too), the triage's, the global chat's and every workstation token
// do not reach the tool at all.
func TestOnlyAnAskNamingItsAgentSendsTheOwnersCommands(t *testing.T) {
	k := keyring(t)
	f, cmds := askOwnerFixture(t, k.MintAsk(ownTask))
	if got := f.callError(testOwnerTool, `{"text":"n"}`); got != errNotAsk {
		t.Errorf("ask without agent: %q, want %q", got, errNotAsk)
	}
	tokens := map[string]string{"task run": k.Mint(ownTask)}
	for _, id := range Identities {
		token, err := k.MintIdentity(id)
		if err != nil {
			t.Fatal(err)
		}
		tokens[id] = token
	}
	for name, token := range tokens {
		f.token = token
		a := f.rpc("tools/call", `{"name":"`+testOwnerTool+`","arguments":{"text":"n","task_id":7}}`)
		if a.Error == nil || a.Error.Message != "unknown tool: "+testOwnerTool {
			t.Errorf("%s: answer %+v, want unknown tool", name, a)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("commands %+v, want none", cmds.accepted)
	}
}

// TestSendForOwnerRefusesACallWithoutAsker: whatever runs it, a call
// whose context names no ask agent sends nothing.
func TestSendForOwnerRefusesACallWithoutAsker(t *testing.T) {
	f, cmds := withCommands(t)
	_, err := f.server.sendForOwner(context.Background(), testOwnerTool, ownTask, 0, writeArgs{},
		event.Command{Name: event.CommandNote, Text: "n"})
	if err == nil || err.result != ResultRefused || err.msg != errNotAsk || len(cmds.accepted) != 0 {
		t.Errorf("error %+v, commands %+v; want refused %q", err, cmds.accepted, errNotAsk)
	}
	if got := askerOf(withAsker(context.Background(), "")); got != "" {
		t.Errorf("asker of an agentless ask %q, want none", got)
	}
}

// TestAskOwnersCommandRefusals: a command Validate refuses is invalid, a
// task at its write limit refused, an inbox failure unavailable.
func TestAskOwnersCommandRefusals(t *testing.T) {
	f, cmds := askOwnerFixture(t, askAsToken(t))
	a := f.rpc("tools/call", `{"name":"`+testOwnerTool+`","arguments":{"text":" "}}`)
	if a.Error == nil || a.Error.Message != "text is required" {
		t.Errorf("blank note: %+v, want text is required", a)
	}
	cmds.err = store.ErrAgentCommandLimit
	if got, want := f.callError(testOwnerTool, `{"text":"n"}`),
		"the task reached its limit of 60 writes per 1h0m0s, retry later"; got != want {
		t.Errorf("limit: %q, want %q", got, want)
	}
	cmds.err = errors.New("pool closed")
	if got, want := f.callError(testOwnerTool, `{"text":"n"}`), "inbox unavailable, retry later"; got != want {
		t.Errorf("inbox: %q, want %q", got, want)
	}
	cmds.err = fmt.Errorf("%w: no ask row", event.ErrMalformed)
	a = f.rpc("tools/call", `{"name":"`+testOwnerTool+`","arguments":{"text":"n"}}`)
	if a.Error == nil || a.Error.Message != "no ask row" {
		t.Errorf("store refusal: %+v, want invalid", a)
	}
}

// TestAskOwnerToolsShareOneRule: every ask-only tool is named in the ask
// token's instructions, and its description sends it only at the
// owner's message's request, in the instructions' words.
func TestAskOwnerToolsShareOneRule(t *testing.T) {
	const rule = "only when the owner's message asks for it"
	if !strings.Contains(askInstructions, "Every write below is sent "+rule+",") {
		t.Errorf("instructions lack the rule: %q", askInstructions)
	}
	if !strings.Contains(ownerCommandNote, " Send it "+rule+": ") {
		t.Errorf("owner's command note lacks the rule: %q", ownerCommandNote)
	}
	for _, d := range askOwnerToolDefs() {
		if !regexp.MustCompile(`\b` + d.Name + `\b`).MatchString(askInstructions) {
			t.Errorf("%s: not named in the instructions", d.Name)
		}
		if !strings.Contains(d.Description, "Send it "+rule) {
			t.Errorf("%s: description %q lacks the rule", d.Name, d.Description)
		}
	}
}
