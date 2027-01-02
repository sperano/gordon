import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import PlanPanel from './PlanPanel.svelte';
import type { PlanApproval, PlanRevision } from './plan';
import type { PlanningActivity, PlanningState } from './planning';
import type { CoreChoice, MemoryChoice } from './thread';
import { OPTIONS } from './newtask.fixture';
import { NO_PICKS } from './planpicks';

/** gordon: gpt-sol by default; claude-opus low..max, gpt-sol low..xhigh; cores 1, 2 (default), 8; memory 4Gi, 16Gi (default). */
const GORDON = OPTIONS[0];

const CORES: CoreChoice[] = [{ name: 'cores-2', cores: 2, default: true }];
const MEMORY: MemoryChoice[] = [{ name: 'mem-8', memory: '8Gi', default: true }];

function taskPlan(over: Partial<PlanRevision> = {}): PlanRevision {
	return {
		revision: 1,
		title: 'Add Italian to the Gordon web interface',
		brief: 'Choose Italian in the web app.',
		outcome: 'Users can read the app in Italian.',
		scope: 'The web app only.',
		exclusions: ['CLI output stays English.'],
		acceptanceCriteria: ['Interface labels use the Italian catalog.'],
		assumptions: ['Localization infrastructure already exists.'],
		openQuestions: [],
		shape: 'TASK',
		task: { agent: null, effort: null, cores: null, memory: null },
		rationale: null,
		children: [],
		author: 'session',
		createdAt: null,
		keptAt: null,
		...over
	};
}

function childrenPlan(over: Partial<PlanRevision> = {}): PlanRevision {
	return taskPlan({
		shape: 'CHILDREN',
		task: null,
		children: [
			{ position: 0, title: 'Locale infrastructure', brief: 'Foundation.', choices: { agent: null, effort: null, cores: null, memory: null }, blockedBy: [] },
			{ position: 1, title: 'Italian catalog', brief: 'Translate.', choices: { agent: null, effort: null, cores: null, memory: null }, blockedBy: [0] }
		],
		...over
	});
}

/** A planning request in state; its base revision defaults to taskPlan's 1, a request made on the revision shown (a request for changes). */
function planning(state: PlanningState, updatedAt = '2026-12-30T00:00:00Z', baseRevision = 1): PlanningActivity {
	return { state, reason: null, requestedAt: '2026-12-30T00:00:00Z', updatedAt, baseRevision };
}

const REMOVED_ACTIONS = ['Approve and dispatch', 'Request changes', 'Keep for later', 'Send'];

/** The buttons the panel shows: only the choices' change button, never a plan decision (the stepper's and the composer's). */
function buttons(): string[] {
	return screen.queryAllByRole('button').map((b) => b.textContent?.trim() ?? '');
}

const KEPT_TEXT = 'Kept for later: the task is back in the backlog. Approve it, or ask for changes, whenever you are ready.';
const AWAITED_TEXT = 'Changes requested: the project Session will answer with a revised plan.';
const FINISHING_TEXT = 'The project Session is finishing its plan.';

const APPROVAL: PlanApproval = {
	revision: 1,
	approvedAt: '2026-01-01T00:00:00Z',
	resolved: [],
	applied: true,
	originalTitle: null,
	originalDescription: null,
	originalDescriptionFormat: null
};

function base(over: Record<string, unknown> = {}) {
	return {
		status: 'WAITING_ON_YOU' as const,
		openBlockers: 0,
		archived: false,
		plan: taskPlan(),
		approval: null,
		coreChoices: CORES,
		memoryChoices: MEMORY,
		...over
	};
}

