package graph_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/sperano/gordon/internal/buildqueue"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

var (
	snapAt  = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	buildAt = time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
)

// fullBuilds are a running build of puckdb carrying every field, a
// queued and a finished one, a finished build of vigie, and two
// builders.
func fullBuilds() *graphtest.Store {
	started := buildAt.Add(time.Minute)
	running := store.ImageBuild{ID: "b-1", Image: "puckdb", Environment: "hollingsworth",
		Artifact: store.BuildArtifactTestFlight, Kind: store.BuildBranchHead,
		Ref: "main", Branch: "main", SHA: "abc", State: store.BuildRunning, Reason: "quiet window", RequestedBy: "eric",
		Source: store.BuildSourcePush, Attempt: 2, TaskName: "img-puckdb-b-1", CreatedAt: buildAt, NotBefore: &started,
		FirstSeenAt: &buildAt, StartedAt: &started, FinishedAt: &started, CancelledBy: "eric",
		MergedIDs: []string{"b-0"}, Result: json.RawMessage(`{"status":"published"}`)}
	queued := store.ImageBuild{ID: "b-2", Image: "puckdb", Environment: "hollingsworth", Kind: store.BuildManual,
		Ref: "v1", State: store.BuildQueued, RequestedBy: "eric", Source: store.BuildSourceAPI, Attempt: 1,
		CreatedAt: buildAt.Add(time.Second)}
	done := queued
	done.ID, done.State, done.FinishedAt = "b-0", store.BuildSucceeded, &started
	vigie := done
	vigie.ID, vigie.Image = "v-1", "vigie"
	return &graphtest.Store{Builds: []store.ImageBuild{vigie, queued, done, running},
		Builders: []store.BuilderProbe{
			{Platform: "linux/amd64", Address: "tcp://a:1234", State: "healthy", Workers: 1, CheckedAt: snapAt, Since: buildAt},
			{Platform: "linux/arm64", Address: "tcp://b:1234", State: "unreachable", CheckedAt: snapAt, Since: buildAt,
				Error: "timeout"}}}
}

const (
	buildFields = `id image environment artifact kind ref branch sha state reason requestedBy source attempt taskName
		createdAt notBefore firstSeenAt startedAt finishedAt cancelledBy mergedIds result`
	buildsFields = `snapshot { generatedAt
		builders { platform address state workers checkedAt since error }
		queues { image environment running { ` + buildFields + ` } pending { id branch mergedIds result }
		finished { id } } }`
	fullRunning = `{"id":"b-1","image":"puckdb","environment":"hollingsworth","artifact":"testflight",
		"kind":"branch-head","ref":"main",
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
		"pending":[{"id":"b-2","branch":null,"mergedIds":[],"result":null}],"finished":[{"id":"b-0"}]},
		{"image":"vigie","environment":"hollingsworth","running":null,"pending":[],"finished":[{"id":"v-1"}]}]}`
)

// buildsResolver reads s at snapAt, ticking the subscription on ticks.
func buildsResolver(s graph.Store, ticks chan time.Time) *graph.Resolver {
	return tickedResolver(s, ticks, nil)
}

// tickedResolver is buildsResolver closing stopped (when not nil) once
// the subscription stopped its ticker: its goroutine is then done.
func tickedResolver(s graph.Store, ticks chan time.Time, stopped chan struct{}) *graph.Resolver {
	return &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric", Now: func() time.Time { return snapAt },
		BuildsTicker: func() (<-chan time.Time, func()) {
			return ticks, func() {
				if stopped != nil {
					close(stopped)
				}
			}
		}}
}

func TestFinishedPerKeyIsTheSchedulers(t *testing.T) {
	if graph.FinishedPerKey != buildqueue.FinishedPerKey {
		t.Fatalf("FinishedPerKey = %d, want buildqueue's %d", graph.FinishedPerKey, buildqueue.FinishedPerKey)
	}
}

