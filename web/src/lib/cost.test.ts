import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { costHref, formatCost, loadCost, noteText, type CostStatus } from './cost';

describe('formatCost', () => {
	it.each([
		['0.4182', 'COMPLETE', '$0.42'],
		['0.415', 'COMPLETE', '$0.42'],
		['0.4149', 'COMPLETE', '$0.41'],
		['0.995', 'COMPLETE', '$1.00'],
		['1234.5', 'COMPLETE', '$1,234.50'],
		['7', 'COMPLETE', '$7.00'],
		['0', 'COMPLETE', '$0.00'],
		['0.004', 'COMPLETE', 'under $0.01'],
		['0.4189', 'PARTIAL', 'at least $0.41'],
		['0.009', 'PARTIAL', 'more than $0.00'],
		['0', 'PARTIAL', 'at least $0.00'],
		['0.42', 'UNKNOWN', 'unknown'],
		[null, 'COMPLETE', 'unknown'],
		['1e3', 'COMPLETE', 'unknown']
	] as [string | null, CostStatus, string][])('writes %s (%s) as %s', (cost, status, text) => {
		expect(formatCost(cost, status)).toBe(text);
	});
});

it('words the notes, keeping an unknown one as sent', () => {
	expect(noteText('cost-not-reported')).toBe('the runner reported no cost');
	expect(noteText('in-progress')).toBe('still running: more usage may come');
	expect(noteText('no-usage-reported')).toBe('an attempt reported no usage');
	expect(noteText('events-dropped')).toBe('some usage events were dropped: a lower bound');
	expect(noteText('new-note')).toBe('new-note');
});

it('reads the cost query, null for no such task', async () => {
	const bodies: { query: string; variables: unknown }[] = [];
	const answers = [{ task: { id: '7', title: 'x' } }, { task: null }];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data: answers.shift() }), { status: 200 });
	};
	expect((await loadCost(fetchFn, '7'))?.id).toBe('7');
	expect(await loadCost(fetchFn, '8')).toBeNull();
	expect(bodies.map((b) => b.variables)).toEqual([{ id: '7' }, { id: '8' }]);
	// Every field the cost page reads, written out here rather than taken from COST_QUERY.
	const tokens = 'tokens { input output cacheRead cacheWrite reasoning }';
	const want = `query TaskCost($id: ID!) { task(id: $id) { id vikunjaId project title status cost {
		status costUSD omittedRuns ${tokens}
		runs { taskUid runName runner final status costUSD notes createdAt ${tokens}
			attempts { id status costUSD source ${tokens} } } } } }`;
	const words = (q: string) => q.replace(/\s+/g, ' ').replace(/\s*([{}])\s*/g, '$1').trim();
	expect(bodies.map((b) => words(b.query))).toEqual([words(want), words(want)]);
});

it('links the cost tab', () => {
	expect(costHref('12')).toBe('/tasks/12/cost');
});
