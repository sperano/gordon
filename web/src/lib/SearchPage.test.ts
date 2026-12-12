import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import SearchPage from './SearchPage.svelte';
import { MAX_SEARCH_BYTES, SEARCH_LIMIT, SEARCH_PAGE_DEBOUNCE_MS, type FoundTask } from './search';

const HOUR_MS = 3_600_000;
const NOW = Date.parse('2026-12-11T12:00:00Z');

function task(id: string, over: Partial<FoundTask> = {}): FoundTask {
	return {
		id,
		vikunjaId: null,
		project: 'gordon',
		title: `Task ${id}`,
		status: 'BACKLOG',
		archived: false,
		updatedAt: new Date(NOW - 2 * HOUR_MS).toISOString(),
		...over
	};
}

function mount(search: (q: string) => Promise<FoundTask[]>, initial = '') {
	const replace = vi.fn();
	render(SearchPage, { initial, search, replace, now: () => NOW });
	return { replace, box: screen.getByRole('searchbox', { name: 'Search the tasks' }) };
}

const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

afterEach(() => vi.useRealTimers());

describe('SearchPage', () => {
	it('focuses its field and searches nothing without a query', async () => {
		const search = vi.fn(async () => []);
		const { box, replace } = mount(search);
		await settle();
		expect(document.activeElement).toBe(box);
		expect(search).not.toHaveBeenCalled();
		expect(replace).not.toHaveBeenCalled();
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('searches the initial query at once and lists each task', async () => {
		const search = vi.fn(async () => [
			task('4', { vikunjaId: 2339, title: 'We need a search', status: 'RUNNING' }),
			task('7', { project: 'wiki', status: 'DONE', archived: true })
		]);
		const { replace } = mount(search, 'search');
		await settle();
		expect(search.mock.calls).toEqual([['search']]);
		expect(replace).toHaveBeenCalledExactlyOnceWith('/search?q=search');
		expect(screen.getByRole('status').textContent?.replace(/\s+/g, ' ').trim()).toBe('2 tasks match “search”.');
		const rows = within(screen.getByRole('list', { name: 'Matching tasks' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'#2339 We need a search gordon running 2h ago',
			'#7 Task 7 wiki done archived 2h ago'
		]);
		expect(within(rows[0]).getByRole('link').getAttribute('href')).toBe('/tasks/4');
	});

	it('says when one task matches', async () => {
		mount(async () => [task('1')], 'x');
		await settle();
		expect(screen.getByRole('status').textContent?.replace(/\s+/g, ' ').trim()).toBe('1 task matches “x”.');
	});

	it('says the list stops at the limit when the answer holds more', async () => {
		const many = Array.from({ length: SEARCH_LIMIT + 1 }, (_, i) => task(String(i + 1)));
		mount(async () => many, 'task');
		await settle();
		expect(screen.getByRole('status').textContent?.replace(/\s+/g, ' ').trim()).toBe(
			`The first ${SEARCH_LIMIT} tasks match “task”.`
		);
		expect(screen.getAllByRole('listitem')).toHaveLength(SEARCH_LIMIT);
		expect(screen.queryByRole('link', { name: `Task ${SEARCH_LIMIT + 1}` })).toBeNull();
	});

	it('counts an answer of exactly the limit in full', async () => {
		const exact = Array.from({ length: SEARCH_LIMIT }, (_, i) => task(String(i + 1)));
		mount(async () => exact, 'task');
		await settle();
		expect(screen.getByRole('status').textContent?.replace(/\s+/g, ' ').trim()).toBe(
			`${SEARCH_LIMIT} tasks match “task”.`
		);
		expect(screen.getAllByRole('listitem')).toHaveLength(SEARCH_LIMIT);
	});

	it('says when nothing matches', async () => {
		mount(async () => [], '  nothing ');
		await settle();
		expect(screen.getByRole('status').textContent).toBe('No task matches “nothing”.');
	});

	it('sends one search for fast typing, once the typing pauses, and keeps it in the address', async () => {
		vi.useFakeTimers();
		const search = vi.fn(async (q: string) => [task('1', { title: q })]);
		const { box, replace } = mount(search);
		for (const text of ['s', 'se', 'sea']) {
			await fireEvent.input(box, { target: { value: text } });
			await vi.advanceTimersByTimeAsync(SEARCH_PAGE_DEBOUNCE_MS - 1);
		}
		expect(search).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(1);
		expect(search.mock.calls).toEqual([['sea']]);
		expect(replace.mock.calls).toEqual([['/search?q=sea']]);
	});

	it('searches at once on Enter', async () => {
		const search = vi.fn(async () => [task('1')]);
		const { box } = mount(search);
		await fireEvent.input(box, { target: { value: 'box' } });
		await fireEvent.submit(box.closest('form')!);
		await settle();
		expect(search.mock.calls).toEqual([['box']]);
	});

	it('clears the results and the address when the field is emptied', async () => {
		vi.useFakeTimers();
		const search = vi.fn(async () => [task('1')]);
		const { box, replace } = mount(search, 'box');
		await vi.advanceTimersByTimeAsync(0);
		await fireEvent.input(box, { target: { value: ' ' } });
		await vi.advanceTimersByTimeAsync(SEARCH_PAGE_DEBOUNCE_MS);
		expect(search).toHaveBeenCalledTimes(1);
		expect(replace.mock.calls).toEqual([['/search?q=box'], ['/search']]);
		expect(screen.queryByRole('list', { name: 'Matching tasks' })).toBeNull();
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('refuses a query past the bound without asking the API', async () => {
		const search = vi.fn(async () => []);
		mount(search, 'a'.repeat(MAX_SEARCH_BYTES + 1));
		await settle();
		expect(search).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe(`Search at most ${MAX_SEARCH_BYTES} bytes.`);
	});

	it('shows a failed search', async () => {
		mount(async () => {
			throw new Error('store down');
		}, 'box');
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not search: store down');
	});

	it('drops the answer to an older text', async () => {
		vi.useFakeTimers();
		let release: (tasks: FoundTask[]) => void = () => {};
		const search = vi.fn((q: string) =>
			q === 'old' ? new Promise<FoundTask[]>((r) => (release = r)) : Promise.resolve([task('2', { title: 'New' })])
		);
		const { box } = mount(search, 'old');
		await fireEvent.input(box, { target: { value: 'new' } });
		await vi.advanceTimersByTimeAsync(SEARCH_PAGE_DEBOUNCE_MS);
		release([task('1', { title: 'Old' })]);
		await vi.advanceTimersByTimeAsync(0);
		const list = screen.getByRole('list', { name: 'Matching tasks' });
		expect(within(list).getAllByRole('link').map((a) => a.textContent)).toEqual(['New']);
	});
});
