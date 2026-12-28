package mcp

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// Attachments of the copy fixtures: own task 7's, its parent 8's (one
// without content), the second-hop task 11's and unrelated task 10's.
const (
	ownAttachment      = 70
	parentAttachment   = 80
	missingAttachment  = 81
	secondHopAttach    = 110
	unrelatedAttach    = 100
	unknownAttachment  = 999
	copyOutOfScopeText = "attachment %d is neither your task's nor a directly related task's"
)

// withCopySources gives f's tasks the copy fixtures' attachments.
func withCopySources(f *fixture) {
	f.store.attachments = map[int64][]store.StoredAttachment{
		ownTask: {{ID: ownAttachment, FileName: "a.png", Bytes: 3}},
		8: {{ID: parentAttachment, FileName: "IMG_1566.jpeg", Bytes: 4},
			{ID: missingAttachment, FileName: "big.mov", Missing: store.MissingTooLarge}},
		11: {{ID: secondHopAttach, FileName: "far.png", Bytes: 1}},
		10: {{ID: unrelatedAttach, FileName: "other.png", Bytes: 1}},
	}
}

// callInvalid runs a tool whose arguments are refused as invalid params
// and returns the protocol error's message.
func callInvalid(f *fixture, tool, args string) string {
	f.t.Helper()
	a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":`+args+`}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams {
		f.t.Fatalf("%s(%s): %+v, want invalid params", tool, args, a)
	}
	return a.Error.Message
}

// TestCreateTaskCopiesAttachments: create_task's copy_attachments,
// attachments of the own task and of a related one, ride the
// create-task in order.
func TestCreateTaskCopiesAttachments(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	withCopySources(f)
	createdTask(t, f.call(ToolCreateTask, fmt.Sprintf(`{"title":"Clone","copy_attachments":[%d,%d]}`,
		parentAttachment, ownAttachment)))
	if len(cmds.accepted) != 1 ||
		!slices.Equal(cmds.accepted[0].NewTask.CopyAttachments, []int64{parentAttachment, ownAttachment}) {
		t.Fatalf("accepted %+v, want attachments %d then %d copied", cmds.accepted, parentAttachment, ownAttachment)
	}
}

// TestCreateTaskCopyRefusals: an attachment two relations away, an
// unrelated task's and an unknown one are refused alike; one without
// content says why; a failed read is unavailable; none queues anything.
func TestCreateTaskCopyRefusals(t *testing.T) {
	cases := map[string]struct {
		id     int64
		fail   error
		result string
		want   string
	}{
		"second hop":  {secondHopAttach, nil, ResultRefused, fmt.Sprintf(copyOutOfScopeText, secondHopAttach)},
		"unrelated":   {unrelatedAttach, nil, ResultRefused, fmt.Sprintf(copyOutOfScopeText, unrelatedAttach)},
		"unknown":     {unknownAttachment, nil, ResultRefused, fmt.Sprintf(copyOutOfScopeText, unknownAttachment)},
		"no content":  {missingAttachment, nil, ResultNotFound, "attachment 81 has no stored content: too_large"},
		"read failed": {ownAttachment, errors.New("db down"), ResultUnavailable, "attachment unavailable, retry later"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f, cmds := withCreateTask(t, false)
			withCopySources(f)
			f.store.ownerErr = c.fail
			got := f.callError(ToolCreateTask, fmt.Sprintf(`{"title":"Clone","copy_attachments":[%d]}`, c.id))
			if got != c.want || len(cmds.accepted) != 0 {
				t.Fatalf("error %q, accepted %+v; want %q and nothing queued", got, cmds.accepted, c.want)
			}
			if want := []string{ToolCreateTask + "/" + c.result}; !reflect.DeepEqual(f.observed, want) {
				t.Errorf("observed %v, want %v", f.observed, want)
			}
		})
	}
}

// TestCreateTaskCopyRelationsUnavailable: the relations read that
// scopes the copies failing answers unavailable.
func TestCreateTaskCopyRelationsUnavailable(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	withCopySources(f)
	f.store.relErr = errors.New("db down")
	got := f.callError(ToolCreateTask, fmt.Sprintf(`{"title":"Clone","copy_attachments":[%d]}`, ownAttachment))
	if got != "task relations unavailable, retry later" || len(cmds.accepted) != 0 {
		t.Fatalf("error %q, accepted %+v", got, cmds.accepted)
	}
}

