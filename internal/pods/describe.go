package pods

import (
	"fmt"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Kinds of pod a Description names.
const (
	// KindRun is a Gordon run's pod (its Kelos Task's).
	KindRun = "run"
	// KindSession is a project's warm ask Session's pod.
	KindSession = "session"
	// KindOther is any other pod of the namespace.
	KindOther = "other"
)

// Description says what a pod is for: its kind, a sentence, and for a
// run the task (Gordon id, 0 for none), project and agent variant.
// Detail is Text naming the task by its title in place of its id ("" when
// the task's title is not known).
type Description struct {
	Kind    string
	Text    string
	Detail  string
	TaskID  int64
	Project string
	Agent   string
}

// Session is a warm ask Session a project of the routing configuration
// names: the project and its variant; Global is the global chat's Session,
// which belongs to no project.
type Session struct {
	Project string
	Variant string
	Global  bool
}

// globalChatText is how the pods page describes the global chat's pod.
const globalChatText = "global chat"

// actions are what each task family's run does, as a sentence starts.
var actions = map[run.Family]string{
	run.TaskImplement:  "implementation",
	run.TaskFollowUp:   "follow-up",
	run.TaskWake:       "wake",
	run.PostMergeSteps: "post-merge step",
}

// prActions are what each pull-request family's run does.
var prActions = map[run.Family]string{
	run.PRFollowUp: "follow-up",
	run.PRConflict: "conflict fix",
}

// describeRun describes run name from its stored identity, and its
// Detail from its task's title ("" for none); a run the store does not
// have (ok false) is described by its name alone.
func describeRun(name string, id run.Identity, ok bool, title string) Description {
	if !ok {
		return Description{Kind: KindRun, Text: "run " + name}
	}
	d := Description{Kind: KindRun, TaskID: id.GordonTaskID, Project: id.Project, Agent: id.Variant}
	d.Text = runSentence(id, "")
	if title != "" && id.GordonTaskID != 0 {
		d.Detail = runSentence(id, title)
	}
	return d
}

// runSentence is what the run does, on what, and with which agent; its
// task is named by title, else by its id.
func runSentence(id run.Identity, title string) string {
	s := runAction(id) + " of " + runSubject(id, title)
	if id.Variant != "" {
		s += " with " + id.Variant
	}
	return s
}

// runAction is what the run does: its mode's for an implementation run,
// its reviewer's for a review, its family's name for a family with no
// words.
func runAction(id run.Identity) string {
	switch {
	case id.Family == run.TaskImplement && id.Ops:
		return "ops run"
	case id.Family == run.TaskImplement && id.AWSApply:
		return "aws-apply run"
	case id.Family == run.TaskImplement && id.AnsibleApply:
		return "ansible-apply run"
	case id.Family == run.PRReview && id.Reviewer != "":
		return id.Reviewer + " review"
	case id.Family == run.PRReview:
		return "review"
	}
	if a, ok := actions[id.Family]; ok {
		return a
	}
	if a, ok := prActions[id.Family]; ok {
		return a
	}
	return string(id.Family) + " run"
}

// runSubject is what the run works on: its pull request for a run on
// one (of its task, else of its workspace), else its project's task, by
// title when one is given, else by Gordon id when it has one.
func runSubject(id run.Identity, title string) string {
	task := ""
	switch {
	case id.GordonTaskID != 0 && title != "":
		task = fmt.Sprintf("%s task \"%s\"", projectOf(id), title)
	case id.GordonTaskID != 0:
		task = fmt.Sprintf("%s task %d", projectOf(id), id.GordonTaskID)
	case id.PR == 0 && id.TaskID != 0:
		task = fmt.Sprintf("%s task key %d", projectOf(id), id.TaskID)
	}
	switch {
	case id.PR != 0 && task != "":
		return fmt.Sprintf("PR #%d of %s", id.PR, task)
	case id.PR != 0:
		return fmt.Sprintf("PR #%d of %s", id.PR, projectOf(id))
	case task != "":
		return task
	}
	return projectOf(id)
}

// projectOf is the run's project, else its workspace.
func projectOf(id run.Identity) string {
	switch {
	case id.Project != "":
		return id.Project
	case id.Workspace != "":
		return id.Workspace
	}
	return "an unknown project"
}

// describeSession describes the pod of Session name, which sessions may
// map to its project.
func describeSession(name string, sessions map[string]Session) Description {
	s, ok := sessions[name]
	if !ok {
		return Description{Kind: KindSession, Text: "ask session " + name}
	}
	if s.Global {
		return Description{Kind: KindSession, Text: globalChatText}
	}
	d := Description{Kind: KindSession, Project: s.Project, Agent: s.Variant, Text: s.Project + " chat bot"}
	if s.Variant != "" {
		d.Text += " with " + s.Variant
	}
	return d
}

// describeOther describes a pod that is neither a run's nor a Session's
// by its app name ("" for none).
func describeOther(app string) Description {
	if app == "" {
		return Description{Kind: KindOther}
	}
	return Description{Kind: KindOther, Text: app}
}

// SessionsOf are the warm ask Sessions projects name (each project's ask
// Session and fan-out Sessions) and the global chat's Session (g, nil
// when there is none), by Session name.
func SessionsOf(projects []profile.Project, g *profile.GlobalSession) map[string]Session {
	out := map[string]Session{}
	for _, p := range projects {
		for _, s := range p.FanOut() {
			out[s.Name] = Session{Project: p.Name, Variant: s.Variant}
		}
	}
	if g != nil {
		out[g.Name] = Session{Global: true}
	}
	return out
}
