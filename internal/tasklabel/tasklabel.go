// Package tasklabel names the Kelos Task label and annotation keys that
// Hollingsworth's dispatch configuration, its spawners and Gordon share
// (the task, role, Workspace, pull request, variant and the rest), all
// under one prefix.
package tasklabel

// Prefix starts every key.
const Prefix = "task.spe.quebec/"

// Key names, without their prefix.
const (
	// Task is the Gordon task a run works on.
	Task = "task"
	// Project is the task's project.
	Project = "project"
	// Role is a Task's role (pr-review, pr-followup, ...); a task's own
	// implementation runs carry none.
	Role = "role"
	// Workspace is the Kelos Workspace of a pull request run.
	Workspace = "workspace"
	// Reviewer is a review run's reviewer.
	Reviewer = "reviewer"
	// PR is the pull request number, a label or an annotation.
	PR = "pr"
	// Repository is the owner/name annotation of the run's repository.
	Repository = "repository"
	// SHA is the head commit annotation of a review or readiness run.
	SHA = "sha"
	// Discuss marked a discuss Task; the mode is gone, and the key stays
	// reserved so no template reuses it with another meaning.
	Discuss = "discuss"
	// Variant is the run's variant: the per-variant concurrency limit
	// counts the Tasks carrying it.
	Variant = "variant"
)

// Name is key under Prefix.
func Name(key string) string { return Prefix + key }

// Lookup is key's value in m under Prefix; false when m lacks it.
func Lookup(m map[string]string, key string) (string, bool) {
	v, ok := m[Name(key)]
	return v, ok
}

// Get is Lookup's value, "" when m lacks the key.
func Get(m map[string]string, key string) string {
	v, _ := Lookup(m, key)
	return v
}
