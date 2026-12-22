import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { taskCount, type BoardPage } from './board';
import { board, boardPage, projectEntry, summary } from './board.fixture';
import { BoardReader } from './boardreader.svelte';

const FOLLOW_MS = 100;
const NOW = 5_000;

function pageOf(n: number): BoardPage {
	return boardPage(board(Array.from({ length: n }, (_, i) => summary({ id: String(i + 1) }))));
}

const never = () => false;

function setup(followReads = 3) {
	const load = vi.fn<() => Promise<BoardPage>>().mockResolvedValue(pageOf(0));
	const now = vi.fn(() => NOW);
	const reader = new BoardReader({ load, now, what: 'the board', followMs: FOLLOW_MS, followReads });
	return { load, now, reader };
}

function hideTab() {
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' });
}

function showTab() {
	// Removes the own property, so the prototype's getter answers again.
	delete (document as { visibilityState?: unknown }).visibilityState;
}

const flush = () => vi.advanceTimersByTimeAsync(0);

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
	showTab();
});

describe('BoardReader refresh', () => {
	it('stores the page and clears the error', async () => {
		const { load, reader } = setup();
		load.mockRejectedValueOnce(new Error('down'));
		await reader.refresh();
		expect(reader.error).toBe('Could not read the board: down');
		await reader.refresh();
		expect(reader.page).toEqual(pageOf(0));
		expect(reader.error).toBeUndefined();
	});

	it('keeps the last page under the error of a failed read', async () => {
		const { load, reader } = setup();
		load.mockResolvedValueOnce(pageOf(2));
		await reader.refresh();
		load.mockRejectedValueOnce(new Error('Gordon is unreachable'));
		await reader.refresh();
		expect(reader.page).toEqual(pageOf(2));
		expect(reader.error).toBe('Could not read the board: Gordon is unreachable');
	});

	it('says a rejection that is not an Error by its text', async () => {
		const { load, reader } = setup();
		load.mockRejectedValueOnce('boom');
		await reader.refresh();
		expect(reader.error).toBe('Could not read the board: boom');
	});

	it('names what it could not read', async () => {
		const load = vi.fn<() => Promise<BoardPage>>().mockRejectedValue(new Error('x'));
		const reader = new BoardReader({ load, now: () => NOW, what: 'the tasks' });
		await reader.refresh();
		expect(reader.error).toBe('Could not read the tasks: x');
	});

	it('sets readAt from now() after a success and after a failure', async () => {
		const { load, now, reader } = setup();
		expect(reader.readAt).toBe(0);
		now.mockReturnValueOnce(111);
		await reader.refresh();
		expect(reader.readAt).toBe(111);
		load.mockRejectedValueOnce(new Error('x'));
		now.mockReturnValueOnce(222);
		await reader.refresh();
		expect(reader.readAt).toBe(222);
	});

	it('returns the same promise during a read and does not read again', async () => {
		const { load, reader } = setup();
		let release: (p: BoardPage) => void = () => {};
		load.mockReturnValueOnce(new Promise<BoardPage>((r) => (release = r)));
		const first = reader.refresh();
		const second = reader.refresh();
		expect(second).toBe(first);
		release(pageOf(1));
		await first;
		expect(load).toHaveBeenCalledTimes(1);
		expect(reader.page).toEqual(pageOf(1));
	});

	it('reads once more after the read under way for refresh(true)', async () => {
		const { load, reader } = setup();
		let release: (p: BoardPage) => void = () => {};
		load.mockReturnValueOnce(new Promise<BoardPage>((r) => (release = r)));
		load.mockResolvedValueOnce(pageOf(3));
		const first = reader.refresh();
		const again = reader.refresh(true);
		expect(again).toBe(first);
		reader.refresh(true);
		release(pageOf(1));
		await first;
		expect(load).toHaveBeenCalledTimes(2);
		expect(reader.page).toEqual(pageOf(3));
	});

	it('reads anew once the read has ended', async () => {
		const { load, reader } = setup();
		await reader.refresh();
		await reader.refresh();
		expect(load).toHaveBeenCalledTimes(2);
	});
});

