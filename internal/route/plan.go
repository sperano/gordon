package route

// Plan revisions: the project's ask Session proposes a task's plan
// (propose_plan), each proposal a new immutable revision numbered per
// task; the owner approves one exact revision (approve-plan) or keeps
// the draft for later (keep-plan). Approving adopts the revision's title
// and brief, resolves the execution choices it leaves to the defaults,
// and either starts the task itself (PlanShapeTask) or creates its
// children as approved subtasks (PlanShapeChildren), which the agent
// subtask scheduler starts as their dependencies allow.

// Plan shapes (plan_revisions.shape).
const (
	// PlanShapeTask is a plan the task itself implements: one run, with
	// the revision's agent, effort, cores and memory.
	PlanShapeTask = "task"
	// PlanShapeChildren is a plan split into subtasks of the task: the
	// parent gets no run of its own.
	PlanShapeChildren = "children"
)

// Refusals of the plan commands.
const (
	// ReasonNoPlan refuses a plan command on a task with no revision.
	ReasonNoPlan = "no-plan"
	// ReasonUnknownPlanRevision rejects a revision the task never had.
	ReasonUnknownPlanRevision = "unknown-plan-revision"
	// ReasonPlanChanged is a command on a revision a newer one replaced:
	// the owner reviews the latest first.
	ReasonPlanChanged = "plan-changed"
	// ReasonPlanApproved is an approve-plan of the revision already
	// approved (a duplicate), and refuses a keep-plan of it.
	ReasonPlanApproved = "plan-approved"
	// ReasonNotDoTask refuses a plan command on a task that is not a do
	// task: a plan is implemented by do runs.
	ReasonNotDoTask = "not-do-task"
	// ReasonNotWaitingOnPlan refuses a keep-plan of a task its planning
	// does not hold in waiting on the owner (planningHeldStart): there
	// is no ready plan to set aside.
	ReasonNotWaitingOnPlan = "not-waiting-on-plan"
	// ReasonPlanKept is a keep-plan of the revision kept already, its
	// task back in the backlog: a duplicate.
	ReasonPlanKept = "plan-kept"
	// ReasonPlanChoicesChildren rejects an approve-plan of a children
	// plan that sets choices: only a one-task plan's choices can be
	// replaced at approval, a child's are its revision's.
	ReasonPlanChoicesChildren = "plan-choices-children"
)

// PlanChoices are a runnable task's execution choices: its agent
// variant, effort, cores and memory choice names. In a revision, ""
// takes the inherited default; once resolved at approval, each holds the
// value approved ("" only for cores or memory when no default is
// configured at all, which leaves the run's resources as composed).
type PlanChoices struct {
	Agent  string `json:"agent"`
	Effort string `json:"effort"`
	Cores  string `json:"cores"`
	Memory string `json:"memory"`
}

// PlanChild is one subtask a children plan creates: its title, its
// brief (Markdown), its execution choices and the positions (from 0) of
// the earlier children it waits for.
type PlanChild struct {
	Title string `json:"title"`
	Brief string `json:"brief"`
	PlanChoices
	BlockedBy []int `json:"blocked_by"`
}

// PlanRevision is one revision of a task's plan as the store holds it.
type PlanRevision struct {
	Revision    int      `json:"revision"`
	Title       string   `json:"title"`
	Brief       string   `json:"brief"`
	Outcome     string   `json:"outcome"`
	Scope       string   `json:"scope"`
	Exclusions  []string `json:"exclusions"`
	Acceptance  []string `json:"acceptance"`
	Assumptions []string `json:"assumptions"`
	Questions   []string `json:"questions"`
	// Shape is PlanShapeTask (Task, Rationale) or PlanShapeChildren
	// (Children).
	Shape     string      `json:"shape"`
	Task      PlanChoices `json:"task"`
	Rationale string      `json:"rationale"`
	Children  []PlanChild `json:"children"`
}

// PlanState is what a plan command reads of its task's plan: the latest
// revision's number, the approved one's and the kept one's (0 for none)
// and the revision the command names (nil when the task has no such
// revision).
type PlanState struct {
	Latest   int           `json:"latest"`
	Approved int           `json:"approved,omitempty"`
	Kept     int           `json:"kept,omitempty"`
	Revision *PlanRevision `json:"revision,omitempty"`
}

// PlanResolved are the execution choices an approval resolved: the
// task's (PlanShapeTask) or each child's, in order (PlanShapeChildren).
type PlanResolved struct {
	Task     *PlanChoices  `json:"task,omitempty"`
	Children []PlanChoices `json:"children,omitempty"`
}

// PlanApproval is the approval an approve-plan's decision asks the store
// to record in its transaction: revision Revision of task Task, under
// the command's delivery key By, with what it resolved. The store
// records it only while Revision is still the task's latest and none is
// approved, else it turns the decision into the refusal the router would
// now decide (ReasonPlanChanged, ReasonPlanApproved), with none of its
// writes.
type PlanApproval struct {
	Task     int64        `json:"task"`
	Revision int          `json:"revision"`
	By       string       `json:"by"`
	Resolved PlanResolved `json:"resolved"`
}

// PlanKeep is the keep a keep-plan's decision asks the store to record
// in its transaction: revision Revision of task Task, under the
// command's delivery key By. The store records it only while Revision
// is still the task's latest and none is approved, else it turns the
// decision into the refusal the router would now decide
// (ReasonPlanChanged, ReasonPlanApproved), with none of its writes.
type PlanKeep struct {
	Task     int64  `json:"task"`
	Revision int    `json:"revision"`
	By       string `json:"by"`
}

// PlanApply is an apply-plan action's detail: the title and the brief
// (Markdown) the task adopts, and for a one-task plan its resolved
// choices, written to its row, and Start, Gordon's own start of it
// queued once they are (StartKey names it).
type PlanApply struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Choices     *PlanChoices `json:"choices,omitempty"`
	Start       bool         `json:"start,omitempty"`
}

// PlanStartKey is the idempotency key of the start command an approved
// one-task plan's apply-plan action queues: one per task, as a task has
// one approved plan.
const PlanStartKey = "gordon-plan-start"

// PlanBatch is the batch key of the children an approved plan of task
// creates: one per task (BatchKey's form, so its children's keys are
// SubtaskKey's).
func PlanBatch(task int64) string { return BatchKey(task, "plan") }
