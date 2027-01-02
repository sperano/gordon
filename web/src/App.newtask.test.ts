// Task creation from the shell: the nav button, the n shortcut and /new,
// through the web API's transport.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { board, projectEntry } from './lib/board.fixture';
import { OPTIONS, parsed } from './lib/newtask.fixture';
import { CREATE_POLL_MS } from './lib/newtaskoutcome';

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const loadProjects = async () => [];

interface Body {
	query: string;
	variables: Record<string, unknown>;
}

/** A web API answering the task creation queries, recording each body. */
function api() {
	const bodies: Body[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		const body = JSON.parse(init.body as string) as Body;
		bodies.push(body);
		let data: unknown;
		if (body.query.includes('newTaskOptions')) {
			data = { newTaskOptions: OPTIONS };
		} else if (body.query.includes('parseQuickAdd')) {
			const project = OPTIONS.find((o) => o.project === body.variables.project);
			data = {
				parseQuickAdd: parsed(body.variables.line as string, {
					project: project?.project ?? null,
					agent: project?.defaultAgent,
					mode: project?.defaultMode,
					effort: project?.defaultEffort
				})
			};
		} else if (body.query.includes('createTaskOutcome')) {
			data = { createTaskOutcome: { state: 'RECORDED', unchanged: false, reason: null, task: '42' } };
		} else if (body.query.includes('board(')) {
			data = { board: board([], [], body.variables.project as string | null), projectList: [projectEntry('wiki')] };
		} else {
			data = { createTask: { project: body.variables.project, command: 'create-task', duplicate: false } };
		}
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function mount(pathname: string, fetchFn: Fetch, go: (href: string) => void = () => {}) {
	const load = vi.fn(async () => EMPTY);
	return render(App, { loadLimits, loadProjects, pathname, load, now: () => 0, fetchFn, newKey: () => 'key-1', go });
}

describe('App task creation', () => {
	it('opens the quick-add line from the nav button', async () => {
		const { fetchFn } = api();
		mount('/', fetchFn);
		expect(screen.queryByRole('dialog')).toBeNull();
		const button = screen.getByRole('button', { name: /New task/ });
		expect(button.getAttribute('aria-keyshortcuts')).toBe('n');
		await fireEvent.click(button);
		await settle();
		expect(screen.getByRole('dialog', { name: 'New task' })).toBeTruthy();
		expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Quick add' }));
	});

	it('opens it on n from any page, and closes it on Escape', async () => {
		const { fetchFn } = api();
		mount('/nowhere', fetchFn);
		await fireEvent.keyDown(document.body, { key: 'n' });
		await settle();
		const line = screen.getByRole('textbox', { name: 'Quick add' });
		// n typed in the line is text, and opens nothing more.
		await fireEvent.keyDown(line, { key: 'n' });
		expect(screen.getAllByRole('dialog')).toHaveLength(1);
		await fireEvent.keyDown(line, { key: 'Escape' });
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])('leaves n with %o to the browser', async (modifier) => {
		const { fetchFn } = api();
		mount('/', fetchFn);
		await fireEvent.keyDown(document.body, { key: 'n', ...modifier });
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it.each(['/board/wiki', '/list/wiki'])('saves a line on %s through the API: a parse, typed fields only, then the tasks read again', async (pathname) => {
		const { bodies, fetchFn } = api();
		mount(pathname, fetchFn);
		await settle();
		bodies.length = 0;
		await fireEvent.keyDown(document.body, { key: 'n' });
		await settle();
		const line = screen.getByRole<HTMLInputElement>('textbox', { name: 'Quick add' });
		await fireEvent.input(line, { target: { value: 'Write it' } });
		await fireEvent.keyDown(line, { key: 'Enter', shiftKey: true });
		await settle();
		expect(bodies.map((b) => b.variables)).toEqual([
			{},
			{ line: 'Write it', project: 'wiki' },
			{
				project: 'wiki',
				key: 'key-1',
				title: 'Write it',
				description: '',
				fields: { mode: 'DO', local: false, manualSteps: false, autoMerge: false, send: true }
			},
			// The board reads again until the new task is on it.
			{ project: 'wiki' }
		]);
		expect(screen.getByRole('status').textContent).toBe('Creating “Write it” in wiki…');
	});

	it('closes the dialog and opens the created task\'s page once Gordon created it', async () => {
		vi.useFakeTimers();
		try {
			const { bodies, fetchFn } = api();
			const go = vi.fn();
			mount('/board/wiki', fetchFn, go);
			await act(() => vi.advanceTimersByTimeAsync(0));
			await fireEvent.keyDown(document.body, { key: 'n' });
			await act(() => vi.advanceTimersByTimeAsync(0));
			const line = screen.getByRole<HTMLInputElement>('textbox', { name: 'Quick add' });
			await fireEvent.input(line, { target: { value: 'Write it' } });
			await fireEvent.keyDown(line, { key: 'Enter' });
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(go).not.toHaveBeenCalled();
			await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
			expect(bodies.filter((b) => b.query.includes('createTaskOutcome')).map((b) => b.variables)).toEqual([
				{ project: 'wiki', key: 'key-1' }
			]);
			expect(go).toHaveBeenCalledExactlyOnceWith('/tasks/42');
			expect(screen.queryByRole('dialog')).toBeNull();
		} finally {
			vi.useRealTimers();
		}
	});

	it('opens the created task\'s page from /new', async () => {
		vi.useFakeTimers();
		try {
			const { fetchFn } = api();
			const go = vi.fn();
			mount('/new', fetchFn, go);
			await act(() => vi.advanceTimersByTimeAsync(0));
			await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: 'Write it' } });
			await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
			await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
			expect(go).toHaveBeenCalledExactlyOnceWith('/tasks/42');
		} finally {
			vi.useRealTimers();
		}
	});

	it('shows the full form at /new, where n is only a letter', async () => {
		const { fetchFn } = api();
		mount('/new', fetchFn);
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('New task');
		expect(screen.getByRole('form', { name: 'New task' })).toBeTruthy();
		await fireEvent.keyDown(document.body, { key: 'n' });
		expect(screen.queryByRole('dialog')).toBeNull();
	});
});
