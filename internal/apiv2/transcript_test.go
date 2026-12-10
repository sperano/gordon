package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// testVikunjaID is the Vikunja id of the fake's one task.
const testVikunjaID = 2077

var testAt = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

// fakeTranscript holds task 7's entries, in order; reads page through
// them as the store does.
type fakeTranscript struct {
	entries []store.TranscriptRecord
	err     error
	// calls records each read's after and limit.
	calls [][2]int64
}

func (f *fakeTranscript) TaskTranscript(_ context.Context, id, after int64, limit int) (int64, []store.TranscriptRecord, error) {
	f.calls = append(f.calls, [2]int64{after, int64(limit)})
	if f.err != nil {
		return 0, nil, f.err
	}
	if id == gordonOnlyID {
		return store.NoVikunjaID, nil, nil
	}
	if id != 7 {
		return 0, nil, store.ErrNoTask
	}
	start := 0
	if after != 0 {
		start = len(f.entries)
		for i, e := range f.entries {
			if e.ID == after {
				start = i + 1
			}
		}
	}
	end := min(start+limit, len(f.entries))
	return testVikunjaID, f.entries[start:end], nil
}

func records(n int) []store.TranscriptRecord {
	out := make([]store.TranscriptRecord, n)
	for i := range out {
		out[i] = store.TranscriptRecord{ID: int64(i + 1), At: testAt.Add(time.Duration(i) * time.Minute),
			Source: store.SourceVikunja, Kind: store.KindOwnerMessage, Author: "eric", Body: "<p>m</p>"}
	}
	return out
}

func transcriptAPI(t *testing.T, f *fakeTranscript) *API {
	t.Helper()
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithTranscript(TranscriptConfig{Store: f})
}

// getTranscript reads target as user, without the identity header when "".
func getTranscript(api *API, target, user string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if user != "" {
		req.Header.Set(HeaderUsername, user)
	}
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	return rec
}

func TestTranscriptReadsAPage(t *testing.T) {
	f := &fakeTranscript{entries: []store.TranscriptRecord{
		{ID: 3, At: testAt, Source: store.SourceVikunja, Kind: store.KindOwnerMessage, Author: "eric",
			Ref: "https://v/tasks/2077#comment-1", Body: "<p>go</p>"},
		{ID: 5, At: testAt.Add(time.Minute), Source: store.SourceGordon, Kind: store.KindRunEvent,
			Author: "claude-opus", Detail: "queued", Ref: "vik-2077-gordon-impl-opus"},
	}}
	rec := getTranscript(transcriptAPI(t, f), "/v2/tasks/7/transcript", testOwner)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	want := `{"task_id":7,"vikunja_task_id":2077,"entries":[` +
		`{"id":3,"at":"2026-12-06T09:00:00Z","source":"vikunja","kind":"owner_message","author":"eric",` +
		`"ref":"https://v/tasks/2077#comment-1","body":"\u003cp\u003ego\u003c/p\u003e"},` +
		`{"id":5,"at":"2026-12-06T09:01:00Z","source":"gordon","kind":"run_event","author":"claude-opus",` +
		`"detail":"queued","ref":"vik-2077-gordon-impl-opus"}]}` + "\n"
	if rec.Body.String() != want {
		t.Fatalf("body\n%s\nwant\n%s", rec.Body, want)
	}
	if want := [][2]int64{{0, DefaultTranscriptLimit}}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("reads %v, want %v", f.calls, want)
	}
}

func TestTranscriptEmptyIsAnEmptyList(t *testing.T) {
	rec := getTranscript(transcriptAPI(t, &fakeTranscript{}), "/v2/tasks/7/transcript", testOwner)
	if want := `{"task_id":7,"vikunja_task_id":2077,"entries":[]}` + "\n"; rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("got %d %s, want 200 %s", rec.Code, rec.Body, want)
	}
}

// TestTranscriptWithoutVikunja: the transcript of a task without a
// Vikunja task has no vikunja_task_id.
func TestTranscriptWithoutVikunja(t *testing.T) {
	rec := getTranscript(transcriptAPI(t, &fakeTranscript{}), "/v2/tasks/9/transcript", testOwner)
	if want := `{"task_id":9,"entries":[]}` + "\n"; rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Fatalf("got %d %q, want 200 %q", rec.Code, rec.Body.String(), want)
	}
}

func TestTranscriptPages(t *testing.T) {
	f := &fakeTranscript{entries: records(5)}
	api := transcriptAPI(t, f)
	var ids []int64
	var nexts []int64
	target := "/v2/tasks/7/transcript?limit=2"
	for range len(f.entries) {
		rec := getTranscript(api, target, testOwner)
		var page TranscriptPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("page %s: %d %s %v", target, rec.Code, rec.Body, err)
		}
		for _, e := range page.Entries {
			ids = append(ids, e.ID)
		}
		nexts = append(nexts, page.Next)
		if page.Next == 0 {
			break
		}
		target = "/v2/tasks/7/transcript?limit=2&after=" + strconv.FormatInt(page.Next, 10)
	}
	if want := []int64{1, 2, 3, 4, 5}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("entries %v, want %v", ids, want)
	}
	if want := []int64{2, 4, 0}; !reflect.DeepEqual(nexts, want) {
		t.Fatalf("next cursors %v, want %v", nexts, want)
	}
	if want := [][2]int64{{0, 2}, {2, 2}, {4, 2}}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("reads %v, want %v", f.calls, want)
	}
}

