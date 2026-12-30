package store_test

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func webCommand(name event.CommandName, key string) event.Command {
	return event.Command{Key: event.WebKeyPrefix + key, Task: 101, Name: name}
}

// webCreate is the web app's create-task of key in project gordon.
func webCreate(key string) event.Command {
	return event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "T", Description: "d"}}
}

func TestWebCommandRefusesWhatTheWebAppNeverSends(t *testing.T) {
	comment := webCommand(event.CommandComment, "k")
	comment.Text = "x"
	unprefixed := webCommand(event.CommandStart, "k")
	unprefixed.Key = "k"
	chain := webCommand(event.CommandStart, "k")
	chain.Chain = 100
	unprefixedCreate := webCreate("k")
	unprefixedCreate.Key = "k"
	for name, c := range map[string]event.Command{"agent comment": comment, "unprefixed key": unprefixed, "chain": chain,
		"unprefixed create-task": unprefixedCreate} {
		if _, err := store.WebCommand(c, 0); !errors.Is(err, store.ErrNotWebCommand) {
			t.Errorf("WebCommand of a %s = %v, want ErrNotWebCommand", name, err)
		}
	}
	bad := webCommand(event.CommandStart, "a b")
	if _, err := store.WebCommand(bad, 0); !errors.Is(err, event.ErrMalformed) {
		t.Errorf("WebCommand with a bad key = %v, want ErrMalformed", err)
	}
}

