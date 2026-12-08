package store_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/apitoken"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const tokenOwner = "eric"

// mint mints a token of tokenOwner named name as s, returning it and its
// secret.
func mint(t *testing.T, s *store.Store, name string) (store.APIToken, apitoken.Token) {
	t.Helper()
	tok, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.MintAPIToken(ctx, tokenOwner, name, tok.Hash, apitoken.DefaultLifetime)
	if err != nil {
		t.Fatalf("MintAPIToken(%q) = %v", name, err)
	}
	return got, tok
}

func TestAPITokenIsStoredAsItsDigestOnly(t *testing.T) {
	_, web, dbURL := webStore(t)
	got, tok := mint(t, web, "laptop")
	if got.Owner != tokenOwner || got.Name != "laptop" || got.LastUsedAt != nil || got.RevokedAt != nil {
		t.Fatalf("minted %+v", got)
	}
	if life := got.ExpiresAt.Sub(got.CreatedAt); life != apitoken.DefaultLifetime {
		t.Fatalf("lifetime %v, want %v", life, apitoken.DefaultLifetime)
	}
	var row string
	var hash []byte
	storetest.QueryRow(t, dbURL, "SELECT row_to_json(t)::text, token_hash FROM api_tokens t WHERE id = $1",
		[]any{got.ID}, &row, &hash)
	secretBody := tok.Secret[len(apitoken.Prefix):]
	if strings.Contains(row, secretBody) || strings.Contains(row, apitoken.Prefix) {
		t.Fatalf("the stored row holds the token: %s", row)
	}
	if !bytes.Equal(hash, apitoken.Hash(tok.Secret)) {
		t.Fatal("the stored digest is not the token's SHA-256")
	}
	var cols []string
	storetest.QueryRow(t, dbURL, `SELECT array_agg(column_name::text ORDER BY ordinal_position)
		FROM information_schema.columns WHERE table_name = 'api_tokens' AND table_schema = current_schema()`, nil, &cols)
	want := "id owner name token_hash created_at expires_at last_used_at revoked_at"
	if strings.Join(cols, " ") != want {
		t.Fatalf("api_tokens columns %v, want %s: a new column must not hold a token", cols, want)
	}
}

// The v2 versions a release without the API tokens may have left a
// database at: 0012_pull_request_files.sql and 0013_vikunja_import.sql (a
// release before the agent subtasks too), 0014_agent_subtasks.sql and
// 0015_wake_cancel_definer.sql. 0016_api_tokens.sql follows all four.
const (
	pullRequestFilesV2Version  = 12
	vikunjaImportV2Version     = 13
	agentSubtasksV2Version     = 14
	wakeCancelDefinerV2Version = 15
)

// TestAPITokensMigrateAfterPullRequestFiles: a database a release without
// the API tokens migrated (v2 through 0012_pull_request_files, through
// 0013_vikunja_import, through 0014_agent_subtasks or through
// 0015_wake_cancel_definer) applies the rest of the v2 track,
// 0016_api_tokens included, and reaches this binary's
// versions.
func TestAPITokensMigrateAfterPullRequestFiles(t *testing.T) {
	cases := []struct {
		name          string
		from          int
		agentSubtasks bool // whether agent_subtasks exists at from
	}{
		{"from 0012_pull_request_files", pullRequestFilesV2Version, false},
		{"from 0013_vikunja_import", vikunjaImportV2Version, false},
		{"from 0014_agent_subtasks", agentSubtasksV2Version, true},
		{"from 0015_wake_cancel_definer", wakeCancelDefinerV2Version, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			migrateFrom(t, c.from, c.agentSubtasks)
		})
	}
}

// migrateFrom migrates a new database's v2 track to from, checks which of
// pull_request_files, agent_subtasks and api_tokens exist, then migrates
// the rest and checks it reached this binary's versions with all three.
func migrateFrom(t *testing.T, from int, agentSubtasks bool) {
	t.Helper()
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	latest := store.LatestVersions()
	if err := s.MigrateV2To(ctx, from); err != nil {
		t.Fatal(err)
	}
	const exist = `SELECT to_regclass('pull_request_files') IS NOT NULL,
		to_regclass('agent_subtasks') IS NOT NULL, to_regclass('api_tokens') IS NOT NULL`
	var before [3]bool
	storetest.QueryRow(t, dbURL, exist, nil, &before[0], &before[1], &before[2])
	if want := [3]bool{true, agentSubtasks, false}; before != want {
		t.Fatalf("before: pull_request_files, agent_subtasks, api_tokens exist = %v, want %v", before, want)
	}
	if n, err := s.Migrate(ctx); n != latest.V2-from || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after %04d", n, err, latest.V2-from, from)
	}
	if v, err := s.SchemaVersions(ctx); v != latest || err != nil {
		t.Fatalf("SchemaVersions = %+v, %v; want %+v", v, err, latest)
	}
	var after [3]bool
	storetest.QueryRow(t, dbURL, exist, nil, &after[0], &after[1], &after[2])
	if after != [3]bool{true, true, true} {
		t.Fatalf("after: pull_request_files, agent_subtasks, api_tokens exist = %v, want all", after)
	}
}

