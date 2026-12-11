package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

var (
	snapAt    = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	buildAt   = time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	fonderieD = time.Date(2026, 12, 9, 9, 30, 0, 0, time.UTC)
)

// fakeFonderie is a graph.Fonderie answering state, each of states on
// Watch, then closing it, and cancel to every cancel, recording its
// arguments.
type fakeFonderie struct {
	state   fonderie.State
	states  []fonderie.State
	cancel  fonderie.CancelResult
	err     error
	cancels []string // "id as actor"
}

func (f *fakeFonderie) State(context.Context) fonderie.State { return f.state }

func (f *fakeFonderie) Watch(context.Context) <-chan fonderie.State {
	out := make(chan fonderie.State, len(f.states))
	for _, st := range f.states {
		out <- st
	}
	close(out)
	return out
}

func (f *fakeFonderie) Cancel(_ context.Context, id, actor string) (fonderie.CancelResult, error) {
	f.cancels = append(f.cancels, id+" as "+actor)
	return f.cancel, f.err
}

// fullSnapshot has a queue with a running build carrying every field, a
// pending and a finished one, an idle queue, and two builders.
func fullSnapshot() *fonderie.Snapshot {
	started := buildAt.Add(time.Minute)
	running := fonderie.Build{ID: "b-1", Image: "puckdb", Environment: "hollingsworth", Kind: "branch-head",
		Ref: "main", Branch: "main", SHA: "abc", State: "running", Reason: "quiet window", RequestedBy: "eric",
		Source: "push", Attempt: 2, TaskName: "img-puckdb-b-1", CreatedAt: buildAt, NotBefore: &started,
		FirstSeenAt: &buildAt, StartedAt: &started, FinishedAt: &started, CancelledBy: "eric",
		MergedIDs: []string{"b-0"}, Result: json.RawMessage(`{"status":"published"}`)}
	bare := fonderie.Build{ID: "b-2", Image: "puckdb", Environment: "hollingsworth", Kind: "manual", Ref: "v1",
		State: "queued", RequestedBy: "eric", Source: "api", Attempt: 1, CreatedAt: buildAt}
	return &fonderie.Snapshot{GeneratedAt: snapAt,
		Builders: []fonderie.Builder{
			{Platform: "linux/amd64", Address: "tcp://a:1234", State: "healthy", Workers: 1, CheckedAt: snapAt, Since: buildAt},
			{Platform: "linux/arm64", Address: "tcp://b:1234", State: "unreachable", CheckedAt: snapAt, Since: buildAt,
				Error: "timeout"}},
		Queues: []fonderie.Queue{
			{Image: "puckdb", Environment: "hollingsworth", Running: &running, Pending: []fonderie.Build{bare},
				Finished: []fonderie.Build{bare}},
			{Image: "vigie", Environment: "hollingsworth", Pending: []fonderie.Build{}, Finished: []fonderie.Build{}}}}
}

const (
	buildFields = `id image environment kind ref branch sha state reason requestedBy source attempt taskName
		createdAt notBefore firstSeenAt startedAt finishedAt cancelledBy mergedIds result`
	buildsFields = `status downSince snapshot { generatedAt
		builders { platform address state workers checkedAt since error }
		queues { image environment running { ` + buildFields + ` } pending { id branch mergedIds result }
		finished { id } } }`
	fullRunning = `{"id":"b-1","image":"puckdb","environment":"hollingsworth","kind":"branch-head","ref":"main",
		"branch":"main","sha":"abc","state":"running","reason":"quiet window","requestedBy":"eric","source":"push",
		"attempt":2,"taskName":"img-puckdb-b-1","createdAt":"2026-12-09T08:00:00Z","notBefore":"2026-12-09T08:01:00Z",
		"firstSeenAt":"2026-12-09T08:00:00Z","startedAt":"2026-12-09T08:01:00Z","finishedAt":"2026-12-09T08:01:00Z",
		"cancelledBy":"eric","mergedIds":["b-0"],"result":"{\"status\":\"published\"}"}`
	fullSnapshotJSON = `{"generatedAt":"2026-12-09T09:00:00Z","builders":[
		{"platform":"linux/amd64","address":"tcp://a:1234","state":"healthy","workers":1,
		 "checkedAt":"2026-12-09T09:00:00Z","since":"2026-12-09T08:00:00Z","error":null},
		{"platform":"linux/arm64","address":"tcp://b:1234","state":"unreachable","workers":0,
		 "checkedAt":"2026-12-09T09:00:00Z","since":"2026-12-09T08:00:00Z","error":"timeout"}],
		"queues":[{"image":"puckdb","environment":"hollingsworth","running":` + fullRunning + `,
		"pending":[{"id":"b-2","branch":null,"mergedIds":[],"result":null}],"finished":[{"id":"b-2"}]},
		{"image":"vigie","environment":"hollingsworth","running":null,"pending":[],"finished":[]}]}`
)

