package notice

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

func TestMarkdownHelpers(t *testing.T) {
	cases := []struct{ name, got, want string }{
		{"text", mdText("#3 *a* _b_ `c` [d] <e> f|g ~h !i &j \\k\nl"),
			`\#3 \*a\* \_b\_ ` + "\\`c\\`" + ` \[d\] \<e\> f\|g \~h \!i \&j \\k l`},
		{"link", mdLink("o/r#1 [x]", "https://h/a b(c)<d>"), `[o/r\#1 \[x\]](https://h/a%20b%28c%29%3Cd%3E)`},
		{"text line breaks", mdText("a\r\nb\rc"), "a b c"},
		{"link line breaks", mdLink("x", "https://h/a\nb\rc"), "[x](https://h/a%0Ab%0Dc)"},
		{"code", mdCode("a`b\nc"), "`a'b c`"},
		{"code line breaks", mdCode("a\r\nb\rc"), "`a b c`"},
		{"codes", codes([]string{"a", "b"}), "`a`, `b`"},
		{"paragraphs", paragraphs("a", "", "b"), "a\n\nb"},
		{"fence", fenced("x"), "```\nx\n```"},
		{"longer fence", fenced("a ```` b"), "`````\na ```` b\n`````"},
		{"table cell", tableCell("`a|b`"), "`a\\|b`"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}

// TestHTML: an HTML notice (recorded before notices were Markdown) is
// read as it is; a Markdown one is rendered, its raw HTML dropped.
func TestHTML(t *testing.T) {
	for body, want := range map[string]string{
		"<p>OLD <code>x</code></p>":      "<p>OLD <code>x</code></p>",
		"NEW `x` <b>bold</b>":            "<p>NEW <code>x</code> <!-- raw HTML omitted -->bold<!-- raw HTML omitted --></p>",
		"MERGED.\n\n<!-- gordon:x=1 -->": "<p>MERGED.</p>\n<!-- raw HTML omitted -->",
		"CANCELLED: plain sentence.":     "<p>CANCELLED: plain sentence.</p>",
	} {
		if got := HTML(body); got != want {
			t.Errorf("HTML(%q) = %q, want %q", body, got, want)
		}
	}
	if !IsHTMLBody("<p>x</p>") || IsHTMLBody("x <p>") || IsHTMLBody("") {
		t.Error("IsHTMLBody: only a body starting with a tag is HTML")
	}
}

// TestMarkdownNoticesRenderAsTheirHTML pins that each one-paragraph
// notice, rendered from its Markdown, is byte for byte the HTML Gordon
// recorded before notices were Markdown (testdata/html): every reader
// that recognises a notice by its HTML reads both alike.
func TestMarkdownNoticesRenderAsTheirHTML(t *testing.T) {
	same := map[string][]string{
		"texts": {"cancel_stop", "chain_cycle", "chain_no_agent", "chain_started", "chain_started_nested",
			"chain_started_parallel", "chain_started_parallel_nested", "chain_stopped", "chain_waiting", "merge_held",
			"merged", "pr_open", "pr_open_ready", "pr_overlap", "start_link_fu_discuss", "start_link_impl", "stop"},
		"blockers_texts":  {"one_blocker", "two_blockers_one_unindexed"},
		"doing_texts":     {"doing_unassigned"},
		"readiness_texts": {"checks_missing_many", "checks_missing_one", "merge_refused", "ready", "ready_escaped", "round_limit_many", "round_limit_one"},
		"restart_texts":   {"gave_up", "gave_up_bare", "restart_bare"},
		"steps_texts":     {"done", "done_long_sha_edge", "done_short_sha", "failed"},
	}
	for file, keys := range same {
		md, old := goldenFile(t, "testdata/"+file+".json"), goldenFile(t, "testdata/html/"+file+".json")
		for _, k := range keys {
			if md[k] == "" || HTML(md[k]) != old[k] {
				t.Errorf("%s/%s: rendered\n%s\nwant\n%s", file, k, HTML(md[k]), old[k])
			}
		}
	}
}

// TestRecognisersReadBothForms: the multi-paragraph notices still read
// as their kind in either form.
func TestRecognisersReadBothForms(t *testing.T) {
	md, old := goldenFile(t, "testdata/texts.json"), goldenFile(t, "testdata/html/texts.json")
	for _, form := range []map[string]string{old, {"chain_done": HTML(md["chain_done"]),
		"chain_done_closed": HTML(md["chain_done_closed"])}} {
		if !IsChain(form["chain_done"], ChainDone) || DoneClosed(form["chain_done"]) ||
			!IsChain(form["chain_done_closed"], ChainDone) || !DoneClosed(form["chain_done_closed"]) {
			t.Errorf("chain-done notices not told apart: %q, %q", form["chain_done"], form["chain_done_closed"])
		}
		got := MergedPRs([][]event.TaskComment{{{Author: "gordon", Body: form["chain_done"]}}}, "gordon")
		if len(got) != 2 || got[1] != "https://github.com/o/r/pull/2?a=1&b=2" {
			t.Errorf("merged PRs of a chain-done notice: %v", got)
		}
	}
}

func goldenFile(t *testing.T, path string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for k, v := range raw {
		var s string
		if json.Unmarshal(v, &s) == nil {
			out[k] = s
		}
	}
	return out
}
