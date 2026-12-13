package config

import (
	"flag"
	"fmt"
	"io"
)

// FonderieImport is the import-fonderie mode's configuration (`gordon
// import-fonderie`): the schema owner's database URL (as migrate's),
// fonderie's read-only database URL, and the run's flag.
type FonderieImport struct {
	Common
	// FonderieDatabaseURL reaches fonderie's builds table; the import
	// only reads it.
	FonderieDatabaseURL string
	// Write imports; without it the run writes nothing (a dry run).
	Write bool
}

// FonderieImportUsage is the mode's usage line.
const FonderieImportUsage = "usage: gordon import-fonderie [--write]"

// LoadFonderieImport reads the mode's configuration and flags (the
// arguments after its name).
func LoadFonderieImport(env Getenv, args []string) (FonderieImport, error) {
	var c FonderieImport
	fs := flag.NewFlagSet("import-fonderie", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&c.Write, "write", false, "import (without it: a dry run that writes nothing)")
	if err := fs.Parse(args); err != nil {
		return FonderieImport{}, fmt.Errorf("%w\n%s", err, FonderieImportUsage)
	}
	if fs.NArg() > 0 {
		return FonderieImport{}, fmt.Errorf("unexpected argument %q\n%s", fs.Arg(0), FonderieImportUsage)
	}
	r := &reader{env: env}
	c.Common = r.common()
	c.FonderieDatabaseURL = r.requiredSecret("GORDON_FONDERIE_DATABASE_URL_FILE")
	return c, r.err()
}

// String names the mode's settings without any secret, for the start log.
func (c FonderieImport) String() string { return fmt.Sprintf("write=%v", c.Write) }
