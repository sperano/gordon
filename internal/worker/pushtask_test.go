package worker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/pushtask"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/upstream"
)

const (
	pushOld  = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	pushHead = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a291807"
	// pushProject is Dot Files in the defaults; otherProject Hollingsworth.
	pushProject, otherProject = 1, 3
)

// pushConfig is the defaults with one rule creating its tasks in Dot Files.
func pushConfig() profile.Config {
	cfg := profiletest.Defaults()
	cfg.PushTasks = []profile.PushTask{{Name: "agentshared", Repository: "sperano/hollingsworth", Branch: "main",
		Paths: []string{"helm/kelos/agentshared/**"}, ProjectID: pushProject, Title: "Sync {short_sha}",
		Agent: "claude-opus"}}
	return cfg
}

// oneTask serves the same task for every id.
type oneTask struct{ task event.Task }

func (o oneTask) Task(context.Context, int64) (event.Task, error) { return o.task, nil }

func (o oneTask) TaskComments(context.Context, int64) ([]event.TaskComment, error) { return nil, nil }

func pushTaskUpdated(project int64) event.Event {
	return event.Event{Kind: event.TaskUpdated,
		OnTask: &event.OnTask{Task: event.Task{ID: 9, ProjectID: project}}}
}

func markedTask(project int64, done bool, creator string) event.Task {
	return event.Task{ID: 9, ProjectID: project, Done: done, CreatedBy: creator,
		Description: "<p>" + pushtask.MarkText("agentshared", pushOld) + "</p>"}
}

// TestStateReaderReadsThePushTaskBranch: a done task the rule created
// reads the rule's branch since the task's commit; an undone one, one
// another user created and one outside the rule's project read nothing.
func TestStateReaderReadsThePushTaskBranch(t *testing.T) {
	cfg := pushConfig()
	gordon := cfg.Policy.ServiceUser
	head := &route.PushHead{SHA: pushHead, Files: []string{"helm/kelos/agentshared/a.md"}, Truncated: true}
	cases := []struct {
		name  string
		event int64
		task  event.Task
		reads []string
	}{
		{"done, by Gordon", pushProject, markedTask(pushProject, true, gordon),
			[]string{"sperano/hollingsworth:main:" + pushOld}},
		{"undone", pushProject, markedTask(pushProject, false, gordon), nil},
		{"done, by another user", pushProject, markedTask(pushProject, true, "eric"), nil},
		{"done, outside the rule's project", otherProject, markedTask(otherProject, true, gordon), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			br := &fakeBranches{head: head}
			st, err := StateReader{Config: cfg, Tasks: oneTask{tc.task}, PRs: &recordingPRs{}, Branches: br}.Read(
				context.Background(), pushTaskUpdated(tc.event), replay.Ledger{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(br.reads, tc.reads) {
				t.Fatalf("branch reads %v, want %v", br.reads, tc.reads)
			}
			if tc.reads == nil && st.PushHead != nil {
				t.Fatalf("push head %+v read for nothing", st.PushHead)
			}
			if tc.reads != nil && !reflect.DeepEqual(st.PushHead, head) {
				t.Fatalf("push head %+v, want %+v", st.PushHead, head)
			}
		})
	}
}

// TestStateReaderPushTaskBranchFailures: a branch that cannot be read
// leaves the head unread and returns the error, the task still read, so
// the router retries the catch-up.
func TestStateReaderPushTaskBranchFailures(t *testing.T) {
	cfg := pushConfig()
	task := markedTask(pushProject, true, cfg.Policy.ServiceUser)
	for name, br := range map[string]BranchReader{"no reader": nil, "failing reader": &fakeBranches{}} {
		st, err := StateReader{Config: cfg, Tasks: oneTask{task}, PRs: &recordingPRs{}, Branches: br}.Read(
			context.Background(), pushTaskUpdated(pushProject), replay.Ledger{})
		if st.PushHead != nil || st.Task == nil {
			t.Errorf("%s: state %+v, want the task without a push head", name, st)
		}
		var up *upstream.Error
		switch {
		case br == nil && !errors.Is(err, errNoBranches):
			t.Errorf("%s: error %v, want %v", name, err, errNoBranches)
		case br != nil && (!errors.As(err, &up) || up.Class != upstream.Unavailable):
			t.Errorf("%s: error %v, want the reader's unavailable error", name, err)
		}
	}
}
