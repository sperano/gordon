package store

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// The usage scopes a cost reads: a session-scope Usage is a running total
// of its attempt (Claude Code's result, Codex's turn.completed), a
// step-scope one an increment (OpenCode's step_finish). Message- and
// turn-scope events repeat what those count.
const (
	UsageScopeSession = "session"
	UsageScopeStep    = "step"
)

// usageDecimal and usageCount are the forms a Usage's costUSD and token
// counters are summed in: anything else is left out of the sums, so a
// malformed event cannot fail the read (nor a bigint overflow it).
const (
	usageDecimal = `^[0-9]{1,15}(\.[0-9]{1,20})?$`
	usageCount   = `^[0-9]{1,12}$`
)

// UsageTokens are token counters as the runner reported them: summed per
// counter, never added across counters (runners count reasoning and
// cached input differently).
type UsageTokens struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	Reasoning  int64
}

// AttemptUsage is what an attempt of a run stream reported of its usage,
// from its stored usage events.
type AttemptUsage struct {
	TaskUID string
	Attempt string
	// Session is the attempt's last session-scope Usage (Lucarne's JSON),
	// nil without one.
	Session json.RawMessage
	// Steps counts its step-scope usage events, StepsPriced those with a
	// costUSD, StepCost the sum of those costs (a decimal string, "" when
	// none has one) and StepTokens the sums of their counters.
	Steps       int
	StepsPriced int
	StepCost    string
	StepTokens  UsageTokens
}

// TaskUsageView is the usage of a Vikunja task's run streams: the limit
// most recently created streams (as TaskRunStreams reads them), the
// usage of their attempts that reported any (by Task UID, then attempt),
// and how many streams the task has in all.
type TaskUsageView struct {
	Streams []RunStreamView
	Usage   []AttemptUsage
	Total   int
}

// TaskUsage reads a Vikunja task's run usage from one snapshot.
func (s *Store) TaskUsage(ctx context.Context, vikunjaID int64, limit int) (TaskUsageView, error) {
	var v TaskUsageView
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			var err error
			if v.Streams, err = taskRunStreams(ctx, tx, vikunjaID, limit); err != nil {
				return err
			}
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM run_streams WHERE vikunja_id = $1 AND vikunja_id <> $2`,
				vikunjaID, buildVikunjaID).Scan(&v.Total); err != nil {
				return err
			}
			v.Usage, err = attemptUsage(ctx, tx, v.Streams)
			return err
		})
	if err != nil {
		return TaskUsageView{}, err
	}
	return v, nil
}

// attemptUsageQuery aggregates the session and step usage events of
// streams $1 per attempt: the last session event, and the step events'
// counts and sums ($2 a decimal's form, $3 a counter's).
var attemptUsageQuery = `WITH u AS (
	SELECT task_uid, attempt, id, body->'usage' AS usage, body->'usage'->>'scope' AS scope
	FROM run_events WHERE task_uid = ANY($1) AND kind = 'usage'
		AND body->'usage'->>'scope' IN ('` + UsageScopeSession + `', '` + UsageScopeStep + `')
), sess AS (
	SELECT DISTINCT ON (task_uid, attempt) task_uid, attempt, usage::text AS last
	FROM u WHERE scope = '` + UsageScopeSession + `' ORDER BY task_uid, attempt, id DESC
), steps AS (
	SELECT task_uid, attempt, count(*) AS n,
		count(*) FILTER (WHERE usage->>'costUSD' ~ $2) AS priced,
		sum(CASE WHEN usage->>'costUSD' ~ $2 THEN (usage->>'costUSD')::numeric END)::text AS cost,
		` + stepSum("inputTokens", "input") + `,
		` + stepSum("outputTokens", "output") + `,
		` + stepSum("cacheReadTokens", "cache_read") + `,
		` + stepSum("cacheWriteTokens", "cache_write") + `,
		` + stepSum("reasoningTokens", "reasoning") + `
	FROM u WHERE scope = '` + UsageScopeStep + `' GROUP BY task_uid, attempt
)
SELECT task_uid, attempt, sess.last, coalesce(steps.n, 0), coalesce(steps.priced, 0), coalesce(steps.cost, ''),
	coalesce(steps.input, 0), coalesce(steps.output, 0), coalesce(steps.cache_read, 0),
	coalesce(steps.cache_write, 0), coalesce(steps.reasoning, 0)
FROM sess FULL JOIN steps USING (task_uid, attempt)
ORDER BY task_uid, attempt`

// stepSum sums the step counter field of usage events as the bigint
// column name.
func stepSum(field, name string) string {
	return `sum(CASE WHEN usage->>'` + field + `' ~ $3 THEN (usage->>'` + field + `')::bigint END)::bigint AS ` + name
}

// attemptUsage reads the usage of streams' attempts in tx.
func attemptUsage(ctx context.Context, tx pgx.Tx, streams []RunStreamView) ([]AttemptUsage, error) {
	uids := make([]string, len(streams))
	for i, v := range streams {
		uids[i] = v.TaskUID
	}
	rows, err := tx.Query(ctx, attemptUsageQuery, uids, usageDecimal, usageCount)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AttemptUsage, error) {
		var a AttemptUsage
		var last *string
		t := &a.StepTokens
		err := r.Scan(&a.TaskUID, &a.Attempt, &last, &a.Steps, &a.StepsPriced, &a.StepCost,
			&t.Input, &t.Output, &t.CacheRead, &t.CacheWrite, &t.Reasoning)
		if last != nil {
			a.Session = json.RawMessage(*last)
		}
		return a, err
	})
}
