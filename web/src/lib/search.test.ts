import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { fitsSearch, MAX_SEARCH_BYTES, queryOf, searchHref, searchTasks } from './search';

// One more than the 50 tasks the page shows, pinned here rather than read from
// search.ts so a page asking for only 50 fails.
const WIRE_LIMIT = 51;

describe('searchHref', () => {
	it.each([
		['', '/search'],
		['  ', '/search'],
		[' a b ', '/search?q=a+b'],
		['#12', '/search?q=%2312'],
		['é&x', '/search?q=%C3%A9%26x']
	])('addresses %j as %s', (query, href) => {
		expect(searchHref(query)).toBe(href);
	});
});

describe('queryOf', () => {
	it.each([
		['', ''],
		['?q=a+b', 'a b'],
		['?x=1&q=%2312', '#12'],
		['?q=', ''],
		['?x=1', '']
	])('reads %j as %j', (search, query) => {
		expect(queryOf(search)).toBe(query);
	});

	it('reads back what searchHref writes', () => {
		const href = searchHref('é & #3');
		expect(queryOf(href.slice(href.indexOf('?')))).toBe('é & #3');
	});
});

describe('fitsSearch', () => {
	it('counts bytes, not characters, after trimming', () => {
		expect(fitsSearch('a'.repeat(MAX_SEARCH_BYTES))).toBe(true);
		expect(fitsSearch(` ${'a'.repeat(MAX_SEARCH_BYTES)} `)).toBe(true);
		expect(fitsSearch('a'.repeat(MAX_SEARCH_BYTES + 1))).toBe(false);
		expect(fitsSearch('é'.repeat(MAX_SEARCH_BYTES / 2))).toBe(true);
		expect(fitsSearch('é'.repeat(MAX_SEARCH_BYTES / 2 + 1))).toBe(false);
	});
});

describe('searchTasks', () => {
	it('sends the trimmed query with the limit and answers the tasks', async () => {
		const sent: Record<string, unknown>[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			sent.push(JSON.parse(init.body as string).variables);
			return new Response(JSON.stringify({ data: { searchTasks: [{ id: '3' }] } }), { status: 200 });
		};
		expect(await searchTasks(fetchFn, '  box ')).toEqual([{ id: '3' }]);
		expect(sent).toEqual([{ query: 'box', limit: WIRE_LIMIT }]);
	});

	it('throws the API error', async () => {
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ errors: [{ message: 'query must be at most 200 bytes' }] }), { status: 200 });
		await expect(searchTasks(fetchFn, 'x')).rejects.toThrow('query must be at most 200 bytes');
	});
});