func TestWebCommandIsARoutableCommand(t *testing.T) {
	c := webCommand(event.CommandClose, "k")
	d, err := store.WebCommand(c, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != event.SourceCommand || d.Kind != event.CommandTask || d.DeliveryKey != "command/task/101/web-k" ||
		d.RequestKey != d.DeliveryKey || !reflect.DeepEqual(d.Headers, map[string]string{event.WebCommandHeader: "close"}) {
		t.Fatalf("WebCommand = %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(*ev.Command, c) {
		t.Fatalf("Parse = %+v, %v; want command %+v", ev.Command, err, c)
	}
}

func TestWebCommandRecordsItsToken(t *testing.T) {
	c := webCommand(event.CommandCancel, "k")
	d, err := store.WebCommand(c, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{event.WebCommandHeader: "cancel", event.WebTokenHeader: "7"}
	if !reflect.DeepEqual(d.Headers, want) {
		t.Fatalf("headers %v, want %v", d.Headers, want)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(*ev.Command, c) {
		t.Fatalf("Parse = %+v, %v; want command %+v", ev.Command, err, c)
	}
}

func TestWebCreateTaskIsAProjectCommand(t *testing.T) {
	c := webCreate("k")
	d, err := store.WebCommand(c, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != event.CommandProject || d.DeliveryKey != "command/project/gordon/web-k" || d.RequestKey != d.DeliveryKey ||
		d.Scope != "" || !reflect.DeepEqual(d.Headers, map[string]string{event.WebCommandHeader: "create-task"}) {
		t.Fatalf("WebCommand = %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || ev.Kind != event.CommandProject || !reflect.DeepEqual(*ev.Command, c) {
		t.Fatalf("Parse = %+v, %v; want command %+v", ev, err, c)
	}
}

// ownerCommands are one web command of each owner command, with the
// arguments it needs.
func ownerCommands() []event.Command {
	start := webCommand(event.CommandStart, "start")
	start.Agent = "codex"
	rel := webCommand(event.CommandSetRelation, "rel")
	rel.Relation = &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 102}
	retract := webCommand(event.CommandRetract, "retract")
	retract.Message = 9001
	ask := webCommand(event.CommandAsk, "ask")
	ask.Text = "why?"
	fanOut := webCommand(event.CommandFanOut, "fan-out")
	fanOut.Text = "which way?"
	fix := webCommand(event.CommandSetFixSuggestions, "fix")
	fix.FixSuggestions = new(false)
	setAgent := webCommand(event.CommandSetAgent, "set-agent")
	setAgent.Agent = "claude-sonnet"
	reject := webCommand(event.CommandRejectSubtasks, "reject")
	reject.Proposals = []int64{1, 2}
	approve := webCommand(event.CommandApproveSubtasks, "approve")
	approve.Proposals = []int64{3}
	do := webCommand(event.CommandDo, "do")
	do.Text = "wrap the call"
	note := webCommand(event.CommandNote, "note")
	note.Text = "for the record"
	move := webCommand(event.CommandMove, "move")
	move.Project = "dummy"
	resources := webCommand(event.CommandSetResources, "resources")
	resources.Resources = &event.CommandResources{Cores: "cores-8"}
	account := webCommand(event.CommandSetAccount, "account")
	account.Account = new("primary")
	setMode := webCommand(event.CommandSetMode, "set-mode")
	setMode.Mode, setMode.OpsTarget = event.SetModeOps, "aws"
	cancelBuild := event.Command{Key: event.WebKeyPrefix + "cancel-build", Name: event.CommandCancelBuild, Build: "b-1"}
	approvePlan := webCommand(event.CommandApprovePlan, "approve-plan")
	approvePlan.Revision = 2
	keepPlan := webCommand(event.CommandKeepPlan, "keep-plan")
	keepPlan.Revision = 2
	planNow := webCommand(event.CommandPlanNow, "plan-now")
	planNow.Text = "keep the CLI in English"
	return []event.Command{do, note, start, webCommand(event.CommandCancel, "cancel"),
		webCommand(event.CommandRestart, "restart"), webCommand(event.CommandClose, "close"),
		webCommand(event.CommandComplete, "complete"),
		webCommand(event.CommandReReview, "rr"), webCommand(event.CommandMergeWhenGreen, "mwg"),
		webCommand(event.CommandCancelMergeWhenGreen, "cmwg"), webCommand(event.CommandMerge, "merge"), rel,
		webCommand(event.CommandRunSteps, "steps"), retract, ask, fanOut, fix, setAgent, resources, account, webCreate("create"),
		approve, reject, move, webCommand(event.CommandDelete, "delete"), cancelBuild, setMode, approvePlan, keepPlan,
		planNow, webCommand(event.CommandCancelPlanning, "cancel-planning"),
		webCommand(event.CommandRestartSession, "restart-session")}
}

// TestWebRoleStoresEveryWebCommand: each command of event.WebCommands
// passes the web role's insert check.
func TestWebRoleStoresEveryWebCommand(t *testing.T) {
	_, web, _ := webStore(t)
	cmds := ownerCommands()
	if len(cmds) != len(event.WebCommands) {
		t.Fatalf("%d commands, want one per web command %v", len(cmds), event.WebCommands)
	}
	for _, c := range cmds {
		if key, dup, err := web.AcceptWebCommand(ctx, c, 0); err != nil || dup || key != c.DeliveryKey() {
			t.Errorf("web AcceptWebCommand(%s) = %q, %v, %v; want %q stored", c.Name, key, dup, err, c.DeliveryKey())
		}
	}
}

func TestWebRoleStoresStartsAndCloses(t *testing.T) {
	owner, web, _ := webStore(t)
	for _, c := range []event.Command{webCommand(event.CommandStart, "s"), webCommand(event.CommandClose, "c")} {
		if key, dup, err := web.AcceptWebCommand(ctx, c, 0); err != nil || dup || key != c.DeliveryKey() {
			t.Fatalf("web AcceptWebCommand(%s) = %q, %v, %v; want %q stored", c.Name, key, dup, err, c.DeliveryKey())
		}
	}
	again := webCommand(event.CommandClose, "s")
	if key, dup, err := web.AcceptWebCommand(ctx, again, 0); err != nil || !dup || key != again.DeliveryKey() {
		t.Fatalf("web AcceptWebCommand of a sent key = %q, %v, %v; want a duplicate", key, dup, err)
	}
	items, err := owner.Claim(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	var got []event.Command
	for _, it := range items {
		var c event.Command
		if err := json.Unmarshal(it.Body, &c); err != nil {
			t.Fatal(err)
		}
		got = append(got, c)
	}
	want := []event.Command{webCommand(event.CommandStart, "s"), webCommand(event.CommandClose, "c")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inbox commands %+v, want %+v", got, want)
	}
}

func TestWebRoleStoresATokenCommandWithItsToken(t *testing.T) {
	owner, web, _ := webStore(t)
	c := webCommand(event.CommandCancel, "native")
	if _, dup, err := web.AcceptWebCommand(ctx, c, 7); err != nil || dup {
		t.Fatalf("web AcceptWebCommand with token 7 = %v, %v; want stored", dup, err)
	}
	items, err := owner.Claim(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Headers[event.WebTokenHeader] != "7" {
		t.Fatalf("inbox rows %+v, want the command with its token's id", items)
	}
}

// TestWebRoleStoresATokensSubtaskDecision: the owner's go on an agent's
// proposals sent with a token passes the web role's insert policy, keeps
// its token's id and parses as the owner's (neither an agent's nor
// Gordon's own row).
func TestWebRoleStoresATokensSubtaskDecision(t *testing.T) {
	owner, web, _ := webStore(t)
	c := webCommand(event.CommandApproveSubtasks, "native-go")
	c.Proposals = []int64{3}
	if _, dup, err := web.AcceptWebCommand(ctx, c, 7); err != nil || dup {
		t.Fatalf("web AcceptWebCommand(approve-subtasks) with token 7 = %v, %v; want stored", dup, err)
	}
	items, err := owner.Claim(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Headers[event.WebTokenHeader] != "7" {
		t.Fatalf("inbox rows %+v, want the approve with its token's id", items)
	}
	ev, err := event.Parse(event.Delivery{Source: event.SourceCommand, Headers: items[0].Headers, Body: items[0].Body})
	if err != nil || !reflect.DeepEqual(*ev.Command, c) {
		t.Fatalf("Parse = %+v, %v; want command %+v", ev.Command, err, c)
	}
}

// forgedWebRows are inbox rows the web role's insert policy refuses.
func forgedWebRows(t *testing.T) map[string]store.Delivery {
	t.Helper()
	start, err := store.WebCommand(webCommand(event.CommandStart, "k"), 0)
	if err != nil {
		t.Fatal(err)
	}
	with := func(edit func(*store.Delivery)) store.Delivery {
		d := start
		d.Headers = map[string]string{event.WebCommandHeader: "start"}
		edit(&d)
		return d
	}
	body := func(c event.Command) []byte {
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	comment := webCommand(event.CommandComment, "k")
	comment.Text = "x"
	chain := webCommand(event.CommandStart, "k")
	chain.Chain = 100
	create, err := store.WebCommand(webCreate("k"), 0)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]store.Delivery{
		"vikunja comment": delivery("forged-webhook"),
		"github source":   with(func(d *store.Delivery) { d.Source = event.SourceGitHub }),
		"unmarked start":  with(func(d *store.Delivery) { d.Headers = map[string]string{"X-Test": "1"} }),
		"agent comment":   with(func(d *store.Delivery) { d.Body = body(comment) }),
		"create as task":  with(func(d *store.Delivery) { d.Body = create.Body }),
		"start as create": with(func(d *store.Delivery) { d.Kind = event.CommandProject; d.DeliveryKey = "command/project/gordon/web-k" }),
		"unprefixed create": func() store.Delivery {
			d := create
			d.DeliveryKey = "command/project/gordon/k"
			return d
		}(),
		"create of another kind": func() store.Delivery {
			d := create
			d.Kind = event.CommandTask
			return d
		}(),
		"chained start":   with(func(d *store.Delivery) { d.Body = body(chain) }),
		"unprefixed key":  with(func(d *store.Delivery) { d.DeliveryKey = "command/task/101/k" }),
		"synthetic start": with(func(d *store.Delivery) { d.Headers[store.SyntheticHeader] = store.SyntheticStart }),
		"agent command":   with(func(d *store.Delivery) { d.Headers[event.AgentCommandHeader] = "1" }),
		"other kind":      with(func(d *store.Delivery) { d.Kind = event.TaskUpdated }),
	}
	maps.Copy(rows, forgedGlobalRows(t, start))
	return rows
}

// forgedGlobalRows are global inbox rows (a cancel-build's kind) the web role's insert policy refuses, start being a stored task
// command.
func forgedGlobalRows(t *testing.T, start store.Delivery) map[string]store.Delivery {
	t.Helper()
	cancel, err := store.WebCommand(event.Command{Key: event.WebKeyPrefix + "k", Name: event.CommandCancelBuild,
		Build: "b-1"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	edit := func(d store.Delivery, f func(*store.Delivery)) store.Delivery {
		d.Headers = maps.Clone(d.Headers)
		f(&d)
		return d
	}
	return map[string]store.Delivery{
		"unprefixed cancel-build": edit(cancel, func(d *store.Delivery) { d.DeliveryKey = "command/global/k" }),
		"cancel-build as task": edit(cancel, func(d *store.Delivery) {
			d.Kind, d.DeliveryKey = event.CommandTask, "command/task/101/"+event.WebKeyPrefix+"k"
		}),
		"task command as global": edit(start, func(d *store.Delivery) {
			d.Kind, d.DeliveryKey = event.CommandGlobal, "command/global/"+event.WebKeyPrefix+"k"
		}),
		"agent cancel-build": edit(cancel, func(d *store.Delivery) { d.Headers[event.AgentCommandHeader] = "1" }),
		// The retired taskless chat: the web app no longer stores one.
		"chat": edit(cancel, func(d *store.Delivery) {
			d.Body = []byte(`{"key":"` + event.WebKeyPrefix + `k","command":"chat","text":"what changed?"}`)
		}),
	}
}

// assertWebRestricted fails unless every forged row the web role
// inserts is refused.
func assertWebRestricted(t *testing.T, dbURL, web string) {
	t.Helper()
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for name, d := range forgedWebRows(t) {
		if _, err := ws.Enqueue(ctx, []store.Delivery{d}); !denied(err) {
			t.Errorf("web %s insert of a %s row = %v, want permission denied", web, name, err)
		}
	}
}

func TestWebRoleInsertsOnlyWebCommands(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	assertWebRestricted(t, dbURL, name)
}

// TestGrantWithoutAWebRoleKeepsTheWebInsertPolicy: a later Grant
// without GORDON_WEB_ROLE leaves the web role's insert check in place.
func TestGrantWithoutAWebRoleKeepsTheWebInsertPolicy(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	web, worker := role(t, dbURL), role(t, dbURL)
	for _, r := range []store.Roles{{Web: web}, {Worker: worker}, {}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	assertWebRestricted(t, dbURL, web)
	assertWorkerRestricted(t, dbURL, worker)
}

// TestGrantWorkerRoleReusedAsWebStoresCommands: a former worker granted
// the web mode leaves the worker insert policy, so its web commands are
// not refused by both checks at once.
func TestGrantWorkerRoleReusedAsWebStoresCommands(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	for _, r := range []store.Roles{{Worker: reused}, {Web: reused}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, dup, err := ws.AcceptWebCommand(ctx, webCommand(event.CommandStart, "k"), 0); err != nil || dup {
		t.Fatalf("former worker's AcceptWebCommand = %v, %v; want a new row", dup, err)
	}
	assertWebRestricted(t, dbURL, reused)
}

// TestGrantWebRoleReusedAsWorkerQueuesSyntheticDeliveries: a former web
// role granted the worker mode leaves the web insert policy, so its
// synthetic deliveries are not refused by both checks at once.
func TestGrantWebRoleReusedAsWorkerQueuesSyntheticDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	for _, r := range []store.Roles{{Web: reused}, {Worker: reused}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	syn, err := store.TaskUpdate(7, 3, event.Synthetic{Reconcile: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{syn}); err != nil || n != 1 {
		t.Fatalf("former web role's synthetic Enqueue = %d, %v; want 1 stored", n, err)
	}
	assertWorkerRestricted(t, dbURL, reused)
}
