import { describe, expect, it } from 'vitest';
import { firstNewRun, itemKey, runKeys } from './followrun';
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

	it('lists only the run blocks', () => {
		expect([...runKeys(ITEMS)]).toEqual(['raa', 'wrun-b', 'rcc']);
	});

	it('finds the first run block not held before', () => {
		expect(firstNewRun(ITEMS, new Set(['raa']))).toBe('wrun-b');
		expect(firstNewRun(ITEMS, new Set(['raa', 'wrun-b', 'rcc']))).toBeUndefined();
	});
});
