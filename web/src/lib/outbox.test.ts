import { afterEach, describe, expect, it, vi } from 'vitest';
import { commandKey, type Outcome, type Receipt } from './commands';
import { COMMAND_PROBLEM_MS, commandFadeMs, Outbox, pollStored, type Tracked } from './outbox.svelte';
import { entry } from './thread.fixture';

const receipt = (duplicate = false): Receipt => ({ task: '1', command: 'do', duplicate });

function keys() {
	let n = 0;
	return () => `k${++n}`;
}

describe('Outbox', () => {
	it('lists an item as sending, then stored once Gordon holds it', async () => {
		const box = new Outbox(keys());
		let done: (r: Receipt) => void = () => {};
		const send = vi.fn(() => new Promise<Receipt>((r) => (done = r)));
		const sending = box.send('message', 'do', 'go', send);
		expect(box.items.map((i) => [i.key, i.slot, i.state, i.text])).toEqual([['k1', 'message', 'sending', 'go']]);
		expect(send).toHaveBeenCalledWith('k1');
		done(receipt());
		expect(await sending).toBe(true);
		expect(box.items[0].state).toBe('stored');
	});

	it('keeps a failed item with its error, and retries it under the same key', async () => {
		const box = new Outbox(keys());
		const send = vi.fn<(key: string) => Promise<Receipt>>().mockRejectedValueOnce(new Error('Gordon is unreachable'));
		expect(await box.send('message', 'do', 'go', send)).toBe(false);
		expect(box.items[0]).toMatchObject({ state: 'failed', error: 'Gordon is unreachable' });
		send.mockResolvedValueOnce(receipt(true));
		await box.retry('k1');
		expect(send.mock.calls).toEqual([['k1'], ['k1']]);
		expect(box.items[0]).toMatchObject({ state: 'stored', duplicate: true, error: undefined });
	});

	it('retries only a failed item', async () => {
		const box = new Outbox(keys());
		const send = vi.fn(async () => receipt());
		await box.send('closeTask', 'Close', '', send);
		await box.retry('k1');
		await box.retry('nope');
		expect(send).toHaveBeenCalledTimes(1);
	});

	it('gives each send its own key and forgets a dismissed item', async () => {
		const box = new Outbox(keys());
		await box.send('message', 'ask', 'a', async () => receipt());
		await box.send('message', 'ask', 'b', async () => receipt());
		expect(box.items.map((i) => i.key)).toEqual(['k1', 'k2']);
		box.dismiss('k1');
		expect(box.items.map((i) => i.key)).toEqual(['k2']);
	});

	it('tracks each item against the transcript, and a slot stays busy until it is decided', async () => {
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		expect(box.tracked([]).map((i) => i.outcome)).toEqual([{ state: 'waiting' }]);
		expect(box.busy('rereview', [])).toBe(true);
		expect(box.busy('closeTask', [])).toBe(false);
		const recorded = [entry(1, { source: 'gordon', kind: 'command', key: commandKey(1001, 'k1') })];
		expect(box.tracked(recorded).map((i) => i.outcome)).toEqual([{ state: 'recorded' }]);
		expect(box.busy('rereview', recorded)).toBe(false);
	});

	it('matches an item by its web key under any task key, not a similar key', async () => {
		const box = new Outbox(keys());
		await box.send('message', 'Ask', 'why?', async () => receipt());
		const similar = [
			entry(1, { source: 'gordon', kind: 'command', key: 'command/task/1001734/web-k10' }),
			entry(2, { source: 'gordon', kind: 'command', key: 'command/task/1001734/xweb-k1' }),
			entry(3, { source: 'gordon', kind: 'command', key: 'command/project/p/web-k1' })
		];
		expect(box.tracked(similar).map((i) => [i.outcome, i.inThread])).toEqual([[{ state: 'waiting' }, false]]);
		expect(box.undecided(similar)).toEqual(['k1']);
		const recorded = [entry(1, { source: 'gordon', kind: 'command', key: 'command/task/1001734/web-k1' })];
		expect(box.tracked(recorded).map((i) => [i.outcome, i.inThread])).toEqual([[{ state: 'recorded' }, true]]);
		expect(box.undecided(recorded)).toEqual([]);
		expect(box.busy('message', recorded)).toBe(false);
	});

	it('is not busy for a failed item', async () => {
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => {
			throw new Error('x');
		});
		expect(box.busy('rereview', [])).toBe(false);
	});

	it('keeps what a command is about with its item, through a retry', async () => {
		const box = new Outbox(keys());
		const change = { kind: 'RELATED', other: '7' };
		let fail = true;
		await box.send('relation:RELATED:7', 'Add related #7', '', async () => {
			if (fail) {
				throw new Error('x');
			}
			return receipt();
		}, change);
		fail = false;
		await box.retry('k1');
		expect(box.items.map((i) => [i.state, i.data])).toEqual([['stored', change]]);
	});
});

