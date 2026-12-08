package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestDropDatabaseEndsOpenSessions: a session the test left open does
// not keep its database, nor hold the drop for the whole wait.
func TestDropDatabaseEndsOpenSessions(t *testing.T) {
	admin := AdminURL(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	name := testPrefix + Random(t)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dropNamed(t, admin, name) })
	leaked, err := pgx.Connect(ctx, WithDatabase(t, admin, name))
	if err != nil {
		t.Fatal(err)
	}
	defer leaked.Close(ctx)

	start := time.Now()
	dropDatabase(ctx, conn, name)
	if took := time.Since(start); took >= sessionWait {
		t.Fatalf("drop took %v, the whole wait for sessions", took)
	}
	if databaseOID(t, admin, name) != 0 {
		t.Fatal("database not dropped")
	}
}