describe('PlanPanel', () => {
	it('renders nothing without a plan', () => {
		const { container } = render(PlanPanel, base({ plan: null }));
		expect(container.querySelector('.surface')).toBeNull();
	});

	it('shows the revision, brief, acceptance criteria, assumptions and exclusions', () => {
		render(PlanPanel, base());
		expect(screen.getByText('revision 1 · one task')).toBeTruthy();
		expect(screen.getByText('Add Italian to the Gordon web interface')).toBeTruthy();
		expect(screen.getByText('Choose Italian in the web app.')).toBeTruthy();
		expect(screen.getByText('Interface labels use the Italian catalog.')).toBeTruthy();
		expect(screen.getByText('Localization infrastructure already exists.')).toBeTruthy();
		expect(screen.getByText('CLI output stays English.')).toBeTruthy();
	});

	it('shows the outcome and scope under their headings, and no heading for a blank one', () => {
		const { unmount } = render(PlanPanel, base());
		expect(screen.getByRole('heading', { name: 'Outcome' })).toBeTruthy();
		expect(screen.getByText('Users can read the app in Italian.')).toBeTruthy();
		expect(screen.getByRole('heading', { name: 'Scope' })).toBeTruthy();
		expect(screen.getByText('The web app only.')).toBeTruthy();
		unmount();
		render(PlanPanel, base({ plan: taskPlan({ outcome: '', scope: '  ' }) }));
		expect(screen.queryByRole('heading', { name: 'Outcome' })).toBeNull();
		expect(screen.queryByRole('heading', { name: 'Scope' })).toBeNull();
	});

	it('lists an open question asked twice twice', () => {
		render(PlanPanel, base({ plan: taskPlan({ openQuestions: ['Which dialect?', 'Which dialect?'] }) }));
		expect(screen.getAllByText('Which dialect?')).toHaveLength(2);
	});

	it('resolves a one-task plan’s null choices instead of showing "Default"', () => {
		render(PlanPanel, base());
		expect(screen.getByText('the default agent')).toBeTruthy();
		expect(screen.getByText('default effort')).toBeTruthy();
		expect(screen.getByText('2 cores')).toBeTruthy();
		expect(screen.getByText('8Gi')).toBeTruthy();
	});

	it.each<[string, Record<string, unknown>]>([
		['awaits a decision', {}],
		['is kept for later', { plan: taskPlan({ keptAt: '2026-12-06T11:00:00Z' }), status: 'BACKLOG' }],
		['is a children plan', { plan: childrenPlan() }],
		['is approved', { approval: APPROVAL, status: 'RUNNING' }],
		['is being revised', { planning: planning('PLANNING') }]
	])('offers no plan decision of its own while the plan %s', (_name, over) => {
		render(PlanPanel, base({ onpick: vi.fn(), ...over }));
		expect(buttons().filter((name) => REMOVED_ACTIONS.includes(name))).toEqual([]);
		expect(screen.queryByLabelText('What should change?')).toBeNull();
	});

	it('shows a children plan’s rows', () => {
		render(PlanPanel, base({ plan: childrenPlan() }));
		expect(screen.getByText('2 tasks · sequential · A starts first.')).toBeTruthy();
	});

	it('shows no state line while the plan simply awaits a decision', () => {
		render(PlanPanel, base());
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('shows a kept revision as kept for later', () => {
		render(PlanPanel, base({ plan: taskPlan({ keptAt: '2026-12-06T11:00:00Z' }), status: 'BACKLOG' }));
		expect(screen.getByRole('status').textContent).toBe(KEPT_TEXT);
	});

	it('shows the outcome once the revision is approved, a kept one included', () => {
		render(PlanPanel, base({ approval: APPROVAL, status: 'RUNNING', plan: taskPlan({ keptAt: '2026-12-06T11:00:00Z' }) }));
		expect(screen.getByRole('status').textContent).toBe('Running.');
	});

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER'])(
		'says changes were requested while the latest planning request on the revision shown is %s',
		(state) => {
			render(PlanPanel, base({ planning: planning(state) }));
			expect(screen.getByRole('status').textContent).toBe(AWAITED_TEXT);
		}
	);

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER'])(
		'says the Session is finishing, not that changes were requested, while a first plan-now is still %s after proposing revision 1',
		(state) => {
			render(PlanPanel, base({ planning: planning(state, undefined, 0) }));
			expect(screen.getByRole('status').textContent).toBe(FINISHING_TEXT);
		}
	);

	it('reads revision 2 as finishing, not as changes requested, while the open request was made on revision 1', () => {
		render(PlanPanel, base({ plan: taskPlan({ revision: 2 }), planning: planning('PLANNING', undefined, 1) }));
		expect(screen.getByRole('status').textContent).toBe(FINISHING_TEXT);
	});

	it('says changes were requested over kept for later while a request revises the kept revision', () => {
		render(PlanPanel, base({ plan: taskPlan({ keptAt: '2026-12-06T11:00:00Z' }), planning: planning('PLANNING') }));
		expect(screen.getByRole('status').textContent).toBe(AWAITED_TEXT);
	});

	it.each<PlanningState>(['PLAN_READY', 'FAILED', 'SUPERSEDED'])('shows no state line once the latest planning request is %s', (state) => {
		render(PlanPanel, base({ planning: planning(state) }));
		expect(screen.queryByRole('status')).toBeNull();
	});

	describe('execution choices', () => {
		const gordon = (over: Record<string, unknown> = {}) =>
			base({ project: GORDON, coreChoices: GORDON.cores, memoryChoices: GORDON.memory, onpick: vi.fn(), ...over });
		const select = (name: string) => screen.getByLabelText<HTMLSelectElement>(name);
		const EDIT = '✎ change before approving';
		/** Opens the choices' selects. */
		const edit = () => fireEvent.click(screen.getByRole('button', { name: EDIT }));
		const runsWith = () => document.querySelector('.runs-with span')?.parentElement?.querySelectorAll('span');

		it('shows the revision’s choices, else the task’s own, else the defaults', async () => {
			render(
				PlanPanel,
				gordon({
					plan: taskPlan({ task: { agent: 'claude-opus', effort: null, cores: null, memory: null } }),
					inherited: { agent: 'gpt-sol', effort: 'xhigh', cores: null, memory: 'memory:4' }
				})
			);
			await edit();
			expect(select('Agent').value).toBe('claude-opus');
			expect(select('Effort').value).toBe('xhigh');
			expect(select('Cores').value).toBe('cores:2');
			expect(select('Memory').value).toBe('memory:4');
		});

		it('hands a picked agent to onpick, its effort falling back to the agent’s first', async () => {
			const onpick = vi.fn();
			render(PlanPanel, gordon({ plan: taskPlan({ task: { agent: 'claude-opus', effort: 'max', cores: null, memory: null } }), onpick }));
			await edit();
			await fireEvent.change(select('Agent'), { target: { value: 'gpt-sol' } });
			expect(onpick).toHaveBeenCalledWith({ agent: 'gpt-sol', effort: 'low', cores: null, memory: null });
		});

		it('hands a picked effort, cores or memory to onpick over the picks made', async () => {
			const onpick = vi.fn();
			const picks = { ...NO_PICKS, agent: 'gpt-sol' };
			render(PlanPanel, gordon({ picks, onpick }));
			await edit();
			await fireEvent.change(select('Effort'), { target: { value: 'high' } });
			await fireEvent.change(select('Cores'), { target: { value: 'cores:8' } });
			await fireEvent.change(select('Memory'), { target: { value: 'memory:4' } });
			expect(onpick.mock.calls).toEqual([
				[{ ...picks, effort: 'high' }],
				[{ ...picks, cores: 'cores:8' }],
				[{ ...picks, memory: 'memory:4' }]
			]);
		});

		it('shows the picks, offering only the picked agent’s efforts', async () => {
			render(PlanPanel, gordon({ picks: { agent: 'gpt-sol', effort: 'high', cores: 'cores:8', memory: 'memory:4' } }));
			await edit();
			expect(select('Agent').value).toBe('gpt-sol');
			expect(select('Effort').value).toBe('high');
			expect(Array.from(select('Effort').options, (o) => o.value)).toEqual(['low', 'medium', 'high', 'xhigh']);
			expect(select('Cores').value).toBe('cores:8');
			expect(select('Memory').value).toBe('memory:4');
		});

		it('reads an effort none is set for as its resolved label, in an option of its own', async () => {
			render(PlanPanel, gordon());
			await edit();
			const effort = select('Effort');
			expect(effort.value).toBe('');
			expect(effort.options[0].textContent).toBe('low');
			expect(effort.options[0].disabled).toBe(true);
		});

		it('shows an agent no longer offered in a disabled option of its own', async () => {
			render(PlanPanel, gordon({ plan: taskPlan({ task: { agent: 'retired-agent', effort: null, cores: null, memory: null } }) }));
			await edit();
			const agent = select('Agent');
			expect(agent.value).toBe('retired-agent');
			expect(agent.options[0].value).toBe('retired-agent');
			expect(agent.options[0].textContent).toBe('retired-agent');
			expect(agent.options[0].disabled).toBe(true);
		});

		it('reads what the plan runs with, with no selects until the owner asks to change it', async () => {
			render(PlanPanel, gordon({ picks: { ...NO_PICKS, agent: 'claude-opus', effort: 'max' } }));
			expect(Array.from(runsWith() ?? [], (e) => e.textContent)).toEqual(['claude-opus', 'max', '2 cores', '16Gi']);
			expect(screen.queryByLabelText('Agent')).toBeNull();
			await edit();
			expect(select('Agent').value).toBe('claude-opus');
			expect(screen.queryByRole('button', { name: EDIT })).toBeNull();
		});

		it('offers no change once the plan is approved, the choices only read', () => {
			const approval: PlanApproval = {
				revision: 1,
				approvedAt: '2026-12-06T11:00:00Z',
				resolved: [],
				applied: true,
				originalTitle: null,
				originalDescription: null,
				originalDescriptionFormat: null
			};
			render(PlanPanel, gordon({ approval, status: 'QUEUED' }));
			expect(screen.queryByRole('button', { name: EDIT })).toBeNull();
			expect(Array.from(runsWith() ?? [], (e) => e.textContent)).toEqual(['gpt-sol', 'low', '2 cores', '16Gi']);
		});

		it('offers no change without onpick', () => {
			render(PlanPanel, gordon({ onpick: undefined }));
			expect(screen.queryByRole('button', { name: EDIT })).toBeNull();
		});

		it('disables the change while the task is archived', () => {
			render(PlanPanel, gordon({ archived: true }));
			expect(screen.getByRole<HTMLButtonElement>('button', { name: EDIT }).disabled).toBe(true);
		});
	});

});
