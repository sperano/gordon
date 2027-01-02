// The thread page's cores, memory and account, end to end through the
// run settings panel (Skip to Run's, or Edit next run's while a run is
// live): what is sent, and what the commands sent list shows as the
// stream brings the transcript's answer.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { commandKey, REFUSED_SUFFIX, type CommandsApi, type Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { TaskStatus, Thread } from './thread';
import { entry, thread } from './thread.fixture';

const receipt = (command: string): Receipt => ({ task: '1', command, duplicate: false });

const CHOICES = {
	coreChoices: [
		{ name: 'cores-1', cores: 1, default: false },
		{ name: 'cores-2', cores: 2, default: false },
		{ name: 'cores-8', cores: 8, default: true }
	],
	memoryChoices: [
		{ name: 'memory-8', memory: '8Gi', default: false },
		{ name: 'memory-16', memory: '16Gi', default: false }
	]
};

/** A task with the choices configured, set to cores-2 and no memory choice, in status. */
function chosen(status: Thread['task']['status'], over: Partial<Thread> = {}): Thread {
	return thread({ ...CHOICES, task: { ...thread().task, status, cores: 'cores-2', memory: null }, ...over });
}

function setup(t: Thread, api: Partial<CommandsApi> = {}) {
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
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide: async () => side,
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
	return { commands, emit };
}

