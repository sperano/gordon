import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeSource } from './taskstream.fake';
import {
	CLOSED,
	cursorOf,
	openTaskStream,
	RECONNECT_NOTICE_DELAY_MS,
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
		gone: () => calls.push(['gone', null]),
		status: (s) => calls.push(['status', s])
	};
	return { calls, handlers };
}

function opened(cursor = '') {
	const { calls, handlers } = recorder();
	let source!: FakeSource;
	const close = openTaskStream('7', cursor, handlers, (url) => (source = new FakeSource(url)));
	return { calls, source, close };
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
		expect(calls).toEqual([
			['status', 'connecting'],
			['status', 'open'],
			['task', { id: '7' }],
			['entry', { id: '6' }],
			['run', { taskUid: 'aa' }],
			['runEvent', { taskUid: 'aa', pos: '3', event: { id: 'e' } }]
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

		it('reports a retry that has not reopened once the delay passes, then a stream given up on as closed', () => {
			const { calls, source } = opened();
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS - 1);
			expect(calls.slice(1)).toEqual([]);
			vi.advanceTimersByTime(1);
			source.readyState = CLOSED;
			source.onerror?.(new Event('error'));
			expect(calls.slice(1)).toEqual([
				['status', 'reconnecting'],
				['status', 'closed']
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

		it('reports a stream given up on as closed at once, without a later reconnecting', () => {
			const { calls, source } = opened();
			source.onerror?.(new Event('error'));
			source.readyState = CLOSED;
			source.onerror?.(new Event('error'));
			vi.advanceTimersByTime(RECONNECT_NOTICE_DELAY_MS);
			expect(calls.slice(1)).toEqual([['status', 'closed']]);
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

		it('reports a planned reconnect that the browser cannot retry as closed', () => {
			const { calls, source } = opened();
			source.emit('reconnect', {});
			source.readyState = CLOSED;
			source.onerror?.(new Event('error'));
			expect(calls.slice(1)).toEqual([['status', 'closed']]);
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
