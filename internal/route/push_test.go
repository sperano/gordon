package route_test

import (
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const (
	pushSHA  = "4f2a9c1e0b7d3a5c8e6f1a2b3c4d5e6f7a8b9c0d"
	pushOld  = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	pushRepo = "sperano/hollingsworth"
	// dotFiles is Dot Files' Vikunja project in the defaults.
	dotFiles = 1
)

func pushRule(name string, paths ...string) profile.PushTask {
	return profile.PushTask{Name: name, Repository: pushRepo, Branch: "main", Paths: paths,
		ProjectID: dotFiles, Title: "Sync {short_sha}", Agent: "claude-opus"}
}

func pushRouter(rules ...profile.PushTask) route.Router {
	r := router()
	r.Config.PushTasks = rules
	return r
}

func pushDelivery(t *testing.T, repo, ref, after string, files ...string) event.Delivery {
	t.Helper()
	body := map[string]any{"ref": ref, "after": after, "repository": map[string]any{"full_name": repo},
		"commits": []map[string]any{{"added": []string{}, "removed": []string{}, "modified": files}}}
	return signed(t, event.SourceGitHub, map[string]string{"X-GitHub-Event": "push", "X-GitHub-Delivery": "p1"}, body)
}

func TestPushMatchesRepositoryBranchAndPaths(t *testing.T) {
	r := pushRouter(pushRule("agentshared", "helm/kelos/agentshared/**"), pushRule("readme", "*.md"))
	cases := []struct {
		name, repo, ref string
		files           []string
		outcome         route.Outcome
		reason          string
		rules           []string
	}{
		{"nested file", pushRepo, "refs/heads/main", []string{"helm/kelos/agentshared/sub/a.md"}, route.Act, "", []string{"agentshared"}},
		{"both rules", pushRepo, "refs/heads/main", []string{"README.md", "helm/kelos/agentshared/a.md"}, route.Act, "",
			[]string{"agentshared", "readme"}},
		{"star stays in its segment", pushRepo, "refs/heads/main", []string{"docs/README.md"}, route.Ignore,
			route.ReasonPushNotMatched, nil},
		{"sibling directory", pushRepo, "refs/heads/main", []string{"helm/kelos/agentshared-old/a.md"}, route.Ignore,
			route.ReasonPushNotMatched, nil},
		{"other branch", pushRepo, "refs/heads/mainline", []string{"README.md"}, route.Ignore, route.ReasonPushNotMatched, nil},
		{"tag", pushRepo, "refs/tags/main", []string{"README.md"}, route.Ignore, route.ReasonPushNotABranch, nil},
		{"other repository", "sperano/dotfiles", "refs/heads/main", []string{"README.md"}, route.Ignore, route.ReasonNotRouted, nil},
		{"no files", pushRepo, "refs/heads/main", nil, route.Ignore, route.ReasonPushNotMatched, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := r.Decide(pushDelivery(t, tc.repo, tc.ref, pushSHA, tc.files...), route.State{}, replay.Ledger{})
			expect(t, d, tc.outcome, tc.reason)
			var got []string
			for _, fd := range d.Families {
				if fd.Family != run.PushTask || fd.Project != "dotfiles" || fd.Outcome != route.Act || len(fd.Actions) != 1 {
					t.Fatalf("family %+v", fd)
				}
				want := action.Action{Key: "create-push-task:vikunja/project/1:" + fd.Actions[0].Value + ":" + pushSHA,
					Kind: action.CreatePushTask, Target: "vikunja/project/1", Value: fd.Actions[0].Value, Detail: pushSHA}
				if fd.Actions[0] != want {
					t.Fatalf("action %+v, want %+v", fd.Actions[0], want)
				}
				got = append(got, fd.Actions[0].Value)
			}
			if strings.Join(got, ",") != strings.Join(tc.rules, ",") {
				t.Fatalf("rules %v, want %v", got, tc.rules)
			}
		})
	}
}

