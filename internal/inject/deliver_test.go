package inject

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const (
	task  = 7
	inbox = 40
	after = 3
)

var doProfile = profile.Resolved{Variant: "claude-opus", Agent: "claude-code", Mode: profile.ModeImplement,
	Profile: "kelos-do", ServiceAccount: "agent", Capabilities: []profile.Capability{profile.GitHubWrite},
	ConfigVersion: "v1"}

// followUpProfile is doProfile as a follow-up of the task runs with it.
func followUpProfile() profile.Resolved {
	p := doProfile
	p.Mode, p.ConfigVersion = profile.ModeFollowUp, "v2"
	return p
}

var liveRun = store.LiveRun{Name: "impl", InboxID: inbox, TaskID: task, Profile: doProfile}

// queued is a follow-up named name queued behind liveRun that it can take.
func queued(name string) store.Waiting {
	return store.Waiting{Name: name, InboxID: inbox + 1, Family: "task-followup", Profile: followUpProfile(),
		State: store.RunSubmitting, Queued: true, FollowUp: true, Found: true, Source: store.SourceImported,
		Body: "msg " + name}
}

// fakeStore records the deliverer's calls; inbound is read at each
// TaskInbound, after the lock taken (locked) once the lock is held.
type fakeStore struct {
	inbound, locked []store.Waiting
	inboundErr      error
	lockErr         error
	deliverErr      error
	answer          []store.InjectedMessage
	answerErr       error

	holding   bool
	locks     int
	delivered [][]string
	read      []int64
}

func (f *fakeStore) TaskInbound(_ context.Context, tk int64, name string, in int64) (store.LiveRun, []store.Waiting, error) {
	if tk != task || name != liveRun.Name || in != inbox {
		return store.LiveRun{}, nil, store.ErrNotLiveRun
	}
	if f.holding && f.locked != nil {
		return liveRun, f.locked, f.inboundErr
	}
	return liveRun, f.inbound, f.inboundErr
}

func (f *fakeStore) DeliverMessages(_ context.Context, live store.LiveRun, msgs []store.Waiting) error {
	if !f.holding {
		return errors.New("delivered without the admission lock")
	}
	if live.Name != liveRun.Name {
		return errors.New("delivered into another run")
	}
	var names []string
	for _, m := range msgs {
		names = append(names, m.Name)
	}
	f.delivered = append(f.delivered, names)
	return f.deliverErr
}

func (f *fakeStore) Deliveries(_ context.Context, name string, in, aft int64) ([]store.InjectedMessage, error) {
	if name != liveRun.Name || in != inbox {
		return nil, errors.New("read another run's deliveries")
	}
	f.read = append(f.read, aft)
	return f.answer, f.answerErr
}

func (f *fakeStore) WithAdmission(ctx context.Context, fn func(context.Context) error) error {
	f.locks++
	if f.lockErr != nil {
		return f.lockErr
	}
	f.holding = true
	defer func() { f.holding = false }()
	return fn(ctx)
}

// fakeTasks answers Get from tasks by name (absent: not found), or err.
type fakeTasks struct {
	tasks map[string]kelos.Task
	err   map[string]error
	gets  []string
}

func (f *fakeTasks) Get(_ context.Context, name string) (kelos.Task, json.RawMessage, error) {
	f.gets = append(f.gets, name)
	if err := f.err[name]; err != nil {
		return kelos.Task{}, nil, err
	}
	t, ok := f.tasks[name]
	if !ok {
		return kelos.Task{}, nil, &kelos.Error{Op: "get", Status: http.StatusNotFound, Sent: true}
	}
	return t, nil, nil
}

func taskIn(phase string) kelos.Task {
	t := kelos.Task{}
	if phase != "" {
		t.Status = &kelos.Status{Phase: phase}
	}
	return t
}

func running() *fakeTasks {
	return &fakeTasks{tasks: map[string]kelos.Task{liveRun.Name: taskIn(kelos.PhaseRunning)}}
}

var answered = []store.InjectedMessage{{ID: 4, QueuedRun: "fu1", Source: store.SourceImported, Body: "msg fu1"}}

func TestMessagesDeliversTheQueuedFollowUpsThenAnswers(t *testing.T) {
	st := &fakeStore{inbound: []store.Waiting{queued("fu1"), queued("fu2")}, answer: answered}
	k := running()
	got, err := (&Deliverer{Store: st, Kelos: k}).Messages(context.Background(), task, "impl", inbox, after)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, answered) {
		t.Fatalf("messages = %+v, want %+v", got, answered)
	}
	if want := [][]string{{"fu1", "fu2"}}; !reflect.DeepEqual(st.delivered, want) {
		t.Fatalf("delivered %v, want %v", st.delivered, want)
	}
	if want := []string{"impl", "fu1", "fu2"}; !reflect.DeepEqual(k.gets, want) {
		t.Fatalf("Kelos reads %v, want %v", k.gets, want)
	}
	if want := []int64{after}; !reflect.DeepEqual(st.read, want) {
		t.Fatalf("deliveries read after %v, want %v", st.read, want)
	}
}

