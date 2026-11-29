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

// The aws-apply mode, on for the fixture's gordon project beside ops.
const (
	awsApplyLabel          = "aws-apply"
	awsApplyProfile        = "aws-apply-operator"
	awsApplyServiceAccount = "kelos-aws-apply"
	awsApplyParagraph      = "The task carries the `aws-apply` label: this Task may apply AWS changes."
	awsApplyTaskPattern    = "vikunja-aws-apply-([0-9]+)-{{.project}}-{{.short_variant}}(?:-retry[0-9]+)?"
)

func awsApplyRouting() profile.Config {
	c := opsRouting()
	c.AWSApplyProfile = awsApplyProfile
	c.Profiles[awsApplyProfile] = profile.Profile{ServiceAccount: awsApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AWSApply}}
	c.Policy.AWSApplyLabel, c.Policy.AWSApplyOwner, c.Policy.AWSApplyProjects = awsApplyLabel, "eric", []string{"gordon"}
	return c
}

// awsApplyFixture is opsFixture with the aws-apply family (the
// implementation template with its paragraph and Task pattern) and the
// aws-apply profile's Secrets.
func awsApplyFixture(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := opsFixture(t)
	impl := cfg.Families[run.VikunjaImplement]
	aws := impl
	aws.Prompt = impl.Prompt + "\n" + awsApplyParagraph + "\n"
	aws.Pod.LastInitContainers = nil
	for _, c := range impl.Pod.LastInitContainers {
		aws.Pod.LastInitContainers = append(aws.Pod.LastInitContainers,
			[]byte(strings.ReplaceAll(string(c), implTaskPattern, awsApplyTaskPattern)))
	}
	cfg.Families[dispatch.AWSApplyFamily] = aws
	cfg.Profiles[awsApplyProfile] = dispatch.ProfileSpec{Secrets: []string{"github-token", "kelos-github-readonly"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("aws-apply fixture refused: %v", err)
	}
	return cfg
}

func awsApplySample() sample {
	tk := vikunjaTask(gordonID, awsApplyLabel)
	tk.CreatedBy = "eric"
	return taskUpdated(tk, "claude-opus")
}

func TestAWSApplyTask(t *testing.T) {
	rn, fd := preparedWith(t, awsApplyRouting(), awsApplyFixture(t), awsApplySample(), run.VikunjaImplement)
	if fd.Outcome != route.Dispatch || rn.Task == nil {
		t.Fatalf("aws-apply run %s %s, task %v", fd.Outcome, fd.Reason, rn.Task)
	}
	task := rn.Task
	labels := task.Metadata.Labels
	if task.Metadata.Name != "vik-1624-gordon-aws-apply-opus" || task.Spec.Branch != "kelos/vikunja-1624" ||
		task.WorkspaceName() != "gordon" || task.Spec.Worker.PodOverrides.ServiceAccountName != awsApplyServiceAccount ||
		labels[dispatch.ProfileLabel] != awsApplyProfile || labels[dispatch.ModeLabel] != "aws-apply" {
		t.Fatalf("aws-apply Task %s branch %q workspace %q sa %q labels %v", task.Metadata.Name, task.Spec.Branch,
			task.WorkspaceName(), task.Spec.Worker.PodOverrides.ServiceAccountName, labels)
	}
	if !strings.HasSuffix(task.Spec.Prompt, awsApplyParagraph+"\n") || strings.Contains(task.Spec.Prompt, opsParagraph) {
		t.Fatalf("aws-apply prompt is not the aws-apply template's:\n%s", task.Spec.Prompt)
	}
	if got := prOpenerHead(t, task); got != agentBranch {
		t.Fatalf("the aws-apply Task %s opens its PR from %q, want %q", task.Metadata.Name, got, agentBranch)
	}
}

// TestAWSApplyTaskNeedsItsTemplate: without the aws-apply family's entry
// an aws-apply run is refused, never built from the implementation or
// the ops template.
func TestAWSApplyTaskNeedsItsTemplate(t *testing.T) {
	cfg := opsFixture(t)
	cfg.Profiles[awsApplyProfile] = dispatch.ProfileSpec{Secrets: []string{"github-token", "kelos-github-readonly"}}
	s := awsApplySample()
	routing := awsApplyRouting()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.
		Prepare(context.Background(), inboxID, ev, s.state, &dec)
	if fd := dec.Families[0]; fd.Family != run.VikunjaImplement || fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeNoTemplate {
		t.Fatalf("aws-apply run without its template: %s %s", fd.Outcome, fd.Reason)
	}
}