// TestBuildsAnswersTheStoredQueues: one queue per key holding builds,
// sorted, its running, pending and finished builds; an API token may
// read them.
func TestBuildsAnswersTheStoredQueues(t *testing.T) {
	for name, c := range map[string]graph.Caller{"browser": browser, "token": native} {
		t.Run(name, func(t *testing.T) {
			s := fullBuilds()
			wantData(t, runCaller(t, buildsResolver(s, nil), c, `{ builds { `+buildsFields+` } }`),
				`{"builds":{"snapshot":`+fullSnapshotJSON+`}}`)
		})
	}
}

// TestBuildsShowsEachKeysLatestFinished: a queue shows FinishedPerKey
// finished builds, the newest first.
func TestBuildsShowsEachKeysLatestFinished(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.FinishedPerKey + 1 {
		at := buildAt.Add(time.Duration(i) * time.Minute)
		s.Builds = append(s.Builds, store.ImageBuild{ID: "b-" + string(rune('a'+i)), Image: "app", Environment: "lab",
			State: store.BuildFailed, CreatedAt: at, FinishedAt: &at})
	}
	a := runResolver(t, buildsResolver(s, nil), `{ builds { snapshot { queues { finished { id } } } } }`)
	var got struct {
		Builds struct {
			Snapshot struct {
				Queues []struct{ Finished []struct{ ID string } }
			}
		}
	}
	if err := json.Unmarshal(a.Data, &got); err != nil || len(got.Builds.Snapshot.Queues) != 1 {
		t.Fatalf("answer %s, %v", a.Data, err)
	}
	var ids []string
	for _, b := range got.Builds.Snapshot.Queues[0].Finished {
		ids = append(ids, b.ID)
	}
	want := []string{"b-k", "b-j", "b-i", "b-h", "b-g", "b-f", "b-e", "b-d", "b-c", "b-b"}
	if !slices.Equal(ids, want) {
		t.Fatalf("finished %v, want the %d newest %v", ids, graph.FinishedPerKey, want)
	}
}

// TestBuildsShowEachBuildsNode: a running, pending or finished build
// shows the node its Task ran on; one whose node is unknown, or without
// a Task, shows null, and so does build(id), which does not read the
// nodes.
func TestBuildsShowEachBuildsNode(t *testing.T) {
	s := fullBuilds()
	for i := range s.Builds {
		switch s.Builds[i].ID {
		case "b-0":
			s.Builds[i].TaskName = "img-puckdb-b-0"
		case "v-1":
			s.Builds[i].TaskName = "img-vigie-v-1"
		}
	}
	scheduled := store.ImageBuild{ID: "b-3", Image: "puckdb", Environment: "hollingsworth", Kind: store.BuildManual,
		Ref: "v2", State: store.BuildQueued, Attempt: 1, TaskName: "img-puckdb-b-3", CreatedAt: buildAt.Add(2 * time.Second)}
	s.Builds = append(s.Builds, scheduled)
	s.BuildNodes = map[string]string{"img-puckdb-b-1": "rpi-3", "img-puckdb-b-0": "rpi-5", "img-puckdb-b-3": "rpi-4",
		"img-other": "rpi-9"}
	r := buildsResolver(s, nil)
	wantData(t, runResolver(t, r, `{ builds { snapshot { queues { running { id node } pending { id node }
		finished { id node } } } } }`),
		`{"builds":{"snapshot":{"queues":[{"running":{"id":"b-1","node":"rpi-3"},
		"pending":[{"id":"b-2","node":null},{"id":"b-3","node":"rpi-4"}],"finished":[{"id":"b-0","node":"rpi-5"}]},
		{"running":null,"pending":[],"finished":[{"id":"v-1","node":null}]}]}}}`)
	wantData(t, runResolver(t, r, `{ build(id: "b-1") { id node } }`), `{"build":{"id":"b-1","node":null}}`)
}

func TestBuildsEmpty(t *testing.T) {
	wantData(t, runResolver(t, buildsResolver(&graphtest.Store{}, nil), `{ builds { snapshot { generatedAt builders { platform } queues { image } } } }`),
		`{"builds":{"snapshot":{"generatedAt":"2026-12-09T09:00:00Z","builders":[],"queues":[]}}}`)
}

func TestBuildsFailsWithTheStore(t *testing.T) {
	s := fullBuilds()
	s.Fail = map[string]error{"BuildsView": errors.New("connection refused")}
	wantError(t, runResolver(t, buildsResolver(s, nil), `{ builds { snapshot { generatedAt } } }`), "connection refused", `null`)
}

