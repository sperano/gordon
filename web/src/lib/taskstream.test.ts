import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeSource } from './taskstream.fake';
import {
	CLOSED,
	cursorOf,
	openTaskStream,
	PROBE_FAILED,
	probeStream,
	RECONNECT_NOTICE_DELAY_MS,
	refusal,
	RETRY_MAX_MS,
	RETRY_MIN_MS,
	streamURL,
	type StreamHandlers
} from './taskstream';

function recorder() {
	const calls: [string, unknown][] = [];
	const handlers: StreamHandlers = {
		task: (t) => calls.push(['task', t]),
		entry: (e) => calls.push(['entry', e]),
		run: (h) => calls.push(['run', h]),
		runEvent: (m) => calls.push(['runEvent', m]),
		draft: (d) => calls.push(['draft', d]),
		plan: (p) => calls.push(['plan', p]),
		gone: () => calls.push(['gone', null]),
		status: (s) => calls.push(['status', s])
	};
	return { calls, handlers };
}

/** A refusal status the retry backoff keeps retrying. */
const SLOTS_FULL = 503;

/** Opens a stream whose probes stay pending until the test answers them. */
function opened(cursor = '') {
	const { calls, handlers } = recorder();
	const sources: FakeSource[] = [];
	const at = { cursor };
	const probes: { url: string; answer: (status: number) => void }[] = [];
	const close = openTaskStream(
		'7',
		() => at.cursor,
		handlers,
		(url) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		(url) => new Promise<number>((answer) => probes.push({ url, answer }))
	);
	return { calls, source: sources[0], sources, at, close, probes };
}

/** Has the browser give source up, as it does on a refusal. */
function giveUp(source: FakeSource) {
	source.readyState = CLOSED;
	source.onerror?.(new Event('error'));
}

describe('streamURL', () => {
	it('resumes after the cursor, encoded', () => {
		expect(streamURL('7', '')).toBe('/api/tasks/7/events');
		expect(streamURL('7', '12,ab:3')).toBe('/api/tasks/7/events?after=12%2Cab%3A3');
	});
});

describe('cursorOf', () => {
	it('is the entry alone without runs, nothing before the first', () => {
		expect(cursorOf(0, new Map())).toBe('');
		expect(cursorOf(12, new Map())).toBe('12');
	});

	it('names each followed run at its position, by Task UID', () => {
		expect(cursorOf(12, new Map([['cd', 0], ['ab', 3]]))).toBe('12,ab:3,cd:0');
		expect(cursorOf(0, new Map([['ab', 3]]))).toBe('0,ab:3');
	});
});

