package notice

import (
	"encoding/json"
	"os"
	"testing"
)

// doing_texts.json holds the exact doing-unassigned notice text for these
// inputs: a Gordon notice with no legacy script before it, pinned like the
// others because vigie and sillage read notices.
func TestUnassignedTextGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/doing_texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"doing_unassigned": Unassigned{DoingBucket: "Doing", NoAgentLabel: "no-agent",
			AgentUsers: []string{"claude-opus", "claude-sonnet"}}.Text(),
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
