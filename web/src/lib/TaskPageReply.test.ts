// The thread page's reply box, end to end: what is sent, and what the
// page shows as the stream brings the transcript's answer (its commands:
// TaskPageCommands.test.ts).
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { commandKey, type CommandsApi, type Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
import { entry, thread } from './thread.fixture';

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

function setup(t: Thread = thread(), api: Partial<CommandsApi> = {}) {
	const sources: FakeSource[] = [];
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => receipt('do')),
		retract: vi.fn(async () => receipt('retract')),
		command: vi.fn(async (c) => receipt(c)),
		setAgent: vi.fn(async () => receipt('set-agent')),
		setResources: vi.fn(async () => receipt('set-resources')),
		setAccount: vi.fn(async () => receipt('set-account')),
		moveTask: vi.fn(async () => receipt('move')),
		setMode: vi.fn(async () => receipt('set-mode')),
		approvePlan: vi.fn(async () => receipt('approve-plan')),
		keepPlan: vi.fn(async () => receipt('keep-plan')),
		planNow: vi.fn(async () => receipt('plan-now')),
		cancelPlanning: vi.fn(),
		outcome: vi.fn(async () => ({ state: 'waiting' as const })),
		...api
	};
	let n = 0;
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	// What the page reads around the thread, as the task stands.
	const now = { side };
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => now.side,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => {
			const s = new FakeSource(url);
			sources.push(s);
			return s;
		},
		defer: (render: () => void) => render(),
		commands,
		newKey: () => `k${++n}`
	});
	const emit = (type: string, value: unknown) => act(() => sources[sources.length - 1].emit(type, value));
	/** The task's status changes: the stream says so, and the page reads its surroundings again. */
	const status = async (s: Thread['task']['status']) => {
		now.side = { ...now.side, task: { ...now.side.task, status: s } };
		await emit('task', now.side.task);
		await settle();
	};
	return { commands, emit, status };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

/** Writes text and sends it with the composer's button (Chat by default). */
async function send(text: string, button = 'Chat') {
	await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: text } });
	await fireEvent.click(within(screen.getByRole('group', { name: 'Send' })).getByRole('button', { name: button }));
	await settle();
}

const pending = () => screen.queryByRole('list', { name: 'Messages being sent' });
const threadText = () => screen.getByRole('list', { name: 'Thread' }).textContent?.replace(/\s+/g, ' ') ?? '';

