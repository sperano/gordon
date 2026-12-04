package notice

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// blockers_texts.json holds the exact blocker-wait notice text for these
// inputs: a Gordon notice with no legacy script before it, pinned like the
// others because vigie and sillage read notices.
func TestBlockedTextGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/blockers_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	web := "https://vikunja.example/"
	cases := map[string]string{
		"one_blocker": Blocked{Web: web, DoingBucket: "Doing",
			Blockers: []event.Task{{ID: 41, Index: 3, Title: "Ship <the> API"}}}.Text(),
		"two_blockers_one_unindexed": Blocked{Web: web, DoingBucket: "Doing",
			Blockers: []event.Task{{ID: 41, Index: 3, Title: "First"}, {ID: 5000, Title: "Other project"}}}.Text(),
	}
	if len(cases) != len(l) {
		t.Fatalf("%d cases for %d golden texts", len(cases), len(l))
	}
	for key, got := range cases {
		if got != l[key] {
			t.Errorf("%s:\n got %s\nwant %s", key, got, l[key])
		}
	}
}
