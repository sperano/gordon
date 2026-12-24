package route_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// createCmd is a stored create-task delivery of nt in project.
func createCmd(t *testing.T, project string, nt event.CommandNewTask) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(event.Command{Key: "web-k1", Name: event.CommandCreateTask, Project: project, NewTask: &nt})
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Body: raw}
}

// plainTask is a new task naming no typed field.
func plainTask() event.CommandNewTask {
	return event.CommandNewTask{Title: "Fix <it>", Description: "Do *this* <script>x</script>"}
}

// sillageDefaults are a settings row of the project the tests create in.
func sillageDefaults() route.State {
	return route.State{Defaults: &route.ProjectDefaults{Agent: "claude-fable", Mode: "do", Effort: "high"}}
}

// createSpec is the spec of the one create-task action d decides.
func createSpec(t *testing.T, d route.Decision) route.NewTaskSpec {
	t.Helper()
	if d.Outcome != route.Act || len(d.Families) != 1 || len(d.Families[0].Actions) != 1 {
		t.Fatalf("decision %+v, want one action", d)
	}
	var spec route.NewTaskSpec
	if err := json.Unmarshal([]byte(d.Families[0].Actions[0].Detail), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestCommandCreateTask(t *testing.T) {
	d := router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), sillageDefaults(), replay.Ledger{})
	if d.Outcome != route.Act || d.DeliveryKey != "command/project/sillage/web-k1" || len(d.Families) != 1 {
		t.Fatalf("decision %+v, want one act on command/project/sillage/web-k1", d)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if fd.Project != "sillage" || len(fd.Actions) != 1 {
		t.Fatalf("family %+v, want sillage's one action", fd)
	}
	a := fd.Actions[0]
	if a.Key != "create-task:task/project/136:web-k1" || a.Kind != action.CreateTask ||
		a.Target != "task/project/136" || a.Value != "web-k1" {
		t.Errorf("action %+v, want create-task of web-k1 in project 136", a)
	}
	want := route.NewTaskSpec{Title: "Fix <it>",
		Description: "<p>Do <em>this</em> <!-- raw HTML omitted -->x<!-- raw HTML omitted --></p>",
		Project:     "sillage", Agent: "claude-fable", Mode: "do", Effort: "high"}
	if spec := createSpec(t, d); !reflect.DeepEqual(spec, want) {
		t.Errorf("spec %+v, want %+v (the description rendered, raw HTML dropped, the project's defaults)", spec, want)
	}
	if d.StatusChange != nil || len(d.Requeue) != 0 {
		t.Errorf("decision %+v, want no status change and no requeue: the task does not exist yet", d)
	}
}

// TestCommandCreateTaskTypedFields: the command's fields win over the
// project's defaults; another agent than the default takes its own
// effort, not the default agent's.
func TestCommandCreateTaskTypedFields(t *testing.T) {
	r := router()
	r.Choices = route.ResourceChoices{Cores: []string{"cores:8"}, Memory: []string{"memory:16"}}
	nt := event.CommandNewTask{Title: "T", Description: "d", Agent: "gpt-sol", Mode: event.NewTaskDo, Local: true,
		ManualSteps: true, Send: true, Cores: "cores:8", Memory: "memory:16", Relations: []event.CommandRelation{{Kind: event.RelationParent, Other: 7},
			{Kind: event.RelationBlockedBy, Other: 9}, {Kind: event.RelationRelated, Other: 11}}}
	spec := createSpec(t, r.DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{}))
	want := route.NewTaskSpec{Title: "T", Description: "<p>d</p>", Project: "sillage", Agent: "gpt-sol", Mode: "do",
		Cores: "cores:8", Memory: "memory:16",
		Labels: []string{route.LocalLabel, route.ManualStepsLabel}, Then: route.ThenStart,
		Relations: []route.NewTaskRelation{{Kind: "parenttask", Other: 7}, {Kind: "blocked", Other: 9}, {Kind: "related", Other: 11}}}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("spec %+v, want %+v", spec, want)
	}
	nt = event.CommandNewTask{Title: "T", Agent: "gpt-sol", Effort: "xhigh"}
	if spec = createSpec(t, router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{})); spec.Effort != "xhigh" || spec.Then != "" {
		t.Fatalf("spec %+v, want effort xhigh and nothing after the creation", spec)
	}
}

