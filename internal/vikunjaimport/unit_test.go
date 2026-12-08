package vikunjaimport

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

func TestRewriterFindsAndRewritesAttachmentLinks(t *testing.T) {
	rw, err := NewRewriter(testAPI, "https://tasks.example")
	if err != nil {
		t.Fatal(err)
	}
	body := `<img src="https://vikunja.example/api/v1/tasks/1/attachments/7">` +
		`<a href="/api/v1/tasks/2/attachments/8">f</a>` +
		`<img src="https://tasks.example/api/v1/tasks/1/attachments/9">` +
		`<img src="https://evil.example/api/v1/tasks/1/attachments/10">` +
		`<img src="https://vikunja.example/api/v1/tasks/1/attachments/7">`
	if got := rw.Refs(body); !slices.Equal(got, []int64{7, 8, 9}) {
		t.Fatalf("refs %v, want 7 8 9 (another host's link is no attachment of this Vikunja)", got)
	}
	out := rw.Apply(body, map[int64]int64{7: 70, 9: 90})
	want := `<img src="/api/attachments/70">` + `<a href="/api/v1/tasks/2/attachments/8">f</a>` +
		`<img src="/api/attachments/90">` + `<img src="https://evil.example/api/v1/tasks/1/attachments/10">` +
		`<img src="/api/attachments/70">`
	if out != want {
		t.Fatalf("rewritten\n%s\nwant\n%s", out, want)
	}
}

func TestRetryRetriesOnlyTransientReads(t *testing.T) {
	var waits []time.Duration
	r := Retry{Attempts: 3, Backoff: worker.Backoff{Base: time.Second, Max: time.Minute},
		Sleep: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }}
	calls := 0
	err := r.do(ctx, func() error { calls++; return errUnavailable })
	if !errors.Is(err, errUnavailable) || calls != 3 || len(waits) != 2 {
		t.Fatalf("unavailable: %v after %d calls, %d waits", err, calls, len(waits))
	}
	calls = 0
	notFound := &upstream.Error{Class: upstream.NotFound}
	if err := r.do(ctx, func() error { calls++; return notFound }); err != notFound || calls != 1 {
		t.Fatalf("not found: %v after %d calls, want one", err, calls)
	}
	calls = 0
	storeErr := errors.New("store")
	if err := r.do(ctx, func() error { calls++; return storeErr }); err != storeErr || calls != 1 {
		t.Fatalf("a store error: %v after %d calls, want one", err, calls)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if err := (Retry{Attempts: 2}).do(c, func() error { return errUnavailable }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait: %v", err)
	}
}

func TestReportPrintsCountsAndNoBodies(t *testing.T) {
	p := &ProjectReport{Name: "alpha", VikunjaID: 10, Routed: true, Imported: true, Open: 1,
		Tasks: Counts{Add: 1}, Unmodeled: map[string]int{"copiedto": 2}, Differences: []string{"task 1: no task row"},
		digest: []string{digestOf(1, "description", "<p>secret body</p>")}}
	unrouted := &ProjectReport{Name: "archive:Old", VikunjaID: 20, Closed: 3, Listed: true, Archived: true,
		Listing: []string{"task 7: in the global listing, not in the project's"}}
	var b strings.Builder
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	Report{Unrouted: UnroutedReport, Projects: []*ProjectReport{p, unrouted}, ListedFrom: at,
		ListedTo: at.Add(time.Minute)}.Print(&b)
	out := b.String()
	for _, want := range []string{"dry run", "tasks       new 1", "copiedto 2", "difference: task 1: no task row",
		"body digest", "NOT IMPORTED", "differences: 2", "routed; archived state unknown",
		"vikunja listed from 2026-12-07T10:00:00Z to 2026-12-07T10:01:00Z (UTC)",
		"NOT IMPORTED (--unrouted=archive imports it); ARCHIVED in Vikunja",
		"  listing: task 7: in the global listing, not in the project's"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret") {
		t.Fatalf("report quotes a body:\n%s", out)
	}
}

