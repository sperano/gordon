// What the thread page sent and is waiting on: each message or command
// from the click until the transcript says what became of it. An item is
// replaced, never changed in place, so the page re-renders what changed.
import { commandKey, outcomeOf, taskKey, type CommandTask, type Outcome, type Receipt } from './commands';
import type { Entry } from './thread';

export interface Sent {
	/** The idempotency key: a retry sends it again, so it is one command. */
	key: string;
	/** What groups the item on the page: 'message', a row command's name, 'retract:<message>'. */
	slot: string;
	label: string;
	/** A message's text, kept so a failed one can be edited. */
	text: string;
	/** sending: the request is under way; failed: Gordon did not store it (error says why);
	 * stored: Gordon holds it, the worker has yet to decide it. */
	state: 'sending' | 'failed' | 'stored';
	error?: string;
	/** Whether Gordon already held the key: the first command sent under it stands. */
	duplicate: boolean;
	send: (key: string) => Promise<Receipt>;
	/** What the command is about, for the view that lists it (a relation's change). */
	data?: unknown;
}

/** An item with what the transcript says of it (inThread), else what its stored row was read to say. */
export type Tracked = Sent & { outcome: Outcome; inThread: boolean };

/** How often the thread page asks what became of a command the transcript holds nothing of yet:
 * the stream brings an entry sooner, but a command with no entry (dead-lettered, or on a task
 * no configured project holds) is answered only by its stored row. */
export const STORED_OUTCOME_POLL_MS = 5_000;

/** How long it keeps asking, in visible time: past it, the page says to look at the task. */
export const STORED_OUTCOME_POLL_LIMIT_MS = 10 * 60_000;

/** How long a command's result the page did not see done (not sent, refused, failed, unknown)
 * stays in the row before it clears: longer than a done one's, to read why. */
export const COMMAND_PROBLEM_MS = 30_000;

/** How long a command's result stays before the page clears it, from when it reached it:
 * a done one as a created task's notice (doneMs), any other settled one COMMAND_PROBLEM_MS,
 * and one still on its way or waiting for the worker not yet (undefined). */
export function commandFadeMs(item: Tracked, doneMs: number): number | undefined {
	if (item.state === 'failed') {
		return COMMAND_PROBLEM_MS;
	}
	if (item.state === 'sending' || item.outcome.state === 'waiting') {
		return undefined;
	}
	return item.outcome.state === 'recorded' ? doneMs : COMMAND_PROBLEM_MS;
}

function message(e: unknown): string {
	return e instanceof Error ? e.message : String(e);
}

export class Outbox {
	items: Sent[] = $state.raw([]);
	/** What each item's stored row was read to say, by key: used while the transcript holds nothing of it. */
	private read: Record<string, Outcome> = $state.raw({});
	private readonly newKey: () => string;
	/** Visible outcome-poll ticks each key has used, kept across pollStored calls. */
	readonly polled: PollBudget = new Map();
	/** The dismissal each fading item waits for, by key. */
	private readonly fading = new Map<string, ReturnType<typeof setTimeout>>();

	constructor(newKey: () => string) {
		this.newKey = newKey;
	}

	/** Sends under a fresh key; the returned promise settles with the request, never rejects. */
	send(slot: string, label: string, text: string, send: (key: string) => Promise<Receipt>, data?: unknown): Promise<void> {
		const item: Sent = { key: this.newKey(), slot, label, text, state: 'sending', duplicate: false, send, data };
		this.items = [...this.items, item];
		return this.run(item);
	}

	/** Sends a failed item again under its key: at most one command comes of it. */
	retry(key: string): Promise<void> {
		const item = this.items.find((i) => i.key === key);
		if (!item || item.state !== 'failed') {
			return Promise.resolve();
		}
		// Sent again, it no longer fades as the failure it was.
		clearTimeout(this.fading.get(key));
		this.fading.delete(key);
		const again: Sent = { ...item, state: 'sending', error: undefined };
		this.replace(again);
		return this.run(again);
	}

	/** Forgets an item: a failed one given up, or a result read. */
	dismiss(key: string): void {
		clearTimeout(this.fading.get(key));
		this.fading.delete(key);
		this.items = this.items.filter((i) => i.key !== key);
		if (key in this.read) {
			const { [key]: _, ...rest } = this.read;
			this.read = rest;
		}
	}

	/** Dismisses the item once ms passed; a later call for an item already fading keeps its first timer. */
	fade(key: string, ms: number): void {
		if (this.fading.has(key) || !this.items.some((i) => i.key === key)) {
			return;
		}
		this.fading.set(key, setTimeout(() => this.dismiss(key), ms));
	}

