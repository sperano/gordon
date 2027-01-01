# Transcript and API contract, version 1

`lucarne.transcript/v1` is the run event schema Gordon stores (folded in
from Lucarne, under its original name so stored streams keep reading) and
the web app's run view reads. The HTTP API and SSE sections describe the
documents `internal/podlog/stream` produces in process; Gordon serves its
stored copy through its own API instead. It is defined three times, kept in
step by tests:

| Where | What | Checked by |
| --- | --- | --- |
| [`v1/transcript.schema.json`](v1/transcript.schema.json) | JSON Schema 2020-12; the reference | `go test ./internal/podlog/contract/` |
| this package (`*.go`) | Go types, identities, limits, `Validate` | `go test ./internal/podlog/contract/` |
| [`web/src/run/lib/contract.ts`](../../../web/src/run/lib/contract.ts) | TypeScript types and enums, copied from Lucarne's UI | `npm test` in `web/` (`src/run/lib/contract.test.ts`) |

[`v1/examples/<Definition>/`](v1/examples) holds valid documents and
[`v1/invalid/<Definition>/`](v1/invalid) documents that must be rejected,
each named after the one rule it breaks. The Go suite validates every example
against the schema, also decodes each valid example into its Go
type without unknown fields and re-encodes it unchanged, and compares
the Go types' fields, required fields and enums with the schema. The examples
illustrate the contract; they are not adapter output.

A change to the wire format changes the schema, the Go types, the TypeScript
types and an example in the same pull request; the stored streams and the
web app read it, so it stays backward compatible within v1. Within v1 the schema is closed: an unknown
property is an error, not something to ignore.

## Principles

- **Identity is by UID.** A run is a Kelos Task identified by cluster,
  namespace and Task UID, never by its name, which a retry or a later Task
  reuses. A link to an old run never shows a newer one.
- **Only what the source emitted.** Every event comes from a line of an
  attempt's log, or is a gap saying lines are missing. Nothing is inferred:
  no prompt, reasoning, time, cost or outcome the source did not write. A
  field the source did not give is absent, never zero or empty, and one it
  gave empty (a command that printed nothing, an emptied file) stays empty.
- **Loss is explicit.** Truncation, gaps, expired pods and replay that can
  no longer be served are states the client sees, not silent omissions.
- **Bounded.** Every input and output has a named limit (see "Limits").

## Identity

| Name | Form | Example |
| --- | --- | --- |
| cluster | DNS label, configured on the server (Kubernetes has no name for itself) | `example` |
| namespace | DNS label | `agents` |
| Task UID | lowercase UID, `metadata.uid` of the Task | `3f8e2a4c-1b2d-4e5f-8a9b-0c1d2e3f4a5b` |
| attempt ID | `<podUID>.<container>.<restart>` | `7c9d0e1f-2a3b-4c5d-9e6f-7a8b9c0d1e2f.claude-code.0` |
| log origin | 16 lowercase hex digits: the first 8 bytes of the SHA-256 of the first line of a log read | `635a06eb36cc2997` |
| event ID | `<attemptID>:<origin>:<line>:<part>`, or `<attemptID>:<origin>:<line>:gap.<part>` for a gap | `7c9d…1e2f.claude-code.0:635a…2997:42:1` |

