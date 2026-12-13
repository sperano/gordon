import { act, render, screen, within } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import CostPage from './CostPage.svelte';
import type { CostPageData, RunCost, Tokens } from './cost';

const T = (input: number, output = 0): Tokens => ({ input, output, cacheRead: 0, cacheWrite: 0, reasoning: 0 });

function run(over: Partial<RunCost>): RunCost {
	return {
		taskUid: 'aa',
		runName: 'vik-1001-impl',
		runner: 'claude-code',
		final: true,
		status: 'COMPLETE',
		costUSD: '0.4182',
		notes: [],
		createdAt: '2026-12-06T12:00:00Z',
		tokens: T(18, 202),
		attempts: [{ id: 'a1', status: 'COMPLETE', costUSD: '0.4182', source: 'session', tokens: T(18, 202) }],
		...over
	};
}

function data(over: Partial<CostPageData['cost']> = {}): CostPageData {
	return {
		id: '1',
		vikunjaId: 1001,
		project: 'gordon',
		title: 'Add retry',
		status: 'REVIEW',
		cost: {
			status: 'PARTIAL',
			costUSD: '0.4182',
			omittedRuns: 0,
			tokens: T(4114, 202),
			runs: [
				run({}),
				run({
					taskUid: 'bb',
					runName: 'vik-1001-fu',
					runner: 'codex',
					final: false,
					status: 'UNKNOWN',
					costUSD: null,
					notes: ['in-progress', 'cost-not-reported'],
					tokens: T(4096),
					attempts: [
						{ id: 'b1', status: 'UNKNOWN', costUSD: null, source: 'session', tokens: T(4096) },
						{ id: 'b2', status: 'UNKNOWN', costUSD: null, source: '', tokens: T(0) }
					]
				})
			],
			...over
		}
	};
}

