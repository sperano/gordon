// The thread page's reply box and command row, end to end: what is sent,
// and what the page shows as the stream brings the transcript's answer.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { commandKey, DO_HINTS, type CommandsApi, type Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { TaskStatus, Thread } from './thread';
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

async function send(text: string) {
	await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: text } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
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
		await fireEvent.click(screen.getByRole('radio', { name: 'do' }));
		await send('wrap the call');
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

	it('offers no do on a task not started, only ask and note', async () => {
		for (const status of ['BACKLOG', 'QUEUED'] as const) {
			cleanup();
			setup(thread({ task: { ...thread().task, status }, messageModes: ['ASK', 'NOTE'] }));
			await settle();
			expect(screen.queryByRole('radio', { name: 'do' })).toBeNull();
			expect(screen.getByRole<HTMLInputElement>('radio', { name: 'chat' }).disabled).toBe(false);
			expect(screen.getByRole<HTMLInputElement>('radio', { name: 'note' }).disabled).toBe(false);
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

	it('offers no do on a closed task, and no plan anywhere', async () => {
		setup(thread({ task: { ...thread().task, status: 'DONE' }, messageModes: ['ASK', 'NOTE'] }));
		await settle();
		expect(screen.queryByRole('radio', { name: 'do' })).toBeNull();
		expect(screen.queryByRole('radio', { name: 'plan' })).toBeNull();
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
		await fireEvent.click(screen.getByRole('radio', { name: 'note' }));
		await send('tried X, it failed');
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
		await fireEvent.click(screen.getByRole('radio', { name: 'do' }));
		await send('go');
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

	it('defaults to do, with ask off and why, in a project without an ask lane', async () => {
		const { commands } = setup(thread({ messageModes: ['DO'] }));
		await settle();
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'chat' }).disabled).toBe(true);
		expect(screen.getByText('Project gordon has no chat lane, so chat is off.')).toBeTruthy();
		await send('go');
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
		expect(screen.queryByRole('group', { name: 'No-model commands' })).toBeNull();
	});
});

