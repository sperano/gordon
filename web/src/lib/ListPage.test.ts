import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ListPage from './ListPage.svelte';
import type { BoardPage as Page } from './board';
import { board, boardPage, columnOf, pullRequest, summary } from './board.fixture';
import { DEFAULT_PREFS, LIST_STORAGE_KEY } from './tasklist';

const NOW = Date.parse('2026-12-06T12:00:00Z');
const REFRESH = 1000;
const FOLLOW = 100;
const FOLLOW_READS = 3;

const BACKLOG = summary({ id: '1', title: 'Plan it', status: 'BACKLOG', updatedAt: '2026-12-06T09:00:00Z' });
const RUNNING = summary({
	id: '2',
	
	title: 'Build it',
	status: 'RUNNING',
	agent: 'codex',
	local: true,
	updatedAt: '2026-12-06T11:00:00Z'
});
const DONE = summary({ id: '3', title: 'Ship it', status: 'DONE', updatedAt: '2026-12-06T10:00:00Z' });
const MIDDLE = summary({ id: '4', title: 'Test it', status: 'BACKLOG', updatedAt: '2026-12-06T10:30:00Z' });
const NEWEST = summary({ id: '6', title: 'Newest', status: 'BACKLOG', updatedAt: '2026-12-06T11:30:00Z' });
const EPIC = { id: '13', title: 'Epic' };
const FULL = boardPage(board([BACKLOG, RUNNING, DONE], [{ task: '2', parent: EPIC }]));
const ADDED = boardPage(
	board([BACKLOG, RUNNING, DONE, summary({ id: '5', title: 'New one' })], [{ task: '2', parent: EPIC }])
);