describe('Outbox order and failures', () => {
	/** A send that settles when the test says, with a receipt or an error. */
	function pending() {
		let answer!: (r: Receipt) => void;
		let refuse!: (e: unknown) => void;
		const send = vi.fn(() => new Promise<Receipt>((res, rej) => ((answer = res), (refuse = rej))));
		return { send, answer: (dup = false) => answer(receipt(dup)), refuse: (e: unknown) => refuse(e) };
	}

	const states = (box: Outbox) => box.items.map((i) => [i.key, i.text, i.state]);

	it('keeps the items in the order they were sent, whatever order their requests settle in', async () => {
		const box = new Outbox(keys());
		const [a, b, c] = [pending(), pending(), pending()];
		const sent = [box.send('message', 'do', 'first', a.send), box.send('message', 'do', 'second', b.send), box.send('message', 'do', 'third', c.send)];
		c.answer();
		await sent[2];
		expect(states(box)).toEqual([['k1', 'first', 'sending'], ['k2', 'second', 'sending'], ['k3', 'third', 'stored']]);
		a.refuse(new Error('Gordon is unreachable'));
		await sent[0];
		b.answer();
		await sent[1];
		expect(states(box)).toEqual([['k1', 'first', 'failed'], ['k2', 'second', 'stored'], ['k3', 'third', 'stored']]);
	});

	it('keeps a retried item in its place among later ones', async () => {
		const box = new Outbox(keys());
		const send = vi.fn<(key: string) => Promise<Receipt>>().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(receipt());
		await box.send('message', 'do', 'first', send);
		await box.send('message', 'do', 'second', send);
		await box.retry('k1');
		expect(send.mock.calls).toEqual([['k1'], ['k2'], ['k1']]);
		expect(states(box)).toEqual([['k1', 'first', 'stored'], ['k2', 'second', 'stored']]);
	});

	it('surfaces a rejection that is not an Error as its text, and settles the send without rejecting', async () => {
		const box = new Outbox(keys());
		await expect(box.send('message', 'do', 'go', () => Promise.reject('HTTP 503'))).resolves.toBe(false);
		expect(box.items[0]).toMatchObject({ state: 'failed', error: 'HTTP 503', text: 'go' });
	});

	it('shows the new error of a retry that fails again, and can retry it once more', async () => {
		const box = new Outbox(keys());
		const send = vi
			.fn<(key: string) => Promise<Receipt>>()
			.mockRejectedValueOnce(new Error('offline'))
			.mockRejectedValueOnce(new Error('Gordon did not answer in time'))
			.mockResolvedValueOnce(receipt());
		await box.send('message', 'do', 'go', send);
		await box.retry('k1');
		expect(box.items).toHaveLength(1);
		expect(box.items[0]).toMatchObject({ key: 'k1', state: 'failed', error: 'Gordon did not answer in time' });
		await box.retry('k1');
		expect(send.mock.calls).toEqual([['k1'], ['k1'], ['k1']]);
		expect(box.items[0]).toMatchObject({ state: 'stored', error: undefined });
	});

	it('shows a retry as sending until it settles, and sends it once however often it is retried meanwhile', async () => {
		const box = new Outbox(keys());
		const again = pending();
		const send = vi.fn<(key: string) => Promise<Receipt>>().mockRejectedValueOnce(new Error('offline')).mockImplementationOnce(again.send);
		await box.send('message', 'do', 'go', send);
		const retried = box.retry('k1');
		expect(box.items[0]).toMatchObject({ state: 'sending', error: undefined });
		await box.retry('k1');
		expect(send).toHaveBeenCalledTimes(2);
		again.answer(true);
		await retried;
		expect(box.items[0]).toMatchObject({ state: 'stored', duplicate: true });
	});
});