/** A command's answer the test gives by hand: the command waits until then. */
function held(command: string) {
	let answer!: () => void;
	const fn = vi.fn(() => new Promise<Receipt>((r) => (answer = () => r(receipt(command)))));
	return { fn, answer: () => answer() };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

/** The panel's select labelled name. */
const select = (name: string) =>
	within(screen.getByRole('form', { name: /settings/ })).getByRole('combobox', { name: new RegExp(`^${name}`) }) as HTMLSelectElement;
const options = (name: string) => within(select(name)).getAllByRole('option').map((o) => o.textContent);
const sent = () => within(screen.getByRole('list', { name: 'Commands sent' }));

/** Opens the run settings panel from Skip to Run (a task not started). */
async function openStart() {
	await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
}

async function submit(label = 'Start') {
	await fireEvent.click(screen.getByRole('button', { name: label }));
	await settle();
}

const LIVE_NOTE = 'The live run keeps what it started with: these apply from the next run.';

const liveRuns = [
	{
		name: 'grdn-1-gordon-impl-opus',
		family: 'task-implement',
		agent: 'claude-opus',
		state: 'RUNNING',
		phase: 'Running',
		generation: 1,
		createdAt: '2026-12-06T12:00:00Z',
		updatedAt: '2026-12-06T12:00:00Z'
	}
] as Thread['runs'];

describe('TaskPage cores and memory', () => {
	afterEach(cleanup);

	it('shows the header chips by a choice\'s value, the default\'s by value without one, plain without a configured default', async () => {
		const chips = () => [...document.querySelectorAll('.task-header .fields > *')].slice(3, 5).map((c) => c.textContent);
		setup(chosen('WAITING_ON_YOU'));
		await settle();
		expect(chips()).toEqual(['2 cores', 'memory default']);
		cleanup();
		const memoryChoices = CHOICES.memoryChoices.map((c, i) => ({ ...c, default: i === 0 }));
		setup(thread({ ...CHOICES, memoryChoices, task: { ...thread().task, status: 'WAITING_ON_YOU', cores: null, memory: null } }));
		await settle();
		expect(chips()).toEqual(['8 cores', 'memory 8Gi']);
	});

	it('selects the task\'s own choice among every one, no choice by the default\'s value alone and once', async () => {
		setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		expect(options('Cores')).toEqual(['8 cores', '1 core', '2 cores']);
		expect(select('Cores').value).toBe('cores-2');
		expect(options('Memory')).toEqual(['default', '8Gi', '16Gi']);
		expect(select('Memory').value).toBe('');
		expect(screen.queryByText(LIVE_NOTE)).toBeNull();
	});

	it('selects the task\'s memory, and no cores choice by the default\'s value', async () => {
		setup(thread({ ...CHOICES, task: { ...thread().task, status: 'BACKLOG', cores: null, memory: 'memory-16' } }));
		await settle();
		await openStart();
		expect(select('Cores').value).toBe('');
		expect(select('Cores').selectedOptions[0].textContent).toBe('8 cores');
		expect(select('Memory').value).toBe('memory-16');
	});

	it('selects the default named explicitly as no choice', async () => {
		const memoryChoices = CHOICES.memoryChoices.map((c, i) => ({ ...c, default: i === 0 }));
		setup(thread({ ...CHOICES, memoryChoices, task: { ...thread().task, status: 'BACKLOG', cores: 'cores-8', memory: 'memory-8' } }));
		await settle();
		await openStart();
		expect(options('Cores')).toEqual(['8 cores', '1 core', '2 cores']);
		expect(options('Memory')).toEqual(['8Gi', '16Gi']);
		expect(select('Cores').value).toBe('');
		expect(select('Memory').value).toBe('');
	});

	it('shows no choice as plain default without a configured default', async () => {
		const coreChoices = CHOICES.coreChoices.map((c) => ({ ...c, default: false }));
		setup(thread({ ...CHOICES, coreChoices, task: { ...thread().task, status: 'BACKLOG', cores: 'cores-2', memory: null } }));
		await settle();
		await openStart();
		expect(options('Cores')).toEqual(['default', '1 core', '2 cores', '8 cores']);
		expect(select('Cores').value).toBe('cores-2');
	});

	it('sends the whole choice with the one picked changed before the start, then shows it done', async () => {
		const { commands, emit } = setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		await fireEvent.change(select('Memory'), { target: { value: 'memory-16' } });
		await submit();
		expect(commands.setResources).toHaveBeenCalledTimes(1);
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: 'cores-2', memory: 'memory-16' });
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k2');
		expect(vi.mocked(commands.setResources).mock.invocationCallOrder[0]).toBeLessThan(
			vi.mocked(commands.command).mock.invocationCallOrder[0]
		);
		expect(screen.queryByRole('form', { name: /settings/ })).toBeNull();
		const line = sent().getByText('Cores: cores-2 · memory: memory-16').parentElement!;
		expect(within(line).getByRole('status').textContent).toBe('sent · waiting for Gordon to decide');
		await emit(
			'entry',
			entry(9, {
				source: 'gordon',
				kind: 'command',
				detail: 'set-resources cores cores-2 memory memory-16',
				key: commandKey(1001, 'k1')
			})
		);
		expect(within(line).getByRole('status').textContent).toBe('done');
	});

	it('sends the start only once the resources change is stored', async () => {
		const resources = held('set-resources');
		const { commands } = setup(chosen('BACKLOG'), { setResources: resources.fn });
		await settle();
		await openStart();
		await fireEvent.change(select('Memory'), { target: { value: 'memory-16' } });
		await submit();
		expect(resources.fn).toHaveBeenCalledTimes(1);
		expect(commands.command).not.toHaveBeenCalled();
		resources.answer();
		await settle();
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k2');
	});

	it('sends no start after a resources change that was not stored, and says why', async () => {
		const { commands } = setup(chosen('BACKLOG'), { setResources: vi.fn(async () => Promise.reject(new Error('offline'))) });
		await settle();
		await openStart();
		await fireEvent.change(select('Memory'), { target: { value: 'memory-16' } });
		await submit();
		expect(commands.setResources).toHaveBeenCalledTimes(1);
		expect(commands.command).not.toHaveBeenCalled();
		expect(screen.queryByRole('form', { name: /settings/ })).toBeNull();
		const line = sent().getByText('Cores: cores-2 · memory: memory-16').parentElement!;
		expect(line.textContent).toContain('offline');
	});

	it('sends only what was changed in the panel, not a change the stream brought while it was open', async () => {
		const { commands, emit } = setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		await emit('task', { ...chosen('BACKLOG').task, cores: 'cores-8' });
		await settle();
		await submit();
		expect(commands.setResources).not.toHaveBeenCalled();
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k1');
	});

	it('sends no resources change when none was picked', async () => {
		const { commands } = setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		await submit();
		expect(commands.setResources).not.toHaveBeenCalled();
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k1');
	});

	it('sends default as no choice', async () => {
		const { commands } = setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		await fireEvent.change(select('Cores'), { target: { value: '' } });
		await submit();
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: '', memory: '' });
	});

	it('shows why Gordon refused a change', async () => {
		const { emit } = setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		await fireEvent.change(select('Cores'), { target: { value: 'cores-1' } });
		await submit();
		await emit(
			'entry',
			entry(9, {
				source: 'gordon',
				kind: 'notice',
				detail: 'refused task-done',
				key: commandKey(1001, 'k1') + REFUSED_SUFFIX
			})
		);
		expect(sent().getByRole('alert').textContent).toBe('refused: task-done');
	});

	it('edits the next run while one is live, saying it applies from then, and starts nothing', async () => {
		const { commands } = setup(chosen('RUNNING', { runs: liveRuns }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Edit next run' }));
		expect(screen.getByText(LIVE_NOTE)).toBeTruthy();
		await fireEvent.change(select('Cores'), { target: { value: 'cores-1' } });
		await submit('Save for next run');
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: 'cores-1', memory: '' });
		expect(commands.command).not.toHaveBeenCalled();
	});

	it('offers no Edit next run on a draft, whose Skip to Run opens the settings', async () => {
		setup(chosen('BACKLOG'));
		await settle();
		expect(screen.queryByRole('button', { name: 'Edit next run' })).toBeNull();
	});

	it.each<TaskStatus>(['REVIEW', 'READY_TO_MERGE', 'WAITING_ON_YOU'])(
		'edits the next run of a started %s task with no live run, without the live note, and starts nothing',
		async (status) => {
			const { commands } = setup(
				chosen(status, {
					runs: [{ ...liveRuns[0], state: 'finished' }],
					pullRequests: status === 'WAITING_ON_YOU' ? [] : [{ repository: 'sperano/gordon', number: 7, url: 'https://github.com/sperano/gordon/pull/7' }]
				})
			);
			await settle();
			await fireEvent.click(screen.getByRole('button', { name: 'Edit next run' }));
			expect(screen.queryByText(LIVE_NOTE)).toBeNull();
			await fireEvent.change(select('Cores'), { target: { value: 'cores-1' } });
			await submit('Save for next run');
			expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: 'cores-1', memory: '' });
			expect(commands.command).not.toHaveBeenCalled();
		}
	);

	it.each<[string, Thread]>([
		['a done task', chosen('DONE')],
		['an archived task', thread({ ...CHOICES, task: { ...thread().task, status: 'BACKLOG', archived: true } })]
	])('offers no run settings on %s', async (_name, t) => {
		setup(t);
		await settle();
		expect(screen.queryByRole('button', { name: 'Skip to Run ▸' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Edit next run' })).toBeNull();
		expect(screen.queryByRole('combobox', { name: /^Cores/ })).toBeNull();
	});

	it('offers no cores or memory select on a deployment without choices', async () => {
		setup(thread({ task: { ...thread().task, status: 'BACKLOG' } }));
		await settle();
		await openStart();
		expect(screen.queryByRole('combobox', { name: /^Cores/ })).toBeNull();
		expect(screen.queryByRole('combobox', { name: /^Memory/ })).toBeNull();
	});
});

describe('TaskPage account', () => {
	afterEach(cleanup);

	const ACCOUNTS = [
		{ name: 'primary', default: true },
		{ name: 'secondary', default: false }
	];
	const withAccounts = (account: string | null, over: Partial<Thread> = {}) =>
		chosen('BACKLOG', { accountChoices: ACCOUNTS, task: { ...thread().task, status: 'BACKLOG', account }, ...over });

	it('shows no account select without choices', async () => {
		setup(chosen('BACKLOG'));
		await settle();
		await openStart();
		expect(screen.queryByRole('combobox', { name: /^Account/ })).toBeNull();
	});

	it('shows no choice as the default account by name alone, once, and selects the task\'s own', async () => {
		setup(withAccounts(null));
		await settle();
		await openStart();
		expect(options('Account')).toEqual(['primary', 'secondary']);
		expect(select('Account').value).toBe('');
		cleanup();
		setup(withAccounts('secondary'));
		await settle();
		await openStart();
		expect(select('Account').value).toBe('secondary');
		cleanup();
		setup(withAccounts('primary'));
		await settle();
		await openStart();
		expect(select('Account').value).toBe('');
	});

	it('shows plain default without a default account', async () => {
		setup(withAccounts(null, { accountChoices: ACCOUNTS.map((a) => ({ ...a, default: false })) }));
		await settle();
		await openStart();
		expect(options('Account')).toEqual(['default', 'primary', 'secondary']);
	});

	it('sends the picked account before the start, then shows it done once the transcript says so', async () => {
		const { commands, emit } = setup(withAccounts(null));
		await settle();
		await openStart();
		await fireEvent.change(select('Account'), { target: { value: 'secondary' } });
		await submit();
		expect(commands.setAccount).toHaveBeenCalledWith('1', 'k1', 'secondary');
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k2');
		const line = sent().getByText('Account: secondary').parentElement!;
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'set-account secondary', key: commandKey(1001, 'k1') }));
		expect(within(line).getByRole('status').textContent).toBe('done');
	});

	it('sends the start only once the account change is stored', async () => {
		const account = held('set-account');
		const { commands } = setup(withAccounts(null), { setAccount: account.fn });
		await settle();
		await openStart();
		await fireEvent.change(select('Account'), { target: { value: 'secondary' } });
		await submit();
		expect(commands.command).not.toHaveBeenCalled();
		account.answer();
		await settle();
		expect(commands.command).toHaveBeenCalledWith('startTask', '1', 'k2');
	});

	it('says the account applies from the next run while one is live', async () => {
		setup(withAccounts(null, { task: { ...thread().task, status: 'RUNNING', account: null }, runs: liveRuns }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Edit next run' }));
		expect(screen.getByText(LIVE_NOTE)).toBeTruthy();
		expect(select('Account').value).toBe('');
	});

	it('sends "" for the default', async () => {
		const { commands } = setup(withAccounts('secondary'));
		await settle();
		await openStart();
		await fireEvent.change(select('Account'), { target: { value: '' } });
		await submit();
		expect(commands.setAccount).toHaveBeenCalledWith('1', 'k1', '');
		expect(sent().getByText('Account: default')).toBeTruthy();
	});
});
