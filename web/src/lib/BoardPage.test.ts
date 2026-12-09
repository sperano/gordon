import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import BoardPage from './BoardPage.svelte';
import type { BoardCommand, BoardPage as Page, CommandReceipt } from './board';
import { board, boardPage, summary } from './board.fixture';

const NOW = Date.parse('2026-12-06T12:00:00Z');
const REFRESH = 1000;

const BACKLOG = summary({ id: '1', vikunjaId: 101, title: 'Plan it', status: 'BACKLOG' });
const RUNNING = summary({ id: '2', vikunjaId: 102, title: 'Build it', status: 'RUNNING', agent: 'codex' });
const DONE = summary({ id: '3', vikunjaId: 103, title: 'Ship it', status: 'DONE' });
const REVIEW = summary({ id: '4', vikunjaId: 104, title: 'Check it', status: 'REVIEW', local: true });
const EPIC = { id: '13', vikunjaId: 113, title: 'Epic' };
const FULL = boardPage(board([BACKLOG, RUNNING, DONE, REVIEW], [{ task: '2', parent: EPIC }]));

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

function renderPage(over: Partial<{ load: ReturnType<typeof loader>; send: ReturnType<typeof sender> }> = {}) {
	const load = over.load ?? loader(FULL);
	const send = over.send ?? sender();
	let n = 0;
	render(BoardPage, {
		project: 'gordon',
		load,
		send,
		newKey: () => `key-${++n}`,
		now: () => NOW,
		refreshMs: REFRESH
	});
	return { load, send };
}

describe('BoardPage', () => {
	it("shows a column per status with its count and cards, the project's links", async () => {
		const { load } = renderPage();
		await settle();
		expect(load).toHaveBeenCalledWith('gordon');
		const headings = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent?.replace(/\s+/g, ' ').trim());
		expect(headings).toEqual([
			'backlog 1',
			'queued 0',
			'running 1',
			'waiting on you 0',
			'review 1',
			'done 1',
			"won't do 0"
		]);
		const running = within(column('running')).getByRole('listitem');
		expect(running.textContent?.replace(/\s+/g, ' ').trim()).toBe('#102 Build it subtask of Epic do codex 1h ago');
		expect(running.querySelector('time')?.getAttribute('title')).toBe('Dec 6, 2026, 11:00 UTC');
		expect(within(running).getByRole('link').getAttribute('href')).toBe('/tasks/2');
		const projects = within(screen.getByRole('navigation', { name: 'Projects' })).getAllByRole('link');
		expect(projects.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['All projects', '/board', null],
			['gordon', '/board/gordon', 'page'],
			['vigie', '/board/vigie', null]
		]);
	});

	it("stripes a subtask in its parent's tone and leaves other cards plain", async () => {
		renderPage();
		await settle();
		const stripe = card('Build it').querySelector('.stripe')!;
		// Parent 13: 13 mod 6 = 1, tone 2.
		expect(stripe.className).toContain('parent-2');
		expect(stripe.getAttribute('title')).toBe('Subtask of #113 Epic');
		expect(card('Plan it').querySelector('.stripe')).toBeNull();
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
		const archived = summary({ id: '9', vikunjaId: 109, title: 'Old one', status: 'BACKLOG', archived: true });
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
