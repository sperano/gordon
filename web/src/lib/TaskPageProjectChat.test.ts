// A project's chat task page: the global chat's page, with the project's
// chat named and the ask Session answering it in the header, and the
// project reported to the shell.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { MarkChatRead } from './chatreads';
import type { CommandsApi } from './commands';
import { fakeApi } from './newtask.fixture';
import type { ProjectChatApi } from './projectchat';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { entry, related, thread } from './thread.fixture';

const REPLY = entry(31, { source: 'gordon', author: 'claude-opus', kind: 'agent_reply', detail: 'ask', body: 'Two are open' });
const CHAT = { id: '1000009', project: 'sillage', session: 'ask-sillage', variant: 'claude-fable' };

/** Sillage's chat task: side fields a project's task would show filled, to see them left out. */
function chatThread(over: Partial<Thread> = {}): Thread {
	const t = thread({
		messageModes: ['ASK'],
		description: 'never shown',
		descriptionFormat: 'MARKDOWN',
		relations: { parents: [], subtasks: [related('3', 'Child task')], blockedBy: [], blocking: [], related: [] },
		entries: [REPLY],
		...over
	});
	return { ...t, task: { ...t.task, id: '1000009', kind: 'PROJECT_CHAT', project: 'sillage', title: 'sillage chat', status: 'BACKLOG' } };
}

