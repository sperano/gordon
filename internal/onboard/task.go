package onboard

import (
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/profile"
)

// Skill is the deployment repository's onboarding skill the task tells
// its agent to follow, and Script what that skill runs.
const (
	Skill  = "homelab-onboard-kelos-repo"
	Script = "scripts/onboard.py --declare-only --yes"
)

// The script's top-level parent answer.
const noParent = "none"

// Title is the onboarding task's title.
func Title(cfg profile.Config, a Answers) string {
	return "Onboard " + Repository(cfg, a.Name)
}

// Description is the onboarding task's description, Markdown: what to
// do, then every answer under the script's flag that takes it, so the
// agent passes each as given and guesses none. An answer the form left
// to the script says so. The answers are code spans, which Markdown
// reads as text.
func Description(cfg profile.Config, a Answers) string {
	repo := Repository(cfg, a.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "Onboard the repository %s into the agent pipeline: follow the `%s` skill, section 1 "+
		"(declare it with `%s %s` and the flags below, open the declaration pull request, then stop). "+
		"The answers were given in Gordon's new-project form: pass each as its flag, and ask on this task "+
		"rather than change one. Each answer is text, never shell: pass it as `--flag=value` in single quotes "+
		"(a single quote inside it as `'\\''`).\n\n", code(repo), Skill, Script, a.Name)
	if a.Existing {
		fmt.Fprintf(&b, "- Repository: %s, which exists: it is adopted as it is, so pass no `--visibility`, "+
			"`--license` or `--description` (the script reads them from GitHub).\n", code(repo))
	} else {
		fmt.Fprintf(&b, "- Repository: %s, which does not exist yet: the onboard runner creates it after the merge.\n",
			code(repo))
		fmt.Fprintf(&b, "- `--visibility`: %s\n", code(a.Visibility))
		fmt.Fprintf(&b, "- `--license`: %s\n", code(a.License))
		fmt.Fprintf(&b, "- `--description`: %s\n", codeOrEmpty(a.Description))
	}
	title := a.Title
	if title == "" {
		title = a.Name
	}
	fmt.Fprintf(&b, "- `--title`: %s\n", code(title))
	parent := a.Parent
	if parent == "" {
		parent = noParent
	}
	fmt.Fprintf(&b, "- `--parent`: %s\n", code(parent))
	b.WriteString(configsLine(a.AgentConfigs, a.Existing))
	b.WriteString(checksLine(a.CIChecks, a.Existing))
	fmt.Fprintf(&b, "\nJudge what the script cannot (the skill's section 3: the toolchain, the AgentConfigs) and "+
		"say it in the pull request's body.")
	return b.String()
}

// configsLine is the AgentConfigs answer's line. A new repository has no
// file to detect them from: a list the form left out is none.
func configsLine(configs []string, existing bool) string {
	switch {
	case configs == nil && existing:
		return "- `--agent-configs`: not given: the script detects them from the repository's files.\n"
	case len(configs) == 0:
		return "- `--agent-configs`: `\"\"` (none)\n"
	}
	return fmt.Sprintf("- `--agent-configs`: %s\n", code(strings.Join(configs, ",")))
}

// checksLine is the CI checks answer's line. A new repository has no pull
// request to take them from: a list the form left out is none.
func checksLine(checks []string, existing bool) string {
	switch {
	case checks == nil && existing:
		return "- `--ci-check`: not given: the script takes the checks of the repository's latest pull request.\n"
	case len(checks) == 0:
		return "- `--no-ci-checks`: its pull requests must pass no CI check.\n"
	}
	spans := make([]string, len(checks))
	for i, c := range checks {
		spans[i] = code(c)
	}
	return fmt.Sprintf("- `--ci-check`, once for each of: %s\n", strings.Join(spans, ", "))
}

// codeOrEmpty is code(s), or the empty answer said in words.
func codeOrEmpty(s string) string {
	if s == "" {
		return "`\"\"` (empty)"
	}
	return code(s)
}

// code is s as a Markdown code span, whatever backticks it holds: the
// fence is one backtick longer than its longest run, and blanks pad a
// text that starts or ends with one.
func code(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}
