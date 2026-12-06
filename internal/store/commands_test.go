package store_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// TestCompleteQueuesAReReview: a decision's re-review becomes one
// synthetic pull_request synchronize of the pull request at its head,
// keyed by its GUID; one the parser would refuse is skipped.
func TestCompleteQueuesAReReview(t *testing.T) {
	s, dbURL := storetest.Open(t)
	accept(t, s, "k1")
	pr := event.PullRequest{Repository: "sperano/sillage", Number: 12, State: "open", HeadRef: "kelos/vikunja-5",
		HeadSHA: "0123456789abcdef0123456789abcdef01234567", Author: "sperano"}
	dec := route.Decision{Outcome: route.Act, DeliveryKey: "k1", Reviews: []route.ReviewRequest{
		{PullRequest: event.PullRequest{Number: 3}, GUID: "gordon-command/bad"},
		{PullRequest: pr, GUID: "gordon-command/command/task/5/k"}}}
	if _, err := s.Complete(ctx, claimOne(t, s, "w").Lease, dec); err != nil {
		t.Fatal(err)
	}
	if got := count(t, dbURL, `SELECT count(*) FROM inbox WHERE headers ? 'X-Gordon-Synthetic'`); got != 1 {
		t.Fatalf("%d synthetic deliveries, want only the valid re-review", got)
	}
	it := claimOne(t, s, "w")
	if it.DeliveryKey != "github/delivery/gordon-command/command/task/5/k" || it.Kind != event.GitHubPullRequest ||
		it.Scope != "github/sperano/sillage" {
		t.Fatalf("queued %s %s %s, want the re-review's pull_request", it.DeliveryKey, it.Kind, it.Scope)
	}
	ev, err := event.Parse(it.Delivery())
	if err != nil {
		t.Fatal(err)
	}
	got := ev.GitHub.PullRequest
	if ev.Action != event.ActionSynchronize || !ev.GitHub.Synthetic || got.Number != pr.Number || got.HeadSHA != pr.HeadSHA {
		t.Fatalf("queued %s of %+v (synthetic %v), want a synchronize of #12 at its head", ev.Action, got, ev.GitHub.Synthetic)
	}
}

func TestTaskByID(t *testing.T) {
	s, _ := storetest.Open(t)
	row := store.TaskRow{VikunjaID: 2077, Project: "gordon", Title: "M1.4", Status: store.StatusRunning, Mode: store.ModeDo,
		Agent: "claude-opus", Effort: "high", Local: true, ManualSteps: true}
	if _, err := s.SyncTasks(ctx, []store.TaskRow{row}, nil); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.TaskByVikunjaID(ctx, 2077)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.TaskByID(ctx, id)
	if err != nil || !reflect.DeepEqual(got, row) {
		t.Fatalf("TaskByID = %+v, %v; want %+v", got, err, row)
	}
	if _, err := s.TaskByID(ctx, id+100); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("unknown task: %v, want ErrNoTask", err)
	}
}

func TestTaskPullRequest(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, _, ok, err := s.TaskPullRequest(ctx, transcriptTask); ok || err != nil {
		t.Fatalf("no link: ok %v, %v; want none", ok, err)
	}
	links := []store.PRLink{{Repository: "sperano/gordon", Number: 52, TaskID: transcriptTask},
		{Repository: "sperano/gordon", Number: 60, TaskID: transcriptTask}, {Repository: "sperano/gordon", Number: 70, TaskID: 99}}
	completeWith(t, s, "k1", route.Decision{Outcome: route.Ignore}, store.Transcript{Links: links})
	repo, number, ok, err := s.TaskPullRequest(ctx, transcriptTask)
	if err != nil || !ok || repo != "sperano/gordon" || number != 60 {
		t.Fatalf("TaskPullRequest = %s#%d, %v, %v; want the highest numbered link, sperano/gordon#60", repo, number, ok, err)
	}
}

// TestCommandEntriesAreRecorded: the v2 migration lets a command entry
// into the transcript.
func TestCommandEntriesAreRecorded(t *testing.T) {
	s, dbURL := storetest.Open(t)
	e := store.TranscriptEntry{TaskID: transcriptTask, Key: "command/task/5/k", Source: store.SourceGordon,
		Kind: store.KindCommand, Detail: "start claude-opus"}
	completeWith(t, s, "k1", route.Decision{Outcome: route.Act}, store.Transcript{Entries: []store.TranscriptEntry{e}})
	want := []entry{{Task: transcriptTask, Source: "gordon", Kind: "command", Detail: "start claude-opus"}}
	if got := entries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %+v, want %+v", got, want)
	}
}

// TestGrantReceiverServesTasks: the receiver reads a task's status
// columns and stores a command, and still writes no task.
func TestGrantReceiverServesTasks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	worker, receiver := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: worker, Receiver: receiver}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(transcriptTask, store.StatusQueued)}, nil); err != nil {
		t.Fatal(err)
	}
	id, _, err := owner.TaskByVikunjaID(ctx, transcriptTask)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := store.Open(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if got, err := rs.TaskByID(ctx, id); err != nil || got.Status != store.StatusQueued {
		t.Fatalf("receiver TaskByID = %+v, %v; want the queued row", got, err)
	}
	raw, err := json.Marshal(event.Command{Key: "k", Task: transcriptTask, Name: event.CommandStart})
	if err != nil {
		t.Fatal(err)
	}
	c := store.Delivery{Source: event.SourceCommand, DeliveryKey: "command/task/5/k", RequestKey: "command/task/5/k",
		Kind: event.CommandTask, Body: raw}
	if _, dup, err := rs.Accept(ctx, c); err != nil || dup {
		t.Fatalf("receiver Accept(command) = %v, %v; want stored", dup, err)
	}
	conn, err := pgx.Connect(ctx, storetest.WithUser(t, dbURL, receiver, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE tasks SET status = 'done'`); !denied(err) {
		t.Errorf("receiver UPDATE tasks = %v, want permission denied", err)
	}
}
