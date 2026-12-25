import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardCommand, BoardPage as Page, CommandReceipt } from './board';
import { board, boardPage, projectEntry, pullRequest, summary } from './board.fixture';
import { PROJECT_COLORS } from './settings';

const NOW = Date.parse('2026-12-06T12:00:00Z');
const REFRESH = 1000;
/** Follow reads: FOLLOW_READS of them end long before the next periodic read. */
const FOLLOW = 100;
const FOLLOW_READS = 3;

const BACKLOG = summary({ id: '1', title: 'Plan it', status: 'BACKLOG' });
const RUNNING = summary({ id: '2', title: 'Build it', status: 'RUNNING', agent: 'codex' });
const DONE = summary({ id: '3', title: 'Ship it', status: 'DONE' });
const REVIEW = summary({ id: '4', title: 'Check it', status: 'REVIEW', local: true });
const EPIC = { id: '13', title: 'Epic' };
const FULL = boardPage(board([BACKLOG, RUNNING, DONE, REVIEW], [{ task: '2', parent: EPIC }]));
/** FULL once the start of BACKLOG was applied. */
const STARTED = boardPage(board([{ ...BACKLOG, status: 'RUNNING' }, RUNNING, DONE, REVIEW], [{ task: '2', parent: EPIC }]));
/** FULL with one more task, created since. */
const ADDED = boardPage(
	board([BACKLOG, RUNNING, DONE, REVIEW, summary({ id: '5', title: 'New one' })], [{ task: '2', parent: EPIC }])
);