function loader(...answers: (Page | Error)[]) {
	return vi.fn(async (_project: string | null) => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

function memory(items: Record<string, string> = {}): Storage {
	return {
		getItem: (k: string) => items[k] ?? null,
		setItem: (k: string, v: string) => void (items[k] = v),
		removeItem: (k: string) => void delete items[k],
		clear: () => undefined,
		key: () => null,
		length: 0
	} as Storage;
}

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle() {
	await act(() => vi.advanceTimersByTimeAsync(0));
}

function renderPage(
	over: Partial<{ load: ReturnType<typeof loader>; project: string | null; items: Record<string, string> }> = {}
) {
	const load = over.load ?? loader(FULL);
	const items = over.items ?? {};
	const { component } = render(ListPage, {
		project: over.project === undefined ? 'gordon' : over.project,
		load,
		now: () => NOW,
		store: memory(items),
		refreshMs: REFRESH,
		followMs: FOLLOW,
		followReads: FOLLOW_READS
	});
	return { load, items, page: component };
}

function headers(): string[] {
	return screen.getAllByRole('columnheader').map((h) => h.textContent!.replace(/\s+/g, ' ').trim());
}

/** Each body row's cells, as text. */
function cells(): string[][] {
	const body = screen.getAllByRole('rowgroup')[1];
	return within(body)
		.getAllByRole('row')
		.map((r) => within(r).getAllByRole('cell').map((c) => c.textContent!.replace(/\s+/g, ' ').trim()));
}

function titles(): string[] {
	return cells().map((r) => r[1]);
}

describe('ListPage', () => {
	it('numbers a task only Gordon holds by its Gordon id', async () => {
		const only = summary({ id: '7', title: 'Local only', updatedAt: '2026-12-06T11:30:00Z' });
		renderPage({ load: loader(boardPage(board([only]))) });
		await settle();
		expect(cells()[0].slice(0, 2)).toEqual(['#7', 'Local only']);
	});

	it('lists the open tasks, most recently changed first, in the default columns', async () => {
		const { load } = renderPage();
		await settle();
		expect(load).toHaveBeenCalledWith('gordon');
		expect(headers()).toEqual(['#', 'Title', 'Project', 'Status', 'Mode', 'Agent', 'Parent', 'Flags', 'Updated ▼']);
		expect(cells()).toEqual([
			['#2', 'Build it', 'gordon', 'running', 'do', 'codex', 'Epic', 'local', '1h ago'],
			['#1', 'Plan it', 'gordon', 'backlog', 'do', '', '', '', '3h ago']
		]);
		const row = screen.getByRole('link', { name: 'Build it' }).closest('tr')!;
		expect(within(row).getByRole('link', { name: 'Epic' }).getAttribute('href')).toBe('/tasks/13');
		expect(row.querySelector('.stripe')?.className).toContain('parent-2');
		expect(row.querySelector('time')?.getAttribute('title')).toBe('Dec 6, 2026, 11:00 UTC');
		expect(screen.getByRole('columnheader', { name: /Updated/ }).getAttribute('aria-sort')).toBe('descending');
	});

	it("links the projects' lists and both views of this project", async () => {
		renderPage();
		await settle();
		const projects = within(screen.getByRole('navigation', { name: 'Projects' })).getAllByRole('link');
		expect(projects.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['All projects', '/list', null],
			['gordon', '/list/gordon', 'page'],
			['vigie', '/list/vigie', null]
		]);
		const views = within(screen.getByRole('navigation', { name: 'Views' })).getAllByRole('link');
		expect(views.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['Board', '/board/gordon', null],
			['List', '/list/gordon', 'page']
		]);
	});

	it('sorts by a header click, the other way on a second one, and keeps the sort', async () => {
		const { items } = renderPage();
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Title' }));
		expect(titles()).toEqual(['Build it', 'Plan it']);
		expect(screen.getByRole('columnheader', { name: /Title/ }).getAttribute('aria-sort')).toBe('ascending');
		expect(screen.getByRole('columnheader', { name: /Updated/ }).getAttribute('aria-sort')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: /Title/ }));
		expect(titles()).toEqual(['Plan it', 'Build it']);
		expect(JSON.parse(items[LIST_STORAGE_KEY]).sort).toEqual({ column: 'title', direction: 'desc' });
	});

	it('moves the focus between the rows\' task links with the arrow keys, skipping the parent links', async () => {
		renderPage();
		await settle();
		await fireEvent.keyDown(window, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toBe('Build it');
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toBe('Plan it');
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowUp' });
		expect(document.activeElement?.textContent).toBe('Build it');
	});

	it('enters the list at its last task link with ArrowUp', async () => {
		renderPage();
		await settle();
		await fireEvent.keyDown(window, { key: 'ArrowUp' });
		expect(document.activeElement?.textContent).toBe('Plan it');
	});

	it('goes on from the removed task\'s neighbours when a refresh removes the focused one and adds one above', async () => {
		for (const [k, expected] of [['ArrowDown', 'Plan it'], ['ArrowUp', 'Build it']] as const) {
			renderPage({ load: loader(boardPage(board([BACKLOG, RUNNING, MIDDLE])), boardPage(board([BACKLOG, RUNNING, NEWEST]))) });
			await settle();
			expect(titles()).toEqual(['Build it', 'Test it', 'Plan it']);
			screen.getByRole('link', { name: 'Test it' }).focus();
			await act(() => vi.advanceTimersByTimeAsync(REFRESH));
			expect(titles()).toEqual(['Newest', 'Build it', 'Plan it']);
			await fireEvent.keyDown(window, { key: k });
			expect(document.activeElement?.textContent).toBe(expected);
			cleanup();
		}
	});

	it('enters at the first task link when the focus left a task before a refresh removed it', async () => {
		renderPage({ load: loader(boardPage(board([BACKLOG, RUNNING, MIDDLE])), boardPage(board([BACKLOG, RUNNING]))) });
		await settle();
		const link = screen.getByRole('link', { name: 'Test it' });
		link.focus();
		link.blur();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(titles()).toEqual(['Build it', 'Plan it']);
		await fireEvent.keyDown(window, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toBe('Build it');
	});

	it('leaves the arrow keys typed in the filter', async () => {
		renderPage();
		await settle();
		const filter = screen.getByRole('searchbox');
		filter.focus();
		await fireEvent.keyDown(filter, { key: 'ArrowDown' });
		expect(document.activeElement).toBe(filter);
	});

	it('lists closed tasks once asked, and keeps the choice', async () => {
		const { items } = renderPage();
		await settle();
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Show closed tasks' }));
		expect(titles()).toEqual(['Build it', 'Ship it', 'Plan it']);
		expect(JSON.parse(items[LIST_STORAGE_KEY]).showClosed).toBe(true);
	});

	it('filters by title or #id', async () => {
		renderPage();
		await settle();
		const filter = screen.getByRole('searchbox', { name: 'Filter tasks' });
		await fireEvent.input(filter, { target: { value: 'plan' } });
		expect(titles()).toEqual(['Plan it']);
		await fireEvent.input(filter, { target: { value: '#2' } });
		expect(titles()).toEqual(['Build it']);
		await fireEvent.input(filter, { target: { value: 'nothing' } });
		expect(cells()).toEqual([['No task to list.']]);
	});

	it('shows the columns chosen, never hiding the title, and keeps them', async () => {
		const { items } = renderPage();
		await settle();
		expect(screen.getByRole('checkbox', { name: 'Title' }).hasAttribute('disabled')).toBe(true);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Project' }));
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Effort' }));
		expect(headers()).toEqual(['#', 'Title', 'Status', 'Mode', 'Agent', 'Effort', 'Parent', 'Flags', 'Updated ▼']);
		expect(JSON.parse(items[LIST_STORAGE_KEY]).columns).toEqual([
			'id',
			'title',
			'status',
			'mode',
			'agent',
			'effort',
			'parent',
			'flags',
			'updated'
		]);
	});

	it('starts from the stored choice', async () => {
		const stored = { columns: ['title', 'created'], sort: { column: 'id', direction: 'asc' }, showClosed: true };
		renderPage({ items: { [LIST_STORAGE_KEY]: JSON.stringify(stored) } });
		await settle();
		expect(headers()).toEqual(['Title', 'Created']);
		expect(cells()).toEqual([
			['Plan it', '5d ago'],
			['Build it', '5d ago'],
			['Ship it', '5d ago']
		]);
		const created = screen.getByRole('link', { name: 'Plan it' }).closest('tr')!.querySelector('time')!;
		expect(created.getAttribute('datetime')).toBe('2026-12-01T10:00:00Z');
		expect(created.getAttribute('title')).toBe('Dec 1, 2026, 10:00 UTC');
	});

	it("takes another tab's choice, so its next save keeps it", async () => {
		const { items } = renderPage();
		await settle();
		const other = { columns: ['title', 'updated'], sort: { column: 'title', direction: 'asc' }, showClosed: false };
		await act(() =>
			window.dispatchEvent(new StorageEvent('storage', { key: LIST_STORAGE_KEY, newValue: JSON.stringify(other) }))
		);
		expect(headers()).toEqual(['Title ▲', 'Updated']);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Show closed tasks' }));
		expect(JSON.parse(items[LIST_STORAGE_KEY])).toEqual({ ...other, showClosed: true });
	});

	it("ignores another tab's change to another key", async () => {
		renderPage();
		await settle();
		const other = { columns: ['title', 'updated'], sort: { column: 'title', direction: 'asc' }, showClosed: false };
		await act(() =>
			window.dispatchEvent(new StorageEvent('storage', { key: 'gordon.theme', newValue: JSON.stringify(other) }))
		);
		expect(headers()).toEqual(['#', 'Title', 'Project', 'Status', 'Mode', 'Agent', 'Parent', 'Flags', 'Updated ▼']);
	});

	it('takes another tab clearing the storage, so its next save keeps the defaults', async () => {
		const stored = { columns: ['title', 'created'], sort: { column: 'id', direction: 'asc' }, showClosed: true };
		const { items } = renderPage({ items: { [LIST_STORAGE_KEY]: JSON.stringify(stored) } });
		await settle();
		await act(() => window.dispatchEvent(new StorageEvent('storage', { key: null, newValue: null })));
		expect(headers()).toEqual(['#', 'Title', 'Project', 'Status', 'Mode', 'Agent', 'Parent', 'Flags', 'Updated ▼']);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Show closed tasks' }));
		expect(JSON.parse(items[LIST_STORAGE_KEY])).toEqual({ ...DEFAULT_PREFS, showClosed: true });
	});

	it('flags a task with steps to run after its merge', async () => {
		const steps = summary({ id: '8', title: 'Deploy it', manualSteps: true });
		renderPage({ load: loader(boardPage(board([steps]))) });
		await settle();
		const row = screen.getByRole('link', { name: 'Deploy it' }).closest('tr')!;
		expect(within(row).getByText('manual steps').className).toContain('attention');
	});

	it("links a task's pull requests in its title cell, outside the arrow keys' links", async () => {
		const reviewed = summary({ id: '7', title: 'Review it', status: 'REVIEW' });
		const prs = [pullRequest('sperano/gordon', 66), pullRequest('sperano/vigie', 3)];
		renderPage({ load: loader(boardPage(board([reviewed, BACKLOG], [], 'gordon', [{ task: '7', pullRequests: prs }]))) });
		await settle();
		const title = screen.getByRole('link', { name: 'Review it' }).closest('td')!;
		const links = [...title.querySelectorAll('a.pr')].map((a) => [
			a.textContent,
			a.getAttribute('href'),
			a.getAttribute('target'),
			a.hasAttribute('data-row-link')
		]);
		expect(links).toEqual([
			['sperano/gordon#66', 'https://github.com/sperano/gordon/pull/66', '_blank', false],
			['sperano/vigie#3', 'https://github.com/sperano/vigie/pull/3', '_blank', false]
		]);
		const other = screen.getByRole('link', { name: 'Plan it' }).closest('td')!;
		expect(other.querySelector('a.pr')).toBeNull();
	});

	it('names what filed a task in its flags', async () => {
		const triaged = summary({ id: '7', title: 'Fix the crash', origin: 'CLUSTER_TRIAGE' });
		renderPage({ load: loader(boardPage(board([triaged]))) });
		await settle();
		const row = screen.getByRole('link', { name: 'Fix the crash' }).closest('tr')!;
		expect(within(row).getByText('cluster triage').className).toBe('chip info');
	});

	it('numbers a task by its Gordon id', async () => {
		const orphan = summary({ id: '208900', title: 'Gordon only' });
		renderPage({ load: loader(boardPage(board([orphan]))) });
		await settle();
		expect(cells()[0][0]).toBe('#208900');
	});

	it('marks archived tasks', async () => {
		const archived = summary({ id: '9', title: 'Old one', archived: true });
		renderPage({ load: loader(boardPage(board([archived]))) });
		await settle();
		const row = screen.getByRole('link', { name: 'Old one' }).closest('tr')!;
		expect(row.classList.contains('archived')).toBe(true);
		expect(within(row).getByText('archived').getAttribute('title')).toBe('Archived: read-only');
	});

	it.each([
		[1, '1 older task is not listed: only each status’s most recently changed tasks are read.'],
		[2, '2 older tasks are not listed: only each status’s most recently changed tasks are read.']
	])('says when %d open tasks were not read', async (extra, text) => {
		const b = board([BACKLOG, DONE]);
		b.columns[0].total += extra;
		columnOf(b, 'DONE').total += 10;
		renderPage({ load: loader(boardPage(b)) });
		await settle();
		expect(screen.getByText(/not listed/).textContent!.replace(/\s+/g, ' ').trim()).toBe(text);
	});

	it('counts the closed tasks not read only while closed tasks are listed', async () => {
		const b = board([BACKLOG, DONE]);
		columnOf(b, 'DONE').total += 4;
		renderPage({ load: loader(boardPage(b)) });
		await settle();
		expect(screen.queryByText(/not listed/)).toBeNull();
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Show closed tasks' }));
		expect(screen.getByText(/not listed/).textContent).toMatch(/^4 older tasks are/);
	});

	it('says a failed read, keeps the last answer and reads again on its period', async () => {
		const { load } = renderPage({ load: loader(new Error('down'), FULL, new Error('again')) });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tasks: down');
		expect(screen.queryByRole('table')).toBeNull();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.queryByRole('alert')).toBeNull();
		expect(titles()).toEqual(['Build it', 'Plan it']);
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tasks: again');
		expect(titles()).toEqual(['Build it', 'Plan it']);
		expect(load).toHaveBeenCalledTimes(3);
	});

	it('says it is reading before the first answer', () => {
		renderPage({ load: vi.fn(() => new Promise<Page>(() => undefined)) });
		expect(screen.getByText('Reading the tasks…')).toBeTruthy();
	});

	it('reads until a task created in its project is listed, then stops', async () => {
		const { load, page } = renderPage({ load: loader(FULL, FULL, FULL, ADDED) });
		await settle();
		page.created('gordon');
		await settle();
		expect(load).toHaveBeenCalledTimes(2);
		await act(() => vi.advanceTimersByTimeAsync(2 * FOLLOW));
		expect(load).toHaveBeenCalledTimes(4);
		expect(titles()).toContain('New one');
		await act(() => vi.advanceTimersByTimeAsync(FOLLOW_READS * FOLLOW));
		expect(load).toHaveBeenCalledTimes(4);
	});

	it('reads nothing for a task created in another project', async () => {
		const { load, page } = renderPage();
		await settle();
		page.created('vigie');
		await settle();
		expect(load).toHaveBeenCalledTimes(1);
	});
});