describe('Outbox fades', () => {
	const FADE_MS = 100;

	afterEach(() => {
		vi.useRealTimers();
	});

	async function twoItems() {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		await box.send('closeTask', 'Close', '', async () => receipt());
		return box;
	}

	it('dismisses a fading item once ms passed, and only that one', async () => {
		const box = await twoItems();
		box.fade('k1', FADE_MS);
		vi.advanceTimersByTime(FADE_MS - 1);
		expect(box.items.map((i) => i.key)).toEqual(['k1', 'k2']);
		vi.advanceTimersByTime(1);
		expect(box.items.map((i) => i.key)).toEqual(['k2']);
	});

	it('keeps the first timer when an item already fading is faded again', async () => {
		const box = await twoItems();
		box.fade('k1', FADE_MS);
		vi.advanceTimersByTime(FADE_MS - 1);
		box.fade('k1', FADE_MS);
		vi.advanceTimersByTime(1);
		expect(box.items.map((i) => i.key)).toEqual(['k2']);
	});

	it('fades no item it does not hold', async () => {
		const box = await twoItems();
		box.fade('k9', FADE_MS);
		expect(vi.getTimerCount()).toBe(0);
	});

	it('cancels the fade of an item dismissed by hand', async () => {
		const box = await twoItems();
		box.fade('k1', FADE_MS);
		box.dismiss('k1');
		expect(vi.getTimerCount()).toBe(0);
	});

	it('stops fading a failed item once it is sent again', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		let fail = true;
		await box.send('closeTask', 'Close', '', async () => {
			if (fail) {
				throw new Error('down');
			}
			return receipt();
		});
		box.fade('k1', FADE_MS);
		fail = false;
		await box.retry('k1');
		expect(vi.getTimerCount()).toBe(0);
		vi.advanceTimersByTime(FADE_MS);
		expect(box.items.map((i) => [i.key, i.state])).toEqual([['k1', 'stored']]);
	});

	it('leaves every item once its fades are stopped', async () => {
		const box = await twoItems();
		box.fade('k1', FADE_MS);
		box.fade('k2', FADE_MS);
		box.stopFading();
		vi.advanceTimersByTime(FADE_MS);
		expect(box.items.map((i) => i.key)).toEqual(['k1', 'k2']);
		expect(vi.getTimerCount()).toBe(0);
	});
});

describe('Outbox stored outcomes', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('takes what the stored row says while the transcript holds nothing, and the transcript over it', async () => {
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		expect(box.undecided([])).toEqual(['k1']);
		box.settle('k1', { state: 'waiting' });
		box.settle('nope', { state: 'recorded' });
		expect(box.tracked([]).map((i) => [i.outcome, i.inThread])).toEqual([[{ state: 'waiting' }, false]]);
		box.settle('k1', { state: 'failed', reason: 'dead-lettered' });
		expect(box.tracked([]).map((i) => [i.outcome, i.inThread])).toEqual([[{ state: 'failed', reason: 'dead-lettered' }, false]]);
		expect(box.undecided([])).toEqual([]);
		expect(box.busy('rereview', [])).toBe(false);
		const recorded = [entry(1, { source: 'gordon', kind: 'command', key: commandKey(1001, 'k1') })];
		expect(box.tracked(recorded).map((i) => [i.outcome, i.inThread])).toEqual([[{ state: 'recorded' }, true]]);
	});

	it('forgets a dismissed item\'s outcome', async () => {
		const box = new Outbox(() => 'k1');
		await box.send('rereview', 'Re-review', '', async () => receipt());
		box.settle('k1', { state: 'failed', reason: 'x' });
		box.dismiss('k1');
		expect(box.items).toEqual([]);
		await box.send('rereview', 'Re-review', '', async () => receipt());
		expect(box.undecided([])).toEqual(['k1']);
	});

	it('lists only stored items as undecided, not one sending or not sent', async () => {
		const box = new Outbox(keys());
		void box.send('message', 'do', 'a', () => new Promise<Receipt>(() => {}));
		await box.send('message', 'do', 'b', async () => {
			throw new Error('x');
		});
		expect(box.undecided([])).toEqual([]);
	});

	it('polls each key while the page is visible, settling each decided answer and asking it no more', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		await box.send('closeTask', 'Close', '', async () => receipt());
		const answers: Record<string, Outcome> = { k1: { state: 'waiting' }, k2: { state: 'refused', unchanged: false, reason: 'task-done' } };
		const read = vi.fn(async (key: string) => {
			if (key === 'k1' && read.mock.calls.length > 2) {
				throw new Error('down');
			}
			return answers[key];
		});
		const stop = pollStored(box, ['k1', 'k2'], read, 100);
		await vi.advanceTimersByTimeAsync(99);
		expect(read).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(1);
		expect(read.mock.calls).toEqual([['k1'], ['k2']]);
		expect(box.tracked([]).map((i) => i.outcome.state)).toEqual(['waiting', 'refused']);
		await vi.advanceTimersByTimeAsync(100);
		expect(read.mock.calls).toEqual([['k1'], ['k2'], ['k1']]);
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		await vi.advanceTimersByTimeAsync(100);
		expect(read).toHaveBeenCalledTimes(3);
		hidden.mockRestore();
		stop();
		await vi.advanceTimersByTimeAsync(1000);
		expect(read).toHaveBeenCalledTimes(3);
	});

	it('reads once more at the limit, then settles each key still waiting as unknown and stops', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		await box.send('closeTask', 'Close', '', async () => receipt());
		await box.send('reopen', 'Reopen', '', async () => receipt());
		const answers: Record<string, Outcome> = { k1: { state: 'waiting' }, k2: { state: 'waiting' }, k3: { state: 'waiting' } };
		const read = vi.fn(async (key: string): Promise<Outcome> => {
			if (key === 'k3' && read.mock.calls.length > 6) {
				throw new Error('down');
			}
			return answers[key];
		});
		pollStored(box, ['k1', 'k2', 'k3'], read, 100, 350);
		await vi.advanceTimersByTimeAsync(300);
		expect(read).toHaveBeenCalledTimes(9);
		expect(box.undecided([])).toEqual(['k1', 'k2', 'k3']);
		answers.k2 = { state: 'recorded' };
		await vi.advanceTimersByTimeAsync(100);
		expect(read).toHaveBeenCalledTimes(12);
		expect(box.tracked([]).map((i) => i.outcome)).toEqual([{ state: 'unknown' }, { state: 'recorded' }, { state: 'unknown' }]);
		expect(box.undecided([])).toEqual([]);
		await vi.advanceTimersByTimeAsync(1000);
		expect(read).toHaveBeenCalledTimes(12);
	});

	it('stops asking a key once it is decided and settles it no more', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		const read = vi.fn(async (): Promise<Outcome> => ({ state: 'refused', unchanged: true, reason: 'nothing-to-do' }));
		pollStored(box, ['k1'], read, 100, 350);
		await vi.advanceTimersByTimeAsync(1000);
		expect(read).toHaveBeenCalledTimes(1);
		expect(box.tracked([]).map((i) => i.outcome)).toEqual([{ state: 'refused', unchanged: true, reason: 'nothing-to-do' }]);
	});

	it('counts only visible ticks toward the limit', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		const read = vi.fn(async (): Promise<Outcome> => ({ state: 'waiting' }));
		pollStored(box, ['k1'], read, 100, 200);
		const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		await vi.advanceTimersByTimeAsync(10_000);
		hidden.mockRestore();
		expect(read).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(100);
		expect(read).toHaveBeenCalledTimes(1);
		expect(box.undecided([])).toEqual(['k1']);
		await vi.advanceTimersByTimeAsync(100);
		expect(read).toHaveBeenCalledTimes(2);
		expect(box.tracked([]).map((i) => i.outcome)).toEqual([{ state: 'unknown' }]);
	});

	it('keeps each key’s visible ticks across calls, so a restart gives no fresh limit', async () => {
		vi.useFakeTimers();
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => receipt());
		await box.send('closeTask', 'Close', '', async () => receipt());
		const read = vi.fn(async (): Promise<Outcome> => ({ state: 'waiting' }));
		const stop = pollStored(box, ['k1', 'k2'], read, 100, 300);
		await vi.advanceTimersByTimeAsync(200);
		stop();
		box.settle('k1', { state: 'recorded' });
		pollStored(box, ['k2'], read, 100, 300);
		await vi.advanceTimersByTimeAsync(100);
		expect(read.mock.calls).toEqual([['k1'], ['k2'], ['k1'], ['k2'], ['k2']]);
		expect(box.tracked([]).map((i) => i.outcome)).toEqual([{ state: 'recorded' }, { state: 'unknown' }]);
		await vi.advanceTimersByTimeAsync(1000);
		expect(read).toHaveBeenCalledTimes(5);
	});
});

