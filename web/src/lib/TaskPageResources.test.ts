// The thread page's cores and memory selects, end to end: what is sent,
// and what the command row shows as the stream brings the transcript's
// answer.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { commandKey, REFUSED_SUFFIX, type CommandsApi, type Receipt } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Thread } from './thread';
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

function setup(t: Thread) {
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
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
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

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const options = (name: string) =>
	within(screen.getByRole('combobox', { name })).getAllByRole('option').map((o) => o.textContent);
const select = (name: string) => screen.getByRole('combobox', { name }) as HTMLSelectElement;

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

	it('shows the task\'s own choice, then every other, no choice by the default\'s value alone and once', async () => {
		setup(chosen('WAITING_ON_YOU'));
		await settle();
		expect(options('Change cores')).toEqual(['2 cores', '8 cores', '1 core']);
		expect(select('Change cores').value).toBe('');
		expect(options('Change memory')).toEqual(['default', '8Gi', '16Gi']);
		expect(screen.queryByText(/apply from the next run/)).toBeNull();
	});

	it('shows the task\'s memory, and no cores choice by the default\'s value, offering no memory choice plain default', async () => {
		setup(thread({ ...CHOICES, task: { ...thread().task, status: 'BACKLOG', cores: null, memory: 'memory-16' } }));
		await settle();
		expect(options('Change cores')).toEqual(['8 cores', '1 core', '2 cores']);
		expect(options('Change memory')).toEqual(['16Gi', 'default', '8Gi']);
	});

	it('shows the default named explicitly as no choice, offering only the others', async () => {
		const memoryChoices = CHOICES.memoryChoices.map((c, i) => ({ ...c, default: i === 0 }));
		setup(thread({ ...CHOICES, memoryChoices, task: { ...thread().task, status: 'BACKLOG', cores: 'cores-8', memory: 'memory-8' } }));
		await settle();
		expect(options('Change cores')).toEqual(['8 cores', '1 core', '2 cores']);
		expect(options('Change memory')).toEqual(['8Gi', '16Gi']);
		expect(select('Change cores').value).toBe('');
		expect(select('Change memory').value).toBe('');
	});

	it('shows no choice as default cores and plain default, and offers it plain default, without a configured default', async () => {
		const coreChoices = CHOICES.coreChoices.map((c) => ({ ...c, default: false }));
		setup(thread({ ...CHOICES, coreChoices, task: { ...thread().task, status: 'BACKLOG', cores: null, memory: null } }));
		await settle();
		expect(options('Change cores')).toEqual(['default cores', '1 core', '2 cores', '8 cores']);
		expect(options('Change memory')).toEqual(['default', '8Gi', '16Gi']);
		cleanup();
		setup(thread({ ...CHOICES, coreChoices, task: { ...thread().task, status: 'BACKLOG', cores: 'cores-2', memory: null } }));
		await settle();
		expect(options('Change cores')).toEqual(['2 cores', 'default', '1 core', '8 cores']);
	});

	it('sends the whole choice with the one picked changed, waits, then shows it done', async () => {
		const { commands, emit } = setup(chosen('WAITING_ON_YOU'));
		await settle();
		await fireEvent.change(select('Change memory'), { target: { value: '1' } });
		await settle();
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: 'cores-2', memory: 'memory-16' });
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Cores: cores-2 · memory: memory-16')).toBeTruthy();
		expect(select('Change cores').disabled).toBe(true);
		expect(select('Change memory').disabled).toBe(true);
		expect(select('Change memory').value).toBe('');
		await emit(
			'entry',
			entry(9, {
				source: 'gordon',
				kind: 'command',
				detail: 'set-resources cores cores-2 memory memory-16',
				key: commandKey(1001, 'k1')
			})
		);
		expect(sent.getByRole('status').textContent).toBe('done');
		expect(select('Change cores').disabled).toBe(false);
	});

	it('sends default as no choice', async () => {
		const { commands } = setup(chosen('BACKLOG'));
		await settle();
		await fireEvent.change(select('Change cores'), { target: { value: '0' } });
		await settle();
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: '', memory: '' });
	});

	it('shows why Gordon refused a change', async () => {
		const { emit } = setup(chosen('REVIEW'));
		await settle();
		await fireEvent.change(select('Change cores'), { target: { value: '1' } });
		await settle();
		await emit(
			'entry',
			entry(9, {
				source: 'gordon',
				kind: 'notice',
				detail: 'refused task-done',
				key: commandKey(1001, 'k1') + REFUSED_SUFFIX
			})
		);
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByRole('alert').textContent).toBe('refused: task-done');
	});

	it('says a change applies from the next run while one is live', async () => {
		const runs = [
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
		setup(chosen('RUNNING', { runs }));
		await settle();
		expect(select('Change cores')).toBeTruthy();
		expect(screen.getByText('Cores and memory apply from the next run: the live one keeps its own.')).toBeTruthy();
	});

	it.each<[string, Thread]>([
		['a done task', chosen('DONE')],
		['an archived task', thread({ ...CHOICES, task: { ...thread().task, status: 'BACKLOG', archived: true } })],
		['a deployment without choices', thread({ task: { ...thread().task, status: 'BACKLOG' } })]
	])('offers no select on %s', async (_name, t) => {
		setup(t);
		await settle();
		expect(screen.queryByRole('combobox', { name: 'Change cores' })).toBeNull();
		expect(screen.queryByRole('combobox', { name: 'Change memory' })).toBeNull();
	});
});