describe('TaskPage command row', () => {
	const pr = { repository: 'sperano/gordon', number: 72, url: 'https://github.com/sperano/gordon/pull/72' };
	const buttons = () =>
		within(screen.getByRole('group', { name: 'No-model commands' }))
			.getAllByRole('button')
			.map((b) => b.textContent?.trim());

	it('shows the commands of the task as it stands, and follows its status', async () => {
		const { status } = setup(thread({ pullRequests: [pr] }));
		await settle();
		expect(buttons()).toEqual(['Re-review', 'Auto merge', 'Close as done', "Close as won't do", 'Cancel', 'Delete']);
		await status('REVIEW');
		expect(buttons()).toEqual(['Re-review', 'Auto merge', 'Close as done', "Close as won't do", 'Delete']);
		await status('WONT_DO');
		expect(buttons()).toEqual(['Delete']);
	});

	it('merges a ready pull request once confirmed, and hides the merge while auto merge is on', async () => {
		const ready = thread({ pullRequests: [pr] });
		const { commands, emit } = setup({ ...ready, task: { ...ready.task, status: 'READY_TO_MERGE' } });
		await settle();
		expect(buttons()).toEqual(['Re-review', 'Merge', 'Auto merge', 'Close as done', "Close as won't do", 'Delete']);
		await fireEvent.click(screen.getByRole('button', { name: 'Merge' }));
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe('Merge this pull request now?');
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Merge' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('mergePullRequest', '1', 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge', body: '', key: commandKey(1001, 'k1') }));
		expect(screen.getByRole('list', { name: 'Commands sent' }).textContent?.replace(/\s+/g, ' ')).toContain('Merge done');
		await emit('task', { ...ready.task, status: 'READY_TO_MERGE', autoMerge: true });
		await settle();
		expect(buttons()).toEqual(['Re-review', '✓ Auto merge on', 'Close as done', "Close as won't do", 'Delete']);
	});

	it('offers no delete on a task deleted already', async () => {
		const t = thread({ pullRequests: [pr] });
		setup({ ...t, task: { ...t.task, status: 'WONT_DO', deleted: true } });
		await settle();
		expect(screen.queryByRole('group', { name: 'No-model commands' })).toBeNull();
	});

	it('sends a re-review at once, and shows it done once the transcript holds it', async () => {
		const { commands, emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Re-review' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('rereview', '1', 'k1');
		const results = () => screen.getByRole('list', { name: 'Commands sent' }).textContent?.replace(/\s+/g, ' ');
		expect(results()).toContain('Re-review sent · waiting for Gordon to decide');
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Re-review' }).disabled).toBe(true);
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 're-review', body: '', key: commandKey(1001, 'k1') }));
		expect(results()).toContain('Re-review done');
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Re-review' }).disabled).toBe(false);
	});

	it('shows a refusal with its reason', async () => {
		const { emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Auto merge' }));
		await settle();
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused auto-merge-off', body: 'merge-when-green was refused: auto-merge-off', key: `${key}/refused` }));
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('alert').textContent).toBe('refused: auto-merge-off');
	});

	const autoMergeButton = () => within(screen.getByRole('group', { name: 'No-model commands' })).getByRole<HTMLButtonElement>('button', { name: /^Auto merge/ });

	it('shows auto merge on for a task that carries it', async () => {
		const t = thread({ pullRequests: [pr] });
		setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('true');
		expect(autoMergeButton().disabled).toBe(false);
	});

	it('turns auto merge off from the pressed button, shown off once the transcript records it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit, commands } = setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		await fireEvent.click(autoMergeButton());
		await settle();
		expect(commands.command).toHaveBeenCalledWith('cancelMergeWhenGreen', '1', 'k1');
		expect(screen.getByRole('list', { name: 'Commands sent' }).textContent?.replace(/\s+/g, ' ')).toContain('Auto merge off sent · waiting for Gordon to decide');
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		expect(autoMergeButton().disabled).toBe(true);
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key }));
		expect(autoMergeButton().textContent?.trim()).toBe('Auto merge');
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('false');
		expect(autoMergeButton().disabled).toBe(false);
		await emit('task', { ...t.task, autoMerge: false });
		await settle();
		expect(autoMergeButton().textContent?.trim()).toBe('Auto merge');
	});

	it('keeps auto merge on when its cancel is refused', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		await fireEvent.click(autoMergeButton());
		await settle();
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused task-done', body: 'cancel-merge-when-green was refused: task-done', key: `${key}/refused` }));
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		const sent = screen.getByRole('list', { name: 'Commands sent' });
		expect(sent.textContent?.replace(/\s+/g, ' ')).toContain('Auto merge off');
		expect(sent.textContent).not.toContain('Auto merge on');
	});

	it('turns an auto merge sent from the page back off, then on again', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup(t);
		await settle();
		await fireEvent.click(autoMergeButton());
		await settle();
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k1') }));
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		await fireEvent.click(autoMergeButton());
		await settle();
		await emit('entry', entry(11, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key: commandKey(1001, 'k2') }));
		expect(autoMergeButton().textContent?.trim()).toBe('Auto merge');
		await fireEvent.click(autoMergeButton());
		await settle();
		await emit('entry', entry(12, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k3') }));
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
	});

	it('shows auto merge on once the stream says the task carries it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup(t);
		await settle();
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('false');
		await emit('task', { ...t.task, autoMerge: true });
		await settle();
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('true');
	});

	it('shows an auto merge sent on once the transcript records it, and off again if it is refused', async () => {
		const { emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await fireEvent.click(autoMergeButton());
		await settle();
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('false');
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key }));
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused auto-merge-off', body: 'merge-when-green was refused: auto-merge-off', key: `${key}/refused` }));
		expect(autoMergeButton().textContent?.trim()).toBe('Auto merge');
		expect(autoMergeButton().disabled).toBe(false);
	});

	it('turns a recorded auto merge off once the sync that read it clears it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup(t);
		await settle();
		await fireEvent.click(autoMergeButton());
		await settle();
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k1') }));
		expect(autoMergeButton().textContent?.trim()).toBe('✓ Auto merge on');
		await emit('task', { ...t.task, autoMerge: true });
		await settle();
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('true');
		await emit('task', { ...t.task, autoMerge: false });
		await settle();
		expect(autoMergeButton().textContent?.trim()).toBe('Auto merge');
		expect(autoMergeButton().getAttribute('aria-pressed')).toBe('false');
		expect(autoMergeButton().disabled).toBe(false);
	});

	const live = () => thread({ runs: [{ name: 'vik-1-impl', family: 'task-implement', agent: 'claude-opus', state: 'active', phase: null, restartable: true, generation: 1, createdAt: '2026-12-06T12:00:00Z', updatedAt: '2026-12-06T12:00:00Z' }] });

	it('asks before closing, and sends the close once confirmed', async () => {
		const { commands } = setup(live());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: "Close as won't do" }));
		await settle();
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: "Close as won't do" }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('closeTask', '1', 'k1');
	});

	it('asks before closing as done, and sends the complete once confirmed', async () => {
		const { commands } = setup(live());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Close as done' }));
		await settle();
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Close as done' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('completeTask', '1', 'k1');
	});

	it('closes as done at once when no run is live', async () => {
		const { commands } = setup();
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Close as done' }));
		await settle();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
		expect(commands.command).toHaveBeenCalledWith('completeTask', '1', 'k1');
	});

	it('starts the task from its Dispatch button at once, and offers none once it runs', async () => {
		const { commands, status } = setup(thread({ task: { ...thread().task, status: 'BACKLOG' } }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k1');
		await status('RUNNING');
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
	});

	it('changes the agent from the select, and offers none while it runs', async () => {
		const { commands, emit, status } = setup(thread({ task: { ...thread().task, status: 'WAITING_ON_YOU' } }));
		await settle();
		const select = screen.getByRole('combobox', { name: 'Change agent' });
		expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['claude-opus', 'claude-sonnet', 'gpt-sol']);
		expect((select as HTMLSelectElement).value).toBe('');
		await fireEvent.change(select, { target: { value: 'gpt-sol' } });
		await settle();
		expect(commands.setAgent).toHaveBeenCalledWith('1', 'k1', 'gpt-sol');
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Agent: gpt-sol')).toBeTruthy();
		expect((screen.getByRole('combobox', { name: 'Change agent' }) as HTMLSelectElement).disabled).toBe(true);
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'set-agent gpt-sol', key: commandKey(1001, 'k1') }));
		expect(sent.getByRole('status').textContent).toBe('done');
		await status('RUNNING');
		expect(screen.queryByRole('combobox', { name: 'Change agent' })).toBeNull();
	});

	it('sets the mode as soon as one is picked, offering the project\'s ops targets', async () => {
		const t = thread({ task: { ...thread().task, status: 'WAITING_ON_YOU' }, opsTargets: ['CLUSTER', 'AWS'] });
		const { commands } = setup(t);
		await settle();
		const select = screen.getByRole('combobox', { name: 'Change mode' });
		expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual([
			'Change mode…',
			'ops · cluster',
			'ops · aws'
		]);
		await fireEvent.change(select, { target: { value: 'OPS:AWS' } });
		await settle();
		expect(commands.setMode).toHaveBeenCalledWith('1', 'k1', 'OPS', 'AWS');
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByText('Mode: ops · aws')).toBeTruthy();
	});

	it('moves the task as soon as a project is picked, and offers none once it is in review', async () => {
		const { commands, emit, status } = setup(thread({ task: { ...thread().task, status: 'WAITING_ON_YOU' } }));
		await settle();
		const select = screen.getByRole('combobox', { name: 'Move to project' });
		expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['Move to…', 'dummy', 'sillage']);
		await fireEvent.change(select, { target: { value: 'dummy' } });
		await settle();
		expect(commands.moveTask).toHaveBeenCalledWith('1', 'k1', 'dummy');
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Move to dummy')).toBeTruthy();
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'move dummy', key: commandKey(1001, 'k1') }));
		expect(sent.getByRole('status').textContent).toBe('done');
		await status('REVIEW');
		expect(screen.queryByRole('combobox', { name: 'Move to project' })).toBeNull();
	});

	it.each<TaskStatus>(['RUNNING', 'REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU'])('renders no Dispatch on a task already started (%s)', async (s) => {
		setup(thread({ task: { ...thread().task, status: s } }));
		await settle();
		expect(screen.getByRole('group', { name: 'No-model commands' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
	});

	it.each<TaskStatus>(['BACKLOG', 'QUEUED'])('renders Dispatch on a task not yet started (%s)', async (s) => {
		setup(thread({ task: { ...thread().task, status: s } }));
		await settle();
		expect(screen.getByRole('button', { name: 'Dispatch' })).toBeTruthy();
	});

	it('offers no start on an archived task', async () => {
		setup(thread({ task: { ...thread().task, status: 'BACKLOG', archived: true } }));
		await settle();
		expect(screen.queryByRole('button', { name: 'Dispatch' })).toBeNull();
	});

	it('gives a started task the archived do hint when archived and the work hint when not', async () => {
		const doTitle = () => screen.getByRole('radio', { name: 'do' }).parentElement?.getAttribute('title');
		const running = { ...thread().task, status: 'RUNNING' as const };
		setup(thread({ task: { ...running, archived: true } }));
		await settle();
		expect(doTitle()).toBe(DO_HINTS.archived);
		cleanup();
		setup(thread({ task: { ...running, archived: false } }));
		await settle();
		expect(doTitle()).toBe(DO_HINTS.work);
	});

	it('says when Gordon did not store a command, and retries it under its key', async () => {
		const command = vi
			.fn<CommandsApi['command']>()
			.mockRejectedValueOnce(new Error('Gordon is unreachable'))
			.mockResolvedValueOnce({ task: '1', command: 'cancel', duplicate: false });
		setup(thread(), { command });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Cancel' }));
		await settle();
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('alert').textContent).toBe('not sent: Gordon is unreachable');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await settle();
		expect(command.mock.calls).toEqual([
			['cancelTask', '1', 'k1'],
			['cancelTask', '1', 'k1']
		]);
	});
});
