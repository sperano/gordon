// Task creation for the tests: two projects' options, a parsed line and
// an API whose calls are recorded.
import { fireEvent, screen, within } from '@testing-library/svelte';
import { vi } from 'vitest';
import type { Outcome } from './commands';
import type { Chip, CreateReceipt, Draft, NewTaskApi, NewTaskProject, QuickAdd, RelationTask, Send } from './newtask';
import { START_BUTTONS, START_TITLES, type StartAt } from './newtaskstart';
import type { UploadReceipt } from './uploads';

const AGENTS = [
	{
		name: 'claude-opus',
		efforts: ['low', 'medium', 'high', 'xhigh', 'max'],
		accounts: [
			{ name: 'primary', default: true },
			{ name: 'secondary', default: false }
		]
	},
	{ name: 'deepseek', efforts: [], accounts: [] },
	{ name: 'gpt-sol', efforts: ['low', 'medium', 'high', 'xhigh'], accounts: [] }
];

/** gordon: gpt-sol at high, ask by default, the cluster and aws ops
 * targets; wiki: claude-opus, no ask lane, no ops target; auto-merge
 * configured, so on by default in both. */
export const OPTIONS: NewTaskProject[] = [
	{
		project: 'gordon',
		defaultAgent: 'gpt-sol',
		defaultMode: 'ASK',
		defaultEffort: 'high',
		modes: ['ASK', 'DO', 'OPS'],
		opsTargets: ['CLUSTER', 'AWS'],
		defaultAutoMerge: true,
		agents: AGENTS,
		cores: [
			{ name: 'cores:1', cores: 1, default: false },
			{ name: 'cores:2', cores: 2, default: true },
			{ name: 'cores:8', cores: 8, default: false }
		],
		memory: [{ name: 'memory:4', memory: '4Gi', default: false }, { name: 'memory:16', memory: '16Gi', default: true }]
	},
	{
		project: 'wiki', defaultAgent: 'claude-opus', defaultMode: 'DO', defaultEffort: null,
		modes: ['DO'], opsTargets: [], defaultAutoMerge: true, agents: AGENTS,
		cores: [{ name: 'cores:2', cores: 2, default: false }], memory: [{ name: 'memory:4', memory: '4Gi', default: false }]
	}
];

export function chip(over: Partial<Chip> = {}): Chip {
	return { kind: 'AGENT', start: 0, end: 0, text: '@gpt-sol', value: 'gpt-sol', detail: null, error: null, ...over };
}

/** A parse of line in gordon at its defaults, overridable. */
export function parsed(line: string, over: Partial<QuickAdd> = {}): QuickAdd {
	return {
		line,
		title: line,
		project: 'gordon',
		agent: 'gpt-sol',
		mode: 'ASK',
		effort: 'high',
		cores: null,
		memory: null,
		local: false,
		manualSteps: false,
		autoMerge: false,
		relations: [],
		chips: [],
		problems: [],
		ok: true,
		...over
	};
}

export const TASKS: RelationTask[] = [
	{ id: '12', project: 'gordon', title: 'Add retry', status: 'RUNNING' },
	{ id: '13', project: 'gordon', title: 'Retry the upload', status: 'BACKLOG' },
	{ id: '20', project: 'wiki', title: 'Write the page', status: 'DONE' }
];

/** An API answering parse through parser and recording what it stores. */
export function fakeApi(parser: (line: string, project: string | null) => QuickAdd = (line) => parsed(line)) {
	const created: { draft: Draft; key: string; send: Send }[] = [];
	let uploaded = 0;
	const api = {
		options: vi.fn(async () => OPTIONS),
		parse: vi.fn(async (line: string, project: string | null) => parser(line, project)),
		create: vi.fn(async (draft: Draft, key: string, send: Send): Promise<CreateReceipt> => {
			created.push({ draft, key, send });
			return { project: draft.project, command: 'create-task', duplicate: false };
		}),
		outcome: vi.fn(async (_project: string, _key: string): Promise<Outcome> => ({ state: 'waiting' })),
		/** Stores uploads 41, 42, ... in turn. */
		upload: vi.fn(async (file: File): Promise<UploadReceipt> => ({ id: `${41 + uploaded++}`, fileName: file.name, size: file.size })),
		tasks: vi.fn(async () => TASKS),
		task: vi.fn(async (id: string): Promise<RelationTask | null> =>
			id === '99' ? { id: '99', project: 'gordon', title: 'An old one', status: 'DONE' } : null
		)
	} satisfies NewTaskApi;
	return { api, created };
}

/** Keys k1, k2, ... in turn. */
export function keys(): () => string {
	let n = 0;
	return () => `k${++n}`;
}

/** Picks the Start at card start, then clicks the primary button it names. */
export async function createAt(start: StartAt) {
	await fireEvent.click(screen.getByRole('radio', { name: START_TITLES[start] }));
	await fireEvent.click(screen.getByRole('button', { name: START_BUTTONS[start] }));
}

/** The run settings panel, open. */
export function settingsPanel(): HTMLElement {
	return screen.getByRole('group', { name: 'Change run settings' });
}

export async function openSettings() {
	await fireEvent.click(screen.getByRole('button', { name: 'Change' }));
}

export async function applySettings() {
	await fireEvent.click(within(settingsPanel()).getByRole('button', { name: 'Apply' }));
}

/** The open panel's select named name. */
export function settingSelect(name: 'Agent' | 'Cores' | 'Memory' | 'Account'): HTMLSelectElement {
	return within(settingsPanel()).getByRole<HTMLSelectElement>('combobox', { name: new RegExp(`^${name}`) });
}

export async function chooseSetting(name: 'Agent' | 'Cores' | 'Memory' | 'Account', value: string) {
	await fireEvent.change(settingSelect(name), { target: { value } });
}

/** The open panel's segments of group, each with whether it is checked. */
export function segments(group: 'Kind' | 'Effort'): [string, boolean][] {
	return within(within(settingsPanel()).getByRole('radiogroup', { name: group }))
		.getAllByRole('radio')
		.map((r) => [r.textContent!.trim(), r.getAttribute('aria-checked') === 'true']);
}

export async function pickSegment(group: 'Kind' | 'Effort', label: string) {
	const radios = within(within(settingsPanel()).getByRole('radiogroup', { name: group }));
	await fireEvent.click(radios.getByRole('radio', { name: label }));
}

/** The run settings' summary line, beside its Change button. */
export function summary(): string | undefined {
	return screen.getByRole('button', { name: 'Change' }).previousElementSibling?.textContent ?? undefined;
}