An **attempt** is one container instance: a pod (by UID; a retried Job makes
a second pod, and Kelos's `status.podName` names only the latest), one of
its containers, and that container's restart count when it ran. Kubernetes
keeps the log of the current instance and of the previous one only; older
restarts are `expired`. The pod name is shown, never used as identity;
`nodeName` is the node Kubernetes scheduled the pod on (its
`spec.nodeName`), absent until it is scheduled.

Neither `.` nor `:` occurs in a UID or a DNS label, so identifiers split
without ambiguity, and none of them needs escaping in a URL path, query or
fragment. Every number is in canonical decimal (no sign, no leading zero).

## Order and event identity

- `line` is the 1-based ordinal of a line in the attempt's log as the
  server read it from the log's start; `part` numbers the events one line
  produced, from 0 (a Claude result line gives a lifecycle event and a usage
  event). Blank lines produce no event but are counted.
- An event ID is stable for the same log read the same way, so two identical
  lines are two events (different `line`) and a re-read overlap is the same
  event (same `line`). If the start of a log is no longer available
  (rotation), ordinals count from the first line read and a
  `source_truncated` gap says so.
- A gap's `line` is the ordinal the next line read gets: `lines` read + 1
  when the gap is found, whether or not a line follows (none does after
  `input_limit` or `attempt_expired`). Its `part` numbers the gaps before
  that line, from 0, apart from the events the line produced: two
  reconnects before line 120 are `…:120:gap.0` and `…:120:gap.1`, and
  neither is the line's own `…:120:0`. An attempt with no line read has no
  origin and so no events; its `coverage` says why.
- The `origin` names where the ordinals start: the first line read, as the
  log API returned it (timestamp prefix included, line ending excluded),
  hashed by `LogOrigin` in [`identity.go`](identity.go). It changes exactly
  when the numbering does: a re-read after rotation numbers another first
  line 1 and gets another origin, so an ID from before it cannot name a
  different line.
- `seq` orders everything a run's stream delivers: events, attempt updates
  and run updates share one counter, which starts at 1 and increases by
  exactly 1 within an **epoch**. Snapshot events therefore have increasing
  but not necessarily contiguous `seq`s; the SSE stream is contiguous.
- The **epoch** names one server-side history of a run. It changes when that
  history restarts (a server restart, a rebuilt run). `seq`s and positions
  of different epochs are unrelated.

## Event kinds

Every event has `seq`, `id`, `attempt`, `kind`, `source` and exactly the
payload named after its kind. `source.type` is the runner's own event type
(`assistant`, `item.completed`, `tool_use`, ...). `source.logTime` is the
container runtime's receipt time of the line, `source.runnerTime` a time the
runner wrote into it; each is absent when the source had none, and neither
is a duration or an outcome. `truncated` names the payload fields cut to
their limit.

| Kind | Payload | From |
| --- | --- | --- |
| `message` | `role` (`user`, `assistant`), `type` (`text`, `reasoning`), `text`, `messageId?`, `media?` | text the runner attributed to someone; reasoning only when the runner printed it |
| `tool_call` | `callId`, `name`, `input` or `inputText` (cut serialization), `title?`, `parentCallId?` | a tool invocation |
| `tool_progress` | `callId`, `phase` (`started`, `running`, `completed`, `failed`, `killed`, `unknown`), `elapsedMs?`, `detail?`, `subtype?`, `background?` | a runner's progress report for the call with the same `callId` |
| `tool_result` | `callId`, `status` (`ok`, `error`, `declined`, `unknown`), `output?`, `exitCode?`, `media?` | the outcome of the call with the same `callId` |
| `edit` | `path`, `change` (`add`, `update`, `delete`, `unknown`), `callId?`, `diff?`, `before?`, `after?` | a file change, with whatever diff or text the source carried |
| `usage` | `scope` (`message`, `step`, `turn`, `session`) and only the counters reported: tokens, `costUSD` (decimal string), `durationMs`, `apiDurationMs`, `turns` | a runner's usage report; `scope` says what it covers as the runner defines it |
| `error` | `message`, `code?`, `status?` (HTTP), `retry?` (`attempt`, `max?`, `delayMs?`) | an error the runner reported; `retry` only when it announced one |
| `lifecycle` | `phase`, and the fields that phase's source line had | session, turn and Kelos markers (below) |
| `raw` | `reason`, `text` (cut to `maxRawBytes`), `bytes` (the length of what `text` holds before the cut) | a line, or a part of one such as a content block, no adapter rendered |
| `gap` | `reason`, `lines?`, `detail?` | lines missing before `source.line`; `source.part` numbers the gaps before that line |

A `tool_call` that repeats an earlier `callId` is the same call, its input
changed in place (Codex updates a todo list this way); the later one
supersedes the earlier.

A `tool_result`'s `media` lists the images and documents it carried, and a
`message`'s those that came with its text (a user's attached screenshot or
PDF; `text` is empty when none did), in source order, one entry each: `type`
(`image`, `document`), `mediaType?` (the source's MIME type), `byteSize?`
(the decoded size of a base64 source; absent for a source that does not give
it, such as a URL or a file reference) and, for a document, `title?`. It
never holds their bytes: they do not reach the browser.

Progress never substitutes for a `tool_result`: it can be the only eventual
outcome a runner reports for background work.

Lifecycle phases: `setup_started`, `setup_completed`, `setup_failed`
(`exitCode`) for the Kelos setup markers on stderr; `session_started`,
`step_started`, `step_completed` (`stopReason`; one model call, as OpenCode
bounds them), `turn_started`, `turn_completed`, `turn_failed`, `compacted`,
`thinking` (the runner's progress while the model thinks, one per progress
line; a conversation shows a batch of them as one indicator),
`session_completed` (`subtype`, `isError`, `stopReason`) and
`rate_limit_status` (`subtype` is the status, `detail` is the runner's rate
limit information) and `runner_notice` (any other line the runner printed:
`subtype` is the runner's name for its kind, a system line's subtype or the
line's own type, `detail?` the text it carried, `exitCode?` a hook's exit
code, `isError?` when it reports something going wrong; a kind the adapter
does not know has only its name) from the runner; `limit_hit` for the
`---KELOS_LIMIT_HIT---` line; `kelos_outputs` for the
`---KELOS_OUTPUTS_START---` block, one `outputs` entry per `key: value`
line, values as written (`response` stays base64); `memory_sample` for a
`kelos-memory` line of the agent image's memory sampler, its `memory` the
container's cgroup memory in bytes (`currentBytes`, `maxBytes` absent when
the cgroup is unlimited, and `anonBytes`, `fileBytes`, `shmemBytes` when the
line gave them) and `top`, the largest processes it listed (`pid`, `name`,
`rssBytes`; empty for `top=none`). A `kelos-memory` line that does not read
as a sample stays `raw` `text`.

