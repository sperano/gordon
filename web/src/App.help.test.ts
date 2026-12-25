// The help page: its route, its navigation link and its ? shortcut.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, projectEntry } from './lib/board.fixture';

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
/** A web API answering an empty board. */
const fetchFn: Fetch = async () =>
	new Response(JSON.stringify({ data: { board: board([], [], null), projectList: [projectEntry('gordon')] } }), {
		status: 200
	});
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

async function mount(pathname: string) {
	const go = vi.fn();
	render(App, {
		pathname,
		go,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsAvailable: async () => true,
		subscribeBuilds: () => () => {},
		now: () => 0,
		fetchFn
	});
	await settle();
	return go;
}

describe('App help page', () => {
	it('shows the help page at /help under the Help heading', async () => {
		await mount('/help');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Help');
		expect(screen.getByRole('navigation', { name: 'Help contents' })).toBeTruthy();
		expect(screen.getByRole('link', { name: 'Help' }).getAttribute('aria-current')).toBe('page');
	});

	it('names ? on the Help link', async () => {
		await mount('/nowhere');
		const link = screen.getByRole('link', { name: 'Help' });
		expect(link.getAttribute('href')).toBe('/help');
		expect(link.getAttribute('aria-keyshortcuts')).toBe('?');
		expect(link.getAttribute('aria-current')).toBeNull();
		expect(link.querySelector('kbd')?.textContent).toBe('?');
	});

	it.each(['/', '/board', '/tasks/12'])('goes to the help page on ? from %s', async (pathname) => {
		const go = await mount(pathname);
		await fireEvent.keyDown(document.body, { key: '?', shiftKey: true });
		expect(go).toHaveBeenCalledExactlyOnceWith('/help');
	});

	it('stays put on ? at the help page', async () => {
		const go = await mount('/help');
		await fireEvent.keyDown(document.body, { key: '?', shiftKey: true });
		expect(go).not.toHaveBeenCalled();
	});

	it('leaves ? with Ctrl to the browser', async () => {
		const go = await mount('/nowhere');
		await fireEvent.keyDown(document.body, { key: '?', shiftKey: true, ctrlKey: true });
		expect(go).not.toHaveBeenCalled();
	});
});
