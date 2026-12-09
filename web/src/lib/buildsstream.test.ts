import { describe, expect, it, vi } from 'vitest';
import { GRAPHQL_PATH, type Fetch } from './api';
import { BUILDS_SUBSCRIPTION, type Builds } from './builds';
import { builds } from './builds.fixture';
import { openBuildsStream, RETRY_MAX_MS, RETRY_MIN_MS, SILENCE_MS, type Connection, type Timer } from './buildsstream';

/** One stream the fake server holds open: the test writes it and ends it. */
class Stream {
	private controller!: ReadableStreamDefaultController<Uint8Array>;
	readonly body = new ReadableStream<Uint8Array>({ start: (c) => (this.controller = c) });
	aborted = false;
	constructor(readonly init: RequestInit) {
		init.signal?.addEventListener('abort', () => {
			this.aborted = true;
			try {
				this.controller.error(new DOMException('aborted', 'AbortError'));
			} catch {
				// Already ended.
			}
		});
	}
	write(text: string): void {
		this.controller.enqueue(new TextEncoder().encode(text));
	}
	next(value: Builds): void {
		this.write(`event: next\ndata: ${JSON.stringify({ data: { builds: value } })}\n\n`);
	}
	complete(): void {
		this.write('event: complete\n\n');
	}
	end(): void {
		this.controller.close();
	}
}