// TestBuildByID: a build by its id or by a request id it absorbed, for
// the browser and an API token (the laptop CLI); null for an unknown id.
func TestBuildByID(t *testing.T) {
	for _, c := range []graph.Caller{browser, native} {
		r := buildsResolver(fullBuilds(), nil)
		wantData(t, runCaller(t, r, c, `{ build(id: "b-1") { `+buildFields+` } }`), `{"build":`+fullRunning+`}`)
		wantData(t, runCaller(t, r, c, `{ own: build(id: "b-0") { id state } none: build(id: "b-9") { id } }`),
			`{"own":{"id":"b-0","state":"succeeded"},"none":null}`)
	}
	s := fullBuilds()
	s.Builds = slices.DeleteFunc(s.Builds, func(b store.ImageBuild) bool { return b.ID == "b-0" })
	wantData(t, runResolver(t, buildsResolver(s, nil), `{ merged: build(id: "b-0") { id state } }`),
		`{"merged":{"id":"b-1","state":"running"}}`)
}

// TestBuildByAbsorbedIDIsTheOldestMerging: of two builds that merged a
// request id, build(id) answers the one created first, whatever their
// stored order.
func TestBuildByAbsorbedIDIsTheOldestMerging(t *testing.T) {
	older := store.ImageBuild{ID: "b-2", Image: "app", Environment: "lab", State: store.BuildSucceeded,
		CreatedAt: buildAt, MergedIDs: []string{"b-0"}}
	newer := older
	newer.ID, newer.State, newer.CreatedAt = "b-1", store.BuildRunning, buildAt.Add(time.Second)
	tied := older
	tied.ID = "b-3"
	s := &graphtest.Store{Builds: []store.ImageBuild{newer, tied, older}}
	wantData(t, runResolver(t, buildsResolver(s, nil), `{ build(id: "b-0") { id state } }`),
		`{"build":{"id":"b-2","state":"succeeded"}}`)
}

func TestBuildRefusals(t *testing.T) {
	for _, id := range []string{"", "B-1", "-b", strings.Repeat("a", store.MaxBuildIDLength+1)} {
		s := fullBuilds()
		wantError(t, runResolver(t, buildsResolver(s, nil), `{ build(id: "`+id+`") { id } }`), graph.ErrBadBuildID.Error(),
			`{"build":null}`)
		if n := s.Reads["ImageBuild"]; n != 0 {
			t.Errorf("id %q: store read %d times, want 0", id, n)
		}
	}
	s := fullBuilds()
	s.Fail = map[string]error{"ImageBuild": errors.New("connection refused")}
	wantError(t, runResolver(t, buildsResolver(s, nil), `{ build(id: "b-1") { id } }`), "connection refused", `{"build":null}`)
}

// subscription runs the builds subscription over server-sent events
// with r, calling run (given the request's cancel) meanwhile, and
// returns its events' data once the stream ended.
func subscription(t *testing.T, r *graph.Resolver, run func(cancel func())) []string {
	t.Helper()
	srv := handler.New(graph.NewExecutableSchema(graph.NewConfig(r)))
	srv.AddTransport(transport.SSE{})
	body, _ := json.Marshal(map[string]string{"query": `subscription { builds { snapshot { queues { image pending { id } } } } }`})
	ctx, cancel := context.WithCancel(graph.WithCaller(context.Background(), browser))
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.ServeHTTP(rec, req)
	}()
	run(cancel)
	<-done
	var data []string
	for frame := range strings.SplitSeq(rec.Body.String(), "\n\n") {
		if d, ok := strings.CutPrefix(frame, "event: next\ndata: "); ok {
			data = append(data, d)
		}
	}
	return data
}

// pendingIDs are the ids of b's one queue's pending builds.
func pendingIDs(t *testing.T, b *graph.Builds) []string {
	t.Helper()
	if len(b.Snapshot.Queues) != 1 {
		t.Fatalf("queues %+v, want one", b.Snapshot.Queues)
	}
	var out []string
	for _, p := range b.Snapshot.Queues[0].Pending {
		out = append(out, p.ID)
	}
	return out
}

