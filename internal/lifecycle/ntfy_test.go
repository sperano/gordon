package lifecycle

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

const ntfyHead = "0123456789abcdef0123456789abcdef01234567"

// readinessTexts are the exact readiness texts
// (internal/notice/testdata).
func readinessTexts(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../notice/testdata/readiness_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// fakeNtfy records the requests a publisher sends; status is its answer.
type fakeNtfy struct {
	*httptest.Server
	mu       sync.Mutex
	status   int
	requests []*http.Request
	bodies   []string
}

func newNtfy(t *testing.T, status int) *fakeNtfy {
	n := &fakeNtfy{status: status}
	n.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.mu.Lock()
		defer n.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		n.requests, n.bodies = append(n.requests, r), append(n.bodies, string(b))
		if n.status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(n.status)
	}))
	t.Cleanup(n.Close)
	return n
}

func (n *fakeNtfy) publisher() *Ntfy {
	return &Ntfy{URL: n.URL + "/", Topic: "pr ready/x", Token: "secret-token", HTTP: n.Client()}
}

func notifyAction() action.Action {
	a := action.New(action.Notify, action.Task(5), ntfyHead)
	a.Detail = notice.Head{Repo: "sperano/gordon", Number: 12, SHA: ntfyHead}.Detail()
	return a
}

// sends are the sends of ntfyHead on task 5.
func sends(f *fake) []store.NtfySend { return f.sends.of(5, ntfyHead) }

func TestNotifySendsOnceWithItsBookkeeping(t *testing.T) {
	f, n := newFake(t), newNtfy(t, http.StatusOK)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	ex.Ntfy = n.publisher()
	for range 2 {
		if err := ex.Execute(ctx, notifyAction()); err != nil {
			t.Fatal(err)
		}
	}
	if len(n.requests) != 1 {
		t.Fatalf("%d sends, want 1", len(n.requests))
	}
	r := n.requests[0]
	if r.Method != http.MethodPost || r.URL.EscapedPath() != "/pr%20ready%2Fx" || r.Header.Get("Authorization") != "Bearer secret-token" ||
		r.Header.Get("Title") != "PR ready: sperano/gordon#12" || r.Header.Get("Click") != "https://github.com/sperano/gordon/pull/12" ||
		r.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("request %s %s %v", r.Method, r.URL.EscapedPath(), r.Header)
	}
	if want := "PR ready: sperano/gordon#12\nHead: " + ntfyHead + "\nhttps://github.com/sperano/gordon/pull/12"; n.bodies[0] != want {
		t.Errorf("body %q, want %q", n.bodies[0], want)
	}
	if got, want := sends(f), []store.NtfySend{{Attempt: 1, Outcome: store.NtfyDelivered}}; !slices.Equal(got, want) {
		t.Errorf("sends %+v, want %+v", got, want)
	}
	if len(f.g.writes) != 0 {
		t.Errorf("task writes %v, want none: the bookkeeping is the sends'", f.g.writes)
	}
}

func TestNotifyFailureIsRecordedAndRetried(t *testing.T) {
	f, n := newFake(t), newNtfy(t, http.StatusBadGateway)
	f.put(Task{ID: 5, ProjectID: 3})
	ex := executor(f, nil)
	ex.Ntfy = n.publisher()
	if err := ex.Execute(ctx, notifyAction()); err == nil || outcome.IsPermanent(err) {
		t.Fatalf("failed send: %v, want a retryable error", err)
	}
	n.status = http.StatusOK
	if err := ex.Execute(ctx, notifyAction()); err != nil {
		t.Fatal(err)
	}
	want := []store.NtfySend{{Attempt: 1, Outcome: store.NtfyFailed}, {Attempt: 2, Outcome: store.NtfyDelivered}}
	if got := sends(f); !slices.Equal(got, want) || len(n.requests) != 2 {
		t.Errorf("sends %+v after %d sends, want %+v after 2", got, len(n.requests), want)
	}
}

func TestNotifyStopsAtTheUnconfirmedLimit(t *testing.T) {
	f, n := newFake(t), newNtfy(t, http.StatusOK)
	f.put(Task{ID: 5, ProjectID: 3})
	f.sends.sends[sendKey(5, ntfyHead)] = []store.NtfySend{{Attempt: 1, Outcome: store.NtfyFailed},
		{Attempt: 2, Outcome: store.NtfyPending}}
	f.sends.sends[sendKey(5, "fedcba98")] = []store.NtfySend{{Attempt: 1, Outcome: store.NtfyPending}}
	ex := executor(f, nil)
	ex.Ntfy = n.publisher()
	if err := ex.Execute(ctx, notifyAction()); err != nil || len(n.requests) != 0 {
		t.Fatalf("one reservation without an outcome: %v, %d sends, want none", err, len(n.requests))
	}
	if applied, err := ex.Recover(ctx, notifyAction()); err != nil || !applied {
		t.Fatalf("Recover = %v, %v, want applied: nothing left to send", applied, err)
	}
	f.sends.sends[sendKey(5, ntfyHead)][1].Outcome = store.NtfyFailed
	if err := ex.Execute(ctx, notifyAction()); err != nil || len(n.requests) != 1 {
		t.Fatalf("a recorded failure frees a send: %v, %d sends", err, len(n.requests))
	}
	if got := sends(f); len(got) != 3 || got[2] != (store.NtfySend{Attempt: 3, Outcome: store.NtfyDelivered}) {
		t.Errorf("next attempt not numbered after the last: %+v", got)
	}
}

