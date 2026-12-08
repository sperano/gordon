package vikunjaimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
)

// Counts are one kind of item of a project's tasks: those Gordon lacks
// (Add), holds as Vikunja has them (Present), and holds otherwise
// (Change). After a write they are what the write found.
type Counts struct {
	Add, Present, Change int
}

func (c *Counts) add(o Counts) {
	c.Add, c.Present, c.Change = c.Add+o.Add, c.Present+o.Present, c.Change+o.Change
}

// ProjectReport is what an import found, or did, in one Vikunja project.
type ProjectReport struct {
	Name      string
	VikunjaID int64
	// Routed is a project of the routing configuration; Imported, one
	// whose tasks this run imports (routed, or archived on request).
	Routed, Imported bool
	// Listed is a project Vikunja's project listing named; Archived, one
	// it named archived.
	Listed, Archived bool
	Open, Closed     int

	Tasks, Comments, Attachments, Relations Counts
	// RelationsRemoved are relations Gordon holds between two imported
	// tasks that Vikunja no longer has.
	RelationsRemoved int
	// Known gaps, reported but no difference: attachments recorded
	// without content (and why), relations to tasks the import leaves
	// out, relation kinds Gordon cannot model, attachment links in
	// bodies to no imported attachment, comments Gordon has that Vikunja
	// no longer has.
	WithoutContent map[string]int
	// MissingContent names each attachment without content (task,
	// attachment, size, reason); Retry counts those a write fetches
	// again.
	MissingContent []string
	Retry          int
	// Held are the tasks to archive the import leaves live because they
	// are at work (a run, a start queued, a pull request open);
	// OwnerUnarchived counts those the owner unarchived.
	Held            []string
	OwnerUnarchived int
	// NULStripped counts the tasks whose text or snapshot held a NUL,
	// stripped (Postgres refuses it).
	NULStripped    int
	Unresolved     int
	Unmodeled      map[string]int
	UnresolvedRefs int
	OnlyInGordon   int
	// Listing are the doubts about the project's task listing (a
	// cross-check mismatch, an archived project listing no task): a
	// difference and a problem, since a task could be left out.
	Listing []string
	// Differences are what a verify fails on, by task; Conflicts what a
	// write cannot settle; Failed the tasks the run could not read or
	// write (a later run tries them again).
	Differences []string
	Conflicts   []string
	Failed      []string
	// digest sums the bodies the import expects, for BodyDigest.
	digest []string
}

