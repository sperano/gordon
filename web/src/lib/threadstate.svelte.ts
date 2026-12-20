// The thread page's state: what the task query answered, kept current by
// the task's event stream. Every field is replaced, never changed in
// place, so the page re-renders what changed.
import { decodeHeader, StoredRun, type RunStreamData, type StoredRunView } from '../run/lib/stored';
import { unanswered, withDraft, type Draft } from './drafts';
import { cursorOf, type RunEventMessage } from './taskstream';
import type { Entry, TaskSummary, Thread, ThreadSide } from './thread';

/** The entry kinds after which what surrounds the thread (runs, PRs, relations) is read again. */
export const SIDE_KINDS: ReadonlySet<string> = new Set(['run_event', 'pr_event', 'subtask_event']);

/** How long run events gather before the page renders them: a run's backlog arrives as thousands of
 * stream messages, each its own task, which must not each re-render the thread. */
export const RENDER_DELAY_MS = 100;

export type Defer = (render: () => void) => void;

export class ThreadState {
	side: ThreadSide = $state.raw() as unknown as ThreadSide;
	entries: Entry[] = $state.raw([]);
	/** Whether only the transcript's oldest entries are held: until the stream, which starts after the
	 * last entry read and sends every later one, brings the next. */
	truncated = $state(false);
	/** Each stored run's view, by Task UID, in the order the streams were created. */
	runs: ReadonlyMap<string, StoredRunView> = $state.raw(new Map());
	/** The replies of the asks still streaming, those the stream first read by key, then the others as they arrive: a draft goes once its reply's entry is held. */
	drafts: Draft[] = $state.raw([]);
	private readonly held = new Map<string, StoredRun>();
	/** The ids of the entries held: the transcript is not in id order (imported entries read first, by time). */
	private readonly heldIds: Set<string>;
	/** The id of the last entry received: the stream's cursor. */
	private lastEntry = 0;
	private pending = false;
	private readonly defer: Defer;

	constructor(thread: Thread, defer: Defer = (render) => setTimeout(render, RENDER_DELAY_MS)) {
		this.defer = defer;
		const { entries, truncated, ...side } = thread;
		this.truncated = truncated;
		this.setSide(side);
		this.entries = entries;
		this.heldIds = new Set(entries.map((e) => e.id));
		this.lastEntry = Number(entries.at(-1)?.id ?? 0);
	}

	get task(): TaskSummary {
		return this.side.task;
	}

	/** Replaces what surrounds the thread, and each run's header. */
	setSide(side: ThreadSide): void {
		this.side = side;
		for (const data of side.runStreams) {
			this.header(data, false);
		}
		this.publish();
	}

	/** A new state of the task's fields. */
	setTask(task: TaskSummary): void {
		this.side = { ...this.side, task };
	}

	/** Adds a new entry; one already held is ignored. True when what surrounds the thread may have changed. */
	addEntry(entry: Entry): boolean {
		if (this.heldIds.has(entry.id)) {
			return false;
		}
		this.heldIds.add(entry.id);
		this.lastEntry = Number(entry.id);
		this.entries = [...this.entries, entry];
		this.truncated = false;
		if (entry.key && this.drafts.some((d) => d.key === entry.key)) {
			this.drafts = unanswered(this.drafts, [entry]);
		}
		return SIDE_KINDS.has(entry.kind);
	}

	/** An ask's reply so far; one whose reply is held already is ignored. */
	setDraft(draft: Draft): void {
		if (unanswered([draft], this.entries).length > 0) {
			this.drafts = withDraft(this.drafts, draft);
		}
	}

	/** A run stream's header, from the stream or a read. */
	setRunHeader(data: RunStreamData): void {
		this.header(data, true);
	}

	private header(data: RunStreamData, publish: boolean): void {
		const header = decodeHeader(data);
		const run = this.held.get(data.taskUid);
		if (run) {
			run.setHeader(header);
		} else {
			this.held.set(data.taskUid, new StoredRun(header));
		}
		if (publish) {
			this.publish();
		}
	}

	/** A stored event of a run whose header was received (others are ignored), rendered with the
	 * events that follow it within RENDER_DELAY_MS. */
	addRunEvent(message: RunEventMessage): void {
		const run = this.held.get(message.taskUid);
		if (!run) {
			return;
		}
		run.add(Number(message.pos), message.event);
		if (!this.pending) {
			this.pending = true;
			this.defer(() => {
				this.pending = false;
				this.publish();
			});
		}
	}

	/** Adds a page of a run's stored events, read through the API. */
	addRunEvents(uid: string, events: { pos: string; event: string }[]): void {
		const run = this.held.get(uid);
		if (!run) {
			return;
		}
		for (const e of events) {
			run.add(Number(e.pos), e.event);
		}
		this.publish();
	}

	/** The position of a run's last event held (0 before the first). */
	position(uid: string): number {
		return this.held.get(uid)?.position ?? 0;
	}

	/** Whether a run has ended without every stored event held: the page reads the rest. */
	incomplete(uid: string): boolean {
		const run = this.held.get(uid);
		return run !== undefined && run.view().header.ended !== '' && !run.complete;
	}

	/** The cursor of a stream that resumes where the page stands: the runs still followed at their positions. */
	cursor(): string {
		const followed = new Map<string, number>();
		for (const [uid, run] of this.held) {
			if (run.view().header.ended === '') {
				followed.set(uid, run.position);
			}
		}
		return cursorOf(this.lastEntry, followed);
	}

	private publish(): void {
		const order = [...this.held.values()].sort((a, b) => {
			const x = a.view().header;
			const y = b.view().header;
			return x.createdAt.localeCompare(y.createdAt) || x.taskUid.localeCompare(y.taskUid);
		});
		this.runs = new Map(order.map((r) => [r.view().header.taskUid, r.view()]));
	}
}