func buildsResolver(f graph.Fonderie) *graph.Resolver {
	return &graph.Resolver{Store: nil, Routing: testRouting(), Owner: "eric", Fonderie: f}
}

func TestBuildsOffWithoutFonderie(t *testing.T) {
	a := runCaller(t, buildsResolver(nil), browser, `{ builds { `+buildsFields+` } }`)
	wantData(t, a, `{"builds":{"status":"OFF","downSince":null,"snapshot":null}}`)
}

func TestBuildsAnswersTheSnapshot(t *testing.T) {
	f := &fakeFonderie{state: fonderie.State{Status: fonderie.Up, Snapshot: fullSnapshot()}}
	a := runCaller(t, buildsResolver(f), browser, `{ builds { `+buildsFields+` } }`)
	wantData(t, a, `{"builds":{"status":"UP","downSince":null,"snapshot":`+fullSnapshotJSON+`}}`)
}

func TestBuildsSaysDownKeepingTheLastSnapshot(t *testing.T) {
	snap := &fonderie.Snapshot{GeneratedAt: snapAt, Queues: []fonderie.Queue{}}
	f := &fakeFonderie{state: fonderie.State{Status: fonderie.Down, Snapshot: snap, DownSince: fonderieD}}
	a := runCaller(t, buildsResolver(f), native, `{ builds { status downSince snapshot { generatedAt builders { platform } queues { image } } } }`)
	wantData(t, a, `{"builds":{"status":"DOWN","downSince":"2026-12-09T09:30:00Z",
		"snapshot":{"generatedAt":"2026-12-09T09:00:00Z","builders":null,"queues":[]}}}`)
}

func TestBuildsKeepsAnEmptyBuildersList(t *testing.T) {
	snap := &fonderie.Snapshot{GeneratedAt: snapAt, Builders: []fonderie.Builder{}, Queues: []fonderie.Queue{}}
	f := &fakeFonderie{state: fonderie.State{Status: fonderie.Up, Snapshot: snap}}
	a := runCaller(t, buildsResolver(f), browser, `{ builds { snapshot { builders { platform } } } }`)
	wantData(t, a, `{"builds":{"snapshot":{"builders":[]}}}`)
}

func TestBuildsConnecting(t *testing.T) {
	f := &fakeFonderie{state: fonderie.State{Status: fonderie.Connecting}}
	a := runCaller(t, buildsResolver(f), browser, `{ builds { status downSince snapshot { generatedAt } } }`)
	wantData(t, a, `{"builds":{"status":"CONNECTING","downSince":null,"snapshot":null}}`)
}

// subscribe runs the builds subscription over server-sent events until
// it completes, and returns its events' data.
func subscribe(t *testing.T, r *graph.Resolver) []string {
	t.Helper()
	srv := handler.New(graph.NewExecutableSchema(graph.NewConfig(r)))
	srv.AddTransport(transport.SSE{})
	body, _ := json.Marshal(map[string]string{"query": `subscription { builds { status downSince snapshot { generatedAt } } }`})
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req = req.WithContext(graph.WithCaller(req.Context(), browser))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var data []string
	for frame := range strings.SplitSeq(rec.Body.String(), "\n\n") {
		switch {
		case strings.HasPrefix(frame, "event: next\ndata: "):
			data = append(data, strings.TrimPrefix(frame, "event: next\ndata: "))
		case frame == "event: complete":
			data = append(data, "complete")
		}
	}
	return data
}