// TestNotifyBookkeepingErrors: a send state that cannot be read, or a
// reservation the store refuses, sends nothing and returns the error.
func TestNotifyBookkeepingErrors(t *testing.T) {
	boom := errors.New("boom")
	for name, set := range map[string]func(*fakeSends){
		"read":    func(s *fakeSends) { s.readErr = boom },
		"reserve": func(s *fakeSends) { s.reserveErr = boom },
	} {
		f, n := newFake(t), newNtfy(t, http.StatusOK)
		f.put(Task{ID: 5, ProjectID: 3})
		set(f.sends)
		ex := executor(f, nil)
		ex.Ntfy = n.publisher()
		if err := ex.Execute(ctx, notifyAction()); !errors.Is(err, boom) || len(n.requests) != 0 {
			t.Errorf("%s: %v after %d sends, want boom and none", name, err, len(n.requests))
		}
	}
}

func TestNotifyRefusesWhatWouldLeakTheToken(t *testing.T) {
	f := newFake(t)
	f.put(Task{ID: 5, ProjectID: 3})
	redirect := newNtfy(t, http.StatusFound)
	ex := executor(f, nil)
	ex.Ntfy = redirect.publisher()
	if err := ex.Execute(ctx, notifyAction()); err == nil || len(redirect.requests) != 1 {
		t.Errorf("redirect: %v after %d requests, want an error and no second request", err, len(redirect.requests))
	}
	for name, p := range map[string]*Ntfy{
		"cleartext":  {URL: "http://ntfy.example", Topic: "t", Token: "x", HTTP: http.DefaultClient},
		"no token":   {URL: "https://ntfy.example", Topic: "t", HTTP: http.DefaultClient},
		"no ntfy":    nil,
		"no topic":   {URL: "https://ntfy.example", Token: "x", HTTP: http.DefaultClient},
		"bad scheme": {URL: "ftp://ntfy.example", Topic: "t", Token: "x", HTTP: http.DefaultClient},
	} {
		clean := newFake(t)
		clean.put(Task{ID: 5, ProjectID: 3})
		ex := executor(clean, nil)
		ex.Ntfy = p
		if err := ex.Execute(ctx, notifyAction()); !outcome.IsPermanent(err) || len(clean.sends.of(5, ntfyHead)) != 0 {
			t.Errorf("%s: %v with sends %v, want permanent and nothing reserved", name, err, clean.sends.of(5, ntfyHead))
		}
	}
	bad := notifyAction()
	bad.Value = "fedcba9876543210"
	ex = executor(f, nil)
	ex.Ntfy = newNtfy(t, http.StatusOK).publisher()
	if err := ex.Execute(ctx, bad); !outcome.IsPermanent(err) {
		t.Errorf("head and detail disagree: %v", err)
	}
}