describe('BoardReader follow', () => {
	it('reads now and stops when the board already shows the change', async () => {
		const { load, reader } = setup();
		await reader.follow(() => true);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 10);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('reads every followMs until the board shows the change', async () => {
		const { load, reader } = setup(10);
		load.mockResolvedValueOnce(pageOf(0));
		load.mockResolvedValueOnce(pageOf(0));
		load.mockResolvedValueOnce(pageOf(0));
		load.mockResolvedValueOnce(pageOf(1));
		await reader.follow((b) => taskCount(b) === 1);
		expect(load).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS - 1);
		expect(load).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(1);
		expect(load).toHaveBeenCalledTimes(2);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(3);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(4);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(4);
	});

	it('gives up after followReads ticks', async () => {
		const { load, reader } = setup(3);
		await reader.follow(never);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(1 + 3);
	});

	it('skips the read of a hidden tab but counts the tick', async () => {
		const { load, reader } = setup(3);
		await reader.follow(never);
		hideTab();
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 2);
		expect(load).toHaveBeenCalledTimes(1);
		showTab();
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(2);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('ends a follow of a tab hidden throughout within followReads ticks', async () => {
		const { load, reader } = setup(3);
		await reader.follow(never);
		hideTab();
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 3);
		showTab();
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('keeps all the reads of a follow added while a tick read is under way', async () => {
		const { load, reader } = setup(2);
		await reader.follow(never);
		expect(load).toHaveBeenCalledTimes(1);

		await vi.advanceTimersByTimeAsync(FOLLOW_MS / 2);
		let release: (p: BoardPage) => void = () => {};
		load.mockReturnValueOnce(new Promise<BoardPage>((r) => (release = r)));
		const added = reader.follow(never);
		expect(load).toHaveBeenCalledTimes(2);

		// The tick at FOLLOW_MS joins the read under way and asks for one more.
		await vi.advanceTimersByTimeAsync(FOLLOW_MS / 2);
		expect(load).toHaveBeenCalledTimes(2);
		release(pageOf(0));
		await added;
		await flush();
		expect(load).toHaveBeenCalledTimes(3);

		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(4);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(5);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(5);
	});
});

describe('BoardReader stop', () => {
	it('is not stopped at first', () => {
		expect(setup().reader.stopped).toBe(false);
	});

	it('ends the follows and reports stopped', async () => {
		const { load, reader } = setup(10);
		await reader.follow(never);
		reader.stop();
		expect(reader.stopped).toBe(true);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 5);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('does nothing for a follow after stop', async () => {
		const { load, reader } = setup(10);
		reader.stop();
		await reader.follow(never);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 5);
		expect(load).not.toHaveBeenCalled();
	});

	it('starts no timer for a follow whose read ends after stop', async () => {
		const { load, reader } = setup(10);
		let release: (p: BoardPage) => void = () => {};
		load.mockReturnValueOnce(new Promise<BoardPage>((r) => (release = r)));
		const following = reader.follow(never);
		reader.stop();
		release(pageOf(0));
		await following;
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 5);
		expect(load).toHaveBeenCalledTimes(1);
	});
});

describe('BoardReader created', () => {
	it('does nothing when the board does not show the project', async () => {
		const { load, reader } = setup();
		await reader.refresh();
		reader.created('vigie', 'gordon');
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 5);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('does nothing when every project is shown and the project is archived', async () => {
		const { load, reader } = setup();
		load.mockResolvedValueOnce(boardPage(board([]), [projectEntry('old', { archived: true })]));
		await reader.refresh();
		reader.created(null, 'old');
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 5);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('follows until the task count grows', async () => {
		const { load, reader } = setup(10);
		load.mockResolvedValueOnce(pageOf(1));
		await reader.refresh();
		load.mockResolvedValueOnce(pageOf(1));
		load.mockResolvedValueOnce(pageOf(1));
		load.mockResolvedValueOnce(pageOf(2));
		reader.created('gordon', 'gordon');
		await flush();
		expect(load).toHaveBeenCalledTimes(2);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(3);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS);
		expect(load).toHaveBeenCalledTimes(4);
		expect(reader.page).toEqual(pageOf(2));
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(4);
	});

	it('settles on the first read when there is no page yet', async () => {
		const { load, reader } = setup(10);
		reader.created(null, 'gordon');
		await flush();
		expect(load).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(FOLLOW_MS * 20);
		expect(load).toHaveBeenCalledTimes(1);
	});
});
