import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { Outcome } from './commands';
import { PLAN_NOW } from './newtask';
import {
	afterFailure,
	afterOutcome,
	confirmText,
	CREATE_POLL_LIMIT_MS,
	CREATE_POLL_MS,
	createdTask,
	fades,
	keyFor,
	storedNotice,
	watchCreate,
	type StoredTask,
	type Watched
} from './newtaskoutcome';

function keys() {
	let n = 0;
	return () => `k${++n}`;
}

describe('keyFor', () => {
	it('takes a new key for a first save, and keeps it for the same project and send kind', () => {
		const next = keys();
		const first = keyFor(undefined, 'gordon', false, next, false);
		expect(first).toEqual({ send: { key: 'k1', project: 'gordon', send: false, uncertain: false } });
		const held = { key: 'k1', project: 'gordon', send: false, uncertain: true };
		expect(keyFor(held, 'gordon', false, next, false)).toEqual({ send: held });
	});

	it('asks before another project when the earlier attempt may be stored, and takes a new key once confirmed', () => {
		const next = keys();
		const held = { key: 'k9', project: 'gordon', send: false, uncertain: true };
		expect(keyFor(held, 'wiki', false, next, false)).toEqual({ confirm: 'gordon' });
		expect(keyFor(held, 'wiki', false, next, true)).toEqual({
			send: { key: 'k1', project: 'wiki', send: false, uncertain: false }
		});
	});

	it('takes a new key for another project at once when the earlier attempt was refused for sure', () => {
		const held = { key: 'k9', project: 'gordon', send: false, uncertain: false };
		expect(keyFor(held, 'wiki', false, keys(), false)).toEqual({
			send: { key: 'k1', project: 'wiki', send: false, uncertain: false }
		});
	});

	it('asks before another send kind in the same project when the earlier attempt may be stored, never replaying it as the new kind', () => {
		const next = keys();
		const held = { key: 'k9', project: 'gordon', send: false, uncertain: true };
		expect(keyFor(held, 'gordon', PLAN_NOW, next, false)).toEqual({ confirm: 'gordon' });
		expect(keyFor(held, 'gordon', PLAN_NOW, next, true)).toEqual({
			send: { key: 'k1', project: 'gordon', send: PLAN_NOW, uncertain: false }
		});
	});

	it('takes a new key for another send kind at once when the earlier attempt was refused for sure', () => {
		const held = { key: 'k9', project: 'gordon', send: false, uncertain: false };
		expect(keyFor(held, 'gordon', PLAN_NOW, keys(), false)).toEqual({
			send: { key: 'k1', project: 'gordon', send: PLAN_NOW, uncertain: false }
		});
	});
});

describe('afterFailure', () => {
	const held = { key: 'k1', project: 'gordon', send: false as const, uncertain: false };

	it('stays certain only after a refusal the API answered', () => {
		expect(afterFailure(held, new ApiError('bad command: x', true)).uncertain).toBe(false);
		expect(afterFailure(held, new ApiError('database unavailable')).uncertain).toBe(true);
		expect(afterFailure(held, new Error('Gordon is unreachable')).uncertain).toBe(true);
	});

	it('stays uncertain once an attempt was', () => {
		expect(afterFailure({ ...held, uncertain: true }, new ApiError('bad command: x', true)).uncertain).toBe(true);
	});

	it('names both projects in the confirmation', () => {
		expect(confirmText('gordon', 'wiki')).toBe(
			"The earlier attempt may have been stored in gordon: saving in wiki could create the task twice. Look on gordon's board first."
		);
	});
});

describe('storedNotice', () => {
	const task = (outcome: Watched, over: Partial<StoredTask> = {}): StoredTask => ({
		title: 'Fix it',
		project: 'gordon',
		send: false,
		duplicate: false,
		outcome,
		...over
	});

	it('says the task is on its way, then created', () => {
		expect(storedNotice(task({ state: 'waiting' }))).toEqual({
			text: '“Fix it” is on its way to gordon: it waits in the backlog. It shows on the board once Gordon has created it.',
			notCreated: false
		});
		expect(storedNotice(task({ state: 'recorded' }, { send: true }))).toEqual({
			text: '“Fix it” was created in gordon: its first message follows.',
			notCreated: false
		});
		expect(storedNotice(task({ state: 'recorded' }, { duplicate: true })).text).toBe(
			'Gordon already had “Fix it” from an earlier attempt, and created it in gordon.'
		);
		expect(storedNotice(task({ state: 'waiting' }, { duplicate: true })).text).toContain('anything changed since was not sent');
	});

	it('says why a task was not created', () => {
		expect(storedNotice(task({ state: 'refused', unchanged: false, reason: 'unknown-agent' }))).toEqual({
			text: '“Fix it” was not created in gordon: refused: unknown-agent.',
			notCreated: true
		});
		expect(storedNotice(task({ state: 'failed', reason: 'no agent user' }))).toEqual({
			text: '“Fix it” was not created in gordon: failed: no agent user.',
			notCreated: true
		});
	});

	it('says the task is being created when its page opens once it is', () => {
		expect(storedNotice(task({ state: 'waiting' }, { opens: true }))).toEqual({ text: 'Creating “Fix it” in gordon…', notCreated: false });
		expect(storedNotice(task({ state: 'waiting' }, { opens: true, duplicate: true })).text).toBe(
			'Gordon already had “Fix it” from an earlier attempt: anything changed since was not sent.'
		);
	});

	it('says when Gordon did not answer in time', () => {
		expect(storedNotice(task({ state: 'unknown' })).text).toBe(
			'“Fix it” is on its way to gordon, but Gordon has not said yet whether it created it: look on the board.'
		);
	});
});

