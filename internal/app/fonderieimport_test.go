package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/fonderieimport"
	"github.com/sperano/gordon/internal/fonderieimport/fonderietest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func fonderieImport(gordonURL, fonderieURL string, write bool) config.FonderieImport {
	return config.FonderieImport{Common: config.Common{DatabaseURL: gordonURL}, FonderieDatabaseURL: fonderieURL,
		Write: write}
}

func TestImportFonderieWritesThenReportsUnchanged(t *testing.T) {
	furl := fonderietest.Database(t)
	fonderietest.Insert(t, furl, "one", "succeeded", "2026-01-01T00:00:00Z")
	s, gurl := storetest.Open(t)
	ctx := context.Background()
	var out bytes.Buffer
	if err := ImportFonderie(ctx, fonderieImport(gurl, furl, true), slog.New(slog.DiscardHandler), &out); err != nil {
		t.Fatal(err)
	}
	if want := "fonderie finished builds: 1; imported: 1; unchanged: 0; conflicts: 0; invalid: 0\n"; out.String() != want {
		t.Fatalf("report %q, want %q", out.String(), want)
	}
	if b, err := s.ImageBuilds().Get(ctx, "one"); err != nil || b.State != store.BuildSucceeded {
		t.Fatalf("Gordon's build %+v, %v", b, err)
	}
	out.Reset()
	if err := ImportFonderie(ctx, fonderieImport(gurl, furl, true), slog.New(slog.DiscardHandler), &out); err != nil {
		t.Fatal(err)
	}
	if want := "fonderie finished builds: 1; imported: 0; unchanged: 1; conflicts: 0; invalid: 0\n"; out.String() != want {
		t.Fatalf("second report %q, want %q", out.String(), want)
	}
}

func TestImportFonderieRefusesWhileABuildRuns(t *testing.T) {
	furl := fonderietest.Database(t)
	fonderietest.Insert(t, furl, "busy", "running", "2026-01-01T00:00:00Z")
	var out bytes.Buffer
	// Gordon's URL is never opened: the refusal comes first.
	err := ImportFonderie(context.Background(), fonderieImport("postgres://unused", furl, true), slog.New(slog.DiscardHandler), &out)
	if !errors.Is(err, fonderieimport.ErrActive) ||
		err.Error() != "fonderie has builds not finished: 1 running; drain it first" || out.Len() != 0 {
		t.Fatalf("error %v, report %q; want refused with no report", err, out.String())
	}
}

func TestImportFonderieWriteFailsOnAnInvalidBuildButADryRunDoesNot(t *testing.T) {
	furl := fonderietest.Database(t)
	fonderietest.Insert(t, furl, "-dash", "failed", "2026-01-01T00:00:00Z")
	_, gurl := storetest.Open(t)
	var out bytes.Buffer
	if err := ImportFonderie(context.Background(), fonderieImport(gurl, furl, false), slog.New(slog.DiscardHandler), &out); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	err := ImportFonderie(context.Background(), fonderieImport(gurl, furl, true), slog.New(slog.DiscardHandler), &out)
	if !errors.Is(err, ErrFonderieImportIncomplete) ||
		err.Error() != "fonderie import incomplete: 1 conflicts or invalid builds" {
		t.Fatalf("write: %v, want incomplete", err)
	}
}

func TestImportFonderieHidesAnInvalidURL(t *testing.T) {
	err := ImportFonderie(context.Background(), fonderieImport("", "postgres://u:secret@h:notaport/db", false),
		slog.New(slog.DiscardHandler), &bytes.Buffer{})
	if err == nil || err.Error() != "fonderie database url invalid" {
		t.Fatalf("error %v, want the URL's error without the URL", err)
	}
}