describe('commandFadeMs', () => {
	const DONE_MS = 7;
	const item = (over: Partial<Tracked>): Tracked => ({
		key: 'k1',
		slot: 'rereview',
		label: 'Re-review',
		text: '',
		state: 'stored',
		duplicate: false,
		send: async () => receipt(),
		outcome: { state: 'waiting' },
		inThread: false,
		...over
	});

	it('clears a done command after the done time', () => {
		expect(commandFadeMs(item({ outcome: { state: 'recorded' } }), DONE_MS)).toBe(DONE_MS);
	});

	it('clears a command not sent, refused, failed or unanswered after COMMAND_PROBLEM_MS', () => {
		const settled = [
			item({ state: 'failed', error: 'down' }),
			item({ outcome: { state: 'refused', unchanged: false, reason: 'state-mismatch' } }),
			item({ outcome: { state: 'refused', unchanged: true, reason: 'auto-merge-set' } }),
			item({ outcome: { state: 'failed', reason: 'dead-lettered' } }),
			item({ outcome: { state: 'unknown' } })
		];
		expect(settled.map((i) => commandFadeMs(i, DONE_MS))).toEqual(settled.map(() => COMMAND_PROBLEM_MS));
	});

	it('keeps a command still sending or waiting for the worker', () => {
		// A retried command the transcript already shows done still waits for its send.
		const pending = [item({ state: 'sending' }), item({ state: 'sending', outcome: { state: 'recorded' } }), item({})];
		expect(pending.map((i) => commandFadeMs(i, DONE_MS))).toEqual([undefined, undefined, undefined]);
	});
});