describe('openTaskStream', () => {
	it('hands each event to its handler', () => {
		const { calls, source } = opened('5');
		expect(source.url).toBe('/api/tasks/7/events?after=5');
		source.onopen?.(new Event('open'));
		source.emit('task', '{"id":"7"}');
		source.emit('entry', '{"id":"6"}');
		source.emit('run', '{"taskUid":"aa"}');
		source.emit('run-event', '{"taskUid":"aa","pos":"3","event":{"id":"e"}}');
		source.emit('draft', '{"key":"ask/s/7/k","body":"Fir"}');
		source.emit('plan', '{"latest":2,"approved":0,"applied":false,"planningState":"plan_ready","planningAt":null}');
		expect(calls).toEqual([
			['status', 'connecting'],
			['status', 'open'],
			['task', { id: '7' }],
			['entry', { id: '6' }],
			['run', { taskUid: 'aa' }],
			['runEvent', { taskUid: 'aa', pos: '3', event: { id: 'e' } }],
			['draft', { key: 'ask/s/7/k', body: 'Fir' }],
			['plan', { latest: 2, approved: 0, applied: false, planningState: 'plan_ready', planningAt: null }]
		]);
	});

	it('skips an event it cannot read', () => {
		const { calls, source } = opened();
		source.emit('entry', '{');
		expect(calls).toEqual([['status', 'connecting']]);
	});

	describe('interruptions', () => {
		beforeEach(() => {
			vi.useFakeTimers();
		});
		afterEach(() => {
			vi.useRealTimers();
		});

		it('reports a retry that has not reopened once the delay passes, then a stream given up on as disconnected', () => {
			const { calls, source } = opened();
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS - 1);
			expect(calls.slice(1)).toEqual([]);
			vi.advanceTimersByTime(1);
			giveUp(source);
			expect(calls.slice(1)).toEqual([
				['status', 'reconnecting'],
				['status', 'disconnected']
			]);
		});

		it('hides an interruption that reopens within the delay', () => {
			const { calls, source } = opened();
			source.onopen?.(new Event('open'));
			source.onerror?.(new Event('error'));
			source.onerror?.(new Event('error'));
			source.onopen?.(new Event('open'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'open'],
				['status', 'open']
			]);
		});

		it('reports repeated failed retries once, timed from the first', () => {
			const { calls, source } = opened();
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS - 1);
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls.slice(1)).toEqual([['status', 'reconnecting']]);
		});

		it('reports a stream given up on as disconnected at once, without a later reconnecting', () => {
			const { calls, source } = opened();
			source.onerror?.(new Event('error'));
			giveUp(source);
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls.slice(1)).toEqual([['status', 'disconnected']]);
		});

		it('reports nothing once the page closes the stream during a retry', () => {
			const { calls, source, close } = opened();
			source.onerror?.(new Event('error'));
			close();
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls.slice(1)).toEqual([]);
		});

		it('skips the planned reconnect but reports a retry that also fails after the delay', () => {
			const { calls, source } = opened();
			source.onopen?.(new Event('open'));
			source.emit('reconnect', {});
			source.onerror?.(new Event('error'));
			expect(vi.getTimerCount()).toBe(0);
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'open'],
				['status', 'reconnecting']
			]);
		});

		it('reports a planned reconnect that the browser cannot retry as disconnected', () => {
			const { calls, source } = opened();
			source.emit('reconnect', {});
			giveUp(source);
			expect(calls.slice(1)).toEqual([['status', 'disconnected']]);
		});

		it('reports a later interruption after a planned reconnect succeeds', () => {
			const { calls, source } = opened();
			source.onopen?.(new Event('open'));
			source.emit('reconnect', {});
			source.onopen?.(new Event('open'));
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'open'],
				['status', 'open'],
				['status', 'reconnecting']
			]);
		});
	});

	describe('a stream given up on', () => {
		beforeEach(() => {
			vi.useFakeTimers();
		});
		afterEach(() => {
			vi.useRealTimers();
		});

		it('is closed and opened again from the current cursor after RETRY_MIN_MS, disconnected until it opens', () => {
			const { calls, source, sources, at } = opened('5');
			giveUp(source);
			expect(source.closed).toBe(true);
			at.cursor = '9,ab:2';
			vi.advanceTimersByTime(RETRY_MIN_MS - 1);
			expect(sources).toHaveLength(1);
			vi.advanceTimersByTime(1);
			expect(sources.map((s) => s.url)).toEqual(['/api/tasks/7/events?after=5', '/api/tasks/7/events?after=9%2Cab%3A2']);
			sources[1].onopen?.(new Event('open'));
			sources[1].emit('entry', '{"id":"10"}');
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected'],
				['status', 'open'],
				['entry', { id: '10' }]
			]);
		});

		it('is retried after a wait that doubles up to RETRY_MAX_MS while every retry is refused', () => {
			const { sources } = opened();
			const waits: number[] = [];
			for (let i = 0; i < 6; i++) {
				giveUp(sources[sources.length - 1]);
				const before = sources.length;
				let waited = 0;
				for (let step = 0; step < RETRY_MAX_MS / RETRY_MIN_MS && sources.length === before; step++) {
					vi.advanceTimersByTime(RETRY_MIN_MS);
					waited += RETRY_MIN_MS;
				}
				expect(sources.length, `retry ${i} opened within RETRY_MAX_MS`).toBe(before + 1);
				waits.push(waited);
			}
			expect(waits).toEqual([RETRY_MIN_MS, 2 * RETRY_MIN_MS, 4 * RETRY_MIN_MS, 8 * RETRY_MIN_MS, RETRY_MAX_MS, RETRY_MAX_MS]);
		});

		it('waits RETRY_MIN_MS again once a retry opened', () => {
			const { sources } = opened();
			giveUp(sources[0]);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			giveUp(sources[1]);
			vi.advanceTimersByTime(2 * RETRY_MIN_MS);
			sources[2].onopen?.(new Event('open'));
			giveUp(sources[2]);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			expect(sources).toHaveLength(4);
		});

		it('ignores what the stream it gave up on sends later', () => {
			const { calls, source, sources } = opened();
			giveUp(source);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			source.emit('entry', '{"id":"9"}');
			source.onopen?.(new Event('open'));
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(sources).toHaveLength(2);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected']
			]);
		});

		it('is not opened again once the page closes the stream', () => {
			const { calls, sources, close } = opened();
			giveUp(sources[0]);
			close();
			vi.advanceTimersByTime(RETRY_MAX_MS);
			expect(sources).toHaveLength(1);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected']
			]);
		});

		it('closes the retried stream when the page closes it', () => {
			const { sources, close } = opened();
			giveUp(sources[0]);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			close();
			expect(sources[1].closed).toBe(true);
		});
	});

	describe('the probe of a refusal', () => {
		beforeEach(() => {
			vi.useFakeTimers();
		});
		afterEach(() => {
			vi.useRealTimers();
		});

		it("asks the refused stream's own address", () => {
			const { source, probes } = opened('5');
			giveUp(source);
			expect(probes.map((p) => p.url)).toEqual(['/api/tasks/7/events?after=5']);
		});

		it('closes the stream as gone on a 404, and opens no other', async () => {
			const { calls, source, sources, probes } = opened();
			giveUp(source);
			probes[0].answer(404);
			await vi.advanceTimersByTimeAsync(RETRY_MAX_MS);
			expect(sources).toHaveLength(1);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected'],
				['gone', null],
				['status', 'closed']
			]);
		});

		it('closes a retry already opened when the 404 comes after it', async () => {
			const { calls, sources, probes } = opened();
			giveUp(sources[0]);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			probes[0].answer(404);
			await vi.advanceTimersByTimeAsync(0);
			expect(sources[1].closed).toBe(true);
			expect(calls.slice(-2)).toEqual([
				['gone', null],
				['status', 'closed']
			]);
		});

		it('stops on a refusal a retry cannot lift, without calling the task gone', async () => {
			const { calls, source, sources, probes } = opened();
			giveUp(source);
			probes[0].answer(401);
			await vi.advanceTimersByTimeAsync(RETRY_MAX_MS);
			expect(sources).toHaveLength(1);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected'],
				['status', 'closed']
			]);
		});

		it('keeps retrying on a refusal a retry can lift', async () => {
			const { calls, source, sources, probes } = opened();
			giveUp(source);
			probes[0].answer(SLOTS_FULL);
			await vi.advanceTimersByTimeAsync(RETRY_MIN_MS);
			expect(sources).toHaveLength(2);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected']
			]);
		});

		it('is ignored once a stream opened since the refusal', async () => {
			const { calls, sources, probes } = opened();
			giveUp(sources[0]);
			vi.advanceTimersByTime(RETRY_MIN_MS);
			sources[1].onopen?.(new Event('open'));
			probes[0].answer(404);
			await vi.advanceTimersByTimeAsync(0);
			expect(sources[1].closed).toBe(false);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected'],
				['status', 'open']
			]);
		});

		it('is ignored once the page closed the stream', async () => {
			const { calls, source, probes, close } = opened();
			giveUp(source);
			close();
			probes[0].answer(404);
			await vi.advanceTimersByTimeAsync(0);
			expect(calls).toEqual([
				['status', 'connecting'],
				['status', 'disconnected']
			]);
		});
	});

	it('closes on gone and reports it', () => {
		const { calls, source } = opened();
		source.emit('gone', '{"error":"no such task"}');
		source.emit('entry', '{"id":"9"}');
		expect(source.closed).toBe(true);
		expect(calls.slice(1)).toEqual([
			['gone', null],
			['status', 'closed']
		]);
	});

	it('hands nothing on once closed', () => {
		const { calls, source, close } = opened();
		close();
		source.emit('entry', '{"id":"9"}');
		source.onerror?.(new Event('error'));
		expect(source.closed).toBe(true);
		expect(calls).toEqual([['status', 'connecting']]);
	});
});

