import { describe, expect, it, vi } from 'vitest';
import { commandKey, type Receipt } from './commands';
import { Outbox } from './outbox.svelte';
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
		await sending;
		expect(box.items[0].state).toBe('stored');
	});

	it('keeps a failed item with its error, and retries it under the same key', async () => {
		const box = new Outbox(keys());
		const send = vi.fn<(key: string) => Promise<Receipt>>().mockRejectedValueOnce(new Error('Gordon is unreachable'));
		await box.send('message', 'do', 'go', send);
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
		expect(box.tracked(1001, []).map((i) => i.outcome)).toEqual([{ state: 'waiting' }]);
		expect(box.busy('rereview', 1001, [])).toBe(true);
		expect(box.busy('closeTask', 1001, [])).toBe(false);
		const recorded = [entry(1, { source: 'gordon', kind: 'command', key: commandKey(1001, 'k1') })];
		expect(box.tracked(1001, recorded).map((i) => i.outcome)).toEqual([{ state: 'recorded' }]);
		expect(box.busy('rereview', 1001, recorded)).toBe(false);
	});

	it('is not busy for a failed item', async () => {
		const box = new Outbox(keys());
		await box.send('rereview', 'Re-review', '', async () => {
			throw new Error('x');
		});
		expect(box.busy('rereview', 1001, [])).toBe(false);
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
