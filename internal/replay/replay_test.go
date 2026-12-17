package replay

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const fixtureDir = "testdata"

// minFixtures is the committed fixture count: deleting one fails, and
// the glob cannot silently match nothing.
const minFixtures = 69

func load(t *testing.T) []Fixture {
	t.Helper()
	fixtures, err := Load(fixtureDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) < minFixtures {
		t.Fatalf("loaded %d fixtures, want at least %d", len(fixtures), minFixtures)
	}
	return fixtures
}

func canonical(t *testing.T, d route.Decision) string {
	t.Helper()
	out, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestReplayDecisions checks every fixture's exact decision.
func TestReplayDecisions(t *testing.T) {
	for _, f := range load(t) {
		t.Run(f.Name, func(t *testing.T) {
			got, err := f.Run()
			if err != nil {
				t.Fatal(err)
			}
			if g, w := canonical(t, got), canonical(t, f.Expect); g != w {
				t.Errorf("decision differs\n got: %s\nwant: %s", g, w)
			}
		})
	}
}

// TestFixturesCoverOutcomes keeps a representative fixture for every
// outcome the acceptance names.
func TestFixturesCoverOutcomes(t *testing.T) {
	seen := map[route.Outcome]bool{}
	for _, f := range load(t) {
		seen[f.Expect.Outcome] = true
	}
	for _, o := range []route.Outcome{route.Dispatch, route.Act, route.Ignore, route.Reject,
		route.Duplicate, route.Stale, route.Conflict, route.Retry} {
		if !seen[o] {
			t.Errorf("no fixture expects %s", o)
		}
	}
}

func TestBuildSignatureModes(t *testing.T) {
	f := Fixture{Name: "x", Delivery: Delivery{Source: "github", Body: json.RawMessage(`{"a": 1}`)}}
	d, err := f.Build()
	if err != nil {
		t.Fatal(err)
	}
	if string(d.Body) != `{"a":1}` {
		t.Errorf("body %q, want compacted", d.Body)
	}
	// HMAC-SHA256 of {"a":1} under FixtureKey, computed with Python's hmac.
	const want = "sha256=e61b6c517214507b603ebbfa23647a3ae5f31905e187d49856c3a8bb524b415f"
	if got := d.Header("X-Hub-Signature-256"); got != want {
		t.Errorf("signature %q, want %q", got, want)
	}
	f.Delivery.Signature = SignatureMissing
	f.Delivery.Headers = map[string]string{"x-hub-signature-256": want, "X-Other": "kept"}
	d, err = f.Build()
	if err != nil {
		t.Fatal(err)
	}
	if d.Header("X-Hub-Signature-256") != "" || d.Header("X-Other") != "kept" {
		t.Errorf("missing-signature headers %v, want only X-Other", d.Headers)
	}
	f.Delivery.Signature = "bogus"
	if _, err := f.Build(); err == nil || err.Error() != `x: unknown signature mode "bogus"` {
		t.Errorf("unknown signature mode: err %v", err)
	}
}

// TestBuildLeavesUnknownSourceUnsigned: a source the receiver has no
// signature scheme for (Vikunja's, a command's) is built as sent, its
// headers kept and none added, rather than failing to sign.
func TestBuildLeavesUnknownSourceUnsigned(t *testing.T) {
	f := Fixture{Name: "x", Delivery: Delivery{Source: "vikunja", Headers: map[string]string{"X-Vikunja-Signature": "sig"},
		Body: json.RawMessage(`{"a": 1}`)}}
	d, err := f.Build()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"X-Vikunja-Signature": "sig"}; !maps.Equal(d.Headers, want) {
		t.Errorf("headers %v, want %v", d.Headers, want)
	}
}

// TestAuthenticated: a command and a delivery carrying Gordon's synthetic
// header skip the receiver; a webhook, of any source, does not.
func TestAuthenticated(t *testing.T) {
	cases := []struct {
		name    string
		d       Delivery
		skipped bool
	}{
		{"command", Delivery{Source: "command"}, true},
		{"synthetic", Delivery{Source: "vikunja", Headers: map[string]string{"x-gordon-synthetic": "requeue"}}, true},
		{"empty synthetic header", Delivery{Source: "vikunja", Headers: map[string]string{"X-Gordon-Synthetic": ""}}, false},
		{"vikunja webhook", Delivery{Source: "vikunja"}, false},
		{"github webhook", Delivery{Source: "github"}, false},
	}
	for _, c := range cases {
		if got := (Fixture{Delivery: c.d}).Authenticated(); got != c.skipped {
			t.Errorf("%s: Authenticated() = %v, want %v", c.name, got, c.skipped)
		}
	}
}

func TestLoadRefusesTrailingData(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.json"), []byte(`{"description":"a"} {"description":"b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	want := filepath.Join(dir, "a.json") + ": trailing data after the fixture"
	if err == nil || err.Error() != want {
		t.Errorf("err %v, want %q", err, want)
	}
}

// TestLedgerTaskRunsByName pins the replay ledger's task runs in name
// order, as the store's: fixture order would change which runs a
// cancellation notice lists first.
func TestLedgerTaskRunsByName(t *testing.T) {
	l := Ledger{Runs: []route.RunRecord{
		{Name: "vikunja-sillage-claude-opus-5", TaskID: 5, Family: run.TaskImplement},
		{Name: "vikunja-other-6", TaskID: 6, Family: run.TaskImplement},
		{Name: "vikunja-sillage-claude-opus-5-retry1", TaskID: 5, Family: run.TaskImplement},
	}}
	var got []string
	for _, r := range l.TaskRuns(5, run.AgentFamilies) {
		got = append(got, r.Name)
	}
	want := []string{"vikunja-sillage-claude-opus-5", "vikunja-sillage-claude-opus-5-retry1"}
	if !slices.Equal(got, want) {
		t.Errorf("TaskRuns = %v, want %v", got, want)
	}
}
