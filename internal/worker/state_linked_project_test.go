package worker

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
)

// TestStateReaderIgnoresAnotherProjectsTask: a pull request whose
// kelos/task-<Gordon id> branch names a task of a project of another
// repository takes nothing from that task's row (agent, effort, flag, choices) nor its
// labels, only its own project's default agent and the Gordon id
// its runs lead with, and the reason is logged.
func TestStateReaderIgnoresAnotherProjectsTask(t *testing.T) {
	cfg := profiletest.Defaults()
	proj := cfg.Projects[0].Name
	pr := fixedPRs{pr: event.PullRequest{Number: 3, Author: cfg.Policy.GitHubOwner, State: event.PullRequestOpen,
		HeadRef: "kelos/task-5"}}
	linked := &fakeLinked{projects: map[int64]string{5: "elsewhere"}, agents: map[int64]string{5: "gpt-sol"},
		efforts: map[int64]string{5: "high"}, defaults: map[string]string{proj: "claude-sonnet"}, suggestions: map[int64]bool{5: true},
		resources: map[int64]route.Resources{5: {Cores: "cores:8", Memory: "memory:16"}}}
	tasks := taskFive()
	var logs bytes.Buffer
	r := StateReader{Config: cfg, PRs: pr, Linked: linked, Tasks: tasks, Log: slog.New(slog.NewTextHandler(&logs, nil))}
	st, err := r.Read(context.Background(), prCommentEvent(cfg), replay.Ledger{})
	if err != nil || st.PRTask == nil {
		t.Fatalf("state %+v, %v", st, err)
	}
	if got := *st.PRTask; !got.Row || got.Ref.ID != 5 || got.Agent != "" || got.Effort != "" || got.DefaultAgent != "claude-sonnet" ||
		len(got.Labels) != 0 || got.FixSuggestions || got.Resources != (route.Resources{}) {
		t.Errorf("linked task %+v, want task 5's link with only the project's default agent", got)
	}
	if tasks.reads != 0 {
		t.Errorf("%d task reads, want none: another project's labels select no cores", tasks.reads)
	}
	if out := logs.String(); !strings.Contains(out, "linked task belongs to a project of another repository") ||
		!strings.Contains(out, "task_project=elsewhere") {
		t.Errorf("log %q, want the reason", out)
	}
	if v := (route.Router{Config: cfg}).PRVariant(*st.PRTask); v != "claude-sonnet" {
		t.Errorf("variant %q, want the project's default agent", v)
	}
}

// TestReadinessIgnoresAnotherProjectsFlag: the readiness gate takes the
// fix-suggestions flag only from a task of a project of the pull
// request's repository, its own or one sharing it.
func TestReadinessIgnoresAnotherProjectsFlag(t *testing.T) {
	cfg := profiletest.Defaults()
	proj := cfg.Projects[0]
	sibling := proj
	sibling.Name = "sibling"
	other := cfg.Projects[1]
	if other.Repository == proj.Repository {
		t.Fatalf("projects %s and %s share a repository", proj.Name, other.Name)
	}
	cfg.Projects = append(cfg.Projects, sibling)
	for _, c := range []struct {
		project string
		want    bool
	}{{proj.Name, true}, {sibling.Name, true}, {other.Name, false}, {"elsewhere", false}} {
		linked := &fakeLinked{projects: map[int64]string{54: c.project}, suggestions: map[int64]bool{54: true}}
		rd := route.Readiness{PullRequest: event.PullRequest{Repository: proj.Repository, Number: 4}}
		if err := (StateReader{Config: cfg, Linked: linked}).readFixSuggestions(context.Background(), &rd, 54); err != nil ||
			rd.FixSuggestions != c.want {
			t.Errorf("task of %s: flag %v, %v; want %v", c.project, rd.FixSuggestions, err, c.want)
		}
	}
}
