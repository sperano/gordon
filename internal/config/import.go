package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/worker"
)

// Import is the import-vikunja mode's configuration (`gordon
// import-vikunja`): the schema owner's database URL (as migrate's), the
// worker's Vikunja read token and routing file, and the run's flags.
type Import struct {
	Common
	VikunjaURL       string
	VikunjaTokenFile string
	Routing          profile.Config
	// UpstreamTimeout bounds one Vikunja read, an attachment's download
	// included.
	UpstreamTimeout time.Duration
	Backoff         worker.Backoff
	Flags           ImportFlags
}

// DefaultImportTimeout is the import's GORDON_UPSTREAM_TIMEOUT default:
// long enough to download an attachment at its cap.
const DefaultImportTimeout = 2 * time.Minute

// ImportFlags are the command line's.
type ImportFlags struct {
	// Write imports; without it the run writes nothing (a dry run).
	Write bool
	// Verify compares Vikunja with Gordon (after the write, with Write)
	// and fails on any difference.
	Verify bool
	// Unrouted is report or archive: what the run does with the projects
	// the routing configuration does not route.
	Unrouted string
	// Projects restricts the run to these routed projects.
	Projects []string
	// MaxAttachmentBytes caps one attachment's stored content.
	MaxAttachmentBytes int64
	// EmptyArchived are the Vikunja ids of archived projects the owner
	// says are empty (an archived project listing no task is otherwise
	// a difference).
	EmptyArchived []int64
	// AcceptMissingAttachments lets a verify pass with attachments
	// recorded without content (listed either way).
	AcceptMissingAttachments bool
	// AcceptHeld lets a verify pass with tasks to archive left live
	// because they are at work (listed either way).
	AcceptHeld bool
	// Unarchive are the Vikunja ids of archived tasks the owner makes
	// live again, for good; the run then does nothing else.
	Unarchive []int64
}

// Unrouted policies (vikunjaimport.UnroutedPolicy).
const (
	UnroutedReport  = "report"
	UnroutedArchive = "archive"
)

// ImportUsage is the mode's usage line.
const ImportUsage = "usage: gordon import-vikunja [--write] [--verify] [--unrouted=report|archive] " +
	"[--project=<name>]... [--max-attachment-bytes=<n>] [--empty-archived-project=<vikunja id>]... " +
	"[--accept-missing-attachments] [--accept-held]\n" +
	"       gordon import-vikunja --unarchive=<vikunja task id>..."

// ParseImportFlags reads the mode's flags (the arguments after its name).
func ParseImportFlags(args []string, defaultMaxBytes int64) (ImportFlags, error) {
	f := ImportFlags{}
	fs := importFlagSet(&f, defaultMaxBytes)
	if err := fs.Parse(args); err != nil {
		return f, fmt.Errorf("%w\n%s", err, ImportUsage)
	}
	if fs.NArg() > 0 {
		return f, fmt.Errorf("unexpected argument %q\n%s", fs.Arg(0), ImportUsage)
	}
	if f.Unrouted != UnroutedReport && f.Unrouted != UnroutedArchive {
		return f, fmt.Errorf("--unrouted=%q: want report or archive", f.Unrouted)
	}
	if f.MaxAttachmentBytes <= 0 {
		return f, errors.New("--max-attachment-bytes must be positive")
	}
	if len(f.Unarchive) > 0 {
		var other []string
		fs.Visit(func(fl *flag.Flag) {
			if fl.Name != "unarchive" {
				other = append(other, "--"+fl.Name)
			}
		})
		if len(other) > 0 {
			return f, fmt.Errorf("--unarchive runs alone: no %s", strings.Join(other, ", "))
		}
	}
	return f, nil
}

// importFlagSet declares the mode's flags into f.
func importFlagSet(f *ImportFlags, defaultMaxBytes int64) *flag.FlagSet {
	fs := flag.NewFlagSet("import-vikunja", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&f.Write, "write", false, "import (without it: a dry run that writes nothing)")
	fs.BoolVar(&f.Verify, "verify", false, "compare Vikunja and Gordon and fail on any difference")
	fs.StringVar(&f.Unrouted, "unrouted", UnroutedReport, "report or archive the projects Gordon does not route")
	fs.Int64Var(&f.MaxAttachmentBytes, "max-attachment-bytes", defaultMaxBytes, "cap of one stored attachment")
	fs.Func("project", "a routed project to import (repeatable; default every one)", func(v string) error {
		if strings.TrimSpace(v) == "" {
			return errors.New("empty project")
		}
		f.Projects = append(f.Projects, v)
		return nil
	})
	fs.BoolVar(&f.AcceptMissingAttachments, "accept-missing-attachments", false,
		"let a verify pass with attachments recorded without content")
	fs.BoolVar(&f.AcceptHeld, "accept-held", false, "let a verify pass with tasks left unarchived because at work")
	idList(fs, "unarchive", "an archived task to make live again, for good (repeatable; nothing else runs)", &f.Unarchive)
	idList(fs, "empty-archived-project", "an archived Vikunja project known empty (repeatable)", &f.EmptyArchived)
	return fs
}

// idList declares a repeatable flag of positive ids, appended to out.
func idList(fs *flag.FlagSet, name, usage string, out *[]int64) {
	fs.Func(name, usage, func(v string) error {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("--%s=%q: want a positive id", name, v)
		}
		*out = append(*out, id)
		return nil
	})
}

// LoadImport reads the import's configuration and flags.
func LoadImport(env Getenv, args []string, defaultMaxBytes int64) (Import, error) {
	flags, err := ParseImportFlags(args, defaultMaxBytes)
	if err != nil {
		return Import{}, err
	}
	r := &reader{env: env}
	c := Import{Common: r.common(), Flags: flags, Routing: profile.Defaults(),
		VikunjaURL:       r.baseURL("GORDON_VIKUNJA_URL", ""),
		VikunjaTokenFile: r.requiredSecretFile("GORDON_VIKUNJA_TOKEN_FILE"),
		UpstreamTimeout:  r.duration("GORDON_UPSTREAM_TIMEOUT", DefaultImportTimeout),
		Backoff: worker.Backoff{Base: r.duration("GORDON_RETRY_BASE", DefaultRetryBase),
			Max: r.duration("GORDON_RETRY_MAX", DefaultRetryMax)}}
	r.jsonFile("GORDON_ROUTING_CONFIG_FILE", &c.Routing)
	if c.Backoff.Max < c.Backoff.Base {
		r.fail("GORDON_RETRY_MAX %s is below GORDON_RETRY_BASE %s", c.Backoff.Max, c.Backoff.Base)
	}
	return c, r.err()
}

// String names the mode's settings without any secret, for the start log.
func (c Import) String() string {
	return fmt.Sprintf("vikunja=%s config=%s write=%v verify=%v unrouted=%s projects=%v max_attachment_bytes=%d "+
		"empty_archived=%v accept_missing_attachments=%v accept_held=%v unarchive=%v timeout=%s backoff=%s..%s",
		c.VikunjaURL, c.Routing.Version, c.Flags.Write, c.Flags.Verify, c.Flags.Unrouted, c.Flags.Projects,
		c.Flags.MaxAttachmentBytes, c.Flags.EmptyArchived, c.Flags.AcceptMissingAttachments, c.Flags.AcceptHeld,
		c.Flags.Unarchive, c.UpstreamTimeout, c.Backoff.Base, c.Backoff.Max)
}