describe('TaskPage reply box', () => {
	it("leaves the focus out of a project task's reply box", async () => {
		setup();
		await settle();
		expect(document.activeElement).not.toBe(screen.getByRole('textbox', { name: 'Message' }));
	});

	it('sends an ask by default, shows it waiting, then in the thread once Gordon recorded it', async () => {
		const { commands, emit } = setup();
		await settle();
		await send('why **this**?');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'ASK', 'why **this**?');
		expect(pending()?.textContent).toContain('sent · waiting for Gordon to record it');
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'ask', body: 'why **this**?', key: commandKey(1001, 'k1') }));
		expect(pending()).toBeNull();
		expect(threadText()).toContain('chat · answering…');
		expect(screen.getByRole('list', { name: 'Thread' }).querySelector('strong')?.textContent).toBe('eric');
		await emit('entry', entry(11, { source: 'gordon', kind: 'agent_reply', author: 'claude-fable', detail: 'ask', body: 'Because.', key: 'ask/ask-gordon/1001/web-k1' }));
		expect(threadText()).toContain('chat · answered');
		expect(threadText()).toContain('Because.');
	});

	it('shows an ask\'s reply as it streams, then the reply in its place', async () => {
		const { emit } = setup();
		await settle();
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'ask', body: 'why?', key: commandKey(1001, 'k1') }));
		const key = 'ask/ask-gordon/1001/web-k1';
		await emit('draft', { key, author: 'claude-fable', body: 'Bec', at: '2026-12-06T12:00:00Z' });
		await emit('draft', { key, author: 'claude-fable', body: 'Because', at: '2026-12-06T12:00:01Z' });
		const thread = screen.getByRole('list', { name: 'Thread' });
		expect(within(thread).getAllByRole('article')).toHaveLength(2);
		const drafted = within(thread).getAllByRole('article').at(-1);
		expect(drafted?.querySelector('strong')?.textContent).toBe('claude-fable');
		expect(drafted?.textContent).toContain('Because');
		// The draft carries no chip: the answering… is on the owner's message alone.
		expect(drafted?.getAttribute('aria-busy')).toBe('true');
		expect(drafted?.querySelectorAll('header .chip')).toHaveLength(0);
		expect(within(thread).getAllByRole('status').map((c) => c.textContent)).toEqual(['chat · answering…']);
		await emit('entry', entry(11, { source: 'gordon', kind: 'agent_reply', author: 'claude-fable', detail: 'ask', body: 'Because.', key }));
		expect(within(thread).getAllByRole('article')).toHaveLength(2);
		expect(threadText()).toContain('chat · answered');
		expect(within(thread).getAllByRole('article').at(-1)?.getAttribute('aria-busy')).toBe('false');
		// A draft the stream sends again after its reply is not shown.
		await emit('draft', { key, author: 'claude-fable', body: 'Because', at: '2026-12-06T12:00:01Z' });
		expect(within(thread).getAllByRole('article')).toHaveLength(2);
	});

	it('drops the empty thread\'s row once a draft is all the thread shows', async () => {
		const { emit } = setup(thread({ entries: [] }));
		await settle();
		expect(threadText()).toContain('Nothing in the thread yet.');
		await emit('draft', { key: 'global-chat/k1/assistant', author: 'claude-fable', body: 'Hello', at: '2026-12-06T12:00:00Z' });
		expect(threadText()).not.toContain('Nothing in the thread yet.');
		expect(within(screen.getByRole('list', { name: 'Thread' })).getAllByRole('article')).toHaveLength(1);
	});

	it('sends a do, and follows its run: queued with a retract, then started', async () => {
		const { commands, emit } = setup();
		await settle();
		await send('wrap the call', 'Send to agent');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'DO', 'wrap the call');
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/42', body: 'wrap the call', key: commandKey(1001, 'k1') }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'queued', ref: 'vik-1001-gordon-followup-msg42', body: '' }));
		expect(threadText()).toContain('do · queued');
		await fireEvent.click(screen.getByRole('button', { name: 'Retract' }));
		await settle();
		expect(commands.retract).toHaveBeenCalledWith('1', 'k2', '42');
		expect(screen.getByRole('list', { name: 'Commands sent' }).textContent).toContain('Retract');
		// A second click while the first is undecided sends nothing more.
		await fireEvent.click(screen.getByRole('button', { name: 'Retract' }));
		await settle();
		expect(commands.retract).toHaveBeenCalledTimes(1);
		await emit('entry', entry(12, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'stopped', ref: 'vik-1001-gordon-followup-msg42', body: '' }));
		expect(threadText()).toContain('do · taken back or stopped');
		expect(screen.queryByRole('button', { name: 'Retract' })).toBeNull();
	});

	it('offers no Send to agent on a task not started, only Note and Chat', async () => {
		for (const status of ['BACKLOG', 'QUEUED'] as const) {
			cleanup();
			setup(thread({ task: { ...thread().task, status }, messageModes: ['ASK', 'NOTE'] }));
			await settle();
			const buttons = within(screen.getByRole('group', { name: 'Send' })).getAllByRole<HTMLButtonElement>('button');
			expect(buttons.map((b) => [b.textContent?.trim(), b.disabled])).toEqual([
				['Note', false],
				['Chat', false]
			]);
		}
	});

	it("still shows an old thread's do that started the task with its implementation run's progress, with no retract", async () => {
		const { emit } = setup();
		await settle();
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/45', body: 'and wrap the call', key: commandKey(1001, 'k8') }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'queued', ref: 'grdn-1001-gordon-impl-opus', body: '' }));
		expect(threadText()).toContain('do · queued');
		expect(screen.queryByRole('button', { name: 'Retract' })).toBeNull();
		await emit('entry', entry(12, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'started', ref: 'grdn-1001-gordon-impl-opus', body: '' }));
		expect(threadText()).toContain('do → run started');
	});

	it('offers no primary verb on a closed task', async () => {
		setup(thread({ task: { ...thread().task, status: 'DONE' }, messageModes: ['ASK', 'NOTE'] }));
		await settle();
		const buttons = within(screen.getByRole('group', { name: 'Send' })).getAllByRole('button');
		expect(buttons.map((b) => b.textContent?.trim())).toEqual(['Note', 'Chat']);
	});

	it('still shows a former plan of an old thread with its run\'s progress', async () => {
		const { emit } = setup();
		await settle();
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'plan', ref: 'message/43', body: 'how would you split it?', key: commandKey(1001, 'k9') }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'succeeded', ref: 'vik-1001-gordon-followup-msg43', body: '' }));
		expect(threadText()).toContain('how would you split it?');
		expect(threadText()).toContain('plan · run finished');
	});

	it('sends a note, which the thread shows as a note with no progress to follow', async () => {
		const { commands, emit } = setup();
		await settle();
		await send('tried X, it failed', 'Note');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'NOTE', 'tried X, it failed');
		expect(within(pending()!).getByText('note')).toBeTruthy();
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'note', body: 'tried X, it failed', key: commandKey(1001, 'k1') }));
		expect(pending()).toBeNull();
		const thread = screen.getByRole('list', { name: 'Thread' });
		expect(within(thread).getByText('note').className).toBe('chip info');
		expect(threadText()).toContain('tried X, it failed');
		expect(threadText()).not.toContain('·');
	});

	it('shows why Gordon refused a message, in the thread', async () => {
		const { emit } = setup();
		await settle();
		await send('go', 'Send to agent');
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/42', body: 'go', key }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused task-done', body: 'do was refused: task-done', key: `${key}/refused` }));
		expect(pending()).toBeNull();
		expect(threadText()).toContain('do · refused: task-done');
		expect(threadText()).toContain('do was refused: task-done');
	});

	it('keeps a message Gordon did not store, and sends it again under the same key', async () => {
		const sendMessage = vi
			.fn<CommandsApi['sendMessage']>()
			.mockRejectedValueOnce(new Error('database unavailable'))
			.mockResolvedValueOnce({ task: '1', command: 'ask', duplicate: true });
		setup(thread(), { sendMessage });
		await settle();
		await send('why?');
		expect(within(pending() as HTMLElement).getByRole('alert').textContent).toBe('not sent: database unavailable');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await settle();
		expect(sendMessage.mock.calls).toEqual([
			['1', 'k1', 'ASK', 'why?'],
			['1', 'k1', 'ASK', 'why?']
		]);
		expect(pending()?.textContent).toContain('sent · waiting for Gordon to record it');
	});

	it('keeps Send to agent, with chat off and why, in a project without an ask lane', async () => {
		const { commands } = setup(thread({ messageModes: ['DO'] }));
		await settle();
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Chat' }).disabled).toBe(true);
		expect(screen.getByText('Project gordon has no chat lane, so chat is off.')).toBeTruthy();
		await send('go', 'Send to agent');
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'DO', 'go');
	});

	it('has no reply box or commands on a page that only reads', async () => {
		render(TaskPage, {
			id: '1',
			load: async () => thread(),
			loadSide: async () => null,
			loadEvents: async () => ({ events: [], next: null }),
			openSource: (url: string) => new FakeSource(url)
		});
		await settle();
		expect(screen.queryByRole('textbox', { name: 'Message' })).toBeNull();
		expect(screen.queryByRole('group', { name: 'Next step' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Task ▾' })).toBeNull();
	});
});