func TestAPITokenAuthenticationReadsRevocationAtOnce(t *testing.T) {
	_, web, _ := webStore(t)
	got, tok := mint(t, web, "phone")
	a, err := web.AuthenticateAPIToken(ctx, tok.Hash, time.Hour)
	if err != nil || a.ID != got.ID || a.Owner != tokenOwner || a.Revoked || a.Expired || !bytes.Equal(a.Hash, tok.Hash) {
		t.Fatalf("AuthenticateAPIToken = %+v, %v; want the live token", a, err)
	}
	revoked, err := web.RevokeAPIToken(ctx, tokenOwner, got.ID)
	if err != nil || revoked.RevokedAt == nil {
		t.Fatalf("RevokeAPIToken = %+v, %v", revoked, err)
	}
	if a, err := web.AuthenticateAPIToken(ctx, tok.Hash, time.Hour); err != nil || !a.Revoked {
		t.Fatalf("after revocation AuthenticateAPIToken = %+v, %v; want revoked", a, err)
	}
	again, err := web.RevokeAPIToken(ctx, tokenOwner, got.ID)
	if err != nil || again.RevokedAt == nil || !again.RevokedAt.Equal(*revoked.RevokedAt) {
		t.Fatalf("second revocation = %+v, %v; want the first one's time", again, err)
	}
	if _, err := web.AuthenticateAPIToken(ctx, apitoken.Hash("unknown"), time.Hour); !errors.Is(err, store.ErrNoAPIToken) {
		t.Fatalf("unknown digest = %v, want ErrNoAPIToken", err)
	}
	if _, err := web.RevokeAPIToken(ctx, "mallory", got.ID); !errors.Is(err, store.ErrNoAPIToken) {
		t.Fatalf("another owner's revocation = %v, want ErrNoAPIToken", err)
	}
	if _, err := web.RevokeAPIToken(ctx, tokenOwner, got.ID+1000); !errors.Is(err, store.ErrNoAPIToken) {
		t.Fatalf("unknown id's revocation = %v, want ErrNoAPIToken", err)
	}
}

func TestAPITokenRevocationIsFinal(t *testing.T) {
	_, web, dbURL := webStore(t)
	got, _ := mint(t, web, "tui")
	if _, err := web.RevokeAPIToken(ctx, tokenOwner, got.ID); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	for _, q := range []string{"UPDATE api_tokens SET revoked_at = NULL WHERE id = $1",
		"UPDATE api_tokens SET revoked_at = now() + interval '1 day' WHERE id = $1"} {
		if _, err := admin.Exec(ctx, q, got.ID); err == nil || !strings.Contains(err.Error(), "is revoked") {
			t.Errorf("%s = %v, want the revocation kept", q, err)
		}
	}
}

func TestAPITokenExpiresByTheDatabaseClock(t *testing.T) {
	_, web, dbURL := webStore(t)
	got, tok := mint(t, web, "old")
	storetest.Exec(t, dbURL, "UPDATE api_tokens SET created_at = now() - interval '2 days', "+
		"expires_at = now() - interval '1 second' WHERE id = $1", got.ID)
	a, err := web.AuthenticateAPIToken(ctx, tok.Hash, 0)
	if err != nil || !a.Expired || a.Revoked {
		t.Fatalf("AuthenticateAPIToken = %+v, %v; want expired", a, err)
	}
	list, err := web.APITokens(ctx, tokenOwner, 10)
	if err != nil || len(list) != 1 || list[0].LastUsedAt != nil {
		t.Fatalf("APITokens = %+v, %v; an expired token's use is not recorded", list, err)
	}
}

