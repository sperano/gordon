// The global chat task's page: the thread, the ask-only reply box, retract,
// attachments and branching into a new task kept; the header names the
// model the global Session runs; every control of a project's task left out.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { CommandsApi } from './commands';
import type { GlobalChat, GlobalChatApi } from './globalchat';
import { CLAUDE, CODEX, globalChat, session } from './globalchat.fixture';
import { fakeApi } from './newtask.fixture';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { entry, related, thread } from './thread.fixture';

const POLL_MS = 1_000;
const REPLY = entry(31, { source: 'gordon', author: 'claude-opus', kind: 'agent_reply', detail: 'ask', body: 'Cover the backoff cap' });

/** The global chat task: every side field a project's task would show filled, to see them left out. */
function chatThread(over: Partial<Thread> = {}): Thread {
	const t = thread({
		messageModes: ['ASK'],
		description: 'never shown',
		descriptionFormat: 'MARKDOWN',
		relations: { parents: [], subtasks: [related('3', 'Child task')], blockedBy: [], blocking: [], related: [] },
		siblings: [related('4', 'Sibling')],
		pullRequests: [{ repository: 'sperano/gordon', number: 9, url: 'https://github.com/sperano/gordon/pull/9' }],
		entries: [REPLY],
		...over
	});
	return { ...t, task: { ...t.task, id: '1000004', kind: 'GLOBAL_CHAT', project: 'global', title: 'Global chat', status: 'BACKLOG' } };
}

function chatApi(answers: GlobalChat[]): GlobalChatApi & { load: ReturnType<typeof vi.fn> } {
	let n = 0;
	return {
		load: vi.fn(async () => answers[Math.min(n++, answers.length - 1)]),
		setTemplate: vi.fn()
	};
}

