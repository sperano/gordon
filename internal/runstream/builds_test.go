package runstream

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/store"
)

// fakeLister answers List with tasks (bySelector's for a selector it
// holds) or err (errs' for a selector it holds) and records the
// selectors.
type fakeLister struct {
	tasks      []kelos.Task
	err        error
	bySelector map[string][]kelos.Task
	errs       map[string]error
	selectors  []string
}

func (f *fakeLister) List(_ context.Context, selector string) ([]kelos.Task, error) {
	f.selectors = append(f.selectors, selector)
	if err, ok := f.errs[selector]; ok {
		return nil, err
	}
	if tasks, ok := f.bySelector[selector]; ok {
		return tasks, nil
	}
	return f.tasks, f.err
}

// fakeRecorder records what it is given; before, when set, runs first.
type fakeRecorder struct {
	recorded [][]store.BuildTask
	err      error
	before   func()
}

func (f *fakeRecorder) RecordBuildStreams(_ context.Context, tasks []store.BuildTask) (int64, error) {
	if f.before != nil {
		f.before()
	}
	f.recorded = append(f.recorded, tasks)
	return int64(len(tasks)), f.err
}

func buildTask(uid, name string) kelos.Task {
	return kelos.Task{Metadata: kelos.Metadata{UID: uid, Name: name}}
}

func bufferLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

// TestBuildsDiscoverRecordsTheLabelledTasks: fonderie's and Gordon's
// build Tasks, each listed by its label.
func TestBuildsDiscoverRecordsTheLabelledTasks(t *testing.T) {
	lister := &fakeLister{bySelector: map[string][]kelos.Task{
		"fonderie.spe.quebec/build":     {buildTask("u-1", "img-a-1-x"), buildTask("u-2", "img-b-2-y")},
		"gordon.spe.quebec/image-build": {buildTask("u-3", "img-c-3-z")},
	}}
	rec := &fakeRecorder{}
	log, buf := bufferLog()
	(&Builds{Tasks: lister, Store: rec, Log: log}).Discover(ctx(t))
	if !reflect.DeepEqual(lister.selectors, []string{"fonderie.spe.quebec/build", "gordon.spe.quebec/image-build"}) {
		t.Fatalf("selectors = %q", lister.selectors)
	}
	want := [][]store.BuildTask{{{UID: "u-1", Name: "img-a-1-x"}, {UID: "u-2", Name: "img-b-2-y"},
		{UID: "u-3", Name: "img-c-3-z"}}}
	if !reflect.DeepEqual(rec.recorded, want) {
		t.Fatalf("recorded = %+v, want %+v", rec.recorded, want)
	}
	if buf.Len() != 0 {
		t.Fatalf("logged %q", buf.String())
	}
}

func TestBuildsDiscoverLogsAFailedList(t *testing.T) {
	lister := &fakeLister{err: errors.New("kelos: status 503")}
	rec := &fakeRecorder{}
	log, buf := bufferLog()
	(&Builds{Tasks: lister, Store: rec, Log: log}).Discover(ctx(t))
	if len(rec.recorded) != 0 {
		t.Fatalf("recorded %+v after a failed list", rec.recorded)
	}
	if got := buf.String(); !strings.Contains(got, `msg="build task list failed" label=fonderie.spe.quebec/build error="kelos: status 503"`) ||
		!strings.Contains(got, `msg="build task list failed" label=gordon.spe.quebec/image-build error="kelos: status 503"`) {
		t.Fatalf("log = %q", got)
	}
}

// TestBuildsDiscoverRecordsTheOtherLabelsTasks: one label's failed list
// leaves the other's Tasks recorded.
func TestBuildsDiscoverRecordsTheOtherLabelsTasks(t *testing.T) {
	lister := &fakeLister{tasks: []kelos.Task{buildTask("u-3", "img-c-3-z")},
		errs: map[string]error{BuildLabel: errors.New("kelos: status 503")}}
	rec := &fakeRecorder{}
	log, buf := bufferLog()
	(&Builds{Tasks: lister, Store: rec, Log: log}).Discover(ctx(t))
	if want := [][]store.BuildTask{{{UID: "u-3", Name: "img-c-3-z"}}}; !reflect.DeepEqual(rec.recorded, want) {
		t.Fatalf("recorded = %+v, want %+v", rec.recorded, want)
	}
	if got := buf.String(); !strings.Contains(got, `label=fonderie.spe.quebec/build error="kelos: status 503"`) {
		t.Fatalf("log = %q", got)
	}
}

func TestBuildsDiscoverLogsAFailedRecord(t *testing.T) {
	lister := &fakeLister{tasks: []kelos.Task{buildTask("u-1", "img-a-1-x")}}
	rec := &fakeRecorder{err: errors.New("db down")}
	log, buf := bufferLog()
	(&Builds{Tasks: lister, Store: rec, Log: log}).Discover(ctx(t))
	if got := buf.String(); !strings.Contains(got, `msg="build stream record failed" error="db down"`) {
		t.Fatalf("log = %q", got)
	}
}

// TestManagerRecordsBuildsBeforeItClaims: a build Task listed on a tick
// is recorded before that tick's claim, so the claim can take it.
func TestManagerRecordsBuildsBeforeItClaims(t *testing.T) {
	st := newFakeStore()
	m := newManager(st, &fakeSource{}, 1)
	claimsBefore := -1
	rec := &fakeRecorder{before: func() { claimsBefore = len(st.limits) }}
	m.Builds = &Builds{Tasks: &fakeLister{tasks: []kelos.Task{buildTask("u-1", "img-a-1-x")}}, Store: rec,
		Log: slog.New(slog.DiscardHandler)}
	m.Tick(ctx(t))
	m.Wait()
	if claimsBefore != 0 || len(rec.recorded) != 1 || !reflect.DeepEqual(st.limits, []int{1}) {
		t.Fatalf("claims before the record %d, records %d, claims %v; want 0, 1, [1]", claimsBefore,
			len(rec.recorded), st.limits)
	}
}