// TestCommandCreateTaskAutoMerge: an auto-merge task carries the
// policy's auto-merge label, apart from its plain labels (the executor
// adds it as the trusted creator made it); the command's choice wins
// over the project's setting, which a command naming none takes; a
// setting that is on gives no label, and no refusal, while the label is
// not configured.
func TestCommandCreateTaskAutoMerge(t *testing.T) {
	unconfigured := router()
	unconfigured.Config.Policy.AutoMergeLabelCreator = ""
	on, off := sillageDefaults(), sillageDefaults()
	on.Defaults.AutoMerge = true
	cases := []struct {
		name      string
		r         route.Router
		st        route.State
		autoMerge *bool
		label     string
	}{
		{"explicit on, setting off", router(), off, new(true), "auto-merge"},
		{"explicit off, setting on", router(), on, new(false), ""},
		{"setting on", router(), on, nil, "auto-merge"},
		{"setting off", router(), off, nil, ""},
		{"setting on, label not configured", unconfigured, on, nil, ""},
		{"explicit off, label not configured", unconfigured, on, new(false), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nt := event.CommandNewTask{Title: "T", Mode: event.NewTaskDo, AutoMerge: c.autoMerge}
			spec := createSpec(t, c.r.DecideAuthenticated(createCmd(t, "sillage", nt), c.st, replay.Ledger{}))
			if spec.AutoMergeLabel != c.label || len(spec.Labels) != 0 {
				t.Fatalf("spec %+v, want auto-merge label %q and no plain label", spec, c.label)
			}
		})
	}
}

// TestCommandCreateTaskSent: a sent ask task is followed by its
// description as an ask (its title without one), a do one by its start.
func TestCommandCreateTaskSent(t *testing.T) {
	cases := []struct {
		name          string
		nt            event.CommandNewTask
		then, message string
	}{
		{"ask with a description", event.CommandNewTask{Title: "T", Description: "why **this**?", Mode: "ask", Send: true},
			route.ThenAsk, "why **this**?"},
		{"ask without one", event.CommandNewTask{Title: "T", Mode: "ask", Send: true}, route.ThenAsk, "T"},
		{"do", event.CommandNewTask{Title: "T", Description: "d", Mode: "do", Send: true}, route.ThenStart, ""},
		{"the default mode, do", event.CommandNewTask{Title: "T", Send: true}, route.ThenStart, ""},
		{"saved for later", event.CommandNewTask{Title: "T", Mode: "ask"}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			spec := createSpec(t, askRouter(&profile.AskSession{Name: "ask-sillage", Variant: "claude-fable"}).DecideAuthenticated(createCmd(t, "sillage", c.nt), sillageDefaults(), replay.Ledger{}))
			if spec.Then != c.then || spec.Message != c.message {
				t.Errorf("then %q message %q, want %q %q", spec.Then, spec.Message, c.then, c.message)
			}
		})
	}
}

// TestNewTaskDefaults: without settings the agent is the project's
// auto-assigned variant, else the configuration's default one, and the
// mode do; a default of ask without an ask session is do, and an
// unknown stored mode is do.
func TestNewTaskDefaults(t *testing.T) {
	r := router()
	sillage, _ := r.Config.ProjectNamed("sillage")
	bare := sillage
	bare.AutoAssignVariant = ""
	cases := []struct {
		name                string
		proj                profile.Project
		d                   route.ProjectDefaults
		agent, mode, effort string
	}{
		{"no settings", sillage, route.ProjectDefaults{}, sillage.AutoAssignVariant, "do", ""},
		{"no settings, no auto-assignment", bare, route.ProjectDefaults{}, r.Config.DefaultVariant, "do", ""},
		{"ask without a lane", sillage, route.ProjectDefaults{Agent: "gpt-sol", Mode: "ask", Effort: "low"}, "gpt-sol", "do", "low"},
		{"unknown mode", sillage, route.ProjectDefaults{Agent: "gpt-sol", Mode: "ops"}, "gpt-sol", "do", ""},
	}
	for _, c := range cases {
		spec, reason := r.NewTask(c.proj, c.d, event.CommandNewTask{Title: "T"})
		if reason != "" || spec.Agent != c.agent || spec.Mode != c.mode || spec.Effort != c.effort {
			t.Errorf("%s: spec %+v (%s), want %s %s %q", c.name, spec, reason, c.agent, c.mode, c.effort)
		}
	}
}

