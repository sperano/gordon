// The thread page's commands (the stage stepper's actions and More menu,
// the Task menu, the run settings panel), end to end: what is sent, and
// what the page shows as the stream brings the transcript's answer.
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

describe('TaskPage commands', () => {
	const pr = { repository: 'sperano/gordon', number: 72, url: 'https://github.com/sperano/gordon/pull/72' };
	const coreChoices = [
		{ name: 'small', cores: 2, default: true },
		{ name: 'large', cores: 8, default: false }
	];
	const memoryChoices = [
		{ name: 'm4', memory: '4Gi', default: true },
		{ name: 'm16', memory: '16Gi', default: false }
	];
	const accountChoices = [
		{ name: 'main', default: true },
		{ name: 'spare', default: false }
	];

	/** The stepper's next-step buttons and links. */
	const nextStep = () =>
		[...(screen.queryByRole('group', { name: 'Next step' })?.querySelectorAll(':scope > button, :scope > a, :scope > .menu-button > button') ?? [])].map((b) =>
			b.textContent?.trim()
		);
	const close = () => fireEvent.keyDown(window, { key: 'Escape' });
	/** Opens a menu (More ▾, Task ▾) and answers it. */
	async function openMenu(button: 'More ▾' | 'Task ▾', name: string) {
		await fireEvent.click(screen.getByRole('button', { name: button }));
		return screen.getByRole('menu', { name });
	}
	/** The labels of a menu's items, the menu closed again; [] without its button. */
	async function menuItems(button: 'More ▾' | 'Task ▾', name: string) {
		if (!screen.queryByRole('button', { name: button })) {
			return [];
		}
		const labels = within(await openMenu(button, name))
			.getAllByRole('menuitem')
			.map((i) => i.textContent?.trim());
		await close();
		return labels;
	}
	const more = () => menuItems('More ▾', 'More');
	const taskMenu = () => menuItems('Task ▾', 'Task');
	async function choose(button: 'More ▾' | 'Task ▾', name: string, item: string) {
		await fireEvent.click(within(await openMenu(button, name)).getByRole('menuitem', { name: item }));
		await settle();
	}
	/** A More item, read with the menu open (and closed after). */
	async function moreItem(label: RegExp) {
		const item = within(await openMenu('More ▾', 'More')).getByRole('menuitem', { name: label });
		const read = { text: item.textContent?.trim(), disabled: item.getAttribute('aria-disabled') === 'true' };
		await close();
		return read;
	}
	const sentText = () => screen.getByRole('list', { name: 'Commands sent' }).textContent?.replace(/\s+/g, ' ');

	it('shows the commands of the task as it stands, and follows its status', async () => {
		const { status } = setup(thread({ pullRequests: [pr] }));
		await settle();
		expect(nextStep()).toEqual(['Stop run', 'More ▾']);
		expect(await more()).toEqual(['Re-review', 'Auto merge']);
		expect(await taskMenu()).toEqual(['Move to project…', 'Close as done', "Close as won't do", 'Delete']);
		await status('REVIEW');
		expect(nextStep()).toEqual(['sperano/gordon#72', 'More ▾']);
		expect(await more()).toEqual(['Re-review', 'Auto merge']);
		expect(await taskMenu()).toEqual(['Close as done', "Close as won't do", 'Delete']);
		await status('WONT_DO');
		expect(nextStep()).toEqual([]);
		expect(await taskMenu()).toEqual(['Delete']);
	});

	it('merges a ready pull request once confirmed, and hides the merge while auto merge is on', async () => {
		const ready = thread({ pullRequests: [pr] });
		const { commands, emit } = setup({ ...ready, task: { ...ready.task, status: 'READY_TO_MERGE' } });
		await settle();
		expect(await more()).toEqual(['Re-review', 'Merge', 'Auto merge']);
		await choose('More ▾', 'More', 'Merge');
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe('Merge this pull request now?');
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Merge' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('mergePullRequest', '1', 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge', body: '', key: commandKey(1001, 'k1') }));
		expect(sentText()).toContain('Merge done');
		await emit('task', { ...ready.task, status: 'READY_TO_MERGE', autoMerge: true });
		await settle();
		expect(await more()).toEqual(['Re-review', 'Auto merge on']);
	});

	it('offers no command on a task deleted already', async () => {
		const t = thread({ pullRequests: [pr] });
		setup({ ...t, task: { ...t.task, status: 'WONT_DO', deleted: true } });
		await settle();
		expect(screen.queryByRole('group', { name: 'Next step' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Task ▾' })).toBeNull();
	});

	it('sends a re-review at once, and shows it done once the transcript holds it', async () => {
		const { commands, emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await choose('More ▾', 'More', 'Re-review');
		expect(commands.command).toHaveBeenCalledWith('rereview', '1', 'k1');
		expect(sentText()).toContain('Re-review sent · waiting for Gordon to decide');
		expect(await moreItem(/^Re-review/)).toEqual({ text: 'Re-review', disabled: true });
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 're-review', body: '', key: commandKey(1001, 'k1') }));
		expect(sentText()).toContain('Re-review done');
		expect(await moreItem(/^Re-review/)).toEqual({ text: 'Re-review', disabled: false });
	});

	it('shows a refusal with its reason', async () => {
		const { emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await choose('More ▾', 'More', 'Auto merge');
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused auto-merge-off', body: 'merge-when-green was refused: auto-merge-off', key: `${key}/refused` }));
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByRole('alert').textContent).toBe('refused: auto-merge-off');
	});

	const autoMergeItem = () => moreItem(/^Auto merge/);
	const chooseAutoMerge = async () => {
		await fireEvent.click(within(await openMenu('More ▾', 'More')).getByRole('menuitem', { name: /^Auto merge/ }));
		await settle();
	};

	it('shows auto merge on for a task that carries it', async () => {
		const t = thread({ pullRequests: [pr] });
		setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge on', disabled: false });
	});

	it('turns auto merge off from its item, shown off once the transcript records it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit, commands } = setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		await chooseAutoMerge();
		expect(commands.command).toHaveBeenCalledWith('cancelMergeWhenGreen', '1', 'k1');
		expect(sentText()).toContain('Auto merge off sent · waiting for Gordon to decide');
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge on', disabled: true });
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key }));
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge', disabled: false });
		await emit('task', { ...t.task, autoMerge: false });
		await settle();
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge', disabled: false });
	});

	it('keeps auto merge on when its cancel is refused', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup({ ...t, task: { ...t.task, autoMerge: true } });
		await settle();
		await chooseAutoMerge();
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key }));
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused task-done', body: 'cancel-merge-when-green was refused: task-done', key: `${key}/refused` }));
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		const sent = screen.getByRole('list', { name: 'Commands sent' });
		expect(sent.textContent?.replace(/\s+/g, ' ')).toContain('Auto merge off');
		expect(sent.textContent).not.toContain('Auto merge on');
	});

	it('turns an auto merge sent from the page back off, then on again', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit, commands } = setup(t);
		await settle();
		await chooseAutoMerge();
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k1') }));
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		await chooseAutoMerge();
		await emit('entry', entry(11, { source: 'gordon', kind: 'command', author: '', detail: 'cancel-merge-when-green', body: '', key: commandKey(1001, 'k2') }));
		expect((await autoMergeItem()).text).toBe('Auto merge');
		await chooseAutoMerge();
		await emit('entry', entry(12, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k3') }));
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		expect(vi.mocked(commands.command).mock.calls).toEqual([
			['mergeWhenGreen', '1', 'k1'],
			['cancelMergeWhenGreen', '1', 'k2'],
			['mergeWhenGreen', '1', 'k3']
		]);
	});

	it('shows auto merge on once the stream says the task carries it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup(t);
		await settle();
		expect((await autoMergeItem()).text).toBe('Auto merge');
		await emit('task', { ...t.task, autoMerge: true });
		await settle();
		expect((await autoMergeItem()).text).toBe('Auto merge on');
	});

	it('shows an auto merge sent on once the transcript records it, and off again if it is refused', async () => {
		const { emit } = setup(thread({ pullRequests: [pr] }));
		await settle();
		await chooseAutoMerge();
		expect((await autoMergeItem()).text).toBe('Auto merge');
		const key = commandKey(1001, 'k1');
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key }));
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		await emit('entry', entry(11, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused auto-merge-off', body: 'merge-when-green was refused: auto-merge-off', key: `${key}/refused` }));
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge', disabled: false });
	});

	it('turns a recorded auto merge off once the sync that read it clears it', async () => {
		const t = thread({ pullRequests: [pr] });
		const { emit } = setup(t);
		await settle();
		await chooseAutoMerge();
		await emit('entry', entry(10, { source: 'gordon', kind: 'command', author: '', detail: 'merge-when-green', body: '', key: commandKey(1001, 'k1') }));
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		await emit('task', { ...t.task, autoMerge: true });
		await settle();
		expect((await autoMergeItem()).text).toBe('Auto merge on');
		await emit('task', { ...t.task, autoMerge: false });
		await settle();
		expect(await autoMergeItem()).toEqual({ text: 'Auto merge', disabled: false });
	});

	const live = (over: Partial<Thread> = {}) =>
		thread({
			runs: [{ name: 'vik-1-impl', family: 'task-implement', agent: 'claude-opus', state: 'active', phase: null, restartable: true, generation: 1, createdAt: '2026-12-06T12:00:00Z', updatedAt: '2026-12-06T12:00:00Z' }],
			...over
		});

	it('asks before closing, and sends the close once confirmed', async () => {
		const { commands } = setup(live());
		await settle();
		await choose('Task ▾', 'Task', "Close as won't do");
		expect(commands.command).not.toHaveBeenCalled();
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe("Close this task as won't do? Its runs are cancelled.");
		await fireEvent.click(within(confirm).getByRole('button', { name: "Close as won't do" }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('closeTask', '1', 'k1');
	});

	it('asks before closing as done, and sends the complete once confirmed', async () => {
		const { commands } = setup(live());
		await settle();
		await choose('Task ▾', 'Task', 'Close as done');
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Close as done' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('completeTask', '1', 'k1');
	});

	it('closes as done at once when no run is live', async () => {
		const { commands } = setup();
		await settle();
		await choose('Task ▾', 'Task', 'Close as done');
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
		expect(commands.command).toHaveBeenCalledWith('completeTask', '1', 'k1');
	});

	it('asks before deleting, and sends the delete once confirmed', async () => {
		const { commands } = setup();
		await settle();
		await choose('Task ▾', 'Task', 'Delete');
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Delete' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('deleteTask', '1', 'k1');
	});

	it('stops a live run once confirmed', async () => {
		const { commands } = setup(live());
		await settle();
		expect(nextStep()).toEqual(['Live log', 'Stop run', 'More ▾']);
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe("Cancel this task's run? Its work so far stays on the branch.");
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Stop run' }));
		await settle();
		expect(commands.command).toHaveBeenCalledWith('cancelTask', '1', 'k1');
	});

	const backlog = (over: Partial<Thread> = {}) => {
		const t = thread(over);
		return { ...t, task: { ...t.task, status: 'BACKLOG' as const } };
	};
	const settingsPanel = () => screen.getByRole('form', { name: 'Run settings' });

	it('starts the task from Skip to Run once its settings are confirmed, and offers none once it runs', async () => {
		const { commands, status } = setup(backlog());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
		expect(commands.command).not.toHaveBeenCalled();
		await fireEvent.click(within(settingsPanel()).getByRole('button', { name: 'Start' }));
		await settle();
		expect(vi.mocked(commands.command).mock.calls).toEqual([['startTask', '1', 'k1']]);
		expect(commands.setAgent).not.toHaveBeenCalled();
		expect(commands.setMode).not.toHaveBeenCalled();
		expect(screen.queryByRole('form', { name: 'Run settings' })).toBeNull();
		await status('RUNNING');
		expect(screen.queryByRole('button', { name: 'Skip to Run ▸' })).toBeNull();
	});

	it('closes the run settings on Cancel, sending nothing', async () => {
		const { commands } = setup(backlog());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
		await fireEvent.click(within(settingsPanel()).getByRole('button', { name: 'Cancel' }));
		await settle();
		expect(screen.queryByRole('form', { name: 'Run settings' })).toBeNull();
		expect(commands.command).not.toHaveBeenCalled();
	});

	it('sends the settings changed in the panel, one after another, then the start', async () => {
		const order: string[] = [];
		const record = (name: string) => async (...args: unknown[]) => {
			order.push(`${name} ${JSON.stringify(args)}`);
			return receipt(name);
		};
		// The mode change waits until the test stores it: nothing else is sent before.
		let storeMode!: () => void;
		const setMode = vi.fn(
			(...args: unknown[]) =>
				new Promise<Receipt>((r) => {
					order.push(`setMode ${JSON.stringify(args)}`);
					storeMode = () => r(receipt('setMode'));
				})
		);
		const { commands } = setup(backlog({ opsTargets: ['CLUSTER', 'AWS'], coreChoices, memoryChoices, accountChoices }), {
			setMode,
			setAgent: vi.fn(record('setAgent')),
			setResources: vi.fn(record('setResources')),
			setAccount: vi.fn(record('setAccount')),
			command: vi.fn(record('command'))
		});
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
		const panel = within(settingsPanel());
		const kind = panel.getByRole('radiogroup', { name: 'Kind' });
		expect(within(kind).getAllByRole('radio').map((r) => [r.textContent, r.getAttribute('aria-checked')])).toEqual([
			['code change', 'true'],
			['ops · cluster', 'false'],
			['ops · aws', 'false']
		]);
		await fireEvent.click(within(kind).getByRole('radio', { name: 'ops · aws' }));
		await fireEvent.change(panel.getByRole('combobox', { name: 'Agent' }), { target: { value: 'gpt-sol' } });
		await fireEvent.change(panel.getByRole('combobox', { name: 'Cores' }), { target: { value: 'large' } });
		await fireEvent.change(panel.getByRole('combobox', { name: 'Account' }), { target: { value: 'spare' } });
		await fireEvent.click(panel.getByRole('switch', { name: /Auto merge/ }));
		await fireEvent.click(panel.getByRole('button', { name: 'Start' }));
		await settle();
		expect(order).toEqual(['setMode ["1","k1","OPS","AWS"]']);
		storeMode();
		await settle();
		expect(order).toEqual([
			'setMode ["1","k1","OPS","AWS"]',
			'setAgent ["1","k2","gpt-sol"]',
			'setResources ["1","k3",{"cores":"large","memory":""}]',
			'setAccount ["1","k4","spare"]',
			'command ["mergeWhenGreen","1","k5"]',
			'command ["startTask","1","k6"]'
		]);
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Mode: ops · aws')).toBeTruthy();
		expect(sent.getByText('Agent: gpt-sol')).toBeTruthy();
		expect(vi.mocked(commands.setMode)).toHaveBeenCalledTimes(1);
	});

	it('shows effort and local read-only in the task page panel, with why', async () => {
		setup(backlog());
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
		const panel = within(settingsPanel());
		const effort = within(panel.getByRole('radiogroup', { name: 'Effort' }));
		expect(effort.getAllByRole('radio').every((r) => (r as HTMLButtonElement).disabled)).toBe(true);
		expect(effort.getByRole('radio', { name: 'high' }).getAttribute('aria-checked')).toBe('true');
		expect(panel.getByRole<HTMLInputElement>('switch', { name: /Local/ }).disabled).toBe(true);
		expect(panel.getAllByText('Set when the task is created: Gordon has no command to change it afterwards.')).toHaveLength(2);
		expect(panel.getByRole<HTMLSelectElement>('combobox', { name: 'Agent' }).disabled).toBe(false);
	});

	it('edits the next run while one is live: kind and agent fixed, the rest saved without a start', async () => {
		const { commands, emit } = setup(live({ coreChoices, memoryChoices }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Edit next run' }));
		const panel = within(screen.getByRole('form', { name: 'Next run settings' }));
		expect(panel.getByText('The live run keeps what it started with: these apply from the next run.')).toBeTruthy();
		expect(panel.getByRole<HTMLSelectElement>('combobox', { name: /^Agent/ }).disabled).toBe(true);
		expect(panel.getAllByText('Fixed while a run is live: change it once the run ends.')).toHaveLength(2);
		await fireEvent.change(panel.getByRole('combobox', { name: 'Memory' }), { target: { value: 'm16' } });
		await fireEvent.click(panel.getByRole('button', { name: 'Save for next run' }));
		await settle();
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: '', memory: 'm16' });
		expect(commands.command).not.toHaveBeenCalled();
		expect(screen.queryByRole('form', { name: 'Next run settings' })).toBeNull();
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Cores: default · memory: m16')).toBeTruthy();
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'set-resources', key: commandKey(1001, 'k1') }));
		expect(sent.getByRole('status').textContent).toBe('done');
	});

	it('offers no Edit next run on a draft', async () => {
		setup(backlog());
		await settle();
		expect(screen.queryByRole('button', { name: 'Edit next run' })).toBeNull();
	});

	it('moves the task from the Task menu, and offers no move once it is in review', async () => {
		const { commands, emit, status } = setup(thread({ task: { ...thread().task, status: 'WAITING_ON_YOU' } }));
		await settle();
		const menu = await openMenu('Task ▾', 'Task');
		await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Move to project…' }));
		expect(
			within(screen.getByRole('menu', { name: 'Task' }))
				.getAllByRole('menuitem')
				.map((i) => i.textContent?.trim())
		).toEqual(['◂ Back', 'dummy', 'sillage']);
		await fireEvent.click(within(screen.getByRole('menu', { name: 'Task' })).getByRole('menuitem', { name: 'dummy' }));
		await settle();
		expect(commands.moveTask).toHaveBeenCalledWith('1', 'k1', 'dummy');
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Move to dummy')).toBeTruthy();
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'move dummy', key: commandKey(1001, 'k1') }));
		expect(sent.getByRole('status').textContent).toBe('done');
		await status('REVIEW');
		expect(await taskMenu()).not.toContain('Move to project…');
	});

	it.each<TaskStatus>(['RUNNING', 'REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU', 'QUEUED'])(
		'offers no Skip to Run on a task already started or queued (%s)',
		async (s) => {
			setup(thread({ task: { ...thread().task, status: s } }));
			await settle();
			expect(screen.getByRole('button', { name: 'Task ▾' })).toBeTruthy();
			expect(screen.queryByRole('button', { name: 'Skip to Run ▸' })).toBeNull();
		}
	);

	it('offers Skip to Run on a task in the backlog', async () => {
		setup(backlog());
		await settle();
		expect(nextStep()).toEqual(['Plan this task', 'Skip to Run ▸']);
	});

	it('offers a queued task Cancel start instead of a second start', async () => {
		setup(thread({ task: { ...thread().task, status: 'QUEUED' } }));
		await settle();
		expect(nextStep()).toEqual(['Cancel start', 'More ▾']);
	});

	it('offers no start on an archived task', async () => {
		setup(thread({ task: { ...thread().task, status: 'BACKLOG', archived: true } }));
		await settle();
		expect(screen.queryByRole('button', { name: 'Skip to Run ▸' })).toBeNull();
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
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Stop run' }));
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
