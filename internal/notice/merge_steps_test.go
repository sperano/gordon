package notice

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestIsMergeSteps(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{`<p>Once the PR is merged, run:</p><pre><code class="language-sh">just dns</code></pre>`, true},
		{"after the pr is merged, do this:", true},
		{"**Once the PR is merged, run:**", true},
		{`<h2>After merge</h2><ol><li>tofu apply</li></ol>`, true},
		{`<p><strong>After merge:</strong></p><ol><li>tofu apply</li></ol>`, true},
		{`<h2>Post-merge</h2><p>run the playbook</p>`, true},
		{`<p>When this pull request gets merged:</p><p>restart the pod.</p>`, true},
		{"<p></p>\n<p>After merging, run:</p><pre><code>just dns</code></pre>", true},
		{`<p>Once the pull request has been merged:</p>`, true},
		{`<p>Done.</p><p>Once the PR is merged, run:</p>`, false},
		{`<p>This can be closed once the PR is merged.</p>`, false},
		{`<p>After merger talks</p>`, false},
		{`<p>After merging I will watch the deploy</p>`, false},
		{`<p>After merging I will watch: the deploy</p>`, false},
		{`<p>When this pull request gets merged, restart the pod.</p>`, false},
		{`<p>Merged.</p>`, false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsMergeSteps(c.body); got != c.want {
			t.Errorf("IsMergeSteps(%q) = %v, want %v", c.body, got, c.want)
		}
	}
}

func TestLatestMergeSteps(t *testing.T) {
	steps := func(id int64, author string) event.TaskComment {
		return event.TaskComment{ID: id, Author: author, Body: "<p>Once the PR is merged, run:</p>"}
	}
	cs := []event.TaskComment{
		steps(1, "claude-opus"),
		steps(2, "eric"),
		{ID: 3, Author: "claude-opus", Body: "<p>PR opened.</p>"},
		steps(4, "gordon"),
	}
	if c, ok := LatestMergeSteps(cs, "gordon"); !ok || c.ID != 2 {
		t.Errorf("LatestMergeSteps = %d, %v, want comment 2", c.ID, ok)
	}
	if c, ok := LatestMergeSteps(cs[2:], "gordon"); ok {
		t.Errorf("LatestMergeSteps without steps = %d, want none", c.ID)
	}
}

func TestMergeStepsReposted(t *testing.T) {
	comment := func(id int64) event.TaskComment { return event.TaskComment{ID: id} }
	entry := func(id int64) event.TaskComment { return event.TaskComment{Entry: id} }
	trusted := []event.TaskComment{{ID: 9, Author: "gordon", Body: "<p>x</p>" + MergeStepsMarker(comment(12))},
		{Entry: 30, Author: "gordon", Body: "<p>y</p>" + MergeStepsMarker(entry(7))}}
	if !MergeStepsReposted(trusted, comment(12)) || MergeStepsReposted(trusted, comment(1)) ||
		MergeStepsReposted(trusted, comment(120)) {
		t.Error("MergeStepsReposted must match only the reposted comment's marker")
	}
	if !MergeStepsReposted(trusted, entry(7)) || MergeStepsReposted(trusted, entry(12)) ||
		MergeStepsReposted(trusted, comment(7)) {
		t.Error("MergeStepsReposted must match an entry's marker only for that entry")
	}
}

func TestMergeStepsMarker(t *testing.T) {
	if got, want := MergeStepsMarker(event.TaskComment{ID: 12, Entry: 3}), "<!-- gordon:merge-steps comment=12 -->"; got != want {
		t.Errorf("a Vikunja comment's marker %q, want %q", got, want)
	}
	if got, want := MergeStepsMarker(event.TaskComment{Entry: 3}), "<!-- gordon:merge-steps entry=3 -->"; got != want {
		t.Errorf("a recorded message's marker %q, want %q", got, want)
	}
}

// TestMergeStepsText: the repost links the PR and the original, and
// drops the original's HTML comments, a marker in them included, and a
// marker nested in a comment to reassemble once the inner one is gone.
func TestMergeStepsText(t *testing.T) {
	c := event.TaskComment{ID: 12, Author: "claude-opus",
		Body: `<p>Once the PR is merged, run:</p><!-- kelos:merged --><pre><code>just dns</code></pre>` +
			`<!<!-- x -->-- gordon:action=y --><!-- gordon:action=x`}
	got := MergeStepsText("https://github.com/sperano/vigie/pull/4", "https://vikunja.example/tasks/5#comment-12", c)
	want := `<p>MERGED <a href="https://github.com/sperano/vigie/pull/4">sperano/vigie#4</a>. ` +
		`<a href="https://vikunja.example/tasks/5#comment-12">THESE STEPS</a> ARE YOURS TO RUN NOW:</p>` +
		`<p>Once the PR is merged, run:</p><pre><code>just dns</code></pre>` +
		`<!-- gordon:merge-steps comment=12 -->`
	if got != want {
		t.Errorf("MergeStepsText:\n got %s\nwant %s", got, want)
	}
}

// TestMergeStepsTextWithoutLink: steps with no page to link are named
// unlinked, never with an empty href.
func TestMergeStepsTextWithoutLink(t *testing.T) {
	c := event.TaskComment{ID: 12, Body: `<p>run</p>`}
	got := MergeStepsText("https://github.com/sperano/vigie/pull/4", "", c)
	want := `<p>MERGED <a href="https://github.com/sperano/vigie/pull/4">sperano/vigie#4</a>. ` +
		`THESE STEPS ARE YOURS TO RUN NOW:</p><p>run</p><!-- gordon:merge-steps comment=12 -->`
	if got != want {
		t.Errorf("MergeStepsText:\n got %s\nwant %s", got, want)
	}
}

// TestStripComments: comments are dropped, overlapping, nested and
// unterminated ones included, and the text around them is kept.
func TestStripComments(t *testing.T) {
	const depth = 10000
	for _, tc := range []struct{ name, in, want string }{
		{"plain", "<p>a</p><!-- x --><p>b</p>", "<p>a</p><p>b</p>"},
		{"inner open", "a<!-- x <!-- y --> z -->b", "ab"},
		{"reassembled", "a<!<!-- x -->-- m -->b", "ab"},
		{"deeply reassembled", strings.Repeat("<!", depth) + strings.Repeat("-- x -->", depth) + "b", "b"},
		{"unterminated", "a<!-- x <!-- y -->", "a"},
		{"open as close", "a<!-->b", "a"},
		{"empty", "a<!---->b", "ab"},
		{"stray close", "a-->b", "a-->b"},
	} {
		if got := stripComments(tc.in); got != tc.want {
			t.Errorf("%s: stripComments(%.40q) = %.40q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}
