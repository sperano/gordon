// A project's chat task page: the global chat's page, with the project's
// chat named and the ask Session answering it in the header, and the
// project reported to the shell.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { CommandsApi } from './commands';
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

function setup(t: Thread = chatThread(), chats?: ProjectChatApi) {
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => ({ task: '1000009', command: 'ask', duplicate: false })),
		retract: vi.fn(),
		command: vi.fn(),
		setAgent: vi.fn(),
		setResources: vi.fn(),
		setAccount: vi.fn(),
		moveTask: vi.fn(),
		setMode: vi.fn(),
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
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
		relations: { set: vi.fn(), outcome: vi.fn() },
		attach: { attach: vi.fn() } as never,
		newKey: () => 'k1',
		onproject,
		projectChats: chats
	});
	return { commands, onproject };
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
		expect(screen.getByTitle("The variant the project's ask Session runs").textContent).toBe('claude-fable');
		expect(screen.getByTitle("The project's ask Session").textContent).toBe('ask-sillage');
		expect(open.mock.calls).toEqual([['sillage']]);
		expect(onproject.mock.calls).toEqual([['sillage']]);
		expect(document.title).toBe('sillage chat · gordon');
	});

	it('names the chat alone without the API', async () => {
		setup();
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('sillage chat');
		expect(screen.queryByTitle("The project's ask Session")).toBeNull();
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
		expect(screen.queryByRole('button', { name: 'Start' })).toBeNull();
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

	it('says no message can be sent without the project\'s ask Session', async () => {
		setup(chatThread({ messageModes: [] }));
		await settle();
		expect(screen.getByRole('note').textContent?.trim()).toBe(
			"No message can be sent: Gordon's routing configuration gives this project no ask Session."
		);
	});
});
