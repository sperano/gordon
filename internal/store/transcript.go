package store

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// TranscriptSource is where a transcript entry came from.
type TranscriptSource string

const (
	SourceVikunja TranscriptSource = "vikunja"
	SourceGitHub  TranscriptSource = "github"
	// SourceGordon is an event Gordon recorded itself: a run's or a
	// subtask's (the transcript triggers of migration v2 0004).
	SourceGordon TranscriptSource = "gordon"
)

// TranscriptKind is what a transcript entry is.
type TranscriptKind string

const (
	// KindTaskCreated is the task's creation: detail its title, body
	// its description.
	KindTaskCreated   TranscriptKind = "task_created"
	KindOwnerMessage  TranscriptKind = "owner_message"
	KindAgentReply    TranscriptKind = "agent_reply"
	KindNotice        TranscriptKind = "notice"
	KindComment       TranscriptKind = "comment"
	KindReviewVerdict TranscriptKind = "review_verdict"
	KindPREvent       TranscriptKind = "pr_event"
	KindRunEvent      TranscriptKind = "run_event"
	KindSubtaskEvent  TranscriptKind = "subtask_event"
	// KindCommand is a model-free command sent through the /v2/ API.
	KindCommand TranscriptKind = "command"
)

// DetailNote is the detail of the owner_message entry of the owner's
// note (event.CommandNote): a message for the record, which no model
// reads (TranscriptRecord.Note).
const DetailNote = "note"

// noteCondition is SQL true for a note's entry (TranscriptRecord.Note) of
// transcript_entries e.
const noteCondition = "(e.kind = '" + string(KindOwnerMessage) + "' AND e.detail = '" + DetailNote + "')"

// PRLink ties an agent pull request to its Vikunja task, so a later
// comment on it, whose delivery names no head branch, finds the task.
type PRLink struct {
	Repository string
	Number     int
	TaskID     int64
	// MergeSHA is a merged pull request's merge commit (40 lowercase
	// hex), "" before the merge or when unknown. Recorded once, with the
	// link (pull_request_merges); the web reads fill it.
	MergeSHA string
}

// TranscriptEntry is one message a delivery adds to a task's transcript.
type TranscriptEntry struct {
	// TaskID is the Vikunja task; 0 finds it through the PRLink of
	// Repository and Number, and an entry neither finds is dropped.
	TaskID     int64
	Repository string
	Number     int
	// Key deduplicates a redelivery or a reconciler resend.
	Key    string
	Source TranscriptSource
	Kind   TranscriptKind
	Author string
	Detail string
	Ref    string
	Body   string
	// ReviewKey is an inline review comment's review's request key
	// (event.CommentRequestKey), "" for any other entry.
	ReviewKey string
}

// Transcript is what one delivery adds: its pull request links (recorded
// first) and its entries, at the delivery's received time.
type Transcript struct {
	Links   []PRLink
	Entries []TranscriptEntry
	// Verdict is what the owner's command that did nothing is noted with
	// on its inbox row ("refused <reason>", "unchanged <reason>"; "" for
	// any other delivery), outside the transcript's savepoint: the web
	// app reads it (CommandStatus) where no entry says why, a command on
	// a task no configured project holds or a create-task.
	Verdict string
}