// TestBuildsSubscriptionAnswersEachChange: the builds now, then at each
// tick only when they changed, until the client leaves; a failed read
// in between is skipped. The clock moves on each read, so an unchanged
// answer differs only in when it was read. A tick is taken only once the
// previous one's read is over, so each send below waits for the one
// before.
func TestBuildsSubscriptionAnswersEachChange(t *testing.T) {
	s := &graphtest.Store{Builds: []store.ImageBuild{{ID: "b-1", Image: "app", Environment: "lab",
		State: store.BuildQueued, CreatedAt: buildAt}}}
	ticks, stopped := make(chan time.Time), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := tickedResolver(s, ticks, stopped)
	var reads atomic.Int64
	r.Now = func() time.Time { return snapAt.Add(time.Duration(reads.Add(1)) * time.Second) }
	out, err := r.WatchBuilds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := pendingIDs(t, <-out); !slices.Equal(got, []string{"b-1"}) {
		t.Fatalf("first answer %v, want b-1", got)
	}
	ticks <- snapAt // unchanged: nothing sent
	s.Lock()
	s.Builds = append(s.Builds, store.ImageBuild{ID: "b-2", Image: "app", Environment: "lab",
		State: store.BuildQueued, CreatedAt: buildAt.Add(time.Second)})
	s.Fail = map[string]error{"BuildsView": errors.New("connection refused")}
	s.Unlock()
	ticks <- snapAt // failed: skipped
	s.Lock()
	s.Fail = nil
	s.Unlock()
	ticks <- snapAt // changed: sent
	if got := pendingIDs(t, <-out); !slices.Equal(got, []string{"b-1", "b-2"}) {
		t.Fatalf("answer after the change %v, want b-1 and b-2", got)
	}
	ticks <- snapAt // unchanged again: nothing sent
	cancel()
	<-stopped
	if b, open := <-out; open {
		t.Fatalf("answer %+v after the client left, want the channel closed", b)
	}
	s.Lock()
	defer s.Unlock()
	if n := s.Reads["BuildsView"]; n != 5 {
		t.Errorf("BuildsView read %d times, want the first and one per tick", n)
	}
}

// TestBuildsSubscriptionStopsWhileItsAnswerWaits: a client gone while a
// changed answer waits to be taken ends the subscription.
func TestBuildsSubscriptionStopsWhileItsAnswerWaits(t *testing.T) {
	s := &graphtest.Store{}
	ticks, stopped := make(chan time.Time), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := tickedResolver(s, ticks, stopped).WatchBuilds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.Lock()
	s.Builds = []store.ImageBuild{{ID: "b-1", Image: "app", Environment: "lab", State: store.BuildQueued}}
	s.Unlock()
	ticks <- snapAt // changed, but the first answer is still untaken: the send waits
	cancel()
	<-stopped
	if b := <-out; len(b.Snapshot.Queues) != 0 {
		t.Fatalf("first answer %+v, want the empty builds", b)
	}
	if _, open := <-out; open {
		t.Fatal("the changed answer was sent after the client left")
	}
}

// TestBuildsSubscriptionFailsWithItsFirstRead: no stream without a
// first answer.
func TestBuildsSubscriptionFailsWithItsFirstRead(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"BuildsView": errors.New("connection refused")}}
	got := subscription(t, buildsResolver(s, make(chan time.Time)), func(func()) {})
	if len(got) != 1 || !strings.Contains(got[0], `"message":"connection refused"`) {
		t.Fatalf("events %q, want the read's error", got)
	}
}