func TestSameJSONIgnoresSpellingOnly(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{`{"a":1,"b":[1,2]}`, "{ \"b\": [1, 2],\n \"a\": 1.0 }", true},
		{`{"id":9007199254740993}`, `{"id":9007199254740992}`, false},
		{`{"n":1e2}`, `{"n":100}`, true},
		{`{"a":1}`, `{"a":"1"}`, false},
		{`{"a":null}`, `{}`, false},
		{`{"a":1}`, `{"a":1} {}`, false},
		{`{"a":1}`, `{"a":1}x`, false},
		{`{"a":1}`, "{\"a\":1}\n", true},
		{`{"a":1}`, `not json`, false},
		{``, ``, false},
	} {
		if got := sameJSON([]byte(c.a), []byte(c.b)); got != c.same {
			t.Errorf("sameJSON(%s, %s) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}

func TestSnapshotWithoutNUL(t *testing.T) {
	for _, c := range []struct {
		in, want string
		found    bool
	}{
		{`{"title":"a\u0000b","n":12345678901234567890}`, `{"n":12345678901234567890,"title":"ab"}`, true},
		{`{"k\u0000":["x\u0000",1.50]}`, `{"k":["x",1.50]}`, true},
		{`{"literal":"a\\u0000b"}`, `{"literal":"a\\u0000b"}`, false},
		{`{"plain":"ab"}`, `{"plain":"ab"}`, false},
		{`{"broken":"\u0000`, `{"broken":"\u0000`, false},
	} {
		got, found := snapshotWithoutNUL(json.RawMessage(c.in))
		if string(got) != c.want || found != c.found {
			t.Errorf("snapshotWithoutNUL(%s) = %s, %v; want %s, %v", c.in, got, found, c.want, c.found)
		}
	}
}

func TestUnknownProjectNameIsRefusedBeforeListing(t *testing.T) {
	fake := newFake()
	im := &Importer{Vikunja: fake, Config: testConfig()}
	_, err := im.Run(ctx, Options{Projects: []string{"alpha", "alhpa"}})
	want := `--project "alhpa": no routed project has that name`
	if err == nil || err.Error() != want {
		t.Fatalf("Run: %v, want %s", err, want)
	}
	if fake.projectReads != 0 {
		t.Fatalf("Vikunja's projects read %d times before the refusal, want none", fake.projectReads)
	}
}

// TestRewriterLeavesPathsOfOtherHosts: a Vikunja attachment path inside
// another host's URL (scheme-relative, another scheme, under a prefix) is
// left; a host-relative one in an attribute, a Markdown link or text is
// rewritten.
func TestRewriterLeavesPathsOfOtherHosts(t *testing.T) {
	rw, err := NewRewriter(testAPI)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[int64]int64{7: 70}
	for _, body := range []string{
		`<img src="//evil.example/api/v1/tasks/1/attachments/7">`,
		`<a href="ftp://evil.example/api/v1/tasks/1/attachments/7">f</a>`,
		`<img src="https://evil.example/mirror/api/v1/tasks/1/attachments/7">`,
	} {
		if refs := rw.Refs(body); len(refs) != 0 {
			t.Errorf("Refs(%s) = %v, want none", body, refs)
		}
		if out := rw.Apply(body, stored); out != body {
			t.Errorf("Apply(%s) = %s, want it unchanged", body, out)
		}
	}
	for body, want := range map[string]string{
		`<img src='/api/v1/tasks/1/attachments/7'>`: `<img src='/api/attachments/70'>`,
		`[f](/api/v1/tasks/1/attachments/7)`:        `[f](/api/attachments/70)`,
		`/api/v1/tasks/1/attachments/7 and more`:    `/api/attachments/70 and more`,
	} {
		if out := rw.Apply(body, stored); out != want {
			t.Errorf("Apply(%s) = %s, want %s", body, out, want)
		}
	}
}

// TestBodyDigest: a body's line is its task, key and SHA-256; the digest
// is the SHA-256 of the sorted lines, whatever order they came in.
func TestBodyDigest(t *testing.T) {
	const xSum = "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881"
	if got := digestOf(1, "description", "x"); got != "1 description "+xSum {
		t.Fatalf("digestOf = %q", got)
	}
	p := &ProjectReport{digest: []string{"2 vikunja/comment/20 0b", "1 description 0a"}}
	const want = "a5c141f66130abcfc0c76d38009613581f0aee6c325753a794180ce8c49def64"
	if got := p.BodyDigest(); got != want {
		t.Fatalf("BodyDigest = %s, want %s", got, want)
	}
}