function loader(...answers: (CostPageData | null | Error)[]) {
	return vi.fn(async () => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

/** A row's cells as text, a run's notes left out (notes reads them). */
function cells(row: HTMLElement): string[] {
	return [...row.querySelectorAll('th, td')].map((c) => {
		const copy = c.cloneNode(true) as HTMLElement;
		copy.querySelector('.notes')?.remove();
		return copy.textContent?.replace(/\s+/g, ' ').trim() ?? '';
	});
}

function notes(table: HTMLElement): string[][] {
	return [...table.querySelectorAll('tbody tr')].map((r) => [...r.querySelectorAll('.notes li')].map((li) => li.textContent ?? ''));
}

/** Three hours after the fixture's runs were created. */
const NOW = Date.parse('2026-12-06T15:00:00Z');
const DAY_MS = 24 * 60 * 60 * 1000;

afterEach(() => {
	vi.useRealTimers();
	document.title = '';
});

it('shows the total, each run with its notes, the attempts of a run with several, and the tabs', async () => {
	const onproject = vi.fn();
	render(CostPage, { now: () => NOW, id: '1', load: loader(data()), onproject });
	await settle();
	expect(onproject).toHaveBeenCalledWith('gordon');
	expect(screen.getByRole('link', { name: 'Cost' }).getAttribute('aria-current')).toBe('page');
	expect(screen.getByText(/for 2 runs/).textContent?.replace(/\s+/g, ' ')).toBe('at least $0.41 for 2 runs');
	const table = screen.getByRole('table');
	expect([...table.querySelectorAll('tr')].map((r) => cells(r as HTMLElement))).toEqual([
		['Run', 'Cost', 'Input', 'Output', 'Cache read', 'Cache write', 'Reasoning'],
		['vik-1001-impl (claude-code) 3h ago', '$0.42', '18', '202', '0', '0', '0'],
		['vik-1001-fu (codex) 3h ago', 'unknown', '4,096', '0', '0', '0', '0'],
		['attempt b1', 'unknown', '4,096', '0', '0', '0', '0'],
		['attempt b2', 'unknown', '0', '0', '0', '0', '0'],
		['Total', 'at least $0.41', '4,114', '202', '0', '0', '0']
	]);
	expect(notes(table)).toEqual([[], ['still running: more usage may come', 'the runner reported no cost'], [], []]);
	expect(screen.queryByRole('note')).toBeNull();
	expect(document.title).toBe('Add retry · cost · gordon');
});

it.each([
	[3, '3 older runs are left out: the total is a lower bound.'],
	[1, '1 older run is left out: the total is a lower bound.']
])('says when %i older runs are left out', async (omittedRuns, text) => {
	render(CostPage, { now: () => NOW, id: '1', load: loader(data({ omittedRuns })) });
	await settle();
	expect(screen.getByRole('note').textContent?.trim()).toBe(text);
});

it('counts a single run in the singular', async () => {
	render(CostPage, { now: () => NOW, id: '1', load: loader(data({ runs: [run({})], status: 'COMPLETE' })) });
	await settle();
	expect(screen.getByText(/for 1 run/).textContent?.replace(/\s+/g, ' ')).toBe('$0.42 for 1 run');
	expect(screen.getAllByRole('row')).toHaveLength(3);
});

it('says when no run is stored, and when there is no task', async () => {
	render(CostPage, { now: () => NOW, id: '1', load: loader(data({ runs: [], status: 'UNKNOWN', costUSD: null })) });
	await settle();
	expect(screen.getByText('No run output is stored for this task.')).toBeTruthy();
	expect(screen.getByText(/for 0 runs/).textContent?.replace(/\s+/g, ' ')).toBe('unknown for 0 runs');
	expect(screen.queryByRole('table')).toBeNull();
});

it('says no task has the id', async () => {
	render(CostPage, { now: () => NOW, id: '9', load: loader(null) });
	await settle();
	expect(screen.getByText('No task has this id.')).toBeTruthy();
});

it('reads again every interval and keeps the last answer under an error', async () => {
	vi.useFakeTimers();
	const load = loader(data(), new Error('database unavailable'));
	render(CostPage, { now: () => NOW, id: '1', load, refreshMs: 1000 });
	await vi.advanceTimersByTimeAsync(0);
	await vi.advanceTimersByTimeAsync(1000);
	expect(load).toHaveBeenCalledTimes(2);
	expect(screen.getByRole('alert').textContent).toBe('Could not read the cost: database unavailable');
	expect(within(screen.getByRole('table')).getAllByRole('row')).toHaveLength(6);
});

it('leaves the runner out of a run that names none', async () => {
	render(CostPage, { now: () => NOW, id: '1', load: loader(data({ runs: [run({ runner: null })], status: 'COMPLETE' })) });
	await settle();
	expect(cells(screen.getAllByRole('row')[1])[0]).toBe('vik-1001-impl 3h ago');
});

it('shows only the error when the first read fails', async () => {
	render(CostPage, { now: () => NOW, id: '1', load: loader(new Error('database unavailable')) });
	await settle();
	expect(screen.getByRole('alert').textContent).toBe('Could not read the cost: database unavailable');
	expect(screen.queryByText('Reading the cost…')).toBeNull();
	expect(screen.queryByRole('table')).toBeNull();
});

it("counts each run's age to the clock of the latest read, and shows its exact time on hover", async () => {
	vi.useFakeTimers();
	const clock = [NOW, NOW + DAY_MS];
	const one = () => data({ runs: [run({})], status: 'COMPLETE' });
	render(CostPage, { now: () => clock.shift()!, id: '1', load: loader(one(), one()), refreshMs: 1000 });
	await vi.advanceTimersByTimeAsync(0);
	const time = () => screen.getByRole('table').querySelector('tbody time')!;
	expect(time().textContent).toBe('3h ago');
	expect(time().getAttribute('title')).toBe('Dec 6, 2026, 12:00 UTC');
	await vi.advanceTimersByTimeAsync(1000);
	expect(time().textContent).toBe('1d ago');
});
