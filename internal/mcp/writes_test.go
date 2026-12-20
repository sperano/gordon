package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// fakeCommands records the commands it accepts; a key accepted before
// is a duplicate.
type fakeCommands struct {
	accepted []event.Command
	filers   []int64
	// askers are the agents of the owner's commands an ask sent, one per
	// accepted ask command.
	askers []string
	// budgets are the budgets of the calls stored, one per accepted
	// command.
	budgets []store.AgentBudget
	err     error
}

// AcceptAskOwnerCommand records the ask's agent and refuses what the
// store refuses (store.AskOwnerCommand).
func (f *fakeCommands) AcceptAskOwnerCommand(_ context.Context, c event.Command, agent string, b store.AgentBudget) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	if _, err := store.AskOwnerCommand(c, agent); err != nil {
		return "", false, err
	}
	for _, a := range f.accepted {
		if a.Key == c.Key && a.Task == c.Task {
			return c.DeliveryKey(), true, nil
		}
	}
	f.accepted, f.askers, f.budgets = append(f.accepted, c), append(f.askers, agent), append(f.budgets, b)
	return c.DeliveryKey(), false, nil
}

// AcceptAgentFiledTask records filer and refuses, like the store, a key
// store.AgentFiledTaskKey did not make for filer.
func (f *fakeCommands) AcceptAgentFiledTask(ctx context.Context, c event.Command, filer int64, b store.AgentBudget) (string, bool, error) {
	tool, _, _ := strings.Cut(strings.TrimPrefix(c.Key, event.AgentKeyPrefix), "-")
	if !strings.HasPrefix(c.Key, store.AgentFiledTaskKey(tool, filer, "")) {
		return "", false, fmt.Errorf("%w: key %q of another filer", event.ErrMalformed, c.Key)
	}
	key, dup, err := f.AcceptAgentCommand(ctx, c, b)
	if err == nil && !dup {
		f.filers = append(f.filers, filer)
	}
	return key, dup, err
}

func (f *fakeCommands) AcceptAgentCommand(_ context.Context, c event.Command, b store.AgentBudget) (string, bool, error) {
	if f.err != nil {
		return "", false, f.err
	}
	// The store's own refusals: a tool whose command no agent may store
	// fails here as it would live.
	if _, err := store.AgentCommand(c); err != nil {
		return "", false, err
	}
	for _, a := range f.accepted {
		if a.Key == c.Key && a.Task == c.Task {
			return c.DeliveryKey(), true, nil
		}
	}
	f.accepted, f.budgets = append(f.accepted, c), append(f.budgets, b)
	return c.DeliveryKey(), false, nil
}

// otherProjectRow is Gordon task 12 (task key 2400), of another project
// and unrelated to the own task.
var otherProjectRow = store.TaskRow{Key: 2400, Project: "vigie", Title: "elsewhere"}

