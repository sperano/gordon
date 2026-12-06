import { describe, expect, it } from 'vitest';
import { ApiError, graphql, GRAPHQL_PATH, type Fetch } from './api';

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
});