func TestAPITokenLastUseMovesAtMostOncePerInterval(t *testing.T) {
	_, web, _ := webStore(t)
	got, tok := mint(t, web, "desk")
	used := func() time.Time {
		t.Helper()
		list, err := web.APITokens(ctx, tokenOwner, 10)
		if err != nil || len(list) != 1 || list[0].ID != got.ID || list[0].LastUsedAt == nil {
			t.Fatalf("APITokens = %+v, %v; want the token, used", list, err)
		}
		return *list[0].LastUsedAt
	}
	for range 2 {
		if _, err := web.AuthenticateAPIToken(ctx, tok.Hash, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	first := used()
	for range 3 {
		if _, err := web.AuthenticateAPIToken(ctx, tok.Hash, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if !used().Equal(first) {
		t.Fatal("last use moved within the interval")
	}
	if _, err := web.AuthenticateAPIToken(ctx, tok.Hash, 0); err != nil {
		t.Fatal(err)
	}
	if !used().After(first) {
		t.Fatal("last use did not move once the interval passed")
	}
}

func TestAPITokenNamesAreUniqueAmongLiveTokens(t *testing.T) {
	_, web, _ := webStore(t)
	first, _ := mint(t, web, "laptop")
	tok, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := web.MintAPIToken(ctx, tokenOwner, "laptop", tok.Hash, apitoken.DefaultLifetime); !errors.Is(err, store.ErrAPITokenNameTaken) {
		t.Fatalf("second live laptop = %v, want ErrAPITokenNameTaken", err)
	}
	if _, err := web.MintAPIToken(ctx, "someone", "laptop", tok.Hash, apitoken.DefaultLifetime); err != nil {
		t.Fatalf("another owner's laptop = %v", err)
	}
	if _, err := web.RevokeAPIToken(ctx, tokenOwner, first.ID); err != nil {
		t.Fatal(err)
	}
	second, _ := mint(t, web, "laptop")
	list, err := web.APITokens(ctx, tokenOwner, 10)
	if err != nil || len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatalf("APITokens = %+v, %v; want the new laptop then the revoked one", list, err)
	}
	if list, err := web.APITokens(ctx, tokenOwner, 0); err != nil || len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("APITokens with no ended token = %+v, %v; want the live laptop alone", list, err)
	}
}

// TestAPITokenMintWaitsForAConcurrentMintOfTheName: a mint whose name a
// concurrent mint holds the owner's lock for, and inserts without having
// committed yet, waits for it and is refused once it commits. Without
// the lock its check would see no row and both would insert.
func TestAPITokenMintWaitsForAConcurrentMintOfTheName(t *testing.T) {
	_, web, dbURL := webStore(t)
	holder, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close(ctx)
	tx, err := holder.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))",
		store.APITokenNameLockPrefix+tokenOwner); err != nil {
		t.Fatal(err)
	}
	held, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	var heldID int64
	if err := tx.QueryRow(ctx, `INSERT INTO api_tokens (owner, name, token_hash, expires_at)
		VALUES ($1, 'laptop', $2, now() + interval '1 day') RETURNING id`, tokenOwner, held.Hash).Scan(&heldID); err != nil {
		t.Fatal(err)
	}
	tok, err := apitoken.New()
	if err != nil {
		t.Fatal(err)
	}
	minted := make(chan error, 1)
	go func() {
		_, err := web.MintAPIToken(ctx, tokenOwner, "laptop", tok.Hash, apitoken.DefaultLifetime)
		minted <- err
	}()
	waitForLockedSession(t, dbURL, minted)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-minted; !errors.Is(err, store.ErrAPITokenNameTaken) {
		t.Fatalf("mint behind a concurrent laptop = %v, want ErrAPITokenNameTaken", err)
	}
	list, err := web.APITokens(ctx, tokenOwner, 10)
	if err != nil || len(list) != 1 || list[0].ID != heldID {
		t.Fatalf("APITokens = %+v, %v; want the concurrent laptop alone", list, err)
	}
}

// concurrentMints is how many mints of one name TestAPITokenConcurrentMints
// starts at once.
const concurrentMints = 4

// TestAPITokenConcurrentMintsOfANameStoreOne: of several mints of one
// name started at once, one stores its token and every other is refused.
func TestAPITokenConcurrentMintsOfANameStoreOne(t *testing.T) {
	_, web, _ := webStore(t)
	start := make(chan struct{})
	errs := make(chan error, concurrentMints)
	for range concurrentMints {
		tok, err := apitoken.New()
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			<-start
			_, err := web.MintAPIToken(ctx, tokenOwner, "laptop", tok.Hash, apitoken.DefaultLifetime)
			errs <- err
		}()
	}
	close(start)
	stored, taken := 0, 0
	for range concurrentMints {
		switch err := <-errs; {
		case err == nil:
			stored++
		case errors.Is(err, store.ErrAPITokenNameTaken):
			taken++
		default:
			t.Errorf("concurrent mint = %v", err)
		}
	}
	if stored != 1 || taken != concurrentMints-1 {
		t.Fatalf("%d stored, %d refused; want 1 and %d", stored, taken, concurrentMints-1)
	}
	if list, err := web.APITokens(ctx, tokenOwner, 10); err != nil || len(list) != 1 || list[0].Name != "laptop" {
		t.Fatalf("APITokens = %+v, %v; want one laptop", list, err)
	}
}

