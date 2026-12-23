import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { recordPageView } from './pageviews';

describe('recordPageView', () => {
	it('sends the route pattern alone as recordPageView', async () => {
		const requests: unknown[] = [];
		const fetchFn: Fetch = async (input, init) => {
			requests.push([input, init.method, JSON.parse(init.body as string)]);
			return new Response(JSON.stringify({ data: { recordPageView: true } }), { status: 200 });
		};
		await recordPageView(fetchFn, '/tasks/:id/graph');
		expect(requests).toEqual([
			[
				'/api/graphql',
				'POST',
				{
					query: 'mutation RecordPageView($route: String!) {\n  recordPageView(route: $route)\n}',
					variables: { route: '/tasks/:id/graph' }
				}
			]
		]);
	});

	const refusal: Fetch = async () =>
		new Response(JSON.stringify({ errors: [{ message: 'unknown route' }] }), { status: 200 });
	const httpError: Fetch = async () => new Response('', { status: 401 });
	const offline: Fetch = async () => {
		throw new TypeError('offline');
	};
	it.each([
		['a refusal', refusal],
		['an HTTP error', httpError],
		['no answer', offline]
	])('drops %s without throwing', async (_name, fetchFn) => {
		await expect(recordPageView(fetchFn, '/inbox')).resolves.toBeUndefined();
	});
});