describe('refusal', () => {
	it.each([
		[404, 'gone'],
		[400, 'stopped'],
		[401, 'stopped'],
		[403, 'stopped'],
		[499, 'stopped'],
		[408, 'retry'],
		[429, 'retry'],
		[500, 'retry'],
		[502, 'retry'],
		[SLOTS_FULL, 'retry'],
		[200, 'retry'],
		[PROBE_FAILED, 'retry']
	])('reads %i as %s', (status, want) => {
		expect(refusal(status)).toBe(want);
	});
});

describe('probeStream', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it("returns the answer's status and drops the request", async () => {
		let signal: AbortSignal | undefined;
		let accept: string | undefined;
		vi.stubGlobal(
			'fetch',
			vi.fn(async (_url: string, init: RequestInit) => {
				signal = init.signal ?? undefined;
				accept = new Headers(init.headers).get('Accept') ?? undefined;
				return new Response(null, { status: 404 });
			})
		);
		expect(await probeStream('/api/tasks/7/events')).toBe(404);
		expect(fetch).toHaveBeenCalledWith('/api/tasks/7/events', expect.anything());
		expect(accept).toBe('text/event-stream');
		expect(signal?.aborted).toBe(true);
	});

	it('returns PROBE_FAILED when no answer came', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () => {
				throw new TypeError('network');
			})
		);
		expect(await probeStream('/api/tasks/7/events')).toBe(PROBE_FAILED);
	});
});
