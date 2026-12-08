import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, graphql, GRAPHQL_PATH, READ_TIMEOUT_MS, refusedForSure, TIMEOUT_MESSAGE, type Fetch } from './api';

function answering(status: number, body: string): { fetchFn: Fetch; calls: [string, RequestInit][] } {
	const calls: [string, RequestInit][] = [];
	const fetchFn: Fetch = async (input, init) => {
		calls.push([input, init]);
		return new Response(body, { status, headers: { 'Content-Type': 'application/json' } });
	};
	return { fetchFn, calls };
}

async function failure(p: Promise<unknown>): Promise<ApiError> {
	try {
		await p;
	} catch (e) {
		expect(e).toBeInstanceOf(ApiError);
		return e as ApiError;
	}
	throw new Error('resolved');
}

describe('graphql', () => {
	it('posts the query and variables as JSON and returns the data', async () => {
		const { fetchFn, calls } = answering(200, '{"data":{"projects":["gordon"]}}');
		const data = await graphql<{ projects: string[] }>(fetchFn, 'query { projects }', { a: 1 });
		expect(data).toEqual({ projects: ['gordon'] });
		expect(calls).toHaveLength(1);
		const [path, init] = calls[0];
		expect(path).toBe(GRAPHQL_PATH);
		expect(init.method).toBe('POST');
		expect(init.headers).toEqual({ 'Content-Type': 'application/json', Accept: 'application/json' });
		expect(JSON.parse(init.body as string)).toEqual({ query: 'query { projects }', variables: { a: 1 } });
	});

	it('joins the GraphQL errors', async () => {
		const { fetchFn } = answering(200, '{"errors":[{"message":"database unavailable"},{"message":"bad id"}],"data":null}');
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('database unavailable; bad id');
	});

	it('marks a GraphQL refusal as certain, and a database failure or no answer as not', async () => {
		const refused = await failure(graphql(answering(200, '{"errors":[{"message":"bad command: x"}],"data":null}').fetchFn, 'q'));
		expect([refused.refused, refusedForSure(refused)]).toEqual([true, true]);
		const database = await failure(
			graphql(answering(200, '{"errors":[{"message":"bad id"},{"message":"database unavailable"}],"data":null}').fetchFn, 'q')
		);
		expect(refusedForSure(database)).toBe(false);
		expect(refusedForSure(await failure(graphql(answering(503, '{"error":"API not configured"}').fetchFn, 'q')))).toBe(false);
		expect(refusedForSure(new Error('bad command: x'))).toBe(false);
	});

	it('never marks an HTTP error as refused, whatever GraphQL errors its body holds', async () => {
		const error = await failure(graphql(answering(502, '{"errors":[{"message":"bad command: x"}],"data":null}').fetchFn, 'q'));
		expect(error.message).toBe('bad command: x');
		expect([error.refused, refusedForSure(error)]).toEqual([false, false]);
	});

	it("reports the API's error body on an HTTP error", async () => {
		const { fetchFn } = answering(503, '{"error":"API not configured"}');
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('API not configured');
	});

	it('reports the status when the error body is not JSON', async () => {
		const { fetchFn } = answering(502, '<html>bad gateway</html>');
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('HTTP 502');
	});

	it('refuses an answer without data', async () => {
		const { fetchFn } = answering(200, '{"data":null}');
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('the answer has no data');
	});

	it('reports a network failure as unreachable', async () => {
		const fetchFn: Fetch = async () => {
			throw new TypeError('Failed to fetch');
		};
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('Gordon is unreachable');
	});

	it('passes an abort signal that is not yet aborted', async () => {
		const { fetchFn, calls } = answering(200, '{"data":{}}');
		await graphql(fetchFn, 'q');
		expect(calls[0][1].signal?.aborted).toBe(false);
	});
});

/** A rejection of p, observed at once so an early settle is not reported
 * as unhandled. */
function settled(p: Promise<unknown>): { result: () => unknown } {
	let outcome: unknown = 'pending';
	p.then(
		() => (outcome = 'resolved'),
		(e) => (outcome = e)
	);
	return { result: () => outcome };
}

describe('graphql timeout', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	it('abandons a request that never answers after READ_TIMEOUT_MS', async () => {
		vi.useFakeTimers();
		const fetchFn: Fetch = (_input, init) =>
			new Promise((_resolve, reject) => {
				init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
			});
		const read = settled(graphql(fetchFn, 'q'));
		await vi.advanceTimersByTimeAsync(READ_TIMEOUT_MS - 1);
		expect(read.result()).toBe('pending');
		await vi.advanceTimersByTimeAsync(1);
		const err = read.result();
		expect(err).toBeInstanceOf(ApiError);
		expect((err as ApiError).message).toBe(TIMEOUT_MESSAGE);
	});

	it('abandons an answer whose body stalls', async () => {
		vi.useFakeTimers();
		const fetchFn: Fetch = async (_input, init) => {
			const body = new ReadableStream({
				start(controller) {
					init.signal?.addEventListener('abort', () => controller.error(new DOMException('aborted', 'AbortError')));
				}
			});
			return new Response(body, { status: 200 });
		};
		const read = settled(graphql(fetchFn, 'q'));
		await vi.advanceTimersByTimeAsync(READ_TIMEOUT_MS);
		const err = read.result();
		expect(err).toBeInstanceOf(ApiError);
		expect((err as ApiError).message).toBe(TIMEOUT_MESSAGE);
	});

	it('clears its timer once the read is done', async () => {
		vi.useFakeTimers();
		const { fetchFn } = answering(200, '{"data":{}}');
		await graphql(fetchFn, 'q');
		expect(vi.getTimerCount()).toBe(0);
	});

	it('clears its timer when the request fails', async () => {
		vi.useFakeTimers();
		const fetchFn: Fetch = async () => {
			throw new TypeError('Failed to fetch');
		};
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('Gordon is unreachable');
		expect(vi.getTimerCount()).toBe(0);
	});

	it('clears its timer on an HTTP error', async () => {
		vi.useFakeTimers();
		const { fetchFn } = answering(503, '{"error":"API not configured"}');
		expect((await failure(graphql(fetchFn, 'q'))).message).toBe('API not configured');
		expect(vi.getTimerCount()).toBe(0);
	});
});