function setup(t: Thread = chatThread(), chat: GlobalChatApi | undefined = chatApi([globalChat()])) {
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => ({ task: '1000004', command: 'ask', duplicate: false })),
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
		id: '1000004',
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
		globalChat: chat,
		switchPollMs: POLL_MS
	});
	return { commands, created, onproject };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('TaskPage of the global chat', () => {
	it('names the chat and the variant and model its Session runs, in place of the task header', async () => {
		const { onproject } = setup();
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Global chat');
		expect(screen.getByTitle('The variant the global Session runs').textContent).toBe('claude-opus');
		expect(screen.getByTitle('Its model').textContent).toBe('claude-opus-5-5[1m]');
		expect(screen.queryByText(/switching to/)).toBeNull();
		expect(onproject).not.toHaveBeenCalled();
		expect(document.title).toBe('Global chat · gordon');
	});

	it("leaves out the tabs, the task's fields, relations, description, proposals and commands", async () => {
		setup();
		await settle();
		expect(screen.queryByRole('navigation', { name: 'Task views' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Relations' })).toBeNull();
		expect(screen.queryByText('never shown')).toBeNull();
		expect(screen.queryByRole('link', { name: 'sperano/gordon#9' })).toBeNull();
		expect(screen.queryByRole('combobox', { name: /agent/i })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Runs on this task' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Subtasks' })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Siblings' })).toBeNull();
		expect(screen.getByRole('region', { name: 'Attachments' })).toBeTruthy();
	});

	it('keeps the thread and a focused reply box sending as ask with no mode to pick and no relation picker', async () => {
		const { commands } = setup();
		await settle();
		expect(screen.getByText('Cover the backoff cap')).toBeTruthy();
		expect(screen.queryByRole('group', { name: 'Send as' })).toBeNull();
		expect(screen.queryAllByRole('radio')).toEqual([]);
		expect(screen.queryByText(/relates a task/)).toBeNull();
		expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Message' }));
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'and now?' } });
		await fireEvent.keyDown(screen.getByRole('textbox', { name: 'Message' }), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(commands.sendMessage).toHaveBeenCalledWith('1000004', 'k1', 'ASK', 'and now?');
	});

	it("restarts the global Session from the header, on the chat's task", async () => {
		const { commands } = setup();
		vi.mocked(commands.command).mockResolvedValue({ task: '1000004', command: 'restart-session', duplicate: false });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		expect(screen.getByRole('group', { name: 'Confirm the restart' }).textContent).toContain(
			"Restart the chat's Session?"
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		expect(commands.command).toHaveBeenCalledExactlyOnceWith('restartChatSession', '1000004', 'k1');
	});

	it('offers no restart without a global Session', async () => {
		setup(chatThread({ messageModes: [] }));
		await settle();
		expect(screen.queryByRole('button', { name: 'Restart session' })).toBeNull();
	});

	it('says no message can be sent without a global Session', async () => {
		setup(chatThread({ messageModes: [] }));
		await settle();
		expect(screen.getByRole('note').textContent?.trim()).toBe(
			"No message can be sent: Gordon's routing configuration has no global Session."
		);
	});

	it('branches a message into a new task of the first project, with no parent', async () => {
		const { created } = setup();
		await settle();
		const branch = screen.getByRole('button', { name: 'Branch into a new task' });
		expect(branch.classList.contains('reveal')).toBe(true);
		await fireEvent.click(branch);
		await settle();
		const dialog = within(screen.getByRole('dialog', { name: 'Branch into a new task' }));
		expect(dialog.getByLabelText<HTMLTextAreaElement>('Idea').value).toBe(
			'Cover the backoff cap\n\n> Cover the backoff cap\n\nBranched from a message by claude-opus in the global chat.\n'
		);
		await fireEvent.click(dialog.getByRole('radio', { name: 'Draft' }));
		await fireEvent.click(dialog.getByRole('button', { name: 'Create' }));
		await settle();
		expect(created).toHaveLength(1);
		expect(created[0].draft).toMatchObject({ project: 'gordon', title: '', relations: [] });
		expect(created[0].draft.branchedFrom).toBeUndefined();
	});

	it('shows the model it is switching to, reading the Session again until the switch is over', async () => {
		vi.useFakeTimers();
		try {
			const switching = globalChat({ session: session({ chosen: CODEX, running: CLAUDE, switching: true }) });
			const done = globalChat({ session: session({ chosen: CODEX, running: CODEX }) });
			const chat = chatApi([switching, done]);
			setup(chatThread(), chat);
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(screen.getByRole('status').textContent).toBe('switching to gpt-5.5-codex');
			expect(screen.getByText('claude-opus-5-5[1m]')).toBeTruthy();
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
			expect(chat.load).toHaveBeenCalledTimes(2);
			expect(screen.queryByText(/switching to/)).toBeNull();
			expect(screen.getByText('gpt-5.5-codex')).toBeTruthy();
			await act(() => vi.advanceTimersByTimeAsync(3 * POLL_MS));
			expect(chat.load).toHaveBeenCalledTimes(2);
		} finally {
			vi.useRealTimers();
		}
	});

	it('names only the model it is switching to before any Session ran', async () => {
		setup(chatThread(), chatApi([globalChat({ session: session({ running: null, switching: true }) })]));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('switching to claude-opus-5-5[1m]');
		expect(screen.queryByTitle('The variant the global Session runs')).toBeNull();
	});

	it('names the chat alone when the Session is deployed with Kelos', async () => {
		setup(chatThread(), chatApi([globalChat({ session: null })]));
		await settle();
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Global chat');
		expect(screen.queryByText('claude-opus-5-5[1m]')).toBeNull();
	});

	it('says why the Session could not be read', async () => {
		setup(chatThread(), { load: vi.fn(async () => Promise.reject(new Error('database unavailable'))), setTemplate: vi.fn() });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the global Session: database unavailable');
	});

	it('opens scrolled to the end of the thread, its reply box in view', async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			setup();
			await settle();
			expect(scroll).toHaveBeenCalledTimes(1);
			expect(scroll).toHaveBeenCalledWith({ block: 'end' });
			const box = scroll.mock.contexts[0] as HTMLElement;
			expect(box.querySelector('ol[aria-label="Thread"]')).not.toBeNull();
			expect(within(box).getByText('Cover the backoff cap')).toBeTruthy();
			expect(within(box).getByRole('textbox', { name: 'Message' })).toBeTruthy();
		} finally {
			scroll.mockRestore();
		}
	});

	it("leaves a project's task page where it opens", async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			setup(thread({ entries: [REPLY] }));
			await settle();
			expect(screen.getByText('Cover the backoff cap')).toBeTruthy();
			expect(scroll).not.toHaveBeenCalled();
		} finally {
			scroll.mockRestore();
		}
	});
});