// TestCancelBuildStoresACommand: cancelBuild stores the owner's
// cancel-build under the web key, with the token it was sent with; the
// same key again is a duplicate.
func TestCancelBuildStoresACommand(t *testing.T) {
	s := &graphtest.Store{}
	r := buildsResolver(s, nil)
	wantData(t, runCaller(t, r, browser, `mutation { cancelBuild(id: "b-1", key: "k") { build duplicate } }`),
		`{"cancelBuild":{"build":"b-1","duplicate":false}}`)
	wantData(t, runCaller(t, r, native, `mutation { cancelBuild(id: "b-1", key: "k") { build duplicate } }`),
		`{"cancelBuild":{"build":"b-1","duplicate":true}}`)
	wantData(t, runCaller(t, r, native, `mutation { cancelBuild(id: "b-2", key: "k2") { build duplicate } }`),
		`{"cancelBuild":{"build":"b-2","duplicate":false}}`)
	want := []event.Command{{Key: "web-k", Name: event.CommandCancelBuild, Build: "b-1"},
		{Key: "web-k2", Name: event.CommandCancelBuild, Build: "b-2"}}
	if !slices.EqualFunc(s.Commands, want, func(a, b event.Command) bool { return a.Key == b.Key && a.Name == b.Name && a.Build == b.Build }) ||
		!slices.Equal(s.CommandTokens, []int64{0, 1}) {
		t.Fatalf("commands %+v tokens %v, want %+v by the browser then token 1", s.Commands, s.CommandTokens, want)
	}
}

func TestCancelBuildRefusals(t *testing.T) {
	for name, c := range map[string]struct{ id, key, want string }{
		"bad id":  {"B 1", "k", graph.ErrBadBuildID.Error()},
		"long id": {strings.Repeat("a", store.MaxBuildIDLength+1), "k", graph.ErrBadBuildID.Error()},
		"bad key": {"b-1", "a b", graph.ErrBadKey.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			s := &graphtest.Store{}
			a := runCaller(t, buildsResolver(s, nil), browser,
				`mutation { cancelBuild(id: "`+c.id+`", key: "`+c.key+`") { build } }`)
			wantError(t, a, c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands stored %+v, want none", s.Commands)
			}
		})
	}
	s := &graphtest.Store{Fail: map[string]error{"AcceptWebCommand": errors.New("connection refused")}}
	wantError(t, runCaller(t, buildsResolver(s, nil), browser, `mutation { cancelBuild(id: "b-1", key: "k") { build } }`),
		"connection refused", `null`)
}

func TestCancelBuildWeighsAsACommand(t *testing.T) {
	c := graph.NewConfig(buildsResolver(nil, nil))
	if got := c.Complexity.Mutation.CancelBuild(1, "b-1", "k"); got != 1+graph.CommandCost {
		t.Errorf("cancelBuild weighs %d, want %d", got, 1+graph.CommandCost)
	}
}

// TestCancelBuildOutcome: a cancelBuild waits until its build is
// cancelled, or says why it was not.
func TestCancelBuildOutcome(t *testing.T) {
	const key = "command/global/web-k"
	cases := map[string]struct {
		status *store.CommandStatus
		want   string
	}{
		"not stored": {nil, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"pending":    {&store.CommandStatus{State: store.InboxPending}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"cancelling": {&store.CommandStatus{State: store.InboxDone}, `{"state":"WAITING","unchanged":false,"reason":null}`},
		"cancelled":  {&store.CommandStatus{State: store.InboxDone, Note: store.NoteCreated}, `{"state":"RECORDED","unchanged":false,"reason":null}`},
		"finished": {&store.CommandStatus{State: store.InboxDone, Note: "refused build-finished"},
			`{"state":"REFUSED","unchanged":false,"reason":"build-finished"}`},
		"failed": {&store.CommandStatus{State: store.InboxDone, Note: "failed stop img-x: 503"},
			`{"state":"FAILED","unchanged":false,"reason":"stop img-x: 503"}`},
		"dead-lettered": {&store.CommandStatus{State: store.InboxFailed, Note: "store-unavailable: x"},
			`{"state":"FAILED","unchanged":false,"reason":"store-unavailable: x"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := &graphtest.Store{}
			if c.status != nil {
				s.Statuses = map[string]store.CommandStatus{key: *c.status}
			}
			wantData(t, run(t, s, `{ cancelBuildOutcome(key: "k") { state unchanged reason } }`),
				`{"cancelBuildOutcome":`+c.want+`}`)
		})
	}
	wantError(t, run(t, &graphtest.Store{}, `{ cancelBuildOutcome(key: "a b") { state } }`), graph.ErrBadKey.Error(), `null`)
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
