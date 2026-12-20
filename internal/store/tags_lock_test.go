package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
)

// holdTagsLock begins a transaction on its own connection that takes
// the tags' advisory lock and runs sql in it, uncommitted: a concurrent
// tag write in flight. The caller commits it.
func holdTagsLock(t *testing.T, dbURL, sql string) pgx.Tx {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(ctx) }) //nolint:errcheck // committed by the test
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", store.TagsLock); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	return tx
}

// setTagsBehind runs web's SetTaskTags(id, names) behind held, which it
// must wait for, then commits held and answers SetTaskTags' error.
func setTagsBehind(t *testing.T, web *store.Store, dbURL string, held pgx.Tx, id int64, names []string) error {
	t.Helper()
	set := make(chan error, 1)
	go func() {
		_, err := web.SetTaskTags(ctx, id, names)
		set <- err
	}()
	waitForLockedSession(t, dbURL, set)
	if err := held.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return <-set
}

// TestSetTaskTagsWaitsForAConcurrentTagDelete: a setTags naming a tag
// whose deletion is in flight waits for it, then creates the tag anew
// and puts it on the task. Without the lock it would find the tag still
// there, skip creating it, and fail on the foreign key once the
// deletion commits.
func TestSetTaskTagsWaitsForAConcurrentTagDelete(t *testing.T) {
	owner, web, dbURL := webStore(t)
	first, second := gordonID(t, owner, 101), gordonID(t, owner, 102)
	if _, err := web.SetTaskTags(ctx, first, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	held := holdTagsLock(t, dbURL, `DELETE FROM tags WHERE name = 'web'`)
	if err := setTagsBehind(t, web, dbURL, held, second, []string{"web"}); err != nil {
		t.Fatalf("set behind a delete: %v, want the tag created anew", err)
	}
	if got, want := tagsOf(t, web, second), []store.TaskTag{{Name: "web", Color: store.ColorPresets[0]}}; !slices.Equal(got, want) {
		t.Fatalf("tags %v, want %v", got, want)
	}
	if got := tagsOf(t, web, first); got != nil {
		t.Fatalf("first task's tags %v, want none (its tag was deleted)", got)
	}
}

// TestSetTaskTagsWaitsForAConcurrentTagCreation: a setTags creating a
// tag while another tag's creation is in flight waits for it and takes
// the next preset colour. Without the lock both would count no tag and
// take the first preset.
func TestSetTaskTagsWaitsForAConcurrentTagCreation(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 101)
	held := holdTagsLock(t, dbURL, `INSERT INTO tags (name, color) VALUES ('api', '`+store.ColorPresets[0]+`')`)
	if err := setTagsBehind(t, web, dbURL, held, id, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	if got, want := tagsOf(t, web, id), []store.TaskTag{{Name: "web", Color: store.ColorPresets[1]}}; !slices.Equal(got, want) {
		t.Fatalf("tags %v, want %v (the next preset)", got, want)
	}
}

// TestTagEditsTakeTheTagsLock: a rename and a delete wait for a tag
// write in flight, so neither lands between a setTags creating a tag
// and putting it on its task, and each one's edit lands once it may.
func TestTagEditsTakeTheTagsLock(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(*store.Store) error
		want []store.Tag
	}{
		{"UpdateTag", func(s *store.Store) error {
			got, err := s.UpdateTag(ctx, "web", store.TagEdit{Name: "ui"})
			if want := (store.Tag{Name: "ui", Color: store.ColorPresets[0], Tasks: 1}); err == nil && got != want {
				return fmt.Errorf("UpdateTag answered %v, want %v", got, want)
			}
			return err
		}, []store.Tag{{Name: "ui", Color: store.ColorPresets[0], Tasks: 1}}},
		{"DeleteTag", func(s *store.Store) error {
			deleted, err := s.DeleteTag(ctx, "web")
			if err == nil && !deleted {
				return errors.New("DeleteTag reported no tag deleted")
			}
			return err
		}, []store.Tag{}},
	} {
		name, edit, want := c.name, c.edit, c.want
		t.Run(name, func(t *testing.T) {
			owner, web, dbURL := webStore(t)
			if _, err := web.SetTaskTags(ctx, gordonID(t, owner, 101), []string{"web"}); err != nil {
				t.Fatal(err)
			}
			held := holdTagsLock(t, dbURL, `SELECT 1`)
			done := make(chan error, 1)
			go func() { done <- edit(web) }()
			waitForLockedSession(t, dbURL, done)
			if err := held.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatalf("%s behind the lock: %v", name, err)
			}
			if got := allTags(t, web); !slices.Equal(got, want) {
				t.Fatalf("tags after %s %v, want %v", name, got, want)
			}
		})
	}
}