// withCommands is the fixture with an inbox; its request ids count up
// from r1.
func withCommands(t *testing.T) (*fixture, *fakeCommands) {
	f := newFixture(t)
	f.store.rows[2400] = gordonRow{12, otherProjectRow}
	cmds := &fakeCommands{}
	f.server = New(keyring(t), Reads{Store: f.store, Commands: cmds}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	f.server.newRequestID = func() string { n++; return "r" + string(rune('0'+n)) }
	return f, cmds
}

func accepted(t *testing.T, r toolResult) Accepted {
	t.Helper()
	if r.IsError {
		t.Fatalf("error %+v", r.Content)
	}
	var a Accepted
	if err := json.Unmarshal(r.StructuredContent, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestWriteToolsQueueCommandsOnTheOwnTask(t *testing.T) {
	yes := true
	cases := []struct {
		tool, args string
		want       event.Command
	}{
		{ToolPostComment, `{"text":"Done **here**."}`,
			event.Command{Key: "mcp-post_comment-r1", Name: event.CommandComment, Text: "Done **here**."}},
		{ToolSetFlag, `{"flag":"local","value":true}`, event.Command{Key: "mcp-set_flag-r1", Name: event.CommandSetFlag,
			Flag: &event.CommandFlag{Name: event.FlagLocal, Set: yes}}},
		{ToolSetFlag, `{"flag":"manual_steps","value":false}`, event.Command{Key: "mcp-set_flag-r1", Name: event.CommandSetFlag,
			Flag: &event.CommandFlag{Name: event.FlagManualSteps}}},
		// 11 is a subtask of the parent: in the own task's project.
		{ToolSetRelation, `{"kind":"blocked_by","other_task_id":11}`, event.Command{Key: "mcp-set_relation-r1",
			Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2300}}},
		{ToolSetRelation, `{"kind":"subtask","other_task_id":9,"remove":true}`, event.Command{Key: "mcp-set_relation-r1",
			Name: event.CommandSetRelation, Relation: &event.CommandRelation{Kind: event.RelationSubtask, Other: 2108, Remove: true}}},
	}
	for _, c := range cases {
		t.Run(c.tool+c.args, func(t *testing.T) {
			f, cmds := withCommands(t)
			a := accepted(t, f.call(c.tool, c.args))
			want := c.want
			want.Task = ownTask
			if !reflect.DeepEqual(cmds.accepted, []event.Command{want}) {
				t.Errorf("commands %+v, want %+v", cmds.accepted, want)
			}
			if a != (Accepted{TaskID: 7, RequestID: "r1", Note: acceptedNote}) {
				t.Errorf("answer %+v", a)
			}
			if !reflect.DeepEqual(f.observed, []string{c.tool + "/" + ResultOK}) {
				t.Errorf("observed %v", f.observed)
			}
		})
	}
}

// TestWriteRequestID: a request_id names the request; the same one again
// is a duplicate, accepted once; without one, every call is new.
func TestWriteRequestID(t *testing.T) {
	f, cmds := withCommands(t)
	first := accepted(t, f.call(ToolPostComment, `{"text":"a","request_id":"retry-1"}`))
	again := accepted(t, f.call(ToolPostComment, `{"text":"a","request_id":"retry-1"}`))
	if first.RequestID != "retry-1" || first.Duplicate || !again.Duplicate {
		t.Errorf("first %+v, again %+v", first, again)
	}
	accepted(t, f.call(ToolPostComment, `{"text":"a"}`))
	accepted(t, f.call(ToolPostComment, `{"text":"a"}`))
	var keys []string
	for _, c := range cmds.accepted {
		keys = append(keys, c.Key)
	}
	if want := []string{"mcp-post_comment-retry-1", "mcp-post_comment-r1", "mcp-post_comment-r2"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("keys %v, want %v", keys, want)
	}
}

func TestRandomRequestID(t *testing.T) {
	id := RandomRequestID()
	if len(id) != 2*randomKeyBytes || !requestIDPattern.MatchString(id) {
		t.Errorf("id %q, want %d hex characters", id, 2*randomKeyBytes)
	}
}

// TestWriteToolsRefuseBadArguments: arguments the schema refuses are
// protocol errors, and nothing is queued.
func TestWriteToolsRefuseBadArguments(t *testing.T) {
	cases := []struct{ tool, args, msg string }{
		{ToolPostComment, `{"text":"  "}`, "text is required"},
		{ToolPostComment, `{"text":"` + strings.Repeat("a", event.MaxCommentText+1) + `"}`, "text is over 16384 bytes"},
		{ToolPostComment, `{"text":"a","task_id":8}`, `unknown field "task_id"`},
		{ToolPostComment, `{"text":"a","request_id":"a b"}`, "request_id must be 1 to 64 characters"},
		{ToolPostComment, `{"text":"a","request_id":"` + strings.Repeat("a", MaxRequestIDLength+1) + `"}`, "request_id must be 1 to 64"},
		{ToolCreateSubtask, `{"description":"d"}`, "title is required"},
		{ToolSetFlag, `{"flag":"local"}`, "value is required"},
		{ToolSetFlag, `{"flag":"urgent","value":true}`, `unknown flag "urgent"`},
		{ToolSetRelation, `{"kind":"related"}`, "other_task_id must be a positive Gordon task id"},
		{ToolSetRelation, `{"kind":"duplicates","other_task_id":11}`, `unknown relation kind "duplicates"`},
		{ToolSetRelation, `{"kind":"related","other_task_id":7}`, "a task cannot relate to itself"},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			f, cmds := withCommands(t)
			a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`)
			if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, c.msg) {
				t.Fatalf("error %+v, want invalid params naming %q", a.Error, c.msg)
			}
			if len(cmds.accepted) != 0 {
				t.Errorf("queued %+v, want nothing", cmds.accepted)
			}
		})
	}
}

// TestSetRelationScope: the other task must be in the own task's project
// or related to it; any other one is refused the same whether it exists.
func TestSetRelationScope(t *testing.T) {
	f, cmds := withCommands(t)
	for _, other := range []string{"12", "999"} {
		msg := f.callError(ToolSetRelation, `{"kind":"related","other_task_id":`+other+`}`)
		if msg != "task "+other+" is neither in your task's project nor related to it" {
			t.Errorf("other %s: %q", other, msg)
		}
	}
	// The parent, of the same project, and a related task of another one.
	f.store.relations[7] = append(f.store.relations[7], store.RelatedTask{Kind: store.RelatedRelated, ID: 12, Row: otherProjectRow})
	accepted(t, f.call(ToolSetRelation, `{"kind":"blocking","other_task_id":12}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Relation.Other != 2400 {
		t.Errorf("commands %+v, want the relation to 2400", cmds.accepted)
	}
	if want := []string{"set_relation/refused", "set_relation/refused", "set_relation/ok"}; !reflect.DeepEqual(f.observed, want) {
		t.Errorf("observed %v, want %v", f.observed, want)
	}
}

func TestWriteToolsUnavailable(t *testing.T) {
	f := newFixture(t) // no inbox
	if msg := f.callError(ToolPostComment, `{"text":"a"}`); msg != "write tools unavailable here" {
		t.Errorf("no inbox: %q", msg)
	}
	g, _ := withCommands(t)
	g.server.reads.Commands = &fakeCommands{err: errors.New("db down")}
	if msg := g.callError(ToolSetFlag, `{"flag":"local","value":true}`); msg != "inbox unavailable, retry later" {
		t.Errorf("inbox down: %q", msg)
	}
	lim, limCmds := withCommands(t)
	limCmds.err = fmt.Errorf("accept: %w", store.ErrAgentCommandLimit)
	if msg := lim.callError(ToolPostComment, `{"text":"a"}`); msg != "an agent command limit is reached, retry later" {
		t.Errorf("limit without its details: %q", msg)
	}
	limCmds.err = fmt.Errorf("accept: %w", &store.AgentLimitError{Budget: store.RunBudget,
		Limit: store.LimitCommandsPerTask, Max: store.MaxAgentCommandsPerTask, FreesAt: testFreesAt})
	if msg := lim.callError(ToolPostComment, `{"text":"b"}`); msg != "the agent limit of 120 writes per task "+
		"within 1h0m0s is reached; room frees up at 2026-12-20T15:04:05Z, retry then" {
		t.Errorf("limit: %q", msg)
	}
	if want := []string{ToolPostComment + "/" + ResultRefused, ToolPostComment + "/" + ResultRefused}; !reflect.DeepEqual(lim.observed, want) {
		t.Errorf("limit observed %v, want %v", lim.observed, want)
	}
	h, cmds := withCommands(t)
	h.store.idErr = map[int64]error{12: errors.New("db down")}
	if msg := h.callError(ToolSetRelation, `{"kind":"related","other_task_id":12}`); msg != "task row unavailable, retry later" {
		t.Errorf("other task's row down: %q", msg)
	}
	h.store.idErr = nil
	h.store.relErr = errors.New("db down")
	if msg := h.callError(ToolSetRelation, `{"kind":"related","other_task_id":12}`); msg != "task relations unavailable, retry later" {
		t.Errorf("relations down: %q", msg)
	}
	h.store.err = errors.New("db down")
	if msg := h.callError(ToolPostComment, `{"text":"a"}`); msg != "task row unavailable, retry later" {
		t.Errorf("rows down: %q", msg)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("queued %+v, want nothing", cmds.accepted)
	}
	if want := []string{ToolSetFlag + "/" + ResultUnavailable}; !reflect.DeepEqual(g.observed, want) {
		t.Errorf("observed %v, want %v", g.observed, want)
	}
}

// TestWriteWithoutGordonRow: a token whose task has no row yet writes
// nothing.
func TestWriteWithoutGordonRow(t *testing.T) {
	f, cmds := withCommands(t)
	delete(f.store.rows, ownTask)
	if msg := f.callError(ToolSetFlag, `{"flag":"local","value":true}`); !strings.HasPrefix(msg, "your task has no Gordon row yet") {
		t.Errorf("message %q", msg)
	}
	if len(cmds.accepted) != 0 {
		t.Errorf("queued %+v", cmds.accepted)
	}
}