// recordTranscript writes t in the decision's transaction. A link already
// recorded keeps its task (a pull request's head branch never changes);
// an entry whose key is recorded is a resend and adds nothing.
func recordTranscript(ctx context.Context, tx pgx.Tx, inboxID int64, t Transcript) error {
	for _, l := range t.Links {
		if _, err := tx.Exec(ctx, `INSERT INTO task_pull_requests (repository, number, vikunja_id)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, l.Repository, l.Number, l.TaskID); err != nil {
			return err
		}
		if err := recordMerge(ctx, tx, l); err != nil {
			return err
		}
	}
	for _, e := range t.Entries {
		if err := recordEntry(ctx, tx, inboxID, withoutNUL(e)); err != nil {
			return err
		}
	}
	return nil
}

// recordMerge records the merge commit of link l, once; a link without
// one records nothing.
func recordMerge(ctx context.Context, tx pgx.Tx, l PRLink) error {
	if l.MergeSHA == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO pull_request_merges (repository, number, merge_sha)
		VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, l.Repository, l.Number, l.MergeSHA)
	return err
}

// recordTranscriptSavepoint is recordTranscript under a savepoint. A
// failed write rolls back to it and comes back as dropped, leaving tx
// usable; err is a failure to set or release the savepoint, which leaves
// tx unusable.
func recordTranscriptSavepoint(ctx context.Context, tx pgx.Tx, inboxID int64, t Transcript) (dropped, err error) {
	if len(t.Links) == 0 && len(t.Entries) == 0 {
		return nil, nil
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if dropped = recordTranscript(ctx, sp, inboxID, t); dropped != nil {
		if err := sp.Rollback(ctx); err != nil {
			return nil, err
		}
		return dropped, nil
	}
	return nil, sp.Commit(ctx)
}

// recordEntry inserts e on its task's transcript under the task's
// transcript lock (migration v2 0004), so the task's ids follow the
// commit order. An entry with no TaskID whose pull request has no
// recorded link is dropped; an entry with a TaskID is kept even before
// the task sync creates the task's row.
func recordEntry(ctx context.Context, tx pgx.Tx, inboxID int64, e TranscriptEntry) error {
	task := e.TaskID
	if task == 0 {
		err := tx.QueryRow(ctx, `SELECT vikunja_id FROM task_pull_requests WHERE repository = $1 AND number = $2`,
			e.Repository, e.Number).Scan(&task)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, task); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, author, detail, ref, body, key,
			review_key)
		SELECT $2, i.received_at, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '') FROM inbox i WHERE i.id = $1
		ON CONFLICT (key) DO NOTHING`,
		inboxID, task, string(e.Source), string(e.Kind), e.Author, e.Detail, e.Ref, e.Body, e.Key, e.ReviewKey)
	return err
}

// withoutNUL drops the NUL characters PostgreSQL text refuses (a JSON
// \u0000 in a comment decodes to one), so they cannot fail the decision.
func withoutNUL(e TranscriptEntry) TranscriptEntry {
	for _, f := range []*string{&e.Author, &e.Detail, &e.Ref, &e.Body, &e.ReviewKey} {
		*f = strings.ReplaceAll(*f, "\x00", "")
	}
	return e
}

// TranscriptRecord is a recorded transcript entry.
type TranscriptRecord struct {
	ID     int64
	At     time.Time
	Source TranscriptSource
	Kind   TranscriptKind
	Author string
	Detail string
	Ref    string
	Body   string
	// Key is what deduplicates the entry ("" for one with none): a
	// command's or a comment's request key, which tells a client which
	// of its commands the entry records.
	Key string
	// Reviewer is the check of the review the entry is or was posted in
	// (review/pr-challenger), as the review's verdict line names it; ""
	// when it names none (another bot's review, an inline comment
	// recorded before its review key was).
	Reviewer string
}

// verdictReviewer finds the check a Gordon review's verdict line names:
// "**Review verdict: approve** (review/pr-challenger)".
var verdictReviewer = regexp.MustCompile(`(?m)^\*\*Review verdict: [a-z]+\*\* \((review/[A-Za-z0-9._-]+)\)`)

// Reviewer is the check the verdict line of review body names, "" when
// it has none.
func Reviewer(body string) string {
	if m := verdictReviewer.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// transcriptColumns are a record's columns (scanTranscriptRecord) over
// an entry e joined to its review r (reviewJoin): the review's body last,
// the entry's own for a review verdict.
const transcriptColumns = `e.id, e.at, e.source, e.kind, e.author, e.detail, e.ref, e.body, coalesce(e.key, ''),
	CASE WHEN e.kind = '` + string(KindReviewVerdict) + `' THEN e.body ELSE coalesce(r.body, '') END`

// reviewJoin joins an entry e to the verdict of the review it was posted
// in, when it records one.
const reviewJoin = `LEFT JOIN transcript_entries r ON r.key = e.review_key AND r.kind = '` +
	string(KindReviewVerdict) + `'`

// ErrNoTask is a task id the store has no row for.
var ErrNoTask = errors.New("no such task")

// transcriptOrder is a task's transcript order over the entry columns of
// prefix: the historical entries (the Vikunja import's, older than every
// entry recorded as it happened) first, by time, then the others in
// recording order (id: each writer holds the task's transcript lock to
// its commit, so a cursor never skips an entry committed late). It is a
// list of keys, for ORDER BY and for a row comparison with a cursor's.
func transcriptOrder(prefix string) string {
	return "NOT " + prefix + "historical, " + historicalAt(prefix) + ", " + prefix + "id"
}

// transcriptOrderDesc is transcriptOrder backwards.
func transcriptOrderDesc(prefix string) string {
	return "NOT " + prefix + "historical DESC, " + historicalAt(prefix) + " DESC, " + prefix + "id DESC"
}

// historicalAt is the order's time key: a historical entry's time, and
// for every other entry the same lowest time, so that id orders them.
func historicalAt(prefix string) string {
	return "CASE WHEN " + prefix + "historical THEN " + prefix + "at ELSE '-infinity'::timestamptz END"
}

// TaskTranscript reads up to limit entries of the task whose Gordon id is
// id, in transcript order (transcriptOrder), starting after the entry
// after (0: from the first; an id that is no entry is a position among
// the entries recorded as they happened, after every historical one). It
// also returns the task's Vikunja id; ErrNoTask when there is no such
// task. An entry imported as historical after a reader passed its place
// is not sent to that reader: the import runs once, before the switch.
func (s *Store) TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []TranscriptRecord, error) {
	var vikunja, key int64
	err := s.pool.QueryRow(ctx, `SELECT coalesce(vikunja_id, 0), task_key FROM tasks WHERE id = $1`, id).Scan(&vikunja, &key)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, ErrNoTask
	}
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.pool.Query(ctx, `WITH c AS (
			SELECT coalesce((SELECT NOT historical FROM transcript_entries WHERE id = $2), $2 <> 0) AS live,
				coalesce((SELECT `+historicalAt("")+` FROM transcript_entries WHERE id = $2),
					'-infinity') AS at
		)
		SELECT `+transcriptColumns+`
		FROM c, transcript_entries e `+reviewJoin+`
		WHERE e.vikunja_id = $1 AND (`+transcriptOrder("e.")+`) > (c.live, c.at, $2)
		ORDER BY `+transcriptOrder("e.")+` LIMIT $3`, key, after, limit)
	if err != nil {
		return 0, nil, err
	}
	out, err := pgx.CollectRows(rows, scanTranscriptRecord)
	return vikunja, out, err
}