func TestReadinessNoticesRenderAndDeduplicate(t *testing.T) {
	texts := readinessTexts(t)
	h := notice.Head{Repo: "sperano/gordon", Number: 12, SHA: ntfyHead}
	limited := h
	limited.Extra = notice.LimitedExtra([]notice.Limited{{Author: "gordon-cole-ai[bot]", Review: 99}})
	missing := notice.Head{Repo: "sperano/vigie", Number: 12, SHA: ntfyHead, Extra: notice.MissingExtra([]string{"check"})}
	refused := h
	refused.Extra = `PUT https://api.github.com/repos/sperano/gordon/pulls/12/merge: HTTP 405 Method Not Allowed: ` +
		`{"message":"Pull Request is not mergeable","status":"405"}`
	cases := []struct {
		kind string
		h    notice.Head
		want string
		// perPayload: a notice of the head recorded under another
		// payload does not count (each refusal of the owner's merge
		// is reported).
		perPayload bool
	}{
		{notice.Ready, h, texts["ready"], false},
		{notice.RoundLimit, limited, texts["round_limit_one"], false},
		{notice.ChecksMissing, missing, texts["checks_missing_one"], false},
		{notice.MergeRefused, refused, texts["merge_refused"], false},
		{notice.MergeNowRefused, refused, texts["merge_now_refused"], true},
	}
	for _, c := range cases {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		ex := executor(f, nil)
		ex.Policy.Readiness.MissingCheckMinutes = 30
		a := action.Notice(action.Task(5), c.kind, c.h.Detail())
		for range 2 {
			if err := ex.Execute(ctx, a); err != nil {
				t.Fatalf("%s: %v", c.kind, err)
			}
		}
		if cs := f.posts(5); len(cs) != 1 || cs[0].Comment != c.want {
			t.Fatalf("%s comments %+v, want one %q", c.kind, cs, c.want)
		}
		// A notice of the head Gordon recorded under another payload
		// counts, but for MERGE REFUSED; its text posted on Vikunja by
		// Gordon's user does not.
		earlier := c.h
		earlier.Extra = "earlier"
		for name, seed := range map[string]func(*fake){
			"recorded": func(f *fake) {
				f.thread.notice(5, action.Notice(action.Task(5), c.kind, earlier.Detail()), c.want)
			},
			"on vikunja": func(f *fake) {
				f.seed(5, Comment{ID: 1, Comment: notice.Markdown(c.want), Author: User{Username: gordon}})
			},
		} {
			other := newFake(t)
			other.put(Task{ID: 5, ProjectID: 3})
			seed(other)
			if err := executor(other, nil).Execute(ctx, a); err != nil {
				t.Fatal(err)
			}
			want := map[string]int{"recorded": 1, "on vikunja": 2}[name]
			if c.perPayload {
				want = 2
			}
			if len(other.posts(5)) != want {
				t.Errorf("%s after the notice %s: %d comments, want %d", c.kind, name, len(other.posts(5)), want)
			}
		}
	}
	for _, bad := range []action.Action{action.Notice(action.Task(5), notice.Ready, "sperano/gordon#12"),
		action.Notice(action.Task(5), notice.RoundLimit, h.Detail())} {
		f := newFake(t)
		f.put(Task{ID: 5, ProjectID: 3})
		if err := executor(f, nil).Execute(ctx, bad); !outcome.IsPermanent(err) {
			t.Errorf("%s %q: %v, want permanent", bad.Value, bad.Detail, err)
		}
	}
}

func TestNotifyNeverResendsARecordedSend(t *testing.T) {
	for _, c := range []struct {
		name      string
		refusals  int
		permanent bool
	}{{"recorded on the last try", DeliveredWriteAttempts - 1, false}, {"never recorded", DeliveredWriteAttempts, true}} {
		f, n := newFake(t), newNtfy(t, http.StatusOK)
		f.put(Task{ID: 5, ProjectID: 3})
		f.sends.outcomeErrs = c.refusals
		ex := executor(f, nil)
		ex.Ntfy = n.publisher()
		err := ex.Execute(ctx, notifyAction())
		if (err != nil) != c.permanent || outcome.IsPermanent(err) != c.permanent || len(n.requests) != 1 {
			t.Errorf("%s: %v after %d sends, want permanent %v after 1", c.name, err, len(n.requests), c.permanent)
		}
		want := map[bool]store.NtfyOutcome{false: store.NtfyDelivered, true: store.NtfyPending}[c.permanent]
		if got := sends(f); len(got) != 1 || got[0].Outcome != want {
			t.Errorf("%s: sends %+v, want one %s", c.name, got, want)
		}
		// A later decision of the head queues a new notify action.
		if err := ex.Execute(ctx, notifyAction()); err != nil || len(n.requests) != 1 {
			t.Errorf("%s: later decision: %v after %d sends, want none more", c.name, err, len(n.requests))
		}
	}
}

func TestNotifyFailureNotRecordedStopsTheHead(t *testing.T) {
	for _, c := range []struct {
		name      string
		refusals  int
		permanent bool
		sends     int
	}{{"recorded on the last try", DeliveredWriteAttempts - 1, false, 2}, {"never recorded", DeliveredWriteAttempts, true, 1}} {
		f, n := newFake(t), newNtfy(t, http.StatusBadGateway)
		f.put(Task{ID: 5, ProjectID: 3})
		f.sends.outcomeErrs = c.refusals
		ex := executor(f, nil)
		ex.Ntfy = n.publisher()
		err := ex.Execute(ctx, notifyAction())
		if err == nil || outcome.IsPermanent(err) != c.permanent {
			t.Errorf("%s: %v, want an error, permanent %v", c.name, err, c.permanent)
		}
		want := map[bool]store.NtfyOutcome{false: store.NtfyFailed, true: store.NtfyPending}[c.permanent]
		if got := sends(f); len(got) != 1 || got[0].Outcome != want {
			t.Errorf("%s: sends %+v, want one %s", c.name, got, want)
		}
		n.status = http.StatusOK
		if err := ex.Execute(ctx, notifyAction()); err != nil || len(n.requests) != c.sends {
			t.Errorf("%s: next attempt: %v after %d sends, want %d", c.name, err, len(n.requests), c.sends)
		}
	}
}

func TestNtfyTransportErrorHidesTheTopic(t *testing.T) {
	n := newNtfy(t, http.StatusOK)
	p := n.publisher()
	n.Close()
	err := p.Publish(ctx, notice.Head{Repo: "sperano/gordon", Number: 12, SHA: ntfyHead})
	if !errors.Is(err, errNtfySend) || err.Error() != "ntfy: request failed" {
		t.Errorf("transport error %v, want %v alone", err, errNtfySend)
	}
}