// BodyDigest is the SHA-256 of every body the import expects Gordon to
// hold for the project (descriptions and comments, their attachment
// links rewritten to the attachments stored), by task and key: two
// verifies over the same data print the same digest. A write's is not
// printed: it is taken before the write stores the attachments its
// bodies link.
func (p *ProjectReport) BodyDigest() string {
	parts := slices.Clone(p.digest)
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

// NotImported is what the import deliberately leaves out of Vikunja,
// printed with every report.
var NotImported = []string{
	"reactions on tasks and comments",
	"time entries",
	"task subscriptions and notifications",
	"project shares, teams, users and link shares",
	"project webhooks and backgrounds",
	"saved filters (pseudo-projects) and favorites",
	"user accounts, settings and API tokens",
	"relation kinds other than subtask, parent, blocked, blocking and related (kept in the task snapshot only)",
}

// Report is a whole run's.
type Report struct {
	Write    bool
	Unrouted UnroutedPolicy
	Projects []*ProjectReport
	// ProjectsError is why Vikunja's projects could not be listed: the
	// projects Gordon does not route are then not counted.
	ProjectsError string
	// Skipped are the entries of Vikunja's project listing that are no
	// projects (pseudo-projects), by title and id.
	Skipped []string
	// ListedFrom and ListedTo bound the listing of Vikunja's projects and
	// tasks (UTC): Vikunja must not change meanwhile, nor until the run
	// ends (comments and attachments are read after, task by task).
	ListedFrom, ListedTo time.Time
}

// Differences counts what a verify fails on: every doubt about a task
// listing, difference, conflict and failure, and a project listing that
// failed.
func (r Report) Differences() int {
	n := 0
	if r.ProjectsError != "" {
		n++
	}
	for _, p := range r.Projects {
		n += len(p.Listing) + len(p.Differences) + len(p.Conflicts) + len(p.Failed)
	}
	return n
}

// MissingContent counts the attachments recorded without content: a
// verify lists them, and fails on them unless the owner accepts them.
func (r Report) MissingContent() int {
	n := 0
	for _, p := range r.Projects {
		n += len(p.MissingContent)
	}
	return n
}

// Held counts the tasks to archive left live because they are at work:
// a verify fails on them unless the owner accepts them.
func (r Report) Held() int {
	n := 0
	for _, p := range r.Projects {
		n += len(p.Held)
	}
	return n
}

// Problems counts what a write could not do: doubts about a task
// listing, conflicts, failures and a project listing that failed.
func (r Report) Problems() int {
	n := 0
	if r.ProjectsError != "" {
		n++
	}
	for _, p := range r.Projects {
		n += len(p.Listing) + len(p.Conflicts) + len(p.Failed)
	}
	return n
}

// Print writes the report: one block per project, then the totals. It
// names tasks by their Vikunja ids and never quotes a body.
func (r Report) Print(w io.Writer) {
	mode := "dry run (nothing written; --write imports)"
	if r.Write {
		mode = "write"
	}
	fmt.Fprintf(w, "vikunja import: %s; unrouted projects: %s\n", mode, r.Unrouted)
	fmt.Fprintf(w, "vikunja listed from %s to %s (UTC); Vikunja must be read-only or idle from then to the end\n",
		r.ListedFrom.Format(time.RFC3339), r.ListedTo.Format(time.RFC3339))
	if r.ProjectsError != "" {
		fmt.Fprintf(w, "projects not listed (the unrouted ones are not counted): %s\n", r.ProjectsError)
	}
	for _, sk := range r.Skipped {
		fmt.Fprintf(w, "skipped %s\n", sk)
	}
	for _, p := range r.Projects {
		p.print(w, r.Write)
	}
	fmt.Fprintf(w, "not imported, by design: %s\n", strings.Join(NotImported, "; "))
	fmt.Fprintf(w, "attachments without content: %d\n", r.MissingContent())
	fmt.Fprintf(w, "tasks left unarchived (at work): %d\n", r.Held())
	fmt.Fprintf(w, "differences: %d\n", r.Differences())
}

func (p *ProjectReport) print(w io.Writer, write bool) {
	kind := "routed"
	switch {
	case !p.Routed && p.Imported:
		kind = "not routed, archived"
	case !p.Routed:
		kind = "not routed, NOT IMPORTED (--unrouted=archive imports it)"
	}
	fmt.Fprintf(w, "project %q (vikunja %d, %s; %s): %d tasks (%d open, %d closed)\n",
		p.Name, p.VikunjaID, kind, p.archiveState(), p.Open+p.Closed, p.Open, p.Closed)
	for _, it := range p.Listing {
		fmt.Fprintf(w, "  listing: %s\n", it)
	}
	if !p.Imported {
		return
	}
	for _, c := range []struct {
		name string
		c    Counts
	}{{"tasks", p.Tasks}, {"comments", p.Comments}, {"attachments", p.Attachments}, {"relations", p.Relations}} {
		fmt.Fprintf(w, "  %-11s new %d, present %d, changed %d\n", c.name, c.c.Add, c.c.Present, c.c.Change)
	}
	fmt.Fprintf(w, "  relations removed %d, to tasks left out %d, kinds not modelled %s\n",
		p.RelationsRemoved, p.Unresolved, counted(p.Unmodeled))
	fmt.Fprintf(w, "  attachments without content %s (%d to fetch again), attachment links to nothing imported %d, "+
		"comments only in Gordon %d\n", counted(p.WithoutContent), p.Retry, p.UnresolvedRefs, p.OnlyInGordon)
	if p.NULStripped > 0 {
		fmt.Fprintf(w, "  tasks with NUL characters stripped %d\n", p.NULStripped)
	}
	if p.OwnerUnarchived > 0 {
		fmt.Fprintf(w, "  unarchived by the owner %d\n", p.OwnerUnarchived)
	}
	if !write {
		fmt.Fprintf(w, "  body digest %s\n", p.BodyDigest())
	}
	for _, l := range []struct {
		name  string
		items []string
	}{{"difference", p.Differences}, {"conflict", p.Conflicts}, {"failed", p.Failed},
		{"warning: without content", p.MissingContent}, {"held", p.Held}} {
		for _, it := range l.items {
			fmt.Fprintf(w, "  %s: %s\n", l.name, it)
		}
	}
}

// archiveState is the project's archived state in Vikunja.
func (p *ProjectReport) archiveState() string {
	switch {
	case !p.Listed:
		return "archived state unknown"
	case p.Archived:
		return "ARCHIVED in Vikunja"
	}
	return "not archived"
}

// counted is "none" or "k1 n1, k2 n2" in key order.
func counted(m map[string]int) string {
	if len(m) == 0 {
		return "none"
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func bump(m *map[string]int, k string) {
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[k]++
}