Raw reasons: `text` (not JSON: startup output, stderr), `malformed_json`
(looks like JSON, does not parse; a cut line), `unknown_type` (JSON of a type
no adapter knows; an adapter that names unknown kinds as a `runner_notice`
keeps it for a line without a string type or whose kind is not a name, such as
markup), `unsupported` (a known type the adapter does not render),
`oversized` (longer than `maxLineBytes`; `text` is its start).

Gap reasons: `source_truncated` (the log's start is gone), `read_interrupted`
(the log stream broke and the reconnect could not prove continuity),
`input_limit` (the attempt passed `maxAttemptLogBytes`), `attempt_expired`
(the pod went away while being read).

## States

**Run** `phase` is the Task's: `pending`, `waiting`, `running`, `succeeded`,
`failed`, or `unknown`. `deleted` is set once the Task is seen deleted; the
run keeps its last values. `created`, `started` and `completed` are the
Task's Kubernetes lifecycle times, absent when its status has none.

**Attempt** `container.state` is the Kubernetes container state (`waiting`,
`running`, `terminated`, `unknown`) with its exit code and reason.
`coverage` says how much of the log Lucarne holds:

| `coverage.state` | Meaning |
| --- | --- |
| `pending` | the container has not started, or its log is not read yet |
| `following` | the log is being read as it is written |
| `ended` | the container terminated and its log was read to the end |
| `unavailable` | the log exists but cannot be read now; `reason` says why |
| `expired` | the log is gone (pod deleted, TTL, an older restart) |

`lines` counts lines read, `gaps` the gap events, `truncatedLines` the lines
cut to `maxLineBytes`. An `ended` attempt with no gaps and no truncated lines
is complete as far as Lucarne can tell; Kubernetes gives no stronger
guarantee. Finished Tasks are deleted 72 hours after completion (Kelos
`ttlSecondsAfterFinished`); a pod can disappear sooner.

## Limits

Named in [`limits.go`](limits.go), published in every snapshot, and
enforced by the schema where JSON Schema can (`maxLength` counts
characters, an upper bound of the byte limit). Lucarne also publishes them
by `GET /api/v1/contract`; Gordon serves no such route.

| Limit | Value | Bounds |
| --- | --- | --- |
| `maxLineBytes` | 1 MiB | one log line parsed (input) |
| `maxAttemptLogBytes` | 64 MiB | log read for one attempt (input) |
| `maxTextBytes` | 64 KiB | message text, error message, lifecycle detail, output value |
| `maxToolInputBytes` | 16 KiB | serialized tool input |
| `maxToolOutputBytes` | 32 KiB | tool output |
| `maxDiffBytes` | 64 KiB | edit diff, before and after |
| `maxRawBytes` | 8 KiB | raw text |
| `maxPathBytes` | 4096 | edit path |
| `maxLabelBytes` | 256 | names, IDs, codes, reasons |
| `maxEventsPerRun`, `maxRunBytes` | 20 000, 32 MiB | events a run retains; the oldest go first, counted in `stream.droppedEvents` |
| `maxAttemptsPerRun` | 16 | attempts listed |
| `maxReplayUpdates` | 5 000 | updates replayable to a reconnecting client |
| `maxClientQueue` | 1 024 | updates queued for one slow client |
| `maxSourceBytes` | 64 KiB | the text of one source line served (below) |
| `maxRunSourceBytes` | 16 MiB | source lines a run retains; the oldest go first |
| `maxListedRuns` | 1 000 | runs a run list holds; the newest are kept, the others counted in `omittedRuns` |

Text is cut at a UTF-8 boundary. Lifecycle `outputs`, a memory sample's
`top` and message and tool result `media` hold at most 64 entries each, and
`truncated` at most 8 names.

## Deep links

These are Lucarne's run links. Gordon's web app has none of them: a run
opens on its task's page, and its Inspector is a switch there, not a `view`
parameter.

The home page, `/[?q={query}]`, searches the runs of the run list (below);
`q` is its search query, kept in the address as it is typed.

```
/runs/{cluster}/{namespace}/{taskUID}[?attempt={attemptID}][&view={view}][#event={eventID}]
```

- The path opens the run; it is the only required part. Any other path
  shape, a trailing slash, or a part that is not in canonical form is not a
  run link: the server answers 404 with the UI, which says what is wrong.
- `attempt` selects an attempt; without it the UI follows the latest.
- `view` is `conversation` (the default) or `inspector`; another value is
  invalid. Other query parameters are ignored.
- `#event=` scrolls to an event. An event ID is tied to how a log was read,
  so a stale one may no longer exist: its origin is no longer the attempt's
  (the log was re-read after rotation), or the run dropped the event
  (`maxEventsPerRun`). The UI says so rather than guessing a neighbour.
- Links carry no credentials and nothing secret; access control is the
  deployment's (an authenticating proxy), not the link's.

## HTTP API

This is Lucarne's API; Gordon serves none of these routes, and reads the
same snapshots and streams in process.

All endpoints are `GET`, under `/api/v1`, and answer JSON (`no-store`)
except the stream.

| Path | Answer |
| --- | --- |
| `/api/v1/contract` | `ContractInfo`: schema version and limits |
| `/api/v1/runs` | `RunList`: the runs the server can read, newest first (below) |
| `/api/v1/runs/{cluster}/{namespace}/{taskUID}` | `Snapshot` |
| `/api/v1/runs/{cluster}/{namespace}/{taskUID}/events` | `text/event-stream` (below) |
| `/api/v1/runs/{cluster}/{namespace}/{taskUID}/source/{eventID}` | `SourceLine`: the log line the event came from (below) |
| `/api/v1/runs/{cluster}/{namespace}/{taskUID}/cost` | `RunCost`: the run's estimated cost, as Sillage reports it (below); 204, no body, from a server that reads no cost |
| `/healthz` (not versioned) | `ok` |

Errors are an `ErrorResponse` `{"error": {"code", "message"}}`: 400
`invalid_run_key`, 404 `run_not_found` (no such run, or it expired; Lucarne
cannot tell the two apart once the Task is gone), 404 `not_found` (no
endpoint at this path), 405 `method_not_allowed` (any method but `GET` or
`HEAD`), 501 `not_implemented` (a server started without a cluster to
read), 503 `unavailable` (the Kubernetes API did not answer or refused the
server, the server follows as many runs as it can, or it is shutting down),
500 `internal`; and for a source line, 400 `invalid_event_id` (not an event
ID in canonical form) and 404 `source_not_found` (below); for a cost, 404
`cost_not_found` (Sillage has not seen the run) and 503 `unavailable`
(Sillage, or the Kubernetes API before it, could not be read, as its
message says; below). Every path under
`/api/v1/runs/` that is not one of the run paths above, a trailing slash
included, is an `invalid_run_key`, and so is a run key with a
percent-encoded character, as for deep links. An error
message is one of the server's own: an error of the source, which can name
hosts or credentials, is logged and never sent.

A **snapshot** is the run, its attempts, its retained events in `seq`
order, and `stream`: the `epoch`, the `lastSeq` it reflects and
`droppedEvents`. Its `lastSeq` never counts the `end` update, so the stream
opened after it always delivers the `end` of a run that has one. The first
snapshot of a run the server was not following waits, a few seconds at most,
for the logs of its terminated attempts to be read, so a finished run opens
whole.

A **source line** is what Lucarne's inspector shows next to an event's
normalized content (Gordon stores only normalized events, so its Inspector
has none): the line of the attempt's log the event came from, as
the runner wrote it (`text`, without the timestamp prefix, cut to
`maxSourceBytes` at a UTF-8 boundary; `bytes`, the whole line's length), with
the `attempt`, `origin` and `line` the event ID names. Every event a line
produced has that line; a gap has none. The server holds the lines of the
runs it follows, beside their events and as long as them, bounded by
`maxRunSourceBytes` and `maxEventsPerRun`, the oldest dropped first; it keeps
nothing else and reads nothing again to answer. It answers 404
`source_not_found` for a gap, a line dropped, a line of a run evicted and
read again under another origin, or an event of another run: the run is
resolved and authorized exactly as for its snapshot, and only the lines it
read for that run are looked in.

A **run list** is the `Run` of every Task in the allowlisted namespaces of
the server's cluster, newest first by creation time (a Task without one
last; then by namespace, Task name and UID), for the UI to search and open
by key. It holds the `maxListedRuns` newest; `omittedRuns` counts the older
ones left out, which open from their link only. Each request lists the
Tasks again, so it holds the Tasks that exist then: a deleted one is gone,
not `deleted`. A Task that cannot be decoded is left out, as its link could
not open it either. It answers 501 `not_implemented` without a cluster, and
503 `unavailable` when the Kubernetes API did not answer or refused.

A **run cost** is what Sillage, which prices the agents' usage telemetry,
estimates the run would have cost at the providers' public API list prices:
not what was billed, never money saved. The server reads it (the browser
never reaches Sillage) for a run it may read, exactly as for its snapshot,
and answers:

- `run`: the run's estimate, Sillage's entry for that Task UID among the
  task's runs (a Task name repeats across restarts, so a run is never found
  by name), as it is: never a sum of attempts, models or subagent threads.
  `categories` split it by token category (`uncachedInput`, `cacheRead`,
  `cacheWrite5m`, `cacheWrite1h`, `cacheWriteUnknownTTL`, `output`, or
  another Sillage names), `unpriced` when some of a category's tokens have
  no price.