func TestMessagesWithNothingToTakeTakesNoLock(t *testing.T) {
	st := &fakeStore{inbound: []store.Waiting{{Name: "wake", State: store.RunSubmitting, Queued: true}}, answer: answered}
	k := running()
	got, err := (&Deliverer{Store: st, Kelos: k}).Messages(context.Background(), task, "impl", inbox, 0)
	if err != nil {
		t.Fatal(err)
	}
	if st.locks != 0 || len(k.gets) != 0 || st.delivered != nil {
		t.Fatalf("locks %d, Kelos reads %v, delivered %v; want none", st.locks, k.gets, st.delivered)
	}
	if !reflect.DeepEqual(got, answered) || !reflect.DeepEqual(st.read, []int64{0}) {
		t.Fatalf("messages = %+v read after %v, want the stored ones after 0", got, st.read)
	}
}

func TestMessagesDecidesAgainUnderTheLock(t *testing.T) {
	// The first follow-up was retracted before the lock was taken.
	st := &fakeStore{inbound: []store.Waiting{queued("fu1"), queued("fu2")}, locked: []store.Waiting{queued("fu2")}}
	if _, err := (&Deliverer{Store: st, Kelos: running()}).Messages(context.Background(), task, "impl", inbox, 0); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"fu2"}}; !reflect.DeepEqual(st.delivered, want) {
		t.Fatalf("delivered %v, want %v", st.delivered, want)
	}
}

func TestMessagesDeliversNothingIntoATaskKelosNoLongerRuns(t *testing.T) {
	for _, c := range []struct {
		name  string
		tasks map[string]kelos.Task
	}{
		{"succeeded", map[string]kelos.Task{"impl": taskIn(kelos.PhaseSucceeded)}},
		{"failed", map[string]kelos.Task{"impl": taskIn(kelos.PhaseFailed)}},
		{"gone", map[string]kelos.Task{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := &fakeStore{inbound: []store.Waiting{queued("fu1")}, answer: answered}
			k := &fakeTasks{tasks: c.tasks}
			got, err := (&Deliverer{Store: st, Kelos: k}).Messages(context.Background(), task, "impl", inbox, 0)
			if err != nil {
				t.Fatal(err)
			}
			if st.delivered != nil || !reflect.DeepEqual(k.gets, []string{"impl"}) {
				t.Fatalf("delivered %v after reading %v, want nothing after reading impl", st.delivered, k.gets)
			}
			if !reflect.DeepEqual(got, answered) {
				t.Fatalf("messages = %+v, want the stored ones", got)
			}
		})
	}
}

func TestMessagesStopsAtAFollowUpWhoseTaskExists(t *testing.T) {
	st := &fakeStore{inbound: []store.Waiting{queued("fu1"), queued("fu2"), queued("fu3")}}
	k := running()
	k.tasks["fu2"] = taskIn("")
	if _, err := (&Deliverer{Store: st, Kelos: k}).Messages(context.Background(), task, "impl", inbox, 0); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"fu1"}}; !reflect.DeepEqual(st.delivered, want) {
		t.Fatalf("delivered %v, want %v", st.delivered, want)
	}
	if want := []string{"impl", "fu1", "fu2"}; !reflect.DeepEqual(k.gets, want) {
		t.Fatalf("Kelos reads %v, want %v", k.gets, want)
	}
}

