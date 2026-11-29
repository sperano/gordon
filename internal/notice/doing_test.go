package notice

import "testing"

func TestUnassignedText(t *testing.T) {
	got := Unassigned{DoingBucket: "Doing", NoAgentLabel: "no-agent", AgentUsers: []string{"claude-opus", "claude-sonnet"}}.Text()
	want := "<p>THIS CARD IS IN <code>Doing</code>, BUT NO AGENT USER IS ASSIGNED TO IT, SO NO AGENT WILL START. " +
		"ASSIGN EXACTLY ONE OF <code>claude-opus</code>, <code>claude-sonnet</code> AND THE AGENT STARTS ON THAT " +
		"EDIT. IF THIS ONE IS YOURS, ADD <code>no-agent</code> AND I'LL STAY OUT OF IT.</p>" +
		"<!-- kelos:doing-unassigned -->"
	if got != want {
		t.Fatalf("text\n%s\nwant\n%s", got, want)
	}
}