// TestCreateTaskCopiesAtMostTheCap: more attachments than
// MaxNewTaskAttachments are refused by the command's validation.
func TestCreateTaskCopiesAtMostTheCap(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	list := make([]store.StoredAttachment, event.MaxNewTaskAttachments+1)
	ids := ""
	for i := range list {
		list[i] = store.StoredAttachment{ID: int64(i + 1), Bytes: 1}
		if i > 0 {
			ids += ","
		}
		ids += fmt.Sprint(i + 1)
	}
	f.store.attachments = map[int64][]store.StoredAttachment{ownTask: list}
	got := callInvalid(f, ToolCreateTask, `{"title":"Clone","copy_attachments":[`+ids+`]}`)
	if want := fmt.Sprintf("a new task copies at most %d attachments", event.MaxNewTaskAttachments); got != want ||
		len(cmds.accepted) != 0 {
		t.Fatalf("error %q, accepted %+v; want %q", got, cmds.accepted, want)
	}
}

// TestAskCreateTaskCopiesAnyTasksAttachments: an ask reads every task,
// so its create_task copies an unrelated task's attachment into its
// standalone proposal.
func TestAskCreateTaskCopiesAnyTasksAttachments(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{})
	withCopySources(f)
	accepted(t, f.call(ToolCreateTask, fmt.Sprintf(`{"title":"Clone","copy_attachments":[%d,%d]}`,
		unrelatedAttach, parentAttachment)))
	if len(cmds.accepted) != 1 || !slices.Equal(cmds.accepted[0].Subtasks.Items[0].CopyAttachments,
		[]int64{unrelatedAttach, parentAttachment}) {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
}

// TestAskCreateTaskRefusesAMissingAttachment: an ask's copy still needs
// stored content, and an unknown id is refused.
func TestAskCreateTaskRefusesAMissingAttachment(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{})
	withCopySources(f)
	if got := f.callError(ToolCreateTask, fmt.Sprintf(`{"title":"C","copy_attachments":[%d]}`, missingAttachment)); got !=
		"attachment 81 has no stored content: too_large" {
		t.Errorf("missing: %q", got)
	}
	if got := f.callError(ToolCreateTask, fmt.Sprintf(`{"title":"C","copy_attachments":[%d]}`, unknownAttachment)); got !=
		fmt.Sprintf(copyOutOfScopeText, unknownAttachment) {
		t.Errorf("unknown: %q", got)
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v, want none", cmds.accepted)
	}
}

// TestCreateSubtasksCopyAttachments: a subtask item's copy_attachments
// rides the batch; an item copying an attachment out of scope refuses
// the whole batch.
func TestCreateSubtasksCopyAttachments(t *testing.T) {
	f, cmds := withCreateTask(t, true)
	withCopySources(f)
	accepted(t, f.call(ToolCreateSubtasks, fmt.Sprintf(`{"subtasks":[{"title":"A","copy_attachments":[%d]},`+
		`{"title":"B"}]}`, parentAttachment)))
	if len(cmds.accepted) != 1 || !slices.Equal(cmds.accepted[0].Subtasks.Items[0].CopyAttachments,
		[]int64{parentAttachment}) || cmds.accepted[0].Subtasks.Items[1].CopyAttachments != nil {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
	got := f.callError(ToolCreateSubtasks, fmt.Sprintf(`{"subtasks":[{"title":"A"},`+
		`{"title":"B","copy_attachments":[%d]}]}`, unrelatedAttach))
	if got != fmt.Sprintf(copyOutOfScopeText, unrelatedAttach) || len(cmds.accepted) != 1 {
		t.Fatalf("error %q, accepted %d; want the out-of-scope refusal and nothing new", got, len(cmds.accepted))
	}
}

// TestWorkstationCreateTaskCopies: with task_id, the named task scopes
// the copies, refusing an unrelated task's attachment; without,
// copy_attachments is refused.
func TestWorkstationCreateTaskCopies(t *testing.T) {
	f, cmds := workstationFixture(t)
	withCopySources(f)
	createdTask(t, f.call(ToolCreateTask, fmt.Sprintf(`{"task_id":7,"title":"T","copy_attachments":[%d]}`,
		parentAttachment)))
	got := callInvalid(f, ToolCreateTask, fmt.Sprintf(`{"project":"gordon","title":"T","copy_attachments":[%d]}`,
		parentAttachment))
	if got != errCopyTaskless || len(cmds.accepted) != 1 ||
		!slices.Equal(cmds.accepted[0].NewTask.CopyAttachments, []int64{parentAttachment}) {
		t.Fatalf("error %q, accepted %+v", got, cmds.accepted)
	}
	got = f.callError(ToolCreateTask, fmt.Sprintf(`{"task_id":7,"title":"T","copy_attachments":[%d]}`,
		unrelatedAttach))
	if got != fmt.Sprintf(copyOutOfScopeText, unrelatedAttach) || len(cmds.accepted) != 1 {
		t.Fatalf("error %q, accepted %d; want the out-of-scope refusal and nothing new", got, len(cmds.accepted))
	}
}