// pushOfCommits is a push to main of n commits, each modifying file.
func pushOfCommits(t *testing.T, n int, file string) event.Delivery {
	t.Helper()
	commits := make([]map[string]any, n)
	for i := range commits {
		commits[i] = map[string]any{"modified": []string{file}}
	}
	body := map[string]any{"ref": "refs/heads/main", "after": pushSHA, "repository": map[string]any{"full_name": pushRepo},
		"commits": commits}
	return signed(t, event.SourceGitHub, map[string]string{"X-GitHub-Event": "push", "X-GitHub-Delivery": "p3"}, body)
}

// TestPushAtTheCommitCapMatchesEveryRule: a payload listing GitHub's
// maximum of commits may miss a changed file, so it matches every rule
// of the branch; one commit fewer matches on its files only.
func TestPushAtTheCommitCapMatchesEveryRule(t *testing.T) {
	const githubPushCommitCap = 2048
	r := pushRouter(pushRule("agentshared", "helm/kelos/agentshared/**"))
	d := r.Decide(pushOfCommits(t, githubPushCommitCap, "README.md"), route.State{}, replay.Ledger{})
	if len(d.Families) != 1 || d.Families[0].Outcome != route.Act ||
		d.Families[0].Actions[0] != action.PushTask(dotFiles, "agentshared", pushSHA) {
		t.Fatalf("at the cap: %+v, want the rule's create", d)
	}
	under := r.Decide(pushOfCommits(t, githubPushCommitCap-1, "README.md"), route.State{}, replay.Ledger{})
	expect(t, under, route.Ignore, route.ReasonPushNotMatched)
	other := pushRule("agentshared", "**")
	other.Branch = "release"
	capped := pushRouter(other).Decide(pushOfCommits(t, githubPushCommitCap, "README.md"), route.State{}, replay.Ledger{})
	expect(t, capped, route.Ignore, route.ReasonPushNotMatched)
}

