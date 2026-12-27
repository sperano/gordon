// Where the thread places each run: its stored output where it started,
// or, while a live run has none stored yet, a block waiting for it.
import type { RunStreamData } from '../run/lib/stored';
import { prStartRun } from './prstart';
import { historyOnly, RUN_STARTED, type Entry, type RunSummary } from './thread';

/**
 * One row of the thread: an entry, a run's output where it started, or a
 * run that started with no output stored yet (waiting for Gordon to
 * follow it), with its live pod's name (null before it has one).
 */
export type ThreadItem =
	| { kind: 'entry'; entry: Entry }
	| { kind: 'run'; uid: string }
	| { kind: 'waiting'; run: string; pod: string | null };

/**
 * What placeRuns reads of a stream: its ended, when given, tells a still
 * followed one; its createdAt, when given, places it in time when its
 * start is not in the transcript.
 */
type StreamKey = Pick<RunStreamData, 'taskUid' | 'runName'> & Partial<Pick<RunStreamData, 'ended' | 'createdAt'>>;

/** A finished run's state (Run.state). */
export const RUN_FINISHED = 'finished';

/** The runs not finished, by name, each with its live pod's name (null before it has one). */
export function liveRuns(runs: Pick<RunSummary, 'name' | 'state' | 'pod'>[]): Map<string, string | null> {
	return new Map(runs.filter((r) => r.state !== RUN_FINISHED).map((r) => [r.name, r.pod ?? null]));
}

/**
 * The thread in order: each entry, and each run stream where its run
 * started: right after the entry of its run's start (a run_event entry
 * whose ref is the run's name and whose detail is "started"), or in place
 * of Gordon's start notice on a pull request naming it (prStartRun),
 * whichever comes first; the n-th stream of a name at its n-th start. A
 * stream whose start is not in the transcript goes where it was
 * created: before the first shown entry after its createdAt, oldest
 * first (byCreation); one with no readable createdAt follows every
 * entry. A start of a run of live (not finished: liveRuns) with no stream
 * for it places a waiting item instead, at the run's last such start only,
 * and none while a stream of the run is still followed (ended empty): the
 * live run's output already shows, whichever start it was paired with.
 * Entries historyOnly matches are left out, and so is every pull request
 * start notice, which still places its run's stream.
 */
export function placeRuns(
	entries: Entry[],
	streams: StreamKey[],
	live: ReadonlyMap<string, string | null> = new Map()
): ThreadItem[] {
	const starts = new RunStarts(streams, live);
	const items: ThreadItem[] = [];
	for (const entry of entries) {
		const announced = prStartRun(entry);
		if (announced !== null) {
			starts.count('notice', announced, items);
			continue;
		}
		if (!historyOnly(entry)) {
			items.push({ kind: 'entry', entry });
		}
		if (entry.kind === 'run_event' && entry.detail === RUN_STARTED) {
			starts.count('event', entry.ref, items);
		}
	}
	const placed = new Set(items.flatMap((i) => (i.kind === 'run' ? [i.uid] : [])));
	for (const s of byCreation(streams.filter((s) => !placed.has(s.taskUid)))) {
		items.splice(creationIndex(items, s.createdAt), 0, { kind: 'run', uid: s.taskUid });
	}
	return lastWaiting(items);
}

/** A time's milliseconds since the epoch; NaN when absent or unreadable. */
function millis(at: string | undefined): number {
	return at === undefined ? NaN : Date.parse(at);
}

/** streams oldest first by createdAt, those without a readable one last, each group in its given order. */
function byCreation(streams: StreamKey[]): StreamKey[] {
	const key = (s: StreamKey) => {
		const ms = millis(s.createdAt);
		return Number.isNaN(ms) ? Infinity : ms;
	};
	return [...streams].sort((a, b) => key(a) - key(b) || 0);
}

/**
 * Where a stream created at createdAt goes in items: before the first
 * entry after it, so after the runs placed at the entries before it;
 * the end when no entry is after it or createdAt is unreadable.
 */
function creationIndex(items: ThreadItem[], createdAt: string | undefined): number {
	const created = millis(createdAt);
	if (Number.isNaN(created)) {
		return items.length;
	}
	const i = items.findIndex((it) => it.kind === 'entry' && millis(it.entry.at) > created);
	return i < 0 ? items.length : i;
}

/** items with only the last waiting item of each run. */
function lastWaiting(items: ThreadItem[]): ThreadItem[] {
	const last = new Map<string, number>();
	items.forEach((i, n) => {
		if (i.kind === 'waiting') {
			last.set(i.run, n);
		}
	});
	return items.filter((i, n) => i.kind !== 'waiting' || last.get(i.run) === n);
}

/**
 * The starts of each run name seen so far, by what marked them: its
 * run_event or its pull request start notice. The k-th of either marks
 * the name's k-th start, so a run announced both ways places one stream.
 */
class RunStarts {
	private readonly pending = new Map<string, string[]>();
	/** The run names with a stream still followed. */
	private readonly followed = new Set<string>();
	private readonly seen = { event: new Map<string, number>(), notice: new Map<string, number>() };

	constructor(
		streams: StreamKey[],
		private readonly live: ReadonlyMap<string, string | null>
	) {
		for (const s of streams) {
			this.pending.set(s.runName, [...(this.pending.get(s.runName) ?? []), s.taskUid]);
			if (s.ended === '') {
				this.followed.add(s.runName);
			}
		}
	}

	/**
	 * Counts a start of name marked by mark; places its next stream in items when no other mark counted it,
	 * or, without one, a waiting item for a live run none of whose streams is still followed.
	 */
	count(mark: 'event' | 'notice', name: string, items: ThreadItem[]): void {
		const other = mark === 'event' ? this.seen.notice : this.seen.event;
		const n = (this.seen[mark].get(name) ?? 0) + 1;
		this.seen[mark].set(name, n);
		if (n > (other.get(name) ?? 0)) {
			const uid = this.pending.get(name)?.shift();
			if (uid !== undefined) {
				items.push({ kind: 'run', uid });
			} else if (this.live.has(name) && !this.followed.has(name)) {
				items.push({ kind: 'waiting', run: name, pod: this.live.get(name) ?? null });
			}
		}
	}
}

/** How often the page reads its runs again while a run waits for output with no pod named yet. */
export const WAITING_POD_POLL_MS = 10_000;

/** How long the page reads its runs again for a waiting run's pod at most: Gordon may read no pods at all. */
export const WAITING_POD_POLL_LIMIT_MS = 5 * 60_000;

/** Whether a waiting item has no pod named yet: the page reads its runs again until it has. */
export function awaitingPod(items: ThreadItem[]): boolean {
	return items.some((i) => i.kind === 'waiting' && i.pod === null);
}