describe('TaskPage account', () => {
	afterEach(cleanup);

	const ACCOUNTS = [
		{ name: 'primary', default: true },
		{ name: 'secondary', default: false }
	];
	const withAccounts = (account: string | null, over: Partial<Thread> = {}) =>
		chosen('WAITING_ON_YOU', { accountChoices: ACCOUNTS, task: { ...thread().task, status: 'WAITING_ON_YOU', account }, ...over });

	it('shows no account select without choices', async () => {
		setup(chosen('WAITING_ON_YOU'));
		await settle();
		expect(screen.queryByRole('combobox', { name: 'Change account' })).toBeNull();
	});

	it('shows no choice as the default account by name alone, and offers the others once', async () => {
		setup(withAccounts(null));
		await settle();
		expect(options('Change account')).toEqual(['primary', 'secondary']);
		cleanup();
		setup(withAccounts('secondary'));
		await settle();
		expect(options('Change account')).toEqual(['secondary', 'primary']);
		cleanup();
		setup(withAccounts('primary'));
		await settle();
		expect(options('Change account')).toEqual(['primary', 'secondary']);
	});

	it('shows plain default without a default account', async () => {
		setup(withAccounts(null, { accountChoices: ACCOUNTS.map((a) => ({ ...a, default: false })) }));
		await settle();
		expect(options('Change account')).toEqual(['default', 'primary', 'secondary']);
	});

	it('sends the picked account, waits, then enables the select once the transcript says done', async () => {
		const { commands, emit } = setup(withAccounts(null));
		await settle();
		await fireEvent.change(select('Change account'), { target: { value: '1' } });
		await settle();
		expect(commands.setAccount).toHaveBeenCalledWith('1', 'k1', 'secondary');
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByText('Account: secondary')).toBeTruthy();
		expect(select('Change account').disabled).toBe(true);
		await emit('entry', entry(9, { source: 'gordon', kind: 'command', detail: 'set-account secondary', key: commandKey(1001, 'k1') }));
		expect(select('Change account').disabled).toBe(false);
	});

	it('says the account applies from the next run only while one is live', async () => {
		const note = 'The account applies from the next run: the live one keeps its own.';
		setup(withAccounts(null));
		await settle();
		expect(screen.queryByText(note)).toBeNull();
		cleanup();
		const runs = [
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
		setup(withAccounts(null, { runs }));
		await settle();
		expect(screen.getByText(note)).toBeTruthy();
	});

		it('sends "" for the default', async () => {
		const { commands } = setup(withAccounts('secondary'));
		await settle();
		await fireEvent.change(select('Change account'), { target: { value: '0' } });
		await settle();
		expect(commands.setAccount).toHaveBeenCalledWith('1', 'k1', '');
		expect(within(screen.getByRole('list', { name: 'Commands sent' })).getByText('Account: default')).toBeTruthy();
	});
});
