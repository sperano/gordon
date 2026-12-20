package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The owner's tags (the tags and task_tags tables): names that group
// tasks across projects, each drawn in its colour. Only the web role
// writes them (the worker reads them with a task: tagTables), and
// nothing routes on them: they are not the
// task's labels (task_labels), which the router reads.

// MaxTagLength is the most characters a tag's name has (the tags check).
const MaxTagLength = 32

// MaxTaskTags is the most tags one task carries.
const MaxTaskTags = 10

// ColorPresets are the RGB colours the web app offers before its free
// picker, in the order it shows them: a project's (settings.ColorPresets)
// and a tag's. A new tag takes the next one in turn (createTags).
var ColorPresets = []string{
	"#e53935", "#f4511e", "#fb8c00", "#f6bf26", "#7cb342", "#33b679",
	"#0b8043", "#039be5", "#3f51b5", "#7986cb", "#8e24aa", "#d81b60",
	"#795548", "#616161",
}

// tagColor is a tag's colour as an HTML colour input gives it (the tags
// check).
var tagColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Tag errors.
var (
	// ErrBadTag refuses a tag name that is blank, longer than
	// MaxTagLength or holds a control character or a comma.
	ErrBadTag = fmt.Errorf("a tag is 1 to %d characters, without a comma or a control character", MaxTagLength)
	// ErrBadTagColor refuses a colour that is not a lowercase #rrggbb.
	ErrBadTagColor = errors.New("a tag's colour is a lowercase #rrggbb")
	// ErrTooManyTags refuses more than MaxTaskTags tags on a task.
	ErrTooManyTags = fmt.Errorf("a task carries at most %d tags", MaxTaskTags)
	// ErrNoTag is a tag that does not exist.
	ErrNoTag = errors.New("no such tag")
	// ErrTagExists refuses renaming a tag to another tag's name.
	ErrTagExists = errors.New("a tag of that name already exists")
)

// Tag is one of the owner's tags.
type Tag struct {
	Name  string
	Color string
	// Tasks counts the tasks carrying it, the deleted ones left out.
	Tasks int
}

// TaskTag is a tag as a task carries it: its name and colour.
type TaskTag struct {
	Name  string
	Color string
}

// NormalizeTag is name as the tags table holds it: trimmed, lowercase,
// each run of white space one space; ErrBadTag when that is blank,
// longer than MaxTagLength or holds a control character or a comma.
func NormalizeTag(name string) (string, error) {
	n := strings.ToLower(strings.Join(strings.Fields(name), " "))
	if n == "" || utf8.RuneCountInString(n) > MaxTagLength || strings.ContainsRune(n, ',') ||
		strings.ContainsFunc(n, unicode.IsControl) {
		return "", ErrBadTag
	}
	return n, nil
}

