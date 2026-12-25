// The chats from the shell: the nav link goes to /chat, which shows the
// global chat task's thread through the web API, and the c key to the
// chat of the project on screen (/chat/{project}) when it has an ask
// Session, else the global one.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, projectEntry } from './lib/board.fixture';
import { globalChat } from './lib/globalchat.fixture';
import { FakeSource } from './lib/taskstream.fake';
import { entry, thread } from './lib/thread.fixture';

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };

interface Body {
	query: string;
	variables: Record<string, unknown>;
}

/** A web API answering the global chat and its task's thread, recording each body. */
function api() {
	const bodies: Body[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		const body = JSON.parse(init.body as string) as Body;
		bodies.push(body);
		if (body.query.includes('globalChat')) {
			return new Response(JSON.stringify({ data: { globalChat: globalChat() } }), { status: 200 });
		}
		if (body.query.includes('board(')) {
			const data = { board: board([], [], body.variables.project as string | null), projectList: [projectEntry('sillage')] };
			return new Response(JSON.stringify({ data }), { status: 200 });
		}
		if (body.query.includes('chatProjects')) {
			return new Response(JSON.stringify({ data: { chatProjects: ['gordon', 'sillage'] } }), { status: 200 });
		}
		if (body.query.includes('openProjectChat')) {
			const chat = { id: '1000009', project: body.variables.project, session: 'ask-gordon', variant: 'claude-fable' };
			return new Response(JSON.stringify({ data: { openProjectChat: chat } }), { status: 200 });
		}
		const t = thread({ entries: [entry(7, { body: 'what changed?' })], messageModes: ['ASK'] });
		const { entries, truncated, ...side } = t;
		void truncated;
		const { task, ...rest } = side;
		const chat =
			body.variables.id === '1000009'
				? { id: '1000009', kind: 'PROJECT_CHAT', project: 'gordon', title: 'gordon chat' }
				: { id: '1000004', kind: 'GLOBAL_CHAT', project: 'global', title: 'Global chat' };
		const data = { task: { ...task, ...chat, ...rest, transcript: { entries, next: null } } };
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

function mount(
	pathname: string,
	fetchFn: Fetch,
	// Without loadChatProjects, the shell reads them through fetchFn as it does by default.
	{ loadChatProjects }: { loadChatProjects?: () => Promise<string[]> } = { loadChatProjects: async () => ['gordon', 'sillage'] }
) {
	const go = vi.fn();
	const sources: FakeSource[] = [];
	const { rerender } = render(App, {
		pathname,
		go,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsAvailable: async () => false,
		loadChatProjects,
		fetchFn,
		newKey: () => 'key-1',
		now: () => 0,
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		}
	});
	return { go, sources, rerender };
}

async function settle() {
	await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
}

describe('App global chat', () => {
	it('links /chat from the navigation and names its shortcut', () => {
		mount('/nowhere', api().fetchFn);
		const link = screen.getByRole('link', { name: 'Chat' });
		expect(link.getAttribute('href')).toBe('/chat');
		expect(link.getAttribute('aria-keyshortcuts')).toBe('c');
		expect(link.getAttribute('aria-current')).toBeNull();
	});

	it('goes to /chat on bare c, not from a text field', async () => {
		const { go } = mount('/nowhere', api().fetchFn);
		const editable = document.createElement('textarea');
		document.body.append(editable);
		editable.focus();
		await fireEvent.keyDown(editable, { key: 'c' });
		editable.remove();
		expect(go).not.toHaveBeenCalled();
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go.mock.calls).toEqual([['/chat']]);
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])('leaves c with %o to the browser', async (modifier) => {
		const { go } = mount('/nowhere', api().fetchFn);
		await fireEvent.keyDown(document.body, { key: 'c', ...modifier });
		expect(go).not.toHaveBeenCalled();
	});

	it("shows the global chat task's thread at /chat, where c goes nowhere", async () => {
		const { bodies, fetchFn } = api();
		const { go, sources } = mount('/chat', fetchFn);
		await settle();
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Global chat');
		expect(screen.getByRole('link', { name: 'Chat' }).getAttribute('aria-current')).toBe('page');
		expect(bodies.filter((b) => b.query.includes('query Task(')).map((b) => b.variables)).toEqual([{ id: '1000004' }]);
		expect(sources.map((s) => s.url)).toEqual(['/api/tasks/1000004/events?after=7']);
		expect(screen.getByText('claude-opus-5-5[1m]')).toBeTruthy();
		expect(screen.getByText('what changed?')).toBeTruthy();
		expect(document.title).toBe('Global chat · gordon');
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go).not.toHaveBeenCalled();
	});

	it('says why the chat cannot be read, and reads it again on demand', async () => {
		let fail = true;
		const { fetchFn } = api();
		mount('/chat', async (input, init) =>
			fail ? new Response(JSON.stringify({ errors: [{ message: 'database unavailable' }] }), { status: 200 }) : fetchFn(input, init)
		);
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not read the global chat: database unavailable');
		fail = false;
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await settle();
		await settle();
		expect(screen.getByText('what changed?')).toBeTruthy();
	});

	it("shows a project's chat at /chat/{project}, its Session named, under a picker of every chat", async () => {
		const { bodies, fetchFn } = api();
		const { go, sources } = mount('/chat/gordon', fetchFn);
		await settle();
		await settle();
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('gordon/Chat');
		// The page and its header share one open.
		expect(bodies.filter((b) => b.query.includes('openProjectChat')).map((b) => b.variables)).toEqual([{ project: 'gordon' }]);
		expect(bodies.filter((b) => b.query.includes('query Task(')).map((b) => b.variables)).toEqual([{ id: '1000009' }]);
		expect(sources.map((s) => s.url)).toEqual(['/api/tasks/1000009/events?after=7']);
		expect(screen.getByRole('heading', { level: 2, name: 'gordon chat' })).toBeTruthy();
		expect(screen.getByText('ask-gordon')).toBeTruthy();
		expect(screen.getByText('what changed?')).toBeTruthy();
		expect(document.title).toBe('gordon chat · gordon');
		const picker = screen.getByRole('navigation', { name: 'Chats' });
		const links = [...picker.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')]);
		expect(links).toEqual([
			['Global', '/chat', null],
			['gordon', '/chat/gordon', 'page'],
			['sillage', '/chat/sillage', null]
		]);
		expect(screen.queryByRole('link', { name: 'Project chat' })).toBeNull();
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go).not.toHaveBeenCalled();
	});

	it("goes to the project's chat on c from its board, which links it beside the heading", async () => {
		const { go } = mount('/board/sillage', api().fetchFn);
		await settle();
		expect(screen.getByRole('link', { name: 'Project chat' }).getAttribute('href')).toBe('/chat/sillage');
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go.mock.calls).toEqual([['/chat/sillage']]);
	});

	it('neither links nor goes to the chat of a project without an ask Session: c goes to the global chat', async () => {
		const { go } = mount('/board/wiki', api().fetchFn);
		await settle();
		expect(screen.queryByRole('link', { name: 'Project chat' })).toBeNull();
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go.mock.calls).toEqual([['/chat']]);
	});

	it("says why a project's chat cannot be read", async () => {
		const { fetchFn } = api();
		mount('/chat/wiki', async (input, init) => {
			const body = JSON.parse(init.body as string) as Body;
			if (body.query.includes('openProjectChat')) {
				return new Response(JSON.stringify({ errors: [{ message: 'the project has no ask Session: it has no chat: "wiki"' }] }), {
					status: 200
				});
			}
			return fetchFn(input, init);
		});
		await settle();
		expect(screen.getByRole('alert').textContent).toContain(
			'Could not read the wiki chat: the project has no ask Session: it has no chat: "wiki"'
		);
	});

	it('reads the chat projects once for the shell and the chat page alike', async () => {
		const { bodies, fetchFn } = api();
		mount('/chat/gordon', fetchFn, {});
		await settle();
		await settle();
		await settle();
		expect(bodies.filter((b) => b.query.includes('chatProjects')).length).toBe(1);
		const picker = screen.getByRole('navigation', { name: 'Chats' });
		expect([...picker.querySelectorAll('a')].map((a) => a.getAttribute('href'))).toEqual(['/chat', '/chat/gordon', '/chat/sillage']);
	});

	it("reads the chat projects through the chat page's API by default, which links the project's chat", async () => {
		const { bodies, fetchFn } = api();
		mount('/board/sillage', fetchFn, {});
		await settle();
		expect(bodies.filter((b) => b.query.includes('chatProjects')).length).toBe(1);
		expect(screen.getByRole('link', { name: 'Project chat' }).getAttribute('href')).toBe('/chat/sillage');
	});

	it("waits for the chat projects when c is pressed before they are read, then goes to the project's chat", async () => {
		let answer: (names: string[]) => void = () => undefined;
		const pending = new Promise<string[]>((resolve) => (answer = resolve));
		const { go } = mount('/board/sillage', api().fetchFn, { loadChatProjects: () => pending });
		await fireEvent.keyDown(document.body, { key: 'c' });
		await fireEvent.keyDown(document.body, { key: 'c' });
		expect(go).not.toHaveBeenCalled();
		answer(['gordon', 'sillage']);
		await settle();
		expect(go.mock.calls).toEqual([['/chat/sillage']]);
	});

	it('goes to the chat of the project on screen when c was pressed, not of the one shown when the read lands', async () => {
		let answer: (names: string[]) => void = () => undefined;
		const pending = new Promise<string[]>((resolve) => (answer = resolve));
		const { go, rerender } = mount('/board/sillage', api().fetchFn, { loadChatProjects: () => pending });
		await fireEvent.keyDown(document.body, { key: 'c' });
		await rerender({ pathname: '/board/gordon' });
		answer(['gordon', 'sillage']);
		await settle();
		expect(go.mock.calls).toEqual([['/chat/sillage']]);
	});

	it('neither links a project chat nor goes to one when the chat projects cannot be read: c goes to the global chat', async () => {
		const { go } = mount('/board/gordon', api().fetchFn, {
			loadChatProjects: async () => {
				throw new Error('database unavailable');
			}
		});
		await settle();
		expect(screen.queryByRole('link', { name: 'Project chat' })).toBeNull();
		await fireEvent.keyDown(document.body, { key: 'c' });
		await settle();
		expect(go.mock.calls).toEqual([['/chat']]);
	});
});