/** A load answering each of answers in turn, then the last one again. */
function loader(...answers: (Page | Error)[]) {
	return vi.fn(async (_project: string | null) => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

function sender(answer: CommandReceipt | Error = { task: '1', command: 'start', duplicate: false }) {
	return vi.fn(async (_command: BoardCommand, _id: string, _key: string) => {
		if (answer instanceof Error) {
			throw answer;
		}
		return answer;
	});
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

function column(name: string) {
	return screen.getByRole('region', { name });
}

function card(title: string) {
	return screen.getByRole('link', { name: title }).closest('li')!;
}

/** Drags the card titled title onto the column named to. */
async function dragTo(title: string, to: string) {
	await fireEvent.dragStart(card(title));
	await fireEvent.dragOver(column(to));
	await fireEvent.drop(column(to));
	await settle();
}

function renderPage(
	over: Partial<{ load: ReturnType<typeof loader>; send: ReturnType<typeof sender>; project: string | null }> = {}
) {
	const load = over.load ?? loader(FULL);
	const send = over.send ?? sender();
	let n = 0;
	const { component, unmount } = render(BoardPage, {
		project: over.project === undefined ? 'gordon' : over.project,
		load,
		send,
		mark: vi.fn(),
		newKey: () => `key-${++n}`,
		now: () => NOW,
		refreshMs: REFRESH,
		followMs: FOLLOW,
		followReads: FOLLOW_READS
	});
	return { load, send, page: component, unmount };
}

/** Lets n follow reads happen. */
async function followReads(n: number) {
	await act(() => vi.advanceTimersByTimeAsync(n * FOLLOW));
}

describe('BoardPage', () => {
	it('numbers a card and its parent by Gordon id', async () => {
		const orphan = summary({ id: '208900', title: 'Gordon only', status: 'BACKLOG' });
		const parent = { id: '208800', title: 'Gordon epic' };
		renderPage({ load: loader(boardPage(board([orphan], [{ task: '208900', parent }]))) });
		await settle();
		const card = within(column('backlog')).getByRole('listitem');
		expect(card.textContent?.replace(/\s+/g, ' ').trim()).toMatch(/^#208900 Gordon only /);
		expect(card.querySelector('.stripe')?.getAttribute('title')).toBe('Subtask of #208800 Gordon epic');
	});

	it("links each card's pull requests, in the columns and the lane awaiting approval", async () => {
		const proposed = summary({ id: '5', title: 'Approve it', status: 'BACKLOG', awaitingApproval: true });
		const prs = [
			{ task: '4', pullRequests: [pullRequest('sperano/gordon', 66)] },
			{ task: '5', pullRequests: [pullRequest('sperano/vigie', 3)] }
		];
		renderPage({ load: loader(boardPage(board([BACKLOG, REVIEW, proposed], [], 'gordon', prs))) });
		await settle();
		const linksOf = (name: string) =>
			[...within(column(name)).getByRole('listitem').querySelectorAll('a.pr')].map((a) => a.getAttribute('href'));
		expect(linksOf('review')).toEqual(['https://github.com/sperano/gordon/pull/66']);
		expect(linksOf('needs approval')).toEqual(['https://github.com/sperano/vigie/pull/3']);
		expect(linksOf('backlog')).toEqual([]);
	});

	it('names what filed a card', async () => {
		const triaged = summary({ id: '5', title: 'Fix the crash', status: 'BACKLOG', origin: 'CLUSTER_TRIAGE' });
		renderPage({ load: loader(boardPage(board([triaged, RUNNING]))) });
		await settle();
		const card = within(column('backlog')).getByRole('listitem');
		expect([...card.querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['cluster triage']);
		expect(within(column('running')).getByRole('listitem').querySelector('.chip')).toBeNull();
	});

	it("shows a column per status with its count and cards, the project's links", async () => {
		const { load } = renderPage();
		await settle();
		expect(load).toHaveBeenCalledWith('gordon');
		const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent?.replace(/\s+/g, ' ').trim());
		expect(headings).toEqual([
			'needs approval 0',
			'backlog 1',
			'queued 0',
			'running 1',
			'waiting on you 0',
			'review 1',
			'ready to merge 0',
			'done 1',
			"won't do 0"
		]);
		const running = within(column('running')).getByRole('listitem');
		expect(running.textContent?.replace(/\s+/g, ' ').trim()).toBe('#2 Build it subtask of Epic do codex 1h ago');
		expect(running.querySelector('time')?.getAttribute('title')).toBe('Dec 6, 2026, 11:00 UTC');
		expect(within(running).getByRole('link').getAttribute('href')).toBe('/tasks/2');
		const projects = within(screen.getByRole('navigation', { name: 'Projects' })).getAllByRole('link');
		expect(projects.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['All projects', '/board', null],
			['gordon', '/board/gordon', 'page'],
			['vigie', '/board/vigie', null]
		]);
	});

	it('shows a task ready to merge in its own column, apart from review', async () => {
		const ready = summary({ id: '6', title: 'Merge it', status: 'READY_TO_MERGE' });
		renderPage({ load: loader(boardPage(board([REVIEW, ready]))) });
		await settle();
		const card = within(column('ready to merge')).getByRole('listitem');
		expect(card.textContent?.replace(/\s+/g, ' ').trim()).toMatch(/^#6 Merge it /);
		expect(within(column('review')).getAllByRole('listitem')).toHaveLength(1);
	});

	it('links the list view of its project', async () => {
		renderPage();
		await settle();
		const views = within(screen.getByRole('navigation', { name: 'Views' })).getAllByRole('link');
		expect(views.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['Board', '/board/gordon', 'page'],
			['List', '/list/gordon', null]
		]);
	});

	it("stripes a subtask in its parent's tone and leaves other cards plain", async () => {
		renderPage();
		await settle();
		const stripe = card('Build it').querySelector('.stripe')!;
		// Parent 13: 13 mod 6 = 1, tone 2.
		expect(stripe.className).toContain('parent-2');
		expect(stripe.getAttribute('title')).toBe('Subtask of #13 Epic');
		expect(card('Plan it').querySelector('.stripe')).toBeNull();
	});

	it("uses each project's assigned color for its cards' borders", async () => {
		const tasks = PROJECT_COLORS.map((color, i) =>
			summary({ id: `${i + 20}`, project: color, title: `${color} task` })
		);
		tasks.push(summary({ id: '30', project: 'plain', title: 'plain task' }));
		const projects = [...PROJECT_COLORS.map((color) => projectEntry(color, { color })), projectEntry('plain')];
		renderPage({ load: loader(boardPage(board(tasks, [], null), projects)), project: null });
		await settle();
		for (const color of PROJECT_COLORS) {
			expect(card(`${color} task`).classList.contains(`project-${color}`)).toBe(true);
		}
		for (const color of PROJECT_COLORS) {
			expect(card('plain task').classList.contains(`project-${color}`)).toBe(false);
		}
	});

	it("draws an RGB project color as its cards' border", async () => {
		const tasks = [summary({ id: '40', project: 'rgb', title: 'rgb task' })];
		tasks.push(summary({ id: '41', project: 'plain', title: 'plain task' }));
		const projects = [projectEntry('rgb', { color: '#123abc' }), projectEntry('plain')];
		renderPage({ load: loader(boardPage(board(tasks, [], null), projects)), project: null });
		await settle();
		expect(card('rgb task').style.borderColor).toBe('rgb(18, 58, 188)');
		expect(card('plain task').style.borderColor).toBe('');
	});

	it("names each card's project on the every-project board", async () => {
		const tasks = [
			summary({ id: '50', project: 'vigie', title: 'vigie task' }),
			summary({ id: '51', project: 'gordon', title: 'gordon task', status: 'RUNNING' }),
			summary({ id: '52', project: 'sillage', title: 'sillage proposal', awaitingApproval: true })
		];
		renderPage({ load: loader(boardPage(board(tasks, [], null))), project: null });
		await settle();
		expect(card('vigie task').querySelector('[title="Project"]')?.textContent).toBe('vigie');
		expect(card('gordon task').querySelector('[title="Project"]')?.textContent).toBe('gordon');
		const proposal = within(column('needs approval')).getByRole('listitem');
		expect(proposal.querySelector('[title="Project"]')?.textContent).toBe('sillage');
	});

	it("names no project on a project's board", async () => {
		renderPage();
		await settle();
		expect(card('Plan it').querySelector('[title="Project"]')).toBeNull();
	});

	it('says when a column holds fewer tasks than its total', async () => {
		const b = board([BACKLOG]);
		b.columns[0].total = 250;
		renderPage({ load: loader(boardPage(b)) });
		await settle();
		expect(within(column('backlog')).getByText('The 1 most recent of 250.')).toBeTruthy();
		expect(within(column('running')).queryByText(/most recent/)).toBeNull();
	});

	it('lets open tasks be dragged, never closed ones', async () => {
		renderPage();
		await settle();
		expect(card('Plan it').getAttribute('draggable')).toBe('true');
		expect(card('Build it').getAttribute('draggable')).toBe('true');
		expect(card('Ship it').getAttribute('draggable')).toBe('false');
	});

	it('shows an archived task as such, and does not let it be dragged', async () => {
		const archived = summary({ id: '9', title: 'Old one', status: 'BACKLOG', archived: true });
		renderPage({ load: loader(boardPage(board([archived]))) });
		await settle();
		expect(card('Old one').getAttribute('draggable')).toBe('false');
		expect(within(card('Old one')).getByText('archived')).toBeTruthy();
	});

	it('marks only the columns the dragged task can go to', async () => {
		renderPage();
		await settle();
		await fireEvent.dragStart(card('Plan it'));
		const taking = screen.getAllByRole('region').filter((r) => r.classList.contains('takes'));
		expect(taking.map((r) => r.getAttribute('aria-label'))).toEqual(['running', 'done']);
		await fireEvent.dragEnd(card('Plan it'));
		expect(screen.getAllByRole('region').filter((r) => r.classList.contains('takes'))).toEqual([]);
	});

	it('starts a task dropped on running, then reads the board again', async () => {
		const { load, send } = renderPage();
		await settle();
		await dragTo('Plan it', 'running');
		expect(send.mock.calls).toEqual([['start', '1', 'key-1']]);
		expect(screen.getByRole('status').textContent).toBe('Start of “Plan it” sent.');
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('reads the board until a dropped task leaves its column, then stops', async () => {
		const { load } = renderPage({ load: loader(FULL, FULL, FULL, STARTED) });
		await settle();
		await dragTo('Plan it', 'running');
		expect(load).toHaveBeenCalledTimes(2);
		expect(within(column('backlog')).queryByText('Plan it')).toBeTruthy();
		await followReads(2);
		expect(load).toHaveBeenCalledTimes(4);
		expect(within(column('running')).getByText('Plan it')).toBeTruthy();
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(4);
	});

	it('reads no more when the read right after a drop shows the move', async () => {
		const { load } = renderPage({ load: loader(FULL, STARTED) });
		await settle();
		await dragTo('Plan it', 'running');
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('leaves a move that never shows to the periodic read after its follow reads', async () => {
		const { load } = renderPage();
		await settle();
		await dragTo('Plan it', 'running');
		await followReads(FOLLOW_READS + 2);
		expect(load).toHaveBeenCalledTimes(2 + FOLLOW_READS);
	});

	it('stops following once the page is gone', async () => {
		const { load, unmount } = renderPage();
		await settle();
		await dragTo('Plan it', 'running');
		unmount();
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('starts no follow when the page is gone during its first read', async () => {
		let answer!: (p: Page) => void;
		const load = vi.fn(async (_project: string | null) => FULL);
		const { unmount } = renderPage({ load });
		await settle();
		load.mockImplementationOnce(() => new Promise<Page>((resolve) => (answer = resolve)));
		await dragTo('Plan it', 'running');
		expect(load).toHaveBeenCalledTimes(2);
		unmount();
		await act(() => answer(FULL));
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('reads nothing for a drop whose command is stored after the page is gone', async () => {
		let stored!: (r: CommandReceipt) => void;
		const send = vi.fn(
			(_command: BoardCommand, _id: string, _key: string) => new Promise<CommandReceipt>((resolve) => (stored = resolve))
		);
		const { load, unmount } = renderPage({ send });
		await settle();
		await dragTo('Plan it', 'running');
		unmount();
		await act(() => stored({ task: '1', command: 'start', duplicate: false }));
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('skips follow reads while the tab is hidden, and gives up after its follow reads', async () => {
		const { load } = renderPage();
		await settle();
		await dragTo('Plan it', 'running');
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('resumes follow reads when a hidden tab is shown before they run out', async () => {
		const { load } = renderPage({ load: loader(FULL, FULL, STARTED) });
		await settle();
		await dragTo('Plan it', 'running');
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
		await followReads(1);
		expect(load).toHaveBeenCalledTimes(2);
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
		await followReads(1);
		expect(load).toHaveBeenCalledTimes(3);
		expect(within(column('running')).getByText('Plan it')).toBeTruthy();
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(3);
	});

	it('keeps every follow read of a follow added while a tick reads', async () => {
		let answer!: (p: Page) => void;
		const load = vi.fn(async (_project: string | null) => FULL);
		const { page } = renderPage({ load });
		await settle();
		await dragTo('Plan it', 'running');
		load.mockImplementationOnce(() => new Promise<Page>((resolve) => (answer = resolve)));
		load.mockImplementation(async () => STARTED);
		page.created('gordon');
		await followReads(1);
		expect(load).toHaveBeenCalledTimes(3);
		await act(() => answer(STARTED));
		expect(load).toHaveBeenCalledTimes(4);
		await followReads(FOLLOW_READS + 2);
		expect(load).toHaveBeenCalledTimes(4 + FOLLOW_READS);
	});

	it("reads the board until a task created in its project is on it, then stops", async () => {
		const { load, page } = renderPage({ load: loader(FULL, FULL, ADDED) });
		await settle();
		page.created('gordon');
		await settle();
		expect(load).toHaveBeenCalledTimes(2);
		expect(screen.queryByText('New one')).toBeNull();
		await followReads(1);
		expect(load).toHaveBeenCalledTimes(3);
		expect(within(column('backlog')).getByText('New one')).toBeTruthy();
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(3);
	});

	it('reads nothing for a task created in another project', async () => {
		const { load, page } = renderPage();
		await settle();
		page.created('vigie');
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it("follows a task created in any project on every project's board", async () => {
		const { load, page } = renderPage({ project: null, load: loader(FULL, ADDED) });
		await settle();
		page.created('vigie');
		await settle();
		expect(load.mock.calls).toEqual([[null], [null]]);
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it("reads nothing for a task created in an archived project on every project's board", async () => {
		const archived = boardPage(board([BACKLOG]), [projectEntry('gordon'), projectEntry('vigie', { archived: true })]);
		const { load, page } = renderPage({ project: null, load: loader(archived) });
		await settle();
		page.created('vigie');
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('reads once for a task created before the first answer, and no more', async () => {
		let answer!: (p: Page) => void;
		const load = vi.fn((_project: string | null) => new Promise<Page>((resolve) => (answer = resolve)));
		const { page } = renderPage({ load });
		page.created('gordon');
		load.mockImplementation(async () => FULL);
		await act(() => answer(FULL));
		await settle();
		expect(load).toHaveBeenCalledTimes(2);
		expect(card('Plan it')).toBeTruthy();
		await followReads(FOLLOW_READS);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('closes a task dropped on done', async () => {
		const { send } = renderPage({ send: sender({ task: '2', command: 'close', duplicate: false }) });
		await settle();
		await dragTo('Build it', 'done');
		expect(send.mock.calls).toEqual([['close', '2', 'key-1']]);
		expect(screen.getByRole('status').textContent).toBe('Close of “Build it” sent.');
	});

	it('reads the board again after a drop made while a read was under way', async () => {
		let answer!: (p: Page) => void;
		const load = vi.fn(async (_project: string | null) => FULL);
		const { send } = renderPage({ load });
		await settle();
		load.mockImplementationOnce(() => new Promise<Page>((resolve) => (answer = resolve)));
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(2);
		await dragTo('Plan it', 'running');
		expect(send).toHaveBeenCalledTimes(1);
		expect(load).toHaveBeenCalledTimes(2);
		await act(() => answer(FULL));
		await settle();
		expect(load).toHaveBeenCalledTimes(3);
	});

	it('skips a periodic read while one is under way', async () => {
		let answer!: (p: Page) => void;
		const load = vi.fn((_project: string | null) => new Promise<Page>((resolve) => (answer = resolve)));
		renderPage({ load });
		await settle();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
		await act(() => answer(FULL));
		await settle();
		expect(load).toHaveBeenCalledTimes(1);
		expect(card('Plan it')).toBeTruthy();
	});

	it('sends a fresh key for each drop', async () => {
		const { send } = renderPage();
		await settle();
		await dragTo('Plan it', 'running');
		await dragTo('Check it', 'done');
		expect(send.mock.calls.map((c) => c[2])).toEqual(['key-1', 'key-2']);
	});

	it('sends nothing for a drop on a column that takes none', async () => {
		const { load, send } = renderPage();
		await settle();
		await dragTo('Plan it', 'review');
		await dragTo('Build it', 'running');
		expect(send).not.toHaveBeenCalled();
		expect(load).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('sends nothing for a drop without a drag', async () => {
		const { send } = renderPage();
		await settle();
		await fireEvent.drop(column('running'));
		expect(send).not.toHaveBeenCalled();
	});

	it("shows a refused command's error and keeps the board", async () => {
		const { load } = renderPage({ send: sender(new Error('no such task')) });
		await settle();
		await dragTo('Plan it', 'running');
		expect(screen.getByRole('alert').textContent).toBe('Could not send the start of “Plan it”: no such task');
		expect(screen.queryByRole('status')).toBeNull();
		expect(column('backlog')).toBeTruthy();
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('shows a failed read under the last board, and clears it on the next read', async () => {
		renderPage({ load: loader(FULL, new Error('database unavailable'), FULL) });
		await settle();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.getByRole('alert').textContent).toBe('Could not read the board: database unavailable');
		expect(card('Plan it')).toBeTruthy();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('says it is reading before the first answer', () => {
		renderPage({ load: vi.fn(() => new Promise<Page>(() => {})) });
		expect(screen.getByText('Reading the board…')).toBeTruthy();
	});

	it('skips the reads of a hidden tab', async () => {
		const { load } = renderPage();
		await settle();
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('reads the board when a hidden tab is shown again', async () => {
		const { load } = renderPage();
		await settle();
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
		document.dispatchEvent(new Event('visibilitychange'));
		await settle();
		expect(load).toHaveBeenCalledTimes(1);
		Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
		document.dispatchEvent(new Event('visibilitychange'));
		await settle();
		expect(load).toHaveBeenCalledTimes(2);
	});
});