/** A transport opening a Stream per request, or answering what answers holds next. */
function server(...answers: (Response | Error)[]) {
	const streams: Stream[] = [];
	const fetchFn = vi.fn<Fetch>(async (_input, init) => {
		const answer = answers.shift();
		if (answer instanceof Error) {
			throw answer;
		}
		if (answer) {
			return answer;
		}
		const s = new Stream(init);
		streams.push(s);
		return new Response(s.body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
	});
	return { fetchFn, streams };
}

/** A timer the test fires by hand. */
function manualTimer() {
	const pending: { fn: () => void; ms: number; cancelled: boolean }[] = [];
	const timer: Timer = (fn, ms) => {
		const t = { fn, ms, cancelled: false };
		pending.push(t);
		return () => (t.cancelled = true);
	};
	const live = () => pending.filter((t) => !t.cancelled);
	const fire = (ms: number) => {
		const t = live().find((x) => x.ms === ms);
		if (!t) {
			throw new Error(`no timer of ${ms} ms`);
		}
		t.cancelled = true;
		t.fn();
	};
	return { timer, live, fire };
}

function open(fetchFn: Fetch, timer: Timer) {
	const seen: Builds[] = [];
	const connections: Connection[] = [];
	const stop = openBuildsStream(fetchFn, { onbuilds: (b) => seen.push(b), onconnection: (c) => connections.push(c) }, timer);
	return { seen, connections, stop };
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe('openBuildsStream', () => {
	it('posts the subscription for server-sent events and hands each answer on', async () => {
		const { fetchFn, streams } = server();
		const { timer } = manualTimer();
		const { seen, connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		const [input, init] = fetchFn.mock.calls[0];
		expect(input).toBe(GRAPHQL_PATH);
		expect(init.method).toBe('POST');
		expect(init.headers).toEqual({ 'Content-Type': 'application/json', Accept: 'text/event-stream' });
		expect(JSON.parse(init.body as string)).toEqual({ query: BUILDS_SUBSCRIPTION });
		streams[0].write(': ping\n\n');
		streams[0].next(builds());
		streams[0].next(builds({ status: 'DOWN', downSince: '2026-12-09T12:01:00Z' }));
		await vi.waitFor(() => expect(seen).toHaveLength(2));
		expect(seen.map((b) => b.status)).toEqual(['UP', 'DOWN']);
		expect(connections).toEqual([{ state: 'connecting' }, { state: 'open' }]);
	});

	it('reconnects after the minimum wait once a stream that answered ends', async () => {
		const { fetchFn, streams } = server();
		const { timer, fire } = manualTimer();
		const { connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].next(builds());
		streams[0].complete();
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'retrying', error: 'the stream ended', retryInMs: RETRY_MIN_MS }));
		expect(streams[0].aborted).toBe(true);
		fire(RETRY_MIN_MS);
		await vi.waitFor(() => expect(streams).toHaveLength(2));
		expect(connections.slice(-2)).toEqual([{ state: 'connecting' }, { state: 'open' }]);
	});

	it('treats a body ending without complete as an end', async () => {
		const { fetchFn, streams } = server();
		const { timer } = manualTimer();
		const { connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].next(builds());
		streams[0].end();
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'retrying', error: 'the stream ended', retryInMs: RETRY_MIN_MS }));
	});

	it('stops for good once the builds are off', async () => {
		const { fetchFn, streams } = server();
		const { timer, live } = manualTimer();
		const { seen, connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].next(builds({ status: 'OFF', snapshot: null }));
		streams[0].complete();
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'closed' }));
		expect(seen.map((b) => b.status)).toEqual(['OFF']);
		expect(live()).toEqual([]);
	});

	it("waits longer after each failure, up to the maximum, and again the minimum after an answer", async () => {
		const busy = () => new Response(JSON.stringify({ error: 'too many streams' }), { status: 503 });
		const failures = [busy(), new Error('offline'), new Response('<html>', { status: 502 }), busy(), busy(), busy()];
		const { fetchFn, streams } = server(...failures);
		const { timer, fire } = manualTimer();
		const { connections } = open(fetchFn, timer);
		const retries: Connection[] = [];
		let wait = RETRY_MIN_MS;
		for (let i = 0; i < failures.length; i++) {
			await vi.waitFor(() => expect(connections.at(-1)?.state).toBe('retrying'));
			retries.push(connections.at(-1)!);
			fire(wait);
			wait = Math.min(wait * 2, RETRY_MAX_MS);
		}
		expect(retries).toEqual([
			{ state: 'retrying', error: 'too many streams', retryInMs: 1_000 },
			{ state: 'retrying', error: 'Gordon is unreachable', retryInMs: 2_000 },
			{ state: 'retrying', error: 'HTTP 502', retryInMs: 4_000 },
			{ state: 'retrying', error: 'too many streams', retryInMs: 8_000 },
			{ state: 'retrying', error: 'too many streams', retryInMs: 16_000 },
			{ state: 'retrying', error: 'too many streams', retryInMs: RETRY_MAX_MS }
		]);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].next(builds());
		streams[0].complete();
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'retrying', error: 'the stream ended', retryInMs: RETRY_MIN_MS }));
	});

	it('drops the connection on an error answer', async () => {
		const { fetchFn, streams } = server();
		const { timer } = manualTimer();
		const { seen, connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].write(`event: next\ndata: ${JSON.stringify({ errors: [{ message: 'API not configured' }], data: null })}\n\n`);
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'retrying', error: 'API not configured', retryInMs: RETRY_MIN_MS }));
		expect(streams[0].aborted).toBe(true);
		expect(seen).toEqual([]);
	});

	it.each([
		['not json', 'the stream sent an unreadable answer'],
		['{"data":null}', 'the answer has no data'],
		['null', 'the answer has no data'],
		['42', 'the answer has no data']
	])('drops the connection on the answer %s', async (data, error) => {
		const { fetchFn, streams } = server();
		const { timer } = manualTimer();
		const { connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].write(`event: next\ndata: ${data}\n\n`);
		await vi.waitFor(() => expect(connections.at(-1)).toEqual({ state: 'retrying', error, retryInMs: RETRY_MIN_MS }));
	});

	it('drops a stream silent for too long, and keeps one that pings', async () => {
		const { fetchFn, streams } = server();
		const { timer, fire, live } = manualTimer();
		const { connections } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		streams[0].write(': ping\n\n');
		await vi.waitFor(() => expect(live().map((t) => t.ms)).toEqual([SILENCE_MS]));
		expect(connections.at(-1)).toEqual({ state: 'open' });
		fire(SILENCE_MS);
		await vi.waitFor(() =>
			expect(connections.at(-1)).toEqual({ state: 'retrying', error: 'the stream went silent', retryInMs: RETRY_MIN_MS })
		);
		expect(streams[0].aborted).toBe(true);
	});

	it('stops: closes the stream and cancels a planned reconnect', async () => {
		const { fetchFn, streams } = server();
		const { timer, live } = manualTimer();
		const { connections, stop } = open(fetchFn, timer);
		await vi.waitFor(() => expect(streams).toHaveLength(1));
		stop();
		await flush();
		expect(streams[0].aborted).toBe(true);
		expect(connections).toEqual([{ state: 'connecting' }, { state: 'open' }]);
		expect(live()).toEqual([]);

		const failing = server(new Error('offline'));
		const second = open(failing.fetchFn, timer);
		await vi.waitFor(() => expect(second.connections.at(-1)?.state).toBe('retrying'));
		const planned = live();
		expect(planned.map((t) => t.ms)).toEqual([RETRY_MIN_MS]);
		second.stop();
		expect(live()).toEqual([]);
	});
});