function setup(
	t: Thread = chatThread(),
	chats?: ProjectChatApi,
	markChatRead?: MarkChatRead,
	decide?: (d: 'approve' | 'reject', id: string, key: string, proposals: string[]) => Promise<unknown>
) {
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => ({ task: '1000009', command: 'ask', duplicate: false })),
		retract: vi.fn(),
		command: vi.fn(),
		setAgent: vi.fn(),
		setResources: vi.fn(),
		setAccount: vi.fn(),
		moveTask: vi.fn(),
		setMode: vi.fn(),
		approvePlan: vi.fn(),
		keepPlan: vi.fn(),
		planNow: vi.fn(),
		cancelPlanning: vi.fn(),
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
	const { api, created } = fakeApi();
	const onproject = vi.fn();
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	render(TaskPage, {
		id: '1000009',
		load: async () => t,
		loadSide: async () => side,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (render: () => void) => render(),
		commands,
		tasks: api,
		relations: { set: vi.fn(), outcome: vi.fn() },
		attach: { attach: vi.fn() } as never,
		newKey: () => 'k1',
		onproject,
		projectChats: chats,
		markChatRead,
		decide: decide as never
	});
	return { commands, created, onproject };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe("TaskPage of a project's chat", () => {
	it('names the chat and the Session answering it, in place of the task header, and reports its project', async () => {
		const open = vi.fn(async () => CHAT);
		const { onproject } = setup(chatThread(), { projects: vi.fn(), open });
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('sillage chat');
		expect(screen.getByTitle("The variant the project's chat Session runs").textContent).toBe('claude-fable');
		expect(screen.getByTitle("The project's chat Session").textContent).toBe('ask-sillage');
		expect(open.mock.calls).toEqual([['sillage']]);
		expect(onproject.mock.calls).toEqual([['sillage']]);
		expect(document.title).toBe('sillage chat · gordon');
	});

	it('shows the tasks its asks proposed, decided on the chat task', async () => {
		const decide = vi.fn(async (d: string, id: string) => ({ task: id, command: `${d}-subtasks`, duplicate: false }));
		const proposed = {
			proposals: [
				{ id: '4', title: 'Filed', standalone: true, mode: 'DO' as const, state: 'PROPOSED' as const, task: '40', blockedBy: [], outcome: null }
			],
			wake: null
		};
		setup(chatThread({ agentSubtasks: proposed }), undefined, undefined, decide);
		await settle();
		const panel = screen.getByRole('region', { name: 'Agent subtasks' });
		expect(within(panel).getByRole('link', { name: 'Filed' }).getAttribute('href')).toBe('/tasks/40');
		await fireEvent.click(within(panel).getByRole('button', { name: 'Reject' }));
		await settle();
		expect(decide).toHaveBeenCalledExactlyOnceWith('reject', '1000009', 'k1', ['4']);
	});

	it('shows no proposals panel on a chat with none', async () => {
		setup();
		await settle();
		expect(screen.queryByRole('region', { name: 'Agent subtasks' })).toBeNull();
	});

	it('names the chat alone without the API', async () => {
		setup();
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('sillage chat');
		expect(screen.queryByTitle("The project's chat Session")).toBeNull();
	});

	it('says why the Session could not be read', async () => {
		setup(chatThread(), { projects: vi.fn(), open: vi.fn(async () => Promise.reject(new Error('down'))) });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe("Could not read the project's Session: down");
	});

	it("leaves out the tabs, the task's fields, relations, description and commands", async () => {
		setup();
		await settle();
		expect(screen.queryByRole('navigation', { name: 'Task views' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Relations' })).toBeNull();
		expect(screen.queryByText('never shown')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
		expect(screen.getByRole('region', { name: 'Attachments' })).toBeTruthy();
	});

	it('keeps the thread and a reply box sending as ask with no mode to pick', async () => {
		const { commands } = setup();
		await settle();
		expect(screen.getByText('Two are open')).toBeTruthy();
		expect(screen.queryByRole('group', { name: 'Send as' })).toBeNull();
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'and now?' } });
		await fireEvent.keyDown(screen.getByRole('textbox', { name: 'Message' }), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(commands.sendMessage).toHaveBeenCalledWith('1000009', 'k1', 'ASK', 'and now?');
	});

	it("branches a message into a plain new task of the chat's project, with no parent", async () => {
		// wiki, not the new-task options' first project, so the draft is seen to take the chat's.
		const t = chatThread();
		const { created } = setup({ ...t, task: { ...t.task, project: 'wiki', title: 'wiki chat' } });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Branch into a new task' }));
		await settle();
		const dialog = within(screen.getByRole('dialog', { name: 'Branch into a new task' }));
		expect(dialog.getByLabelText<HTMLTextAreaElement>('Idea').value).toBe(
			'Two are open\n\n> Two are open\n\nBranched from a message by claude-opus in the wiki chat.\n'
		);
		await fireEvent.click(dialog.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created).toHaveLength(1);
		expect(created[0].draft).toMatchObject({ project: 'wiki', title: '', relations: [] });
		expect(created[0].draft.branchedFrom).toBeUndefined();
	});

	it("restarts the project's chat Session from the header, naming it, on the chat's task", async () => {
		const { commands } = setup(chatThread(), { projects: vi.fn(), open: vi.fn(async () => CHAT) });
		vi.mocked(commands.command).mockResolvedValue({ task: '1000009', command: 'restart-session', duplicate: false });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		expect(screen.getByRole('group', { name: 'Confirm the restart' }).textContent).toContain(
			'Restart Session ask-sillage?'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		expect(commands.command).toHaveBeenCalledExactlyOnceWith('restartChatSession', '1000009', 'k1');
	});

	it("offers no restart without the project's ask Session", async () => {
		setup(chatThread({ messageModes: [] }));
		await settle();
		expect(screen.queryByRole('button', { name: 'Restart session' })).toBeNull();
	});

	it('says no message can be sent without the project\'s ask Session', async () => {
		setup(chatThread({ messageModes: [] }));
		await settle();
		expect(screen.getByRole('note').textContent?.trim()).toBe(
			"No message can be sent: Gordon's routing configuration gives this project no chat Session."
		);
	});

	it('marks the chat read through the last entry it shows', async () => {
		const mark = vi.fn<MarkChatRead>(async () => true);
		setup(chatThread({ entries: [entry(12, { kind: 'owner_message' }), REPLY] }), undefined, mark);
		await settle();
		expect(mark.mock.calls).toEqual([['1000009', '31']]);
	});

	it('marks a chat shown in a hidden tab once the tab is shown', async () => {
		const visibility = (state: DocumentVisibilityState) =>
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
		const mark = vi.fn<MarkChatRead>(async () => true);
		visibility('hidden');
		try {
			setup(chatThread(), undefined, mark);
			await settle();
			expect(mark).not.toHaveBeenCalled();
			visibility('visible');
			document.dispatchEvent(new Event('visibilitychange'));
			expect(mark.mock.calls).toEqual([['1000009', '31']]);
		} finally {
			delete (document as { visibilityState?: unknown }).visibilityState;
		}
	});

	it("does not mark a task's page", async () => {
		const mark = vi.fn<MarkChatRead>(async () => true);
		const t = thread({ entries: [REPLY] });
		const { entries, truncated, ...side } = t;
		void entries;
		void truncated;
		render(TaskPage, {
			id: t.task.id,
			load: async () => t,
			loadSide: async () => side,
			loadEvents: async () => ({ events: [], next: null }),
			openSource: (url: string) => new FakeSource(url),
			defer: (render: () => void) => render(),
			markChatRead: mark
		});
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe(t.task.title);
		expect(mark).not.toHaveBeenCalled();
	});
});