func TestBuildsSubscriptionCarriesEachStateAndTheDownEvent(t *testing.T) {
	snap := &fonderie.Snapshot{GeneratedAt: snapAt, Queues: []fonderie.Queue{}}
	f := &fakeFonderie{states: []fonderie.State{{Status: fonderie.Connecting}, {Status: fonderie.Up, Snapshot: snap},
		{Status: fonderie.Down, Snapshot: snap, DownSince: fonderieD}}}
	got := subscribe(t, buildsResolver(f))
	want := []string{
		`{"data":{"builds":{"status":"CONNECTING","downSince":null,"snapshot":null}}}`,
		`{"data":{"builds":{"status":"UP","downSince":null,"snapshot":{"generatedAt":"2026-12-09T09:00:00Z"}}}}`,
		`{"data":{"builds":{"status":"DOWN","downSince":"2026-12-09T09:30:00Z","snapshot":{"generatedAt":"2026-12-09T09:00:00Z"}}}}`,
		"complete",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBuildsSubscriptionOffAnswersOnce(t *testing.T) {
	got := subscribe(t, buildsResolver(nil))
	want := []string{`{"data":{"builds":{"status":"OFF","downSince":null,"snapshot":null}}}`, "complete"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events %q, want %q", got, want)
	}
}

const cancelFields = `outcome build { id state cancelledBy } message problems state`

func TestCancelBuildOutcomes(t *testing.T) {
	cancelled := &fonderie.Build{ID: "b-1", State: "cancelled", CancelledBy: "eric", CreatedAt: buildAt}
	for _, tc := range []struct {
		name   string
		result fonderie.CancelResult
		want   string
	}{
		{"cancelled", fonderie.CancelResult{Outcome: fonderie.Cancelled, Build: cancelled},
			`{"outcome":"CANCELLED","build":{"id":"b-1","state":"cancelled","cancelledBy":"eric"},"message":null,"problems":[],"state":null}`},
		{"invalid", fonderie.CancelResult{Outcome: fonderie.Invalid, Problems: []string{"X-Fonderie-Actor: too long"}},
			`{"outcome":"INVALID","build":null,"message":null,"problems":["X-Fonderie-Actor: too long"],"state":null}`},
		{"not found", fonderie.CancelResult{Outcome: fonderie.NotFound, Message: "build not found"},
			`{"outcome":"NOT_FOUND","build":null,"message":"build not found","problems":[],"state":null}`},
		{"not cancellable", fonderie.CancelResult{Outcome: fonderie.NotCancellable, Message: "not cancellable", State: "succeeded"},
			`{"outcome":"NOT_CANCELLABLE","build":null,"message":"not cancellable","problems":[],"state":"succeeded"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFonderie{cancel: tc.result}
			a := runCaller(t, buildsResolver(f), browser, `mutation { cancelBuild(id: "b-1") { `+cancelFields+` } }`)
			wantData(t, a, `{"cancelBuild":`+tc.want+`}`)
			if len(f.cancels) != 1 || f.cancels[0] != "b-1 as eric" {
				t.Errorf("cancels %q, want b-1 as eric", f.cancels)
			}
		})
	}
}

func TestCancelBuildRefusals(t *testing.T) {
	long := strings.Repeat("a", graph.MaxBuildIDBytes+1)
	for _, tc := range []struct {
		name   string
		f      *fakeFonderie
		caller graph.Caller
		id     string
		want   string
	}{
		{"off", nil, browser, "b-1", graph.ErrBuildsOff.Error()},
		{"token caller", &fakeFonderie{}, native, "b-1", graph.ErrForwardAuthOnly.Error()},
		{"empty id", &fakeFonderie{}, browser, "", graph.ErrBadBuildID.Error()},
		{"long id", &fakeFonderie{}, browser, long, graph.ErrBadBuildID.Error()},
		{"unavailable", &fakeFonderie{err: errors.Join(fonderie.ErrUnavailable, errors.New("dial"))}, browser, "b-1",
			"fonderie unavailable\ndial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f graph.Fonderie
			if tc.f != nil {
				f = tc.f
			}
			a := runCaller(t, buildsResolver(f), tc.caller, `mutation { cancelBuild(id: "`+tc.id+`") { outcome } }`)
			wantError(t, a, tc.want, `null`)
			if tc.f != nil && tc.want != "fonderie unavailable\ndial" && len(tc.f.cancels) != 0 {
				t.Errorf("fonderie called: %q", tc.f.cancels)
			}
		})
	}
}

func TestCancelBuildTakesAnIDOfTheMaximumLength(t *testing.T) {
	id := strings.Repeat("a", graph.MaxBuildIDBytes)
	f := &fakeFonderie{cancel: fonderie.CancelResult{Outcome: fonderie.NotFound, Message: "build not found"}}
	a := runCaller(t, buildsResolver(f), browser, `mutation { cancelBuild(id: "`+id+`") { outcome } }`)
	wantData(t, a, `{"cancelBuild":{"outcome":"NOT_FOUND"}}`)
	if len(f.cancels) != 1 || f.cancels[0] != id+" as eric" {
		t.Errorf("cancels %q, want the %d-byte id as eric", f.cancels, graph.MaxBuildIDBytes)
	}
}

func TestCancelBuildWeighsAsACommand(t *testing.T) {
	c := graph.NewConfig(buildsResolver(nil))
	if got := c.Complexity.Mutation.CancelBuild(1, "b-1"); got != 1+graph.CommandCost {
		t.Errorf("cancelBuild weighs %d, want %d", got, 1+graph.CommandCost)
	}
}

// buildStreamStore holds the stream of build Task img-puckdb-b-1.
func buildStreamStore() *graphtest.Store {
	return &graphtest.Store{BuildStreams: map[string]store.RunStreamView{"img-puckdb-b-1": {
		TaskUID: "cc", RunName: "img-puckdb-b-1", Run: json.RawMessage(`{"runner":"opencode"}`),
		Attempts: []store.RunAttempt{{ID: "a1", Body: json.RawMessage(`{"id":"a1"}`)}}, Events: 3, Dropped: 1,
		SourceDropped: 2, CreatedAt: buildAt, UpdatedAt: snapAt}}}
}

func TestBuildOutputAnswersTheStoredStream(t *testing.T) {
	a := run(t, buildStreamStore(), `{ buildOutput(taskName: "img-puckdb-b-1") {
		taskUid runName run attempts events dropped sourceDropped ended createdAt updatedAt } }`)
	wantData(t, a, `{"buildOutput":{"taskUid":"cc","runName":"img-puckdb-b-1","run":"{\"runner\":\"opencode\"}",
		"attempts":["{\"id\":\"a1\"}"],"events":3,"dropped":1,"sourceDropped":2,"ended":"",
		"createdAt":"2026-12-09T08:00:00Z","updatedAt":"2026-12-09T09:00:00Z"}}`)
}

func TestBuildOutputIsNullWithoutAStream(t *testing.T) {
	wantData(t, run(t, buildStreamStore(), `{ buildOutput(taskName: "img-puckdb-b-2") { taskUid } }`),
		`{"buildOutput":null}`)
}

func TestBuildOutputRefusesABadTaskName(t *testing.T) {
	for _, name := range []string{"", strings.Repeat("a", graph.MaxTaskNameBytes+1)} {
		a := run(t, buildStreamStore(), `{ buildOutput(taskName: "`+name+`") { taskUid } }`)
		wantError(t, a, graph.ErrBadTaskName.Error(), `{"buildOutput":null}`)
	}
	wantData(t, run(t, buildStreamStore(), `{ buildOutput(taskName: "`+strings.Repeat("a", graph.MaxTaskNameBytes)+
		`") { taskUid } }`), `{"buildOutput":null}`)
}

func TestBuildOutputFailsWithTheStore(t *testing.T) {
	s := buildStreamStore()
	s.Fail = map[string]error{"BuildRunStream": errors.New("connection refused")}
	wantError(t, run(t, s, `{ buildOutput(taskName: "img-puckdb-b-1") { taskUid } }`), "connection refused",
		`{"buildOutput":null}`)
}
