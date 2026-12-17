// Package tasklabel names the Kelos Task label and annotation keys that
// Hollingsworth's dispatch configuration, its spawners and Gordon share
// (the task, role, Workspace, pull request, variant and the rest). They
// moved from the vikunja.spe.quebec/ prefix to task.spe.quebec/: Gordon
// writes the new keys it sets itself and reads both, the new one first,
// while Tasks rendered with the legacy keys still live.
package tasklabel

// Prefix starts every key Gordon writes; LegacyPrefix every key a Task
// rendered before the rename carries.
const (
	Prefix       = "task.spe.quebec/"
	LegacyPrefix = "vikunja.spe.quebec/"
)

// Prefixes are both prefixes, the new one first: a reader lists or
// selects once per prefix.
var Prefixes = []string{Prefix, LegacyPrefix}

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

// Name is key under the new prefix.
func Name(key string) string { return Prefix + key }

// LegacyName is key under the legacy prefix.
func LegacyName(key string) string { return LegacyPrefix + key }

// Lookup is key's value in m: the new key's when m has it, else the
// legacy key's; false when m has neither.
func Lookup(m map[string]string, key string) (string, bool) {
	for _, p := range Prefixes {
		if v, ok := m[p+key]; ok {
			return v, true
		}
	}
	return "", false
}

// Get is Lookup's value, "" when m has neither key.
func Get(m map[string]string, key string) string {
	v, _ := Lookup(m, key)
	return v
}
