package fonderieimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Target is Gordon's image_builds table (store.ImageBuilds).
type Target interface {
	Get(ctx context.Context, id string) (store.ImageBuild, error)
	Insert(ctx context.Context, b store.ImageBuild) error
}

// Report is what a run did (a write) or would do (a dry run), each list
// in fonderie's order (created_at, then id).
type Report struct {
	Write bool
	// Read counts fonderie's finished builds.
	Read int
	// Imported are the builds copied (a write) or to copy (a dry run).
	Imported []string
	// Unchanged are the builds Gordon already has, equal: an earlier run
	// copied them.
	Unchanged []string
	// Conflicts are the builds Gordon has under the same id but
	// different; the run leaves Gordon's row as it is.
	Conflicts []Conflict
	// Invalid are the builds Gordon's table refuses (store.ErrBuildInvalid).
	Invalid []Invalid
}

// Conflict is a build Gordon has under fonderie's id with other values.
type Conflict struct {
	ID string
	// Columns are the columns that differ, in the table's order.
	Columns []string
}

// Invalid is a fonderie build Gordon's table refuses, and why.
type Invalid struct {
	ID     string
	Reason string
}

// Problems counts the builds the run could not copy.
func (r Report) Problems() int { return len(r.Conflicts) + len(r.Invalid) }

// Run copies every build of snap Gordon lacks into target (only with
// write; a dry run writes nothing) and reports each. It refuses a
// snapshot with an active build (ErrActive) before reading Gordon. A
// build Gordon already has is compared, never overwritten, so a run
// repeated copies nothing twice.
func Run(ctx context.Context, snap Snapshot, target Target, write bool) (Report, error) {
	rep := Report{Write: write, Read: len(snap.Finished)}
	if err := snap.Refuse(); err != nil {
		return rep, err
	}
	for _, b := range snap.Finished {
		if err := copyBuild(ctx, target, b, write, &rep); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// copyBuild records b in rep as imported, unchanged, a conflict or
// invalid, inserting it on a write; an error is the database's.
func copyBuild(ctx context.Context, target Target, b store.ImageBuild, write bool, rep *Report) error {
	if err := b.Validate(); err != nil {
		rep.Invalid = append(rep.Invalid, Invalid{ID: b.ID, Reason: err.Error()})
		return nil
	}
	have, err := target.Get(ctx, b.ID)
	switch {
	case err == nil:
		if d := differences(b, have); len(d) > 0 {
			rep.Conflicts = append(rep.Conflicts, Conflict{ID: b.ID, Columns: d})
		} else {
			rep.Unchanged = append(rep.Unchanged, b.ID)
		}
		return nil
	case !errors.Is(err, store.ErrBuildNotFound):
		return fmt.Errorf("reading Gordon's build %s: %w", b.ID, err)
	}
	if write {
		if err := target.Insert(ctx, b); err != nil {
			return fmt.Errorf("importing build %s: %w", b.ID, err)
		}
	}
	rep.Imported = append(rep.Imported, b.ID)
	return nil
}

// Print writes the report: a summary line, then one line per conflict
// and invalid build.
func (r Report) Print(w io.Writer) {
	verb := "to import"
	if r.Write {
		verb = "imported"
	}
	fmt.Fprintf(w, "fonderie finished builds: %d; %s: %d; unchanged: %d; conflicts: %d; invalid: %d\n",
		r.Read, verb, len(r.Imported), len(r.Unchanged), len(r.Conflicts), len(r.Invalid))
	for _, c := range r.Conflicts {
		fmt.Fprintf(w, "conflict %s: Gordon's row differs in %s; left as it is\n", c.ID, strings.Join(c.Columns, ", "))
	}
	for _, i := range r.Invalid {
		fmt.Fprintf(w, "invalid %s: %s\n", i.ID, i.Reason)
	}
}
