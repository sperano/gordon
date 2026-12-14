package store_test

import (
	"errors"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func replaceAction(value string) action.Action {
	a := action.New(action.ReplaceGlobalSession, action.KelosSession("kelos-agents", "global-chat"), value)
	a.Detail = `{"template":"claude"}`
	return a
}

// TestGlobalSessionStartsUnset: the migration's row has no choice and no
// running Session.
func TestGlobalSessionStartsUnset(t *testing.T) {
	s, _ := storetest.Open(t)
	g, err := s.GlobalSessionState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if g.Template != "" || g.Revision != 0 || g.UpdatedBy != "" || g.Running || g.RunningTemplate != "" ||
		g.RunningUID != "" {
		t.Fatalf("initial row = %+v", g)
	}
}

// TestSetGlobalSessionTemplate: a new choice counts a revision and names
// who made it; the same choice again changes nothing.
func TestSetGlobalSessionTemplate(t *testing.T) {
	s, _ := storetest.Open(t)
	g, err := s.SetGlobalSessionTemplate(ctx, "codex", "eric")
	if err != nil {
		t.Fatal(err)
	}
	if g.Template != "codex" || g.Revision != 1 || g.UpdatedBy != "eric" {
		t.Fatalf("after a choice = %+v", g)
	}
	again, err := s.SetGlobalSessionTemplate(ctx, "codex", "someone")
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != 1 || again.UpdatedBy != "eric" || !again.UpdatedAt.Equal(g.UpdatedAt) {
		t.Fatalf("after the same choice = %+v", again)
	}
	if g, _ = s.SetGlobalSessionTemplate(ctx, "claude", "eric"); g.Revision != 2 || g.Template != "claude" {
		t.Fatalf("after a second choice = %+v", g)
	}
}

// TestRecordGlobalSession: the running Session is recorded, and an
// older revision's never replaces a later one's.
func TestRecordGlobalSession(t *testing.T) {
	s, _ := storetest.Open(t)
	if err := s.RecordGlobalSession(ctx, "codex", 2, "u2"); err != nil {
		t.Fatal(err)
	}
	g, err := s.GlobalSessionState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Running || g.RunningTemplate != "codex" || g.RunningRevision != 2 || g.RunningUID != "u2" || g.RunningAt.IsZero() {
		t.Fatalf("recorded = %+v", g)
	}
	if err := s.RecordGlobalSession(ctx, "claude", 1, "u1"); err != nil {
		t.Fatal(err)
	}
	if g, _ = s.GlobalSessionState(ctx); g.RunningTemplate != "codex" || g.RunningUID != "u2" {
		t.Fatalf("an older revision replaced the running Session: %+v", g)
	}
	if err := s.RecordGlobalSession(ctx, "codex", 2, "u3"); err != nil {
		t.Fatal(err)
	}
	if g, _ = s.GlobalSessionState(ctx); g.RunningUID != "u3" {
		t.Fatalf("a recreated Session was not recorded: %+v", g)
	}
}

// TestQueueGlobalSessionAction: the action hangs on the migration's
// inbox row with the global session family, once per key, and is open
// until done.
func TestQueueGlobalSessionAction(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if open, err := s.GlobalSessionActionOpen(ctx); err != nil || open {
		t.Fatalf("open before any = %v, %v", open, err)
	}
	a := replaceAction("1/claude/h/none")
	for range 2 {
		if err := s.QueueGlobalSessionAction(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, dbURL, `SELECT count(*) FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE i.delivery_key = $1 AND i.state = 'done' AND a.family = $2 AND a.kind = $3 AND a.detail = $4`,
		store.GlobalSessionInbox, store.GlobalSessionFamily, string(action.ReplaceGlobalSession), a.Detail); n != 1 {
		t.Fatalf("%d actions, want 1", n)
	}
	if open, err := s.GlobalSessionActionOpen(ctx); err != nil || !open {
		t.Fatalf("open with a pending action = %v, %v", open, err)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done' WHERE key = $1`, a.Key)
	if open, err := s.GlobalSessionActionOpen(ctx); err != nil || open {
		t.Fatalf("open with the action done = %v, %v", open, err)
	}
}

func TestQueueGlobalSessionActionWithoutTheInboxRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `DELETE FROM inbox WHERE delivery_key = $1`, store.GlobalSessionInbox)
	if err := s.QueueGlobalSessionAction(ctx, replaceAction("x")); !errors.Is(err, store.ErrNoGlobalSession) {
		t.Fatalf("queue = %v, want ErrNoGlobalSession", err)
	}
}

func TestGlobalSessionStateWithoutTheRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `DELETE FROM global_session`)
	if _, err := s.GlobalSessionState(ctx); !errors.Is(err, store.ErrNoGlobalSession) {
		t.Fatalf("state = %v, want ErrNoGlobalSession", err)
	}
}

// TestLastGlobalSessionFailure: only the newest action is read, and it
// is reported only when it failed.
func TestLastGlobalSessionFailure(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, failed, err := s.LastGlobalSessionFailure(ctx); err != nil || failed {
		t.Fatalf("before any action = %v, %v", failed, err)
	}
	older := replaceAction("1/claude/h/none")
	if err := s.QueueGlobalSessionAction(ctx, older); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'failed', last_error = 'refused' WHERE key = $1`, older.Key)
	f, failed, err := s.LastGlobalSessionFailure(ctx)
	if err != nil || !failed || f != (store.GlobalSessionFailure{Detail: older.Detail, LastError: "refused"}) {
		t.Fatalf("failed action = %+v, %v, %v", f, failed, err)
	}
	newer := replaceAction("2/claude/h/none")
	if err := s.QueueGlobalSessionAction(ctx, newer); err != nil {
		t.Fatal(err)
	}
	if _, failed, err := s.LastGlobalSessionFailure(ctx); err != nil || failed {
		t.Fatalf("with a newer pending action = %v, %v", failed, err)
	}
}