func TestCommandCreateTaskRefusals(t *testing.T) {
	noAgent := router()
	noAgent.Config.DefaultVariant = ""
	for i := range noAgent.Config.Projects {
		noAgent.Config.Projects[i].AutoAssignVariant = ""
	}
	noCreator := router()
	noCreator.Config.Policy.AutoMergeLabelCreator = ""
	noLabel := router()
	noLabel.Config.Policy.AutoMergeLabel = ""
	resources := router()
	resources.Choices = route.ResourceChoices{Cores: []string{"cores:8"}, Memory: []string{"memory:16"}}
	cases := []struct {
		name   string
		r      route.Router
		st     route.State
		nt     event.CommandNewTask
		reason string
	}{
		{"unknown agent", router(), sillageDefaults(), event.CommandNewTask{Title: "T", Agent: "nobody"}, route.ReasonUnknownAgent},
		{"a default agent no longer configured", router(), route.State{Defaults: &route.ProjectDefaults{Agent: "retired"}},
			event.CommandNewTask{Title: "T"}, route.ReasonUnknownAgent},
		{"no default agent", noAgent, route.State{Defaults: &route.ProjectDefaults{}}, event.CommandNewTask{Title: "T"},
			route.ReasonNoDefaultAgent},
		{"an effort the agent does not take", router(), sillageDefaults(),
			event.CommandNewTask{Title: "T", Agent: "gpt-sol", Effort: "max"}, route.ReasonUnknownEffort},
		{"an effort for an agent that takes none", router(), sillageDefaults(),
			event.CommandNewTask{Title: "T", Agent: "deepseek", Effort: "low"}, route.ReasonUnknownEffort},
		{"unknown cores", resources, sillageDefaults(), event.CommandNewTask{Title: "T", Cores: "cores:2"}, route.ReasonUnknownNewTaskCores},
		{"unknown memory", resources, sillageDefaults(), event.CommandNewTask{Title: "T", Memory: "memory:4"}, route.ReasonUnknownNewTaskMemory},
		{"ask without a lane", router(), sillageDefaults(), event.CommandNewTask{Title: "T", Mode: "ask"}, route.ReasonAskOff},
		{"auto-merge without a trusted creator", noCreator, sillageDefaults(),
			event.CommandNewTask{Title: "T", AutoMerge: new(true)}, route.ReasonAutoMergeOff},
		{"auto-merge without a label", noLabel, sillageDefaults(),
			event.CommandNewTask{Title: "T", AutoMerge: new(true)}, route.ReasonAutoMergeOff},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(createCmd(t, "sillage", c.nt), c.st, replay.Ledger{})
			if len(d.Families) != 1 || d.Families[0].Outcome != route.Reject || d.Families[0].Reason != c.reason ||
				len(d.Families[0].Actions) != 0 {
				t.Fatalf("decision %+v, want rejected %s with no action", d, c.reason)
			}
		})
	}
}

func TestCommandCreateTaskRefusesAnUnconfiguredProject(t *testing.T) {
	d := router().DecideAuthenticated(createCmd(t, "nowhere", plainTask()), route.State{}, replay.Ledger{})
	if d.Outcome != route.Ignore || d.Reason != route.ReasonProjectNotConfigured || len(d.Families) != 0 {
		t.Errorf("decision %+v, want ignored: no such project", d)
	}
}

// TestCommandCreateTaskWaitsForTheSettings: settings that could not be
// read are retried, never taken for none.
func TestCommandCreateTaskWaitsForTheSettings(t *testing.T) {
	d := router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), route.State{}, replay.Ledger{})
	if d.Outcome != route.Retry || d.Reason != route.ReasonStateUnavailable {
		t.Errorf("decision %s/%s, want a retry", d.Outcome, d.Reason)
	}
}