// TestAnExpiredTokenFreesItsName: an expired token that was never
// revoked no longer holds its name, and stays listed as ended.
func TestAnExpiredTokenFreesItsName(t *testing.T) {
	_, web, dbURL := webStore(t)
	old, _ := mint(t, web, "laptop")
	storetest.Exec(t, dbURL, "UPDATE api_tokens SET created_at = now() - interval '2 days', "+
		"expires_at = now() - interval '1 second' WHERE id = $1", old.ID)
	again, _ := mint(t, web, "laptop")
	list, err := web.APITokens(ctx, tokenOwner, 10)
	if err != nil || len(list) != 2 || list[0].ID != again.ID || list[1].ID != old.ID || list[1].RevokedAt != nil {
		t.Fatalf("APITokens = %+v, %v; want the new laptop then the expired, unrevoked one", list, err)
	}
}

func TestAPITokensListEveryLiveTokenBeforeTheEndedOnes(t *testing.T) {
	_, web, dbURL := webStore(t)
	oldLive, _ := mint(t, web, "old desk")
	var revoked []int64
	for _, name := range []string{"r1", "r2", "r3"} {
		got, _ := mint(t, web, name)
		if _, err := web.RevokeAPIToken(ctx, tokenOwner, got.ID); err != nil {
			t.Fatal(err)
		}
		revoked = append(revoked, got.ID)
	}
	// The expired token is the oldest ended one: the cap leaves it out,
	// which it would not if it were counted live.
	expired, _ := mint(t, web, "expired")
	storetest.Exec(t, dbURL, "UPDATE api_tokens SET created_at = now() - interval '2 days', "+
		"expires_at = now() - interval '1 second' WHERE id = $1", expired.ID)
	newLive, _ := mint(t, web, "new desk")
	storetest.Exec(t, dbURL, "UPDATE api_tokens SET created_at = now() - interval '3 days' WHERE id = $1", oldLive.ID)
	endedLimit := len(revoked)
	list, err := web.APITokens(ctx, tokenOwner, endedLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{newLive.ID, oldLive.ID, revoked[2], revoked[1], revoked[0]}
	var got []int64
	for _, tok := range list {
		got = append(got, tok.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("APITokens(%d) = %v, want both live tokens, then the %d newest ended %v", endedLimit, got, endedLimit, want)
	}
}

func TestGrantWebTokenRightsAreExact(t *testing.T) {
	_, web, dbURL, name := webRole(t)
	got, _ := mint(t, web, "grants")
	conn := roleConn(t, dbURL, name)
	for _, q := range []string{
		"DELETE FROM api_tokens",
		"UPDATE api_tokens SET token_hash = token_hash",
		"UPDATE api_tokens SET owner = 'mallory'",
		"UPDATE api_tokens SET name = 'x'",
		"UPDATE api_tokens SET expires_at = expires_at + interval '1 year'",
		"UPDATE api_tokens SET created_at = now()",
		"INSERT INTO api_tokens (owner, name, token_hash, expires_at, created_at) " +
			"VALUES ('eric', 'y', decode(repeat('ab', 32), 'hex'), now() + interval '1 day', now())",
		"TRUNCATE api_tokens",
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
	if _, err := conn.Exec(ctx, "UPDATE api_tokens SET last_used_at = now() WHERE id = $1", got.ID); err != nil {
		t.Errorf("web last use update = %v", err)
	}
}

func TestGrantNoOtherRoleReadsAPITokens(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{receiver, worker} {
		conn := roleConn(t, dbURL, r)
		for _, q := range []string{"SELECT token_hash FROM api_tokens", "SELECT id FROM api_tokens",
			"UPDATE api_tokens SET revoked_at = now()", "DELETE FROM api_tokens"} {
			if _, err := conn.Exec(ctx, q); !denied(err) {
				t.Errorf("%s: %s = %v, want permission denied", r, q, err)
			}
		}
	}
}

func TestGrantWebRoleReusedLosesItsTokenRights(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Web: reused}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Grant(ctx, store.Roles{Worker: reused}); err != nil {
		t.Fatal(err)
	}
	if _, err := roleConn(t, dbURL, reused).Exec(ctx, "SELECT token_hash FROM api_tokens"); !denied(err) {
		t.Fatalf("former web role reads api_tokens: %v", err)
	}
}