// NormalizeTags are names normalized (NormalizeTag), without
// duplicates, sorted: ErrBadTag for a bad one, ErrTooManyTags for more
// than MaxTaskTags.
func NormalizeTags(names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	for _, name := range names {
		n, err := NormalizeTag(name)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > MaxTaskTags {
		return nil, ErrTooManyTags
	}
	return out, nil
}

// ValidTagColor reports whether c is a tag's colour: a lowercase #rrggbb.
func ValidTagColor(c string) bool { return tagColor.MatchString(c) }

// MaxListedTags is the most tags Tags reads, so a read of them is
// bounded (the GraphQL complexity of tags weighs it); far more than the
// owner keeps.
const MaxListedTags = 500

// listTags reads the first $1 tags, by name, with how many tasks that are
// not deleted carry each.
const listTags = `SELECT g.name, g.color,
	(SELECT count(*) FROM task_tags tt JOIN tasks t ON t.id = tt.task_id
		WHERE tt.tag = g.name AND t.deleted_at IS NULL)
	FROM tags g ORDER BY g.name LIMIT $1`

// Tags reads the first MaxListedTags tags, by name.
func (s *Store) Tags(ctx context.Context) ([]Tag, error) {
	rows, err := s.pool.Query(ctx, listTags, MaxListedTags)
	if err != nil {
		return nil, fmt.Errorf("reading the tags: %w", err)
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var g Tag
		if err := rows.Scan(&g.Name, &g.Color, &g.Tasks); err != nil {
			return nil, fmt.Errorf("reading the tags: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the tags: %w", err)
	}
	return out, nil
}

// TagEdit is what UpdateTag makes of a tag: its new name and colour.
type TagEdit struct {
	Name string
	// Color is the new colour; nil keeps the stored one, so a rename
	// does not revert a recolour made since the caller read the tag.
	Color *string
}

// updateTag renames tag $1 to $2 and recolours it $3 (NULL keeps its
// colour), the tasks carrying it following the rename (ON UPDATE
// CASCADE).
const updateTag = `UPDATE tags SET name = $2, color = COALESCE($3, color) WHERE name = $1`

// tagsLock is the advisory lock key every write of the tags table takes
// (SetTaskTags, UpdateTag, DeleteTag), held until it commits: a tag is
// neither renamed nor deleted between SetTaskTags creating it and
// putting it on the task, and two SetTaskTags never count the same tags
// to pick a new one's preset colour.
const tagsLock = "gordon/tags"

// lockTagsSQL takes tagsLock for the transaction.
const lockTagsSQL = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`

// lockTags takes tagsLock in tx.
func lockTags(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, lockTagsSQL, tagsLock)
	return err
}

// execLockedTags runs sql with args in a transaction holding tagsLock.
func (s *Store) execLockedTags(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	var tag pgconn.CommandTag
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockTags(ctx, tx); err != nil {
			return err
		}
		var err error
		tag, err = tx.Exec(ctx, sql, args...)
		return err
	})
	return tag, err
}

// UpdateTag renames and recolours tag name as e says (a nil colour
// keeps the stored one) and answers it:
// ErrBadTag or ErrBadTagColor for a bad edit, ErrNoTag when there is no
// such tag, ErrTagExists for a new name another tag has.
func (s *Store) UpdateTag(ctx context.Context, name string, e TagEdit) (Tag, error) {
	old, err := NormalizeTag(name)
	if err != nil {
		return Tag{}, ErrNoTag
	}
	n, err := NormalizeTag(e.Name)
	if err != nil {
		return Tag{}, err
	}
	if e.Color != nil && !ValidTagColor(*e.Color) {
		return Tag{}, ErrBadTagColor
	}
	tag, err := s.execLockedTags(ctx, updateTag, old, n, e.Color)
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &pg) && pg.Code == uniqueViolation:
		return Tag{}, ErrTagExists
	case err != nil:
		return Tag{}, fmt.Errorf("updating tag %q: %w", old, err)
	case tag.RowsAffected() == 0:
		return Tag{}, ErrNoTag
	}
	return s.tag(ctx, n)
}

// readTag reads tag $1 as listTags reads each.
const readTag = `SELECT g.name, g.color,
	(SELECT count(*) FROM task_tags tt JOIN tasks t ON t.id = tt.task_id
		WHERE tt.tag = g.name AND t.deleted_at IS NULL)
	FROM tags g WHERE g.name = $1`

// tag reads tag name; ErrNoTag when there is none.
func (s *Store) tag(ctx context.Context, name string) (Tag, error) {
	var g Tag
	err := s.pool.QueryRow(ctx, readTag, name).Scan(&g.Name, &g.Color, &g.Tasks)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Tag{}, ErrNoTag
	case err != nil:
		return Tag{}, fmt.Errorf("reading tag %q: %w", name, err)
	}
	return g, nil
}

// DeleteTag deletes tag name, taking it off every task, and reports
// whether there was one.
func (s *Store) DeleteTag(ctx context.Context, name string) (bool, error) {
	n, err := NormalizeTag(name)
	if err != nil {
		return false, nil
	}
	tag, err := s.execLockedTags(ctx, `DELETE FROM tags WHERE name = $1`, n)
	if err != nil {
		return false, fmt.Errorf("deleting tag %q: %w", n, err)
	}
	return tag.RowsAffected() > 0, nil
}