func TestMessagesFailures(t *testing.T) {
	boom := errors.New("boom")
	kelosDown := &kelos.Error{Op: "get", Status: http.StatusServiceUnavailable, Sent: true}
	for _, c := range []struct {
		name      string
		st        *fakeStore
		kelosErr  map[string]error
		runName   string
		want      error
		delivered bool
	}{
		{name: "not live", st: &fakeStore{}, runName: "other", want: store.ErrNotLiveRun},
		{name: "store read", st: &fakeStore{inboundErr: boom}, want: boom},
		{name: "admission lock", st: &fakeStore{inbound: []store.Waiting{queued("fu1")}, lockErr: boom}, want: boom},
		{name: "live Task read", st: &fakeStore{inbound: []store.Waiting{queued("fu1")}},
			kelosErr: map[string]error{"impl": kelosDown}, want: kelosDown},
		{name: "queued Task read", st: &fakeStore{inbound: []store.Waiting{queued("fu1")}},
			kelosErr: map[string]error{"fu1": kelosDown}, want: kelosDown},
		{name: "delivery write", st: &fakeStore{inbound: []store.Waiting{queued("fu1")}, deliverErr: boom}, want: boom,
			delivered: true},
		{name: "deliveries read", st: &fakeStore{answerErr: boom}, want: boom},
	} {
		t.Run(c.name, func(t *testing.T) {
			k := running()
			k.err = c.kelosErr
			name := c.runName
			if name == "" {
				name = "impl"
			}
			_, err := (&Deliverer{Store: c.st, Kelos: k}).Messages(context.Background(), task, name, inbox, 0)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if (c.st.delivered != nil) != c.delivered {
				t.Fatalf("delivered %v, want a write: %t", c.st.delivered, c.delivered)
			}
			if c.want != c.st.answerErr && len(c.st.read) != 0 {
				t.Fatalf("deliveries read after a failure: %v", c.st.read)
			}
		})
	}
}

func TestDeliverable(t *testing.T) {
	dead := store.Waiting{Name: "dead", State: store.RunSubmitting, FollowUp: true, Found: true, Profile: followUpProfile()}
	readOnly := queued("readonly")
	readOnly.Profile.ReadOnly, readOnly.Profile.Profile = true, "kelos-readonly"
	unread := queued("unread")
	unread.Found = false
	wake := queued("wake")
	wake.FollowUp = false
	started := queued("started")
	started.State = "active"
	for _, c := range []struct {
		name    string
		waiting []store.Waiting
		want    []string
	}{
		{"none", nil, nil},
		{"every follow-up in order", []store.Waiting{queued("a"), queued("b")}, []string{"a", "b"}},
		{"a dead-lettered submission passed over", []store.Waiting{queued("a"), dead, queued("b")}, []string{"a", "b"}},
		{"stops at another profile", []store.Waiting{queued("a"), readOnly, queued("b")}, []string{"a"}},
		{"stops at a message the transcript lacks", []store.Waiting{unread, queued("b")}, nil},
		{"stops at a wake", []store.Waiting{wake, queued("b")}, nil},
		{"stops at a run under way", []store.Waiting{started, queued("b")}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, w := range deliverable(liveRun, c.waiting) {
				got = append(got, w.Name)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("deliverable = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSameExecution(t *testing.T) {
	bare := doProfile
	bare.Capabilities = nil
	arch := doProfile
	arch.ArchImages = map[string]string{"amd64": "img-amd64"}
	for _, c := range []struct {
		name string
		edit func(p *profile.Resolved)
		a    profile.Resolved
		want bool
	}{
		{"mode and configuration version differ", func(p *profile.Resolved) { *p = followUpProfile() }, doProfile, true},
		{"empty and absent collections", func(p *profile.Resolved) {
			p.Capabilities, p.ArchImages = []profile.Capability{}, map[string]string{}
		}, bare, true},
		{"another variant", func(p *profile.Resolved) { p.Variant = "codex" }, doProfile, false},
		{"another agent", func(p *profile.Resolved) { p.Agent = "other" }, doProfile, false},
		{"another model", func(p *profile.Resolved) { p.Model = "other" }, doProfile, false},
		{"another effort", func(p *profile.Resolved) { p.Effort = "high" }, doProfile, false},
		{"another image", func(p *profile.Resolved) { p.Image = "other" }, doProfile, false},
		{"another architecture image", func(p *profile.Resolved) { p.ArchImages = map[string]string{"amd64": "x"} }, arch, false},
		{"another credential", func(p *profile.Resolved) { p.CredentialSecret = "other" }, doProfile, false},
		{"another credential type", func(p *profile.Resolved) { p.CredentialType = "other" }, doProfile, false},
		{"another profile", func(p *profile.Resolved) { p.Profile = "kelos-ops" }, doProfile, false},
		{"another ServiceAccount", func(p *profile.Resolved) { p.ServiceAccount = "ops" }, doProfile, false},
		{"another Workspace", func(p *profile.Resolved) { p.Workspace = "other" }, doProfile, false},
		{"read-only", func(p *profile.Resolved) { p.ReadOnly = true }, doProfile, false},
		{"other capabilities", func(p *profile.Resolved) { p.Capabilities = nil }, doProfile, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := c.a
			b.Capabilities = append([]profile.Capability(nil), c.a.Capabilities...)
			c.edit(&b)
			if got := sameExecution(c.a, b); got != c.want {
				t.Fatalf("sameExecution = %t, want %t", got, c.want)
			}
		})
	}
}