	/** Cancels every pending fade: the items stay until dismissed. */
	stopFading(): void {
		for (const timer of this.fading.values()) {
			clearTimeout(timer);
		}
		this.fading.clear();
	}

	/** Records what the item's stored row says (commandOutcome): it stands until the transcript says otherwise. */
	settle(key: string, outcome: Outcome): void {
		if (outcome.state !== 'waiting' && this.items.some((i) => i.key === key)) {
			this.read = { ...this.read, [key]: outcome };
		}
	}

	/** The keys of the stored items neither the transcript nor their row has decided. */
	undecided(task: CommandTask, entries: Entry[]): string[] {
		return this.tracked(task, entries)
			.filter((i) => i.state === 'stored' && i.outcome.state === 'waiting')
			.map((i) => i.key);
	}

	/** Whether the slot has an item still on its way or waiting for the worker. */
	busy(slot: string, task: CommandTask, entries: Entry[]): boolean {
		return this.tracked(task, entries).some(
			(i) => i.slot === slot && (i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting'))
		);
	}

	/** Each item with its outcome in the transcript, else the one its stored row was read to say. */
	tracked(task: CommandTask, entries: Entry[]): Tracked[] {
		const key = taskKey(task);
		return this.items.map((i) => {
			const outcome = outcomeOf(commandKey(key, i.key), entries);
			const inThread = outcome.state !== 'waiting';
			return { ...i, outcome: inThread ? outcome : (this.read[i.key] ?? outcome), inThread };
		});
	}

	private async run(item: Sent): Promise<void> {
		try {
			const receipt = await item.send(item.key);
			this.replace({ ...item, state: 'stored', duplicate: receipt.duplicate });
		} catch (e) {
			this.replace({ ...item, state: 'failed', error: message(e) });
		}
	}

	private replace(item: Sent): void {
		this.items = this.items.map((i) => (i.key === item.key ? item : i));
	}
}

/**
 * Visible poll ticks each command key has used toward its limit. The caller
 * keeps it across restarts of pollOutcomes (a restart when a sibling key is
 * decided), so a key still waiting does not get a fresh limit.
 */
export type PollBudget = Map<string, number>;

/**
 * Asks read what became of each of keys every pollMs while the page is
 * visible, and hands settle each decided answer; a key decided is no longer
 * asked, and a failed read is asked again at the next tick. Only visible
 * ticks count toward limitMs, per key in spent (named by name): the tick
 * that reaches a key's limit reads it once more, then settles it with that
 * answer, or as unknown when it is still waiting or the read fails. Stops
 * once every key had its last read; returns what stops it sooner.
 */
export function pollOutcomes<K>(
	keys: K[],
	name: (key: K) => string,
	read: (key: K) => Promise<Outcome>,
	settle: (key: K, outcome: Outcome) => void,
	pollMs: number,
	limitMs: number,
	spent: PollBudget = new Map()
): () => void {
	const open = new Set(keys);
	const asking = new Set(keys);
	const ticks = Math.max(1, Math.ceil(limitMs / pollMs));
	const decide = (key: K, o: Outcome) => {
		if (open.delete(key)) {
			asking.delete(key);
			settle(key, o);
		}
	};
	const timer = setInterval(() => {
		if (document.visibilityState === 'hidden') {
			return;
		}
		for (const key of asking) {
			const used = (spent.get(name(key)) ?? 0) + 1;
			spent.set(name(key), used);
			const last = used >= ticks;
			if (last) {
				asking.delete(key);
			}
			read(key).then(
				(o) => {
					if (o.state !== 'waiting' || last) {
						decide(key, o.state === 'waiting' ? { state: 'unknown' } : o);
					}
				},
				() => {
					// Asked again at the next tick, or unknown after the last.
					if (last) {
						decide(key, { state: 'unknown' });
					}
				}
			);
		}
		if (asking.size === 0) {
			clearInterval(timer);
		}
	}, pollMs);
	return () => clearInterval(timer);
}

/**
 * pollOutcomes of the box's stored items: each answer is settled in box, and
 * each key's visible ticks are counted in the box, across calls.
 */
export function pollStored(
	box: Outbox,
	keys: string[],
	read: (key: string) => Promise<Outcome>,
	pollMs: number,
	limitMs = STORED_OUTCOME_POLL_LIMIT_MS
): () => void {
	return pollOutcomes(keys, (key) => key, read, (key, o) => box.settle(key, o), pollMs, limitMs, box.polled);
}