// TaskPullRequest is the agent pull request Gordon linked to a Vikunja
// task, the highest numbered when it linked several; ok is false when it
// linked none.
func (s *Store) TaskPullRequest(ctx context.Context, vikunjaID int64) (repository string, number int, ok bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT repository, number FROM task_pull_requests WHERE vikunja_id = $1
		ORDER BY number DESC, repository LIMIT 1`, vikunjaID).Scan(&repository, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, false, nil
	}
	return repository, number, err == nil, err
}

// RecentTranscript is the end of a task's transcript a run's prompt
// quotes.
type RecentTranscript struct {
	// Entries are the newest entries read, oldest first.
	Entries []TranscriptRecord
	// Earlier reports entries before Entries that the read left out.
	Earlier bool
	// Started reports that the task's creation is recorded: without it
	// the transcript starts after the task's first comments (no
	// backfill of the history before the transcript was deployed).
	Started bool
}

// RecentTranscript reads the newest limit entries of the Vikunja task
// vikunjaID's transcript (the last in transcriptOrder), leaving out the entries whose key is in
// exclude (the delivery being decided, recorded by an earlier attempt)
// and the owner's notes, which no model reads. Started looks at every
// entry, the excluded ones included.
func (s *Store) RecentTranscript(ctx context.Context, vikunjaID int64, exclude []string, limit int) (RecentTranscript, error) {
	var out RecentTranscript
	if exclude == nil {
		exclude = []string{}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+transcriptColumns+`
		FROM transcript_entries e `+reviewJoin+`
		WHERE e.vikunja_id = $1 AND (e.key IS NULL OR NOT e.key = ANY($2)) AND NOT `+noteCondition+`
		ORDER BY `+transcriptOrderDesc("e.")+` LIMIT $3`, vikunjaID, exclude, limit+1)
	if err != nil {
		return out, err
	}
	newest, err := pgx.CollectRows(rows, scanTranscriptRecord)
	if err != nil {
		return out, err
	}
	if len(newest) > limit {
		newest, out.Earlier = newest[:limit], true
	}
	slices.Reverse(newest)
	out.Entries = newest
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transcript_entries
		WHERE vikunja_id = $1 AND kind = $2)`, vikunjaID, string(KindTaskCreated)).Scan(&out.Started)
	return out, err
}

// Note reports the entry of the owner's note: the thread shows it, run
// prompts and agents' reads leave it out.
func (e TranscriptRecord) Note() bool { return e.Kind == KindOwnerMessage && e.Detail == DetailNote }

func scanTranscriptRecord(r pgx.CollectableRow) (TranscriptRecord, error) {
	var e TranscriptRecord
	var source, kind, review string
	err := r.Scan(&e.ID, &e.At, &source, &kind, &e.Author, &e.Detail, &e.Ref, &e.Body, &e.Key, &review)
	e.Source, e.Kind, e.Reviewer = TranscriptSource(source), TranscriptKind(kind), Reviewer(review)
	return e, err
}
