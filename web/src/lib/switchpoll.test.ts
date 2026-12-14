import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { GlobalChat } from './globalchat';
import { CODEX, globalChat, session } from './globalchat.fixture';
import { pollSwitch, SessionReads } from './switchpoll';

const POLL_MS = 1_000;
const LIMIT_MS = 3_000;

/** A read the test answers by hand. */
function deferred() {
	let resolve!: (c: GlobalChat) => void;
	let reject!: (e: unknown) => void;
	const promise = new Promise<GlobalChat>((res, rej) => {
		resolve = res;
		reject = rej;
	});
	return { promise, resolve, reject };
}

function recorder() {
	const applied: GlobalChat[] = [];
	const failed: unknown[] = [];
	const reads = new SessionReads(
		(c) => applied.push(c),
		(e) => failed.push(e)
	);
	return { reads, applied, failed };
}

const SWITCHING = globalChat({
	session: session({ chosen: CODEX, switching: true })
});
const DONE = globalChat({
	session: session({ chosen: CODEX, running: CODEX })
});

describe('SessionReads', () => {
	it('drops an answer older than the last one applied', async () => {
		const { reads, applied } = recorder();
		const older = deferred();
		const first = reads.run(() => older.promise);
		await reads.run(async () => DONE);
		older.resolve(SWITCHING);
		await first;
		expect(applied).toEqual([DONE]);
	});

	it('drops a failure older than the last answer applied, and reports a newer one to the fail given', async () => {
		const { reads, applied, failed } = recorder();
		const older = deferred();
		const first = reads.run(() => older.promise);
		await reads.run(async () => DONE);
		older.reject(new Error('stale'));
		await first;
		expect(failed).toEqual([]);
		const own: unknown[] = [];
		await reads.run(
			() => Promise.reject(new Error('switch refused')),
			(e) => own.push(e)
		);
		expect(own).toEqual([new Error('switch refused')]);
		expect(failed).toEqual([]);
		expect(applied).toEqual([DONE]);
	});

	it('is busy while a read has not answered', async () => {
		const { reads } = recorder();
		const pending = deferred();
		const run = reads.run(() => pending.promise);
		expect(reads.busy).toBe(true);
		pending.resolve(DONE);
		await run;
		expect(reads.busy).toBe(false);
	});
});

describe('pollSwitch', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});
	afterEach(() => {
		vi.useRealTimers();
		vi.restoreAllMocks();
	});

	it('skips a tick while the last read has not answered', async () => {
		const { reads } = recorder();
		const pending = deferred();
		const read = vi.fn(() => pending.promise);
		const stop = pollSwitch(reads, read, POLL_MS, LIMIT_MS);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(read).toHaveBeenCalledTimes(1);
		pending.resolve(SWITCHING);
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(read).toHaveBeenCalledTimes(2);
		stop();
	});

	it('reads nothing while the tab is hidden, and reads again once it is visible', async () => {
		const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
		const { reads } = recorder();
		const read = vi.fn(async () => SWITCHING);
		const stop = pollSwitch(reads, read, POLL_MS, LIMIT_MS);
		await vi.advanceTimersByTimeAsync(2 * POLL_MS);
		expect(read).not.toHaveBeenCalled();
		visibility.mockReturnValue('visible');
		await vi.advanceTimersByTimeAsync(POLL_MS);
		expect(read).toHaveBeenCalledTimes(1);
		stop();
	});

	it('gives up once the limit passed', async () => {
		const { reads } = recorder();
		const read = vi.fn(async () => SWITCHING);
		pollSwitch(reads, read, POLL_MS, LIMIT_MS);
		await vi.advanceTimersByTimeAsync(LIMIT_MS);
		expect(read).toHaveBeenCalledTimes(3);
		await vi.advanceTimersByTimeAsync(5 * POLL_MS);
		expect(read).toHaveBeenCalledTimes(3);
	});

	it('reads no more once stopped', async () => {
		const { reads } = recorder();
		const read = vi.fn(async () => SWITCHING);
		const stop = pollSwitch(reads, read, POLL_MS, LIMIT_MS);
		stop();
		await vi.advanceTimersByTimeAsync(2 * POLL_MS);
		expect(read).not.toHaveBeenCalled();
	});
});
