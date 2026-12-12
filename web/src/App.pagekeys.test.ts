// The b and B shortcuts: from any other page to the board and the builds page.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, projectEntry } from './lib/board.fixture';
import type { BuildsStatus } from './lib/builds';
import { OPTIONS } from './lib/newtask.fixture';

const EMPTY = { waitingOnYou: [], readyToMerge: [], review: [], accounts: [] };
/** A web API answering the quick-add line's options and an empty board. */
const fetchFn: Fetch = async (_input, init) => {
	const { query } = JSON.parse(init.body as string);
	const data = query.includes('newTaskOptions')
		? { newTaskOptions: OPTIONS }
		: { board: board([], [], null), projectList: [projectEntry('gordon')] };
	return new Response(JSON.stringify({ data }), { status: 200 });
};
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

async function mount(pathname: string, builds: BuildsStatus = 'UP') {
	const go = vi.fn();
	render(App, {
		pathname,
		go,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsStatus: async () => builds,
		subscribeBuilds: () => () => {},
		now: () => 0,
		fetchFn
	});
	await settle();
	return go;
}

describe('App board shortcut', () => {
	it('names b on the Board link', async () => {
		await mount('/nowhere');
		const link = screen.getByRole('link', { name: 'Board' });
		expect(link.getAttribute('aria-keyshortcuts')).toBe('b');
		expect(link.querySelector('kbd')?.textContent).toBe('b');
	});

	it.each(['/', '/nowhere', '/settings', '/builds', '/list/gordon'])(
		'goes to the board on b from %s',
		async (pathname) => {
			const go = await mount(pathname);
			await fireEvent.keyDown(document.body, { key: 'b' });
			expect(go).toHaveBeenCalledExactlyOnceWith('/board');
		}
	);

	it.each(['/board', '/board/gordon'])('stays put on b at %s', async (pathname) => {
		const go = await mount(pathname);
		await fireEvent.keyDown(document.body, { key: 'b' });
		expect(go).not.toHaveBeenCalled();
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])(
		'leaves b with %o to the browser',
		async (modifier) => {
			const go = await mount('/nowhere');
			await fireEvent.keyDown(document.body, { key: 'b', ...modifier });
			expect(go).not.toHaveBeenCalled();
		}
	);

	it('leaves b typed in a text field as text', async () => {
		const go = await mount('/new');
		const title = await screen.findByRole('textbox', { name: 'Title' });
		await fireEvent.keyDown(title, { key: 'b' });
		await fireEvent.keyDown(title, { key: 'B', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('leaves b and B alone while the quick-add line is open', async () => {
		const go = await mount('/nowhere');
		await fireEvent.keyDown(document.body, { key: 'n' });
		await settle();
		const line = screen.getByRole('textbox', { name: 'Quick add' });
		await fireEvent.keyDown(line, { key: 'b' });
		await fireEvent.keyDown(document.body, { key: 'b' });
		await fireEvent.keyDown(document.body, { key: 'B', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});
});

describe('App builds shortcut', () => {
	it('names Shift+B on the Builds link', async () => {
		await mount('/nowhere');
		const link = screen.getByRole('link', { name: 'Builds' });
		expect(link.getAttribute('aria-keyshortcuts')).toBe('Shift+B');
		expect(link.querySelector('kbd')?.textContent).toBe('B');
	});

	it.each(['/', '/board', '/settings'])('goes to the builds page on Shift+B from %s', async (pathname) => {
		const go = await mount(pathname);
		await fireEvent.keyDown(document.body, { key: 'B', shiftKey: true });
		expect(go).toHaveBeenCalledExactlyOnceWith('/builds');
	});

	it('stays put on Shift+B at the builds page', async () => {
		const go = await mount('/builds');
		await fireEvent.keyDown(document.body, { key: 'B', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('does nothing on Shift+B while the builds are off', async () => {
		const go = await mount('/nowhere', 'OFF');
		await fireEvent.keyDown(document.body, { key: 'B', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('does nothing on B without Shift (Caps Lock)', async () => {
		const go = await mount('/nowhere');
		await fireEvent.keyDown(document.body, { key: 'B' });
		expect(go).not.toHaveBeenCalled();
	});

	it('goes to the builds page on Shift+B with Caps Lock on (a lowercase b)', async () => {
		const go = await mount('/nowhere');
		await fireEvent.keyDown(document.body, { key: 'b', shiftKey: true });
		expect(go).toHaveBeenCalledExactlyOnceWith('/builds');
	});

	it('does nothing on Shift+B with Caps Lock on at the builds page', async () => {
		const go = await mount('/builds');
		await fireEvent.keyDown(document.body, { key: 'b', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('does nothing on Shift+B with Caps Lock on while the builds are off', async () => {
		const go = await mount('/nowhere', 'OFF');
		await fireEvent.keyDown(document.body, { key: 'b', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('leaves Shift+B with Ctrl to the browser', async () => {
		const go = await mount('/nowhere');
		await fireEvent.keyDown(document.body, { key: 'B', shiftKey: true, ctrlKey: true });
		expect(go).not.toHaveBeenCalled();
	});
});