describe('ListPage tags', () => {
	const WEB = { name: 'web', color: '#000001' };
	const API = { name: 'api', color: '#000002' };
	const TAGGED = summary({ id: '8', title: 'Tagged web', status: 'BACKLOG', updatedAt: '2026-12-06T11:00:00Z', tags: [WEB] });
	const BOTH = summary({ id: '9', title: 'Tagged both', status: 'BACKLOG', updatedAt: '2026-12-06T11:10:00Z', tags: [API, WEB] });

	it("shows each task's tags beside its title", async () => {
		renderPage({ load: loader(boardPage(board([TAGGED]))) });
		await settle();
		expect(screen.getByTitle('Tag web').textContent).toBe('web');
	});

	it('offers the tags of the listed tasks and lists only the tasks carrying the chosen one', async () => {
		renderPage({ load: loader(boardPage(board([BACKLOG, TAGGED, BOTH]))) });
		await settle();
		const select = screen.getByRole('combobox', { name: 'Tag' }) as HTMLSelectElement;
		expect([...select.options].map((o) => o.value)).toEqual(['', 'api', 'web']);
		expect(cells().map((r) => r[0])).toEqual(['#9', '#8', '#1']);
		await fireEvent.change(select, { target: { value: 'api' } });
		expect(cells().map((r) => r[0])).toEqual(['#9']);
		await fireEvent.change(select, { target: { value: '' } });
		expect(cells().map((r) => r[0])).toEqual(['#9', '#8', '#1']);
	});

	it('offers a tag only closed tasks carry once they are shown', async () => {
		const SHIPPED = summary({ id: '7', title: 'Shipped', status: 'DONE', updatedAt: '2026-12-06T10:30:00Z', tags: [API] });
		renderPage({ load: loader(boardPage(board([TAGGED, SHIPPED]))) });
		await settle();
		const options = () =>
			[...(screen.getByRole('combobox', { name: 'Tag' }) as HTMLSelectElement).options].map((o) => o.value);
		expect(options()).toEqual(['', 'web']);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Show closed tasks' }));
		expect(options()).toEqual(['', 'api', 'web']);
	});

	it('offers no tag choice when no listed task carries a tag', async () => {
		renderPage();
		await settle();
		expect(screen.queryByRole('combobox', { name: 'Tag' })).toBeNull();
	});
});
