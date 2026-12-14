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
		{ name: '8Gi', memory: '8Gi', default: false },
		{ name: '16Gi', memory: '16Gi', default: false }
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
		moveTask: vi.fn(async () => receipt('move')),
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

	it('offers none as its labels\' choice when the labels select one, as the default otherwise', async () => {
		const labelled = chosen('WAITING_ON_YOU', {
			labelChoices: { cores: 'cores-8', memory: null, coresConflict: false, memoryConflict: false }
		});
		setup({ ...labelled, task: { ...labelled.task, memory: '8Gi' } });
		await settle();
		expect(options('Change cores')).toEqual(['Cores…', 'cores-8 (labels)', 'cores-1 (1 core)', 'cores-8 (8 cores)']);
		expect(options('Change memory')).toEqual(['Memory…', 'default', '16Gi (16Gi)']);
	});

	it('offers none as its labels\' conflict when they select different ones', async () => {
		const labelled = chosen('WAITING_ON_YOU', {
			labelChoices: { cores: null, memory: null, coresConflict: false, memoryConflict: true }
		});
		setup({ ...labelled, task: { ...labelled.task, memory: '8Gi' } });
		await settle();
		expect(options('Change memory')).toEqual(['Memory…', 'labels conflict', '16Gi (16Gi)']);
	});

	it('shows the header chips by its labels\' choice, and their conflict rather than the default', async () => {
		const labelled = chosen('WAITING_ON_YOU', {
			labelChoices: { cores: 'cores-8', memory: null, coresConflict: false, memoryConflict: true }
		});
		setup({ ...labelled, task: { ...labelled.task, cores: null } });
		await settle();
		const chips = [...document.querySelectorAll('.task-header .fields > *')].slice(3, 5);
		expect(chips.map((c) => c.textContent)).toEqual(['cores cores-8 (labels)', 'memory labels conflict']);
	});

	it('offers every choice but the task\'s own, default among them with its value', async () => {
		setup(chosen('WAITING_ON_YOU'));
		await settle();
		expect(options('Change cores')).toEqual(['Cores…', 'default (8 cores)', 'cores-1 (1 core)', 'cores-8 (8 cores)']);
		expect(options('Change memory')).toEqual(['Memory…', '8Gi (8Gi)', '16Gi (16Gi)']);
		expect(screen.queryByText(/apply from the next run/)).toBeNull();
	});

	it('names no choice plain default without a configured default', async () => {
		setup(thread({ ...CHOICES, task: { ...thread().task, status: 'BACKLOG', cores: null, memory: '16Gi' } }));
		await settle();
		expect(options('Change memory')).toEqual(['Memory…', 'default', '8Gi (8Gi)']);
	});

	it('sends the whole choice with the one picked changed, waits, then shows it done', async () => {
		const { commands, emit } = setup(chosen('WAITING_ON_YOU'));
		await settle();
		await fireEvent.change(select('Change memory'), { target: { value: '1' } });
		await settle();
		expect(commands.setResources).toHaveBeenCalledWith('1', 'k1', { cores: 'cores-2', memory: '16Gi' });
		const sent = within(screen.getByRole('list', { name: 'Commands sent' }));
		expect(sent.getByText('Cores: cores-2 · memory: 16Gi')).toBeTruthy();
		expect(select('Change cores').disabled).toBe(true);
		expect(select('Change memory').disabled).toBe(true);
		expect(select('Change memory').value).toBe('');
		await emit(
			'entry',
			entry(9, {
				source: 'gordon',
				kind: 'command',
				detail: 'set-resources cores cores-2 memory 16Gi',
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
