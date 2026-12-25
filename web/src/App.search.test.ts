// The search page in the shell: its link, the / shortcut, its query read
// from the address and sent through the web API.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { OPTIONS } from './lib/newtask.fixture';

/** No project has a chat, so the shell sends no chat read through fetchFn. */
const loadChatProjects = async (): Promise<string[]> => [];

// One more than the 50 tasks the search page shows, pinned here rather than
// read from search.ts so a page asking for only 50 fails.
const WIRE_LIMIT = 51;

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };

function mount(pathname: string, search = '', fetchFn?: Fetch) {
	const go = vi.fn();
	const replaceURL = vi.fn();
	render(App, {
		pathname,
		search,
		go,
		replaceURL,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsAvailable: async () => false,
		now: () => 0,
		fetchFn:
			fetchFn ?? (async () => new Response(JSON.stringify({ data: { newTaskOptions: OPTIONS } }), { status: 200 })),
		loadChatProjects
	});
	return { go, replaceURL };
}

describe('App search', () => {
	it('names / on the Search link, current on the search page', () => {
		mount('/search');
		const link = screen.getByRole('link', { name: 'Search' });
		expect(link.getAttribute('href')).toBe('/search');
		expect(link.getAttribute('aria-keyshortcuts')).toBe('/');
		expect(link.querySelector('kbd')?.textContent).toBe('/');
		expect(link.getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Search');
	});

	it.each(['/', '/nowhere', '/new'])('goes to the search page on / from %s', async (pathname) => {
		const { go } = mount(pathname);
		await fireEvent.keyDown(document.body, { key: '/' });
		expect(go).toHaveBeenCalledExactlyOnceWith('/search');
	});

	it('stays put on / at the search page', async () => {
		const { go } = mount('/search');
		await fireEvent.keyDown(document.body, { key: '/' });
		expect(go).not.toHaveBeenCalled();
	});

	it('leaves / with a modifier, or typed in a text field, alone', async () => {
		const { go } = mount('/new');
		await fireEvent.keyDown(document.body, { key: '/', ctrlKey: true });
		const title = await screen.findByRole('textbox', { name: 'Title' });
		await fireEvent.keyDown(title, { key: '/' });
		expect(go).not.toHaveBeenCalled();
	});

	it("searches the address's query through the web API", async () => {
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			const task = { id: '9', project: 'gordon', title: 'Find tasks', status: 'BACKLOG',
				archived: false, updatedAt: '1970-01-01T00:00:00Z' };
			return new Response(JSON.stringify({ data: { searchTasks: [task] } }), { status: 200 });
		};
		const { replaceURL } = mount('/search', '?q=find%20tasks', fetchFn);
		await act(() => new Promise((r) => setTimeout(r, 0)));
		expect(bodies.map((b) => b.variables)).toEqual([{ query: 'find tasks', limit: WIRE_LIMIT }]);
		expect(bodies[0].query).toContain('searchTasks(query: $query, limit: $limit)');
		expect(screen.getByRole('link', { name: 'Find tasks' }).getAttribute('href')).toBe('/tasks/9');
		expect(replaceURL).toHaveBeenCalledExactlyOnceWith('/search?q=find+tasks');
	});
});