describe('createdTask', () => {
	it.each<[Watched, string | null]>([
		[{ state: 'recorded', task: '42' }, '42'],
		[{ state: 'recorded' }, null],
		[{ state: 'waiting' }, null],
		[{ state: 'unknown' }, null]
	])('names the task %o created: %s', (o, want) => {
		expect(createdTask(o)).toBe(want);
	});
});

describe('afterOutcome', () => {
	it.each<[boolean, Watched, ReturnType<typeof afterOutcome>]>([
		[true, { state: 'recorded', task: '42' }, { open: '42' }],
		[true, { state: 'recorded' }, { clear: true }],
		[true, { state: 'unknown' }, { clear: true }],
		[true, { state: 'refused', unchanged: false, reason: 'unknown-agent' }, { clear: false }],
		[true, { state: 'failed', reason: 'no agent user' }, { clear: false }],
		[false, { state: 'recorded', task: '42' }, { clear: false }],
		[false, { state: 'unknown' }, { clear: false }]
	])('with opens %s, after %o: %o', (opens, o, want) => {
		expect(afterOutcome(opens, o)).toEqual(want);
	});
});

describe('fades', () => {
	it.each<[Watched, boolean]>([
		[{ state: 'recorded' }, true],
		[{ state: 'waiting' }, false],
		[{ state: 'refused', unchanged: false, reason: 'unknown-agent' }, false],
		[{ state: 'failed', reason: 'no agent user' }, false],
		[{ state: 'unknown' }, false]
	])('clears the notice of %o by itself: %s', (o, want) => {
		expect(fades(o)).toBe(want);
	});
});

describe('watchCreate', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('asks until the outcome is decided, a failed read asked again, then stops', async () => {
		vi.useFakeTimers();
		const answers: (Outcome | Error)[] = [{ state: 'waiting' }, new Error('down'), { state: 'refused', unchanged: false, reason: 'x' }];
		const read = vi.fn(async () => {
			const a = answers.shift() ?? { state: 'recorded' };
			if (a instanceof Error) {
				throw a;
			}
			return a;
		});
		const seen: Watched[] = [];
		watchCreate(read, (o) => seen.push(o));
		await vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 3);
		expect(seen).toEqual([{ state: 'refused', unchanged: false, reason: 'x' }]);
		await vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 3);
		expect(read).toHaveBeenCalledTimes(3);
	});

	it('asks nothing while a read is unanswered, and asks again once it is', async () => {
		vi.useFakeTimers();
		let answer: (o: Outcome) => void = () => {};
		const read = vi.fn(
			() =>
				new Promise<Outcome>((resolve) => {
					answer = resolve;
				})
		);
		const seen: Watched[] = [];
		watchCreate(read, (o) => seen.push(o));
		await vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 3);
		expect(read).toHaveBeenCalledTimes(1);
		answer({ state: 'waiting' });
		await vi.advanceTimersByTimeAsync(CREATE_POLL_MS);
		expect(read).toHaveBeenCalledTimes(2);
		answer({ state: 'recorded', task: '7' });
		await vi.advanceTimersByTimeAsync(0);
		expect(seen).toEqual([{ state: 'recorded', task: '7' }]);
	});

	it('gives up as unknown past its limit, and asks nothing once stopped', async () => {
		vi.useFakeTimers();
		const read = vi.fn(async (): Promise<Outcome> => ({ state: 'waiting' }));
		const seen: Watched[] = [];
		watchCreate(read, (o) => seen.push(o));
		await vi.advanceTimersByTimeAsync(CREATE_POLL_LIMIT_MS + CREATE_POLL_MS);
		expect(seen).toEqual([{ state: 'unknown' }]);
		const other = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		const stop = watchCreate(other, (o) => seen.push(o));
		stop();
		await vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 2);
		expect(other).not.toHaveBeenCalled();
		expect(seen).toHaveLength(1);
	});
});
