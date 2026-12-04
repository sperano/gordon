package dispatch_test

import (
	"context"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The ansible-apply mode, on for the fixture's gordon project beside ops
// and aws-apply.
const (
	ansibleApplyLabel          = "ansible-apply"
	ansibleApplyProfile        = "ansible-apply-operator"
	ansibleApplyServiceAccount = "kelos-ansible-apply"
	ansibleApplyParagraph      = "The task carries the `ansible-apply` label: this Task may apply Ansible changes."
	ansibleApplyTaskPattern    = "vikunja-ansible-apply-([0-9]+)-{{.project}}-{{.short_variant}}(?:-retry[0-9]+)?"
)

func ansibleApplyRouting() profile.Config {
	c := awsApplyRouting()
	c.AnsibleApplyProfile = ansibleApplyProfile
	c.Profiles[ansibleApplyProfile] = profile.Profile{ServiceAccount: ansibleApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AnsibleApply}}
	c.Policy.AnsibleApplyLabel, c.Policy.AnsibleApplyOwner, c.Policy.AnsibleApplyProjects = ansibleApplyLabel, "eric", []string{"gordon"}
	return c
}

// ansibleApplyFixture is awsApplyFixture with the ansible-apply family
// (the implementation template with its paragraph and Task pattern) and
// the ansible-apply profile's Secrets.
func ansibleApplyFixture(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := awsApplyFixture(t)
	impl := cfg.Families[run.VikunjaImplement]
	ansible := impl
	ansible.Prompt = impl.Prompt + "\n" + ansibleApplyParagraph + "\n"
	ansible.Pod.LastInitContainers = nil
	for _, c := range impl.Pod.LastInitContainers {
		ansible.Pod.LastInitContainers = append(ansible.Pod.LastInitContainers,
			[]byte(strings.ReplaceAll(string(c), implTaskPattern, ansibleApplyTaskPattern)))
	}
	cfg.Families[dispatch.AnsibleApplyFamily] = ansible
	cfg.Profiles[ansibleApplyProfile] = dispatch.ProfileSpec{Secrets: []string{"github-token", "kelos-github-readonly"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("ansible-apply fixture refused: %v", err)
	}
	return cfg
}

func ansibleApplySample() sample {
	tk := vikunjaTask(gordonID, ansibleApplyLabel)
	tk.CreatedBy = "eric"
	return taskUpdated(tk, "claude-opus")
}

func TestAnsibleApplyTask(t *testing.T) {
	rn, fd := preparedWith(t, ansibleApplyRouting(), ansibleApplyFixture(t), ansibleApplySample(), run.VikunjaImplement)
	if fd.Outcome != route.Dispatch || rn.Task == nil {
		t.Fatalf("ansible-apply run %s %s, task %v", fd.Outcome, fd.Reason, rn.Task)
	}
	task := rn.Task
	labels := task.Metadata.Labels
	if task.Metadata.Name != "vik-1624-gordon-ansible-apply-opus" || task.Spec.Branch != "kelos/vikunja-1624" ||
		task.WorkspaceName() != "gordon" || task.Spec.Worker.PodOverrides.ServiceAccountName != ansibleApplyServiceAccount ||
		labels[dispatch.ProfileLabel] != ansibleApplyProfile || labels[dispatch.ModeLabel] != "ansible-apply" {
		t.Fatalf("ansible-apply Task %s branch %q workspace %q sa %q labels %v", task.Metadata.Name, task.Spec.Branch,
			task.WorkspaceName(), task.Spec.Worker.PodOverrides.ServiceAccountName, labels)
	}
	if !strings.HasSuffix(task.Spec.Prompt, ansibleApplyParagraph+"\n") ||
		strings.Contains(task.Spec.Prompt, opsParagraph) || strings.Contains(task.Spec.Prompt, awsApplyParagraph) {
		t.Fatalf("ansible-apply prompt is not the ansible-apply template's:\n%s", task.Spec.Prompt)
	}
	if got := prOpenerHead(t, task); got != agentBranch {
		t.Fatalf("the ansible-apply Task %s opens its PR from %q, want %q", task.Metadata.Name, got, agentBranch)
	}
}

// TestAnsibleApplyTaskNeedsItsTemplate: without the ansible-apply
// family's entry an ansible-apply run is refused, never built from the
// implementation, ops or aws-apply template.
func TestAnsibleApplyTaskNeedsItsTemplate(t *testing.T) {
	cfg := awsApplyFixture(t)
	cfg.Profiles[ansibleApplyProfile] = dispatch.ProfileSpec{Secrets: []string{"github-token", "kelos-github-readonly"}}
	s := ansibleApplySample()
	routing := ansibleApplyRouting()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.
		Prepare(context.Background(), inboxID, ev, s.state, &dec)
	if fd := dec.Families[0]; fd.Family != run.VikunjaImplement || fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoTemplate {
		t.Fatalf("ansible-apply run without its template: %s %s", fd.Outcome, fd.Reason)
	}
}