- `total`: the task's estimate to date, over `runs` runs.
- Each estimate has a `status`: `complete`; `partial`, whose
  `estimatedUSD` is a lower bound; `unknown`, which has no amount and is
  never zero; `none`, a run that used no model. Its `notes` are Sillage's
  codes for what lowers its coverage (`in-progress`, `price-unknown`, ...).
- `final`: false while more of the run's usage may still reach Sillage;
  no figure is final before it is.
- `prices` (the price table's `version` and `verifiedAt`) and
  `assumptions` (what the estimates leave out, by `code` and `text`).
- `breakdownURL`, when the server knows Sillage's public address: the
  task's cost on Sillage's own page.

Amounts are decimal strings. Every list holds at most 32 entries; an answer
of Sillage that does not fit the schema, or that does not answer within
the server's bound, is `unavailable`, never a zero.

## SSE stream and replay

```
GET /api/v1/runs/{cluster}/{namespace}/{taskUID}/events?after={epoch}:{seq}
Last-Event-ID: {epoch}:{seq}
```

1. The client loads the snapshot, then opens the stream with
   `after={stream.epoch}:{stream.lastSeq}`. On a reconnect the browser sends
   `Last-Event-ID`, which takes precedence over `after`. Without either, the
   stream starts with a `reset`.
2. The server sends every update with `seq` greater than the cursor, then
   new ones as they happen, each once and in order:

   | `event:` | `id:` | `data:` |
   | --- | --- | --- |
   | `transcript` | `{epoch}:{seq}` | `Event` |
   | `attempt` | `{epoch}:{seq}` | `AttemptUpdate` (the attempt's full new state) |
   | `run` | `{epoch}:{seq}` | `RunUpdate` (the run's full new state) |
   | `end` | `{epoch}:{seq}` | `End` (below): nothing more will follow; the client closes the stream and does not reconnect |
   | `reset` | none | `Reset`: drop all state, load a new snapshot, reconnect from it |
   | `live` | none | `Live`: sent once, after the updates replayed; `lastSeq` is the last of them (the cursor when there were none), and every update after it is new |

   Replayed updates had happened before the client connected; `live` is
   where they stop, so a client can tell catching up from new activity. A
   comment line (`: keepalive`) is sent when the stream is otherwise idle,
   so proxies keep it open.
3. `reset` reasons: `epoch_changed` (the cursor's epoch is not the current
   one), `replay_expired` (the cursor is older than the last
   `maxReplayUpdates`), `client_too_slow` (more than `maxClientQueue`
   updates were waiting; the server closes the stream after it),
   `bad_cursor` (no cursor, or a malformed one).
4. `end` reasons: `run_deleted` (the Task was seen deleted), and
   `run_finished` (the run's `phase` is `succeeded` or `failed` and every
   attempt's coverage is `ended` or `expired`). The run's phase is part of
   the condition: a `pending` run with no attempt yet, or one whose known
   attempts all ended while Kubernetes starts a retry (a new pod, or a
   restart of the same container), is not finished, and the stream stays
   open for the new attempt. An `unavailable` attempt can become readable
   again, so it keeps the stream open too, until the log is read or the
   Task is deleted. The `run` update that carries the terminal phase, and
   the last `attempt` updates, are sent before `end`.
5. A cursor at or after the `end` of a run is answered `204 No Content`,
   which tells an `EventSource` not to reconnect.
6. The client checks that each `seq` is its last plus one. Any other value
   means something was lost: it discards its state and reloads the snapshot,
   as on `reset`.

So a reconnect either resumes exactly or says that it cannot; it never
silently skips or repeats an update. Events lost before the server read them
(source loss) are not a replay problem: they are `gap` events and coverage
counts, delivered like any other update.

An update is a whole event the runner emitted, never part of one: the stream
is as fine-grained as the runner's own output (Claude Code prints a message
once it is complete), not token by token.

A run's history lives in the server's memory while someone watches it, and
for a few minutes after; a server restart, or a run evicted after nobody
watched it, starts a new epoch, read again from the source. A log that could
not be read is read again from its start: the lines up to the last one
delivered are recognized (by their receipt time and content, so two
identical lines stay two lines) and skipped. When a log read again does not
line up with what was delivered, a `read_interrupted` gap says so; when its
first line changed (rotation), it is numbered from a new origin after a
`source_truncated` gap.
