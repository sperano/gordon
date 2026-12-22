package store_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

var updateGrants = flag.Bool("update", false, "rewrite testdata/grants.golden from the granted privileges")

// grantsGolden is every runtime role's privileges on every table and
// column of the migrated schema.
var grantsGolden = filepath.Join("testdata", "grants.golden")

// columnPrivileges are granted per column; tablePrivileges only per
// table.
var (
	columnPrivileges = []string{"SELECT", "INSERT", "UPDATE", "REFERENCES"}
	tablePrivileges  = []string{"DELETE", "TRUNCATE", "TRIGGER"}
)

// TestGrantMatrixIsTheGolden: the privileges Grant gives the receiver,
// the worker and the web role, on every table and column the migrations
// create, equal testdata/grants.golden. A table a migration adds shows
// up under every role, and a column it adds to a table a role is granted
// only some columns of shows up among the columns withheld: either way
// the golden changes, and the grant is decided, not inherited by
// accident. Rewrite it with go test ./internal/store -run
// TestGrantMatrixIsTheGolden -update (under scripts/test-postgres.sh).
func TestGrantMatrixIsTheGolden(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	roles := map[string]string{"receiver": role(t, dbURL), "worker": role(t, dbURL), "web": role(t, dbURL)}
	if err := owner.Grant(ctx, store.Roles{Receiver: roles["receiver"], Worker: roles["worker"], Web: roles["web"]}); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var b strings.Builder
	for _, label := range []string{"receiver", "web", "worker"} {
		b.WriteString(renderGrants(label, grantsOf(t, conn, roles[label]), tableGrantsOf(t, conn, roles[label])))
	}
	got := b.String()
	if *updateGrants {
		if err := os.WriteFile(grantsGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(grantsGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("granted privileges differ from %s (rewrite it with -update once the change is meant):\n%s",
			grantsGolden, lineDiff(string(want), got))
	}
}

// columnGrant is whether a role holds a privilege on one column.
type columnGrant struct {
	table, column, privilege string
	granted                  bool
}

// grantsOf reads every privilege of role on every column of the schema,
// ordered by table, privilege and column.
func grantsOf(t *testing.T, conn *pgx.Conn, role string) []columnGrant {
	t.Helper()
	rows, err := conn.Query(ctx, `SELECT c.relname, a.attname, p.priv, has_column_privilege($1, c.oid, a.attnum, p.priv)
		FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid CROSS JOIN unnest($2::text[]) p(priv)
		WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p')
		  AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY c.relname, array_position($2::text[], p.priv), a.attname`, role, columnPrivileges)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (columnGrant, error) {
		var g columnGrant
		return g, r.Scan(&g.table, &g.column, &g.privilege, &g.granted)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// tableGrantsOf reads the table-wide privileges role holds, as
// "table PRIVILEGE".
func tableGrantsOf(t *testing.T, conn *pgx.Conn, role string) []string {
	t.Helper()
	rows, err := conn.Query(ctx, `SELECT c.relname || ' ' || p.priv
		FROM pg_class c CROSS JOIN unnest($2::text[]) p(priv)
		WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind IN ('r', 'p')
		  AND has_table_privilege($1, c.oid, p.priv)
		ORDER BY c.relname, array_position($2::text[], p.priv)`, role, tablePrivileges)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// renderGrants renders what a role (written as label) may do on each
// table, from its column grants (ordered by table, privilege and column)
// and its table-wide ones: one line per privilege it holds, "all" or the
// columns granted and those withheld, or "none" when it holds nothing on
// the table.
func renderGrants(label string, cols []columnGrant, tables []string) string {
	var b strings.Builder
	for i := 0; i < len(cols); {
		table, n := cols[i].table, b.Len()
		for i < len(cols) && cols[i].table == table {
			priv := cols[i].privilege
			var granted, withheld []string
			for ; i < len(cols) && cols[i].table == table && cols[i].privilege == priv; i++ {
				if cols[i].granted {
					granted = append(granted, cols[i].column)
				} else {
					withheld = append(withheld, cols[i].column)
				}
			}
			switch {
			case len(granted) == 0:
			case len(withheld) == 0:
				fmt.Fprintf(&b, "%s %s %s all\n", label, table, priv)
			default:
				fmt.Fprintf(&b, "%s %s %s %s; not %s\n", label, table, priv,
					strings.Join(granted, ", "), strings.Join(withheld, ", "))
			}
		}
		for _, tp := range tables {
			if name, priv, _ := strings.Cut(tp, " "); name == table {
				fmt.Fprintf(&b, "%s %s %s\n", label, table, priv)
			}
		}
		if b.Len() == n {
			fmt.Fprintf(&b, "%s %s none\n", label, table)
		}
	}
	return b.String()
}

// lineDiff lists the lines only want has (-) and only got has (+).
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out []string
	for _, l := range w {
		if !slices.Contains(g, l) {
			out = append(out, "- "+l)
		}
	}
	for _, l := range g {
		if !slices.Contains(w, l) {
			out = append(out, "+ "+l)
		}
	}
	return strings.Join(out, "\n")
}