func TestPushRefusesWhatARuleCannotTake(t *testing.T) {
	r := pushRouter(pushRule("agentshared", "**"))
	deleted := pushDelivery(t, pushRepo, "refs/heads/main", strings.Repeat("0", 40), "a")
	expect(t, r.Decide(deleted, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonPushDeleted)
	flagged := signed(t, event.SourceGitHub, map[string]string{"X-GitHub-Event": "push", "X-GitHub-Delivery": "p2"},
		map[string]any{"ref": "refs/heads/main", "after": pushSHA, "deleted": true, "repository": map[string]any{"full_name": pushRepo}})
	expect(t, r.Decide(flagged, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonPushDeleted)
	short := pushDelivery(t, pushRepo, "refs/heads/main", "4f2a9c1", "a")
	expect(t, r.Decide(short, route.State{}, replay.Ledger{}), route.Reject, route.ReasonMalformed)
	// A repository without a rule ignores any push, malformed or not.
	expect(t, pushRouter().Decide(short, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonNotRouted)
}

// doneTask is a done Dot Files task Gordon created for the rule's old commit.
func doneTask(r route.Router, rule string) *event.Task {
	return &event.Task{ID: 77, ProjectID: dotFiles, Done: true, Buckets: []string{"Done"},
		CreatedBy: r.Config.Policy.VikunjaServiceUser, Description: "<p>" + pushtask.MarkText(rule, pushOld) + "</p>"}
}

func taskUpdated(t *testing.T, task event.Task) event.Delivery {
	t.Helper()
	body := map[string]any{"event_name": "task.updated", "data": map[string]any{
		"task": map[string]any{"id": task.ID, "project_id": task.ProjectID, "done": task.Done},
		"doer": map[string]any{"username": "eric"}}}
	return signed(t, event.SourceVikunja, nil, body)
}

// catchUp is the decision's catch-up family, if any.
func catchUp(d route.Decision) (route.FamilyDecision, bool) {
	for _, fd := range d.Families {
		if fd.Family == run.PushTaskCatchUp {
			return fd, true
		}
	}
	return route.FamilyDecision{}, false
}

func TestPushCatchUp(t *testing.T) {
	r := pushRouter(pushRule("agentshared", "helm/kelos/agentshared/**"))
	cases := []struct {
		name    string
		head    *route.PushHead
		outcome route.Outcome
		reason  string
	}{
		{"moved with a matching change", &route.PushHead{SHA: pushSHA, Files: []string{"x", "helm/kelos/agentshared/a.md"}}, route.Act, ""},
		{"moved, listing truncated", &route.PushHead{SHA: pushSHA, Files: []string{"x"}, Truncated: true}, route.Act, ""},
		{"moved elsewhere only", &route.PushHead{SHA: pushSHA, Files: []string{"x"}}, route.Ignore, route.ReasonPushTaskCurrent},
		{"not moved", &route.PushHead{SHA: pushOld}, route.Ignore, route.ReasonPushTaskCurrent},
		{"not moved, matching listing", &route.PushHead{SHA: pushOld, Files: []string{"helm/kelos/agentshared/a.md"}, Truncated: true},
			route.Ignore, route.ReasonPushTaskCurrent},
		{"branch unread", nil, route.Retry, route.ReasonStateUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := doneTask(r, "agentshared")
			d := r.DecideAuthenticated(taskUpdated(t, *task), route.State{Task: task, PushHead: tc.head}, replay.Ledger{})
			fd, ok := catchUp(d)
			if !ok {
				t.Fatalf("no catch-up in %+v", d)
			}
			expectFamily(t, fd, run.PushTaskCatchUp, tc.outcome, tc.reason)
			if tc.outcome != route.Act {
				if len(fd.Actions) != 0 {
					t.Fatalf("actions %+v", fd.Actions)
				}
				return
			}
			if want := action.PushTask(dotFiles, "agentshared", pushSHA); len(fd.Actions) != 1 || fd.Actions[0] != want {
				t.Fatalf("actions %+v, want %+v", fd.Actions, want)
			}
		})
	}
}

// TestPushCatchUpTrustsOnlyGordonsTasks: a task with no catch-up is one
// that is not done, that another user created, whose mark names no rule
// or a rule of another project, or that carries no mark.
func TestPushCatchUpTrustsOnlyGordonsTasks(t *testing.T) {
	r := pushRouter(pushRule("agentshared", "**"))
	other := pushRule("elsewhere", "**")
	other.ProjectID = 3
	r.Config.PushTasks = append(r.Config.PushTasks, other)
	head := &route.PushHead{SHA: pushSHA, Files: []string{"a"}}
	edits := map[string]func(*event.Task){
		"undone":                  func(t *event.Task) { t.Done, t.Buckets = false, []string{"To-Do"} },
		"another creator":         func(t *event.Task) { t.CreatedBy = "eric" },
		"unknown rule":            func(t *event.Task) { t.Description = pushtask.MarkText("gone", pushOld) },
		"rule of another project": func(t *event.Task) { t.Description = pushtask.MarkText("elsewhere", pushOld) },
		"no mark":                 func(t *event.Task) { t.Description = "<p>agentshared " + pushOld + "</p>" },
	}
	for name, edit := range edits {
		task := doneTask(r, "agentshared")
		edit(task)
		d := r.DecideAuthenticated(taskUpdated(t, *task), route.State{Task: task, PushHead: head}, replay.Ledger{})
		if fd, ok := catchUp(d); ok {
			t.Errorf("%s: catch-up %+v", name, fd)
		}
	}
}

// TestPushCatchUpNeedsAServiceUser: with no Gordon Vikunja user
// configured, no task counts as Gordon's, an authorless one included.
func TestPushCatchUpNeedsAServiceUser(t *testing.T) {
	r := pushRouter(pushRule("agentshared", "**"))
	r.Config.Policy.VikunjaServiceUser = ""
	task := doneTask(r, "agentshared")
	if task.CreatedBy != "" {
		t.Fatalf("creator %q, want none", task.CreatedBy)
	}
	head := &route.PushHead{SHA: pushSHA, Files: []string{"a"}}
	d := r.DecideAuthenticated(taskUpdated(t, *task), route.State{Task: task, PushHead: head}, replay.Ledger{})
	if fd, ok := catchUp(d); ok {
		t.Fatalf("catch-up %+v", fd)
	}
}
