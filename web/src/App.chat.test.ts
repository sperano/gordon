// The global chat from the shell: its nav link and key go to /chat, which
// shows the global chat task's thread through the web API.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { globalChat } from './lib/globalchat.fixture';
import { FakeSource } from './lib/taskstream.fake';
import { entry, thread } from './lib/thread.fixture';

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], accounts: [] };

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
		const t = thread({ entries: [entry(7, { body: 'what changed?' })], messageModes: ['ASK'] });
		const { entries, truncated, ...side } = t;
		void truncated;
		const { task, ...rest } = side;
		const data = {
			task: { ...task, id: '1000004', kind: 'GLOBAL_CHAT', project: 'global', title: 'Global chat', ...rest, transcript: { entries, next: null } }
		};
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

function mount(pathname: string, fetchFn: Fetch) {
	const go = vi.fn();
	const sources: FakeSource[] = [];
	render(App, {
		pathname,
		go,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsAvailable: async () => false,
		fetchFn,
		newKey: () => 'key-1',
		now: () => 0,
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		}
	});
	return { go, sources };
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
});
