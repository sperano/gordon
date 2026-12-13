package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/fonderieimport"
	"github.com/sperano/gordon/internal/store"
)

// ErrFonderieImportIncomplete is a write that left builds out: a
// conflict with a build Gordon has, or a build its table refuses. The
// report says which.
var ErrFonderieImportIncomplete = errors.New("fonderie import incomplete")

// ImportFonderie runs `gordon import-fonderie`: it reads fonderie's
// builds (never writing to its database) and copies the finished ones
// Gordon lacks into image_builds (with --write), the report printed to
// out.
func ImportFonderie(ctx context.Context, cfg config.FonderieImport, log *slog.Logger, out io.Writer) error {
	log.Info("fonderie import", "settings", cfg.String())
	snap, err := readFonderie(ctx, cfg.FonderieDatabaseURL)
	if err != nil {
		return err
	}
	if err := snap.Refuse(); err != nil {
		return err
	}
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	rep, err := fonderieimport.Run(ctx, snap, s.ImageBuilds(), cfg.Write)
	rep.Print(out)
	if err != nil {
		return err
	}
	if cfg.Write && rep.Problems() > 0 {
		return fmt.Errorf("%w: %d conflicts or invalid builds", ErrFonderieImportIncomplete, rep.Problems())
	}
	return nil
}

// readFonderie takes the snapshot of fonderie's builds over one
// connection.
func readFonderie(ctx context.Context, url string) (fonderieimport.Snapshot, error) {
	pc, err := pgx.ParseConfig(url)
	if err != nil {
		// pgx's message can quote the URL, password included.
		return fonderieimport.Snapshot{}, errors.New("fonderie database url invalid")
	}
	conn, err := pgx.ConnectConfig(ctx, pc)
	if err != nil {
		return fonderieimport.Snapshot{}, fmt.Errorf("connecting to fonderie's database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) //nolint:errcheck // closing ends the session
	return fonderieimport.Read(ctx, conn)
}
