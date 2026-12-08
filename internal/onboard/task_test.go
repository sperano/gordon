package onboard

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/notice"
)

const freshDescription = "Onboard the repository `sperano/courge` into the agent pipeline: follow the " +
	"`homelab-onboard-kelos-repo` skill, section 1 (declare it with `scripts/onboard.py --declare-only --yes courge` " +
	"and the flags below, open the declaration pull request, then stop). The answers were given in Gordon's " +
	"new-project form: pass each as its flag, and ask on this task rather than change one. Each answer is text, " +
	"never shell: pass it as `--flag=value` in single quotes (a single quote inside it as `'\\''`).\n\n" +
	"- Repository: `sperano/courge`, which does not exist yet: the onboard runner creates it after the merge.\n" +
	"- `--visibility`: `private`\n" +
	"- `--license`: `none`\n" +
	"- `--description`: `A squash`\n" +
	"- `--title`: `Courge`\n" +
	"- `--parent`: `none`\n" +
	"- `--agent-configs`: `go-service,web`\n" +
	"- `--ci-check`, once for each of: `test`, `build (linux)`\n" +
	"\nJudge what the script cannot (the skill's section 3: the toolchain, the AgentConfigs) and say it in the " +
	"pull request's body."

func TestTaskOfANewRepository(t *testing.T) {
	if got := Title(testConfig(), fresh()); got != "Onboard sperano/courge" {
		t.Errorf("Title = %q", got)
	}
	if got := Description(testConfig(), fresh()); got != freshDescription {
		t.Errorf("Description =\n%s\nwant\n%s", got, freshDescription)
	}
}

// TestTaskSaysWhatIsLeftToTheScript: an existing repository gives no
// visibility, license or description, and each list the form left out
// says the script decides it; an empty one says none.
func TestTaskSaysWhatIsLeftToTheScript(t *testing.T) {
	got := Description(testConfig(), Answers{Name: "courge", Existing: true, Parent: "hollingsworth"})
	for _, want := range []string{
		"- Repository: `sperano/courge`, which exists: it is adopted as it is, so pass no `--visibility`, " +
			"`--license` or `--description` (the script reads them from GitHub).\n",
		"- `--title`: `courge`\n",
		"- `--parent`: `hollingsworth`\n",
		"- `--agent-configs`: not given: the script detects them from the repository's files.\n",
		"- `--ci-check`: not given: the script takes the checks of the repository's latest pull request.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("description lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "- `--visibility`") || strings.Contains(got, "- `--license`") {
		t.Errorf("an existing repository's description gives a visibility or a license:\n%s", got)
	}
	none := fresh()
	none.Description, none.AgentConfigs, none.CIChecks = "", []string{}, []string{}
	got = Description(testConfig(), none)
	for _, want := range []string{"- `--description`: `\"\"` (empty)\n", "- `--agent-configs`: `\"\"` (none)\n",
		"- `--no-ci-checks`: its pull requests must pass no CI check.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("description lacks %q:\n%s", want, got)
		}
	}
}

// TestAnswersStayTextOnceRendered: an answer's Markdown and HTML reach
// the task as the text written, inside its code span.
func TestAnswersStayTextOnceRendered(t *testing.T) {
	a := fresh()
	a.Description = "the `best` <b>squash</b> **ever** [x](http://e)"
	a.Title = "`"
	html := notice.Markdown(Description(testConfig(), a))
	for _, want := range []string{
		"<code>the `best` &lt;b&gt;squash&lt;/b&gt; **ever** [x](http://e)</code>",
		"<code>--title</code>: <code>`</code>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered description lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<b>") || strings.Contains(html, "<strong>") || strings.Contains(html, "<a ") {
		t.Errorf("an answer was rendered as markup:\n%s", html)
	}
}

func TestCode(t *testing.T) {
	for in, want := range map[string]string{"a": "`a`", "a`b": "``a`b``", "`": "`` ` ``", "a``b`c": "```a``b`c```"} {
		if got := code(in); got != want {
			t.Errorf("code(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestNewRepositoryWithoutListsTakesNone: a new repository has nothing
// for the script to detect a list from, so one the caller left out is
// none, never "the script detects them".
func TestNewRepositoryWithoutListsTakesNone(t *testing.T) {
	a := fresh()
	a.AgentConfigs, a.CIChecks = nil, nil
	got := Description(testConfig(), a)
	for _, want := range []string{"- `--agent-configs`: `\"\"` (none)\n", "- `--no-ci-checks`: its pull requests must pass no CI check.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("Description lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "the script") && strings.Contains(got, "detects") {
		t.Errorf("Description leaves a list of a new repository to the script:\n%s", got)
	}
}
