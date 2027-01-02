import { describe, expect, it } from 'vitest';
import type { Outcome } from './commands';
import { approvalEnded, firstNewRun, itemKey, lastRunKey, runKeys } from './followrun';
import type { ThreadItem } from './placeruns';
import { entry } from './thread.fixture';

const ITEMS: ThreadItem[] = [
	{ kind: 'entry', entry: entry(1) },
	{ kind: 'run', uid: 'aa' },
	{ kind: 'waiting', run: 'run-b', pod: null },
	{ kind: 'run', uid: 'cc' }
];

describe('followrun', () => {
	it('keys each kind of item apart', () => {
		expect(ITEMS.map(itemKey)).toEqual(['e1', 'raa', 'wrun-b', 'rcc']);
	});

	it('finds the last run block, waiting or stored, and none without one', () => {
		expect(lastRunKey(ITEMS)).toBe('rcc');
		expect(lastRunKey(ITEMS.slice(0, 3))).toBe('wrun-b');
		expect(lastRunKey(ITEMS.slice(0, 1))).toBeUndefined();
		expect(lastRunKey([])).toBeUndefined();
	});

	it('lists only the run blocks', () => {
		expect([...runKeys(ITEMS)]).toEqual(['raa', 'wrun-b', 'rcc']);
	});

	it('finds the first run block not held before', () => {
		expect(firstNewRun(ITEMS, new Set(['raa']))).toBe('wrun-b');
		expect(firstNewRun(ITEMS, new Set(['raa', 'wrun-b', 'rcc']))).toBeUndefined();
	});

	it.each<[Outcome, boolean]>([
		[{ state: 'waiting' }, false],
		[{ state: 'recorded' }, false],
		[{ state: 'refused', unchanged: false, reason: 'no' }, true],
		[{ state: 'failed', reason: 'boom' }, true],
		[{ state: 'unknown' }, true]
	])('ends the follow on %o: %s', (o, ended) => {
		expect(approvalEnded(o)).toBe(ended);
	});
});
