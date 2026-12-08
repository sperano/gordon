// What the thread page sent and is waiting on: each message or command
// from the click until the transcript says what became of it. An item is
// replaced, never changed in place, so the page re-renders what changed.
import { commandKey, outcomeOf, type Outcome, type Receipt } from './commands';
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

/** An item with what the transcript says of it. */
export type Tracked = Sent & { outcome: Outcome };

function message(e: unknown): string {
	return e instanceof Error ? e.message : String(e);
}

export class Outbox {
	items: Sent[] = $state.raw([]);
	private readonly newKey: () => string;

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
		const again: Sent = { ...item, state: 'sending', error: undefined };
		this.replace(again);
		return this.run(again);
	}

	/** Forgets an item: a failed one given up, or a result read. */
	dismiss(key: string): void {
		this.items = this.items.filter((i) => i.key !== key);
	}

	/** Whether the slot has an item still on its way or waiting for the worker. */
	busy(slot: string, vikunjaId: number, entries: Entry[]): boolean {
		return this.tracked(vikunjaId, entries).some(
			(i) => i.slot === slot && (i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting'))
		);
	}

	/** Each item with its outcome in the transcript. */
	tracked(vikunjaId: number, entries: Entry[]): Tracked[] {
		return this.items.map((i) => ({ ...i, outcome: outcomeOf(commandKey(vikunjaId, i.key), entries) }));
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