func TestTranscriptLimitBounds(t *testing.T) {
	f := &fakeTranscript{}
	api := transcriptAPI(t, f)
	if rec := getTranscript(api, "/v2/tasks/7/transcript?limit=1000", testOwner); rec.Code != http.StatusOK {
		t.Fatalf("limit at the maximum = %d, want 200", rec.Code)
	}
	if want := [][2]int64{{0, MaxTranscriptLimit}}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("reads %v, want %v", f.calls, want)
	}
}

func TestTranscriptRefusesBadQueries(t *testing.T) {
	cases := map[string]string{
		"/v2/tasks/0/transcript":                  ErrBadTaskID,
		"/v2/tasks/-3/transcript":                 ErrBadTaskID,
		"/v2/tasks/abc/transcript":                ErrBadTaskID,
		"/v2/tasks/7/transcript?after=0":          ErrBadAfter,
		"/v2/tasks/7/transcript?after=x":          ErrBadAfter,
		"/v2/tasks/7/transcript?limit=0":          ErrBadLimit,
		"/v2/tasks/7/transcript?limit=1001":       ErrBadLimit,
		"/v2/tasks/7/transcript?limit=ten":        ErrBadLimit,
		"/v2/tasks/7/transcript?after=1&limit=-1": ErrBadLimit,
	}
	for target, msg := range cases {
		f := &fakeTranscript{}
		rec := getTranscript(transcriptAPI(t, f), target, testOwner)
		want := `{"error":"` + msg + `"}` + "\n"
		if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
			t.Errorf("%s = %d %s, want 400 %s", target, rec.Code, rec.Body, want)
		}
		if len(f.calls) != 0 {
			t.Errorf("%s read the store %v", target, f.calls)
		}
	}
	if ErrBadLimit != "limit must be an integer from 1 to 1000" {
		t.Fatalf("ErrBadLimit = %q", ErrBadLimit)
	}
}

func TestTranscriptStoreAnswers(t *testing.T) {
	cases := []struct {
		name   string
		f      *fakeTranscript
		target string
		status int
		body   string
	}{
		{"unknown task", &fakeTranscript{}, "/v2/tasks/8/transcript", http.StatusNotFound, ErrNoTask},
		{"database down", &fakeTranscript{err: errors.New("down")}, "/v2/tasks/7/transcript",
			http.StatusServiceUnavailable, ReasonDatabase},
	}
	for _, c := range cases {
		rec := getTranscript(transcriptAPI(t, c.f), c.target, testOwner)
		if want := `{"error":"` + c.body + `"}` + "\n"; rec.Code != c.status || rec.Body.String() != want {
			t.Errorf("%s = %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, want)
		}
	}
}

func TestTranscriptIdentity(t *testing.T) {
	f := &fakeTranscript{}
	api := transcriptAPI(t, f)
	for user, want := range map[string]struct {
		status int
		body   string
	}{"": {http.StatusUnauthorized, ErrNoIdentity}, "mallory": {http.StatusForbidden, ErrForbidden}} {
		rec := getTranscript(api, "/v2/tasks/7/transcript", user)
		if body := `{"error":"` + want.body + `"}` + "\n"; rec.Code != want.status || rec.Body.String() != body {
			t.Errorf("user %q = %d %s, want %d %s", user, rec.Code, rec.Body, want.status, body)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("refused requests read the store %v", f.calls)
	}
}

func TestTranscriptNotConfigured(t *testing.T) {
	rec := getTranscript(New(&fakeSchema{}, testBuild).WithOwner(testOwner), "/v2/tasks/7/transcript", testOwner)
	if want := `{"error":"` + ErrTranscriptNotConfigured + `"}` + "\n"; rec.Code != http.StatusServiceUnavailable || rec.Body.String() != want {
		t.Fatalf("unconfigured = %d %s, want 503 %s", rec.Code, rec.Body, want)
	}
}

func TestTranscriptMethods(t *testing.T) {
	api := transcriptAPI(t, &fakeTranscript{})
	req := httptest.NewRequest(http.MethodPost, "/v2/tasks/7/transcript", nil)
	req.Header.Set(HeaderUsername, testOwner)
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST = %d Allow %q, want 405 GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestTranscriptBusy(t *testing.T) {
	api := transcriptAPI(t, &fakeTranscript{})
	for range maxTranscriptRequests {
		api.transcriptSlots <- struct{}{}
	}
	rec := getTranscript(api, "/v2/tasks/7/transcript", testOwner)
	if want := `{"error":"busy"}` + "\n"; rec.Code != http.StatusServiceUnavailable || rec.Body.String() != want {
		t.Fatalf("full slots = %d %s, want 503 %s", rec.Code, rec.Body, want)
	}
}