func TestCommandCreateTaskOnceByRequest(t *testing.T) {
	led := replay.Ledger{Requests: []string{"command/project/sillage/web-k1"}}
	d := router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), sillageDefaults(), led)
	if d.Outcome != route.Duplicate || d.Reason != route.ReasonRequestHandled {
		t.Errorf("decision %s/%s, want a handled request's duplicate", d.Outcome, d.Reason)
	}
}

// TestCommandCreateTaskReadsItsProjectsSettings: a create-task reads no
// upstream state, only the settings of a configured project.
func TestCommandCreateTaskReadsItsProjectsSettings(t *testing.T) {
	for project, want := range map[string]route.Reads{"sillage": {NewTaskDefaults: true}, "nowhere": {}} {
		ev, err := event.Parse(createCmd(t, project, plainTask()))
		if err != nil {
			t.Fatal(err)
		}
		if reads := router().Reads(ev); !reflect.DeepEqual(reads, want) {
			t.Errorf("%s: reads %+v, want %+v", project, reads, want)
		}
	}
}

// TestCommandCreateTaskBranch: a task branched from a message carries
// the parent whose thread records it; any other task carries none.
func TestCommandCreateTaskBranch(t *testing.T) {
	nt := event.CommandNewTask{Title: "T", BranchedFrom: 31, Relations: []event.CommandRelation{
		{Kind: event.RelationBlockedBy, Other: 9}, {Kind: event.RelationParent, Other: 7}}}
	spec := createSpec(t, router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{}))
	if spec.Branch != 7 {
		t.Fatalf("spec %+v, want the branch's parent 7", spec)
	}
	nt.BranchedFrom = 0
	spec = createSpec(t, router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{}))
	if spec.Branch != 0 {
		t.Fatalf("spec %+v, want no branch", spec)
	}
}

// TestCommandCreateTaskAttachments: the command's uploads are the
// spec's, in order; a task without any carries none, and its action's
// detail does not name them.
func TestCommandCreateTaskAttachments(t *testing.T) {
	nt := event.CommandNewTask{Title: "T", Attachments: []int64{12, 4}}
	d := router().DecideAuthenticated(createCmd(t, "sillage", nt), sillageDefaults(), replay.Ledger{})
	if spec := createSpec(t, d); !slices.Equal(spec.Attachments, []int64{12, 4}) {
		t.Fatalf("spec %+v, want uploads 12 and 4", spec)
	}
	if !strings.Contains(d.Families[0].Actions[0].Detail, `"attachments":[12,4]`) {
		t.Fatalf("detail %s does not name the uploads", d.Families[0].Actions[0].Detail)
	}
	d = router().DecideAuthenticated(createCmd(t, "sillage", plainTask()), sillageDefaults(), replay.Ledger{})
	if spec := createSpec(t, d); spec.Attachments != nil || strings.Contains(d.Families[0].Actions[0].Detail, "attachments") {
		t.Fatalf("spec %+v, detail %s; want no attachments", spec, d.Families[0].Actions[0].Detail)
	}
}

// TestCommandCreateTaskOrigin: an agent's triage task carries the
// cluster-triage label, after its mode's and flags'.
func TestCommandCreateTaskOrigin(t *testing.T) {
	nt := event.CommandNewTask{Title: "T", Origin: event.OriginClusterTriage, Local: true,
		Relations: []event.CommandRelation{{Kind: event.RelationRelated, Other: 11}}}
	del := createCmd(t, "sillage", nt)
	del.Headers = map[string]string{event.AgentCommandHeader: "mcp"}
	spec := createSpec(t, router().DecideAuthenticated(del, sillageDefaults(), replay.Ledger{}))
	want := route.NewTaskSpec{Title: "T", Description: "", Project: "sillage", Agent: "claude-fable", Mode: "do",
		Effort: "high", Labels: []string{route.LocalLabel, route.ClusterTriageLabel},
		Relations: []route.NewTaskRelation{{Kind: "related", Other: 11}}}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("spec %+v, want %+v", spec, want)
	}
}
