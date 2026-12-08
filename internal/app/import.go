package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/vikunjaimport"
)

// ErrImportIncomplete is a run that left something out: a write with a
// conflict or a failed task, or a verify with a difference. The report
// says what.
var ErrImportIncomplete = errors.New("vikunja import incomplete")

// ImportVikunja runs `gordon import-vikunja`: the dry run, the write and
// the verify (internal/vikunjaimport), each report printed to out. It
// reads Vikunja with the GET-only client and never writes to it.
func ImportVikunja(ctx context.Context, cfg config.Import, log *slog.Logger, out io.Writer) error {
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	im, closeLock, err := importer(ctx, cfg, s, log)
	if err != nil {
		return err
	}
	defer closeLock()
	log.Info("vikunja import", "settings", cfg.String())
	if len(cfg.Flags.Unarchive) > 0 {
		return unarchive(ctx, s, cfg.Flags.Unarchive, out)
	}
	return runImport(ctx, im, cfg.Flags, out)
}

// unarchive makes the owner's archived tasks live again, for good (a
// later import does not archive them again), each reported.
func unarchive(ctx context.Context, s *store.Store, ids []int64, out io.Writer) error {
	for _, id := range ids {
		if err := s.UnarchiveTask(ctx, id); err != nil {
			return fmt.Errorf("unarchiving task %d: %w", id, err)
		}
		fmt.Fprintf(out, "task %d unarchived\n", id)
	}
	return nil
}

// importer wires the import: the Vikunja reader of the worker's token,
// the store and the task sync's pass lock.
func importer(ctx context.Context, cfg config.Import, s *store.Store, log *slog.Logger) (*vikunjaimport.Importer, func(), error) {
	rw, err := vikunjaimport.NewRewriter(cfg.VikunjaURL, cfg.Routing.Policy.VikunjaWebURL)
	if err != nil {
		return nil, nil, fmt.Errorf("attachment links: %w", err)
	}
	lock, err := s.TaskSyncPassLock(ctx)
	if err != nil {
		return nil, nil, err
	}
	v := upstream.Vikunja{Client: &upstream.Client{Provider: upstream.ProviderVikunja, BaseURL: cfg.VikunjaURL,
		TokenFile: cfg.VikunjaTokenFile, HTTP: &http.Client{Timeout: cfg.UpstreamTimeout}}}
	im := &vikunjaimport.Importer{Vikunja: v, Store: s, Lock: lock, Config: cfg.Routing, Rewriter: rw, Log: log,
		Retry: vikunjaimport.Retry{Attempts: vikunjaimport.DefaultAttempts, Backoff: cfg.Backoff}}
	return im, func() { lock.Close(context.WithoutCancel(ctx)) }, nil //nolint:errcheck // closing ends the session
}

// runImport runs the passes flags ask for: a dry run or a write, then
// the verify when asked. A write that could not import everything, or a
// verify that found a difference, is ErrImportIncomplete.
func runImport(ctx context.Context, im *vikunjaimport.Importer, f config.ImportFlags, out io.Writer) error {
	opts := vikunjaimport.Options{Write: f.Write, Unrouted: vikunjaimport.UnroutedPolicy(f.Unrouted),
		Projects: f.Projects, MaxAttachmentBytes: f.MaxAttachmentBytes, EmptyArchived: f.EmptyArchived}
	if f.Write || !f.Verify {
		rep, err := im.Run(ctx, opts)
		rep.Print(out)
		if err != nil {
			return err
		}
		if f.Write && rep.Problems() > 0 {
			return fmt.Errorf("%w: %d conflicts or failures", ErrImportIncomplete, rep.Problems())
		}
	}
	if !f.Verify {
		return nil
	}
	opts.Write = false
	fmt.Fprintln(out, "verify:")
	rep, err := im.Run(ctx, opts)
	rep.Print(out)
	if err != nil {
		return err
	}
	if n := rep.Differences(); n > 0 {
		return fmt.Errorf("%w: %d differences", ErrImportIncomplete, n)
	}
	return verifyWarnings(rep, f)
}

// verifyWarnings fails a verify on what it lists as warnings, unless the
// owner accepts them: attachments without content, tasks to archive left
// live because they are at work.
func verifyWarnings(rep vikunjaimport.Report, f config.ImportFlags) error {
	if n := rep.MissingContent(); n > 0 && !f.AcceptMissingAttachments {
		return fmt.Errorf("%w: %d attachments without content (--accept-missing-attachments accepts them)",
			ErrImportIncomplete, n)
	}
	if n := rep.Held(); n > 0 && !f.AcceptHeld {
		return fmt.Errorf("%w: %d tasks left unarchived because at work (--accept-held accepts them)",
			ErrImportIncomplete, n)
	}
	return nil
}
