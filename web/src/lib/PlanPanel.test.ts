import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import PlanPanel from './PlanPanel.svelte';
import type { Receipt } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
import type { PlanningActivity, PlanningState } from './planning';
import type { CoreChoice, MemoryChoice } from './thread';
import { OPTIONS } from './newtask.fixture';
import { NO_PICKS } from './planpicks';

/** gordon: gpt-sol by default; claude-opus low..max, gpt-sol low..xhigh; cores 1, 2 (default), 8; memory 4Gi, 16Gi (default). */
const GORDON = OPTIONS[0];

const CORES: CoreChoice[] = [{ name: 'cores-2', cores: 2, default: true }];
const MEMORY: MemoryChoice[] = [{ name: 'mem-8', memory: '8Gi', default: true }];

function receipt(command: string, duplicate = false): Receipt {
	return { task: '1', command, duplicate };
}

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

const ACTIONS = ['Approve and dispatch', 'Request changes', 'Keep for later'];

function actionsShown(): string[] {
	return ACTIONS.filter((name) => screen.queryByRole('button', { name }) !== null);
}

const AWAITED_TEXT = 'Changes requested: the project Session will answer with a revised plan.';
const FINISHING_TEXT = 'The project Session is finishing its plan.';
const SENT_TEXT = 'Sent: the project Session will answer with a revised plan.';

async function requestChanges(): Promise<void> {
	await fireEvent.click(screen.getByRole('button', { name: 'Request changes' }));
	await fireEvent.input(screen.getByLabelText('What should change?'), { target: { value: 'Drop the CLI exclusion.' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
}

function base(over: Record<string, unknown> = {}) {
	return {
		id: '1',
		status: 'WAITING_ON_YOU' as const,
		openBlockers: 0,
		archived: false,
		plan: taskPlan(),
		approval: null,
		coreChoices: CORES,
		memoryChoices: MEMORY,
		newKey: () => 'key-1',
		ondecided: vi.fn(),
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

	it('approves a one-task plan and shows Starting… until the task reaches queued', async () => {
		vi.useFakeTimers();
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		const outcome = vi.fn(async () => ({ state: 'waiting' as const }));
		render(PlanPanel, base({ approvePlan, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1, NO_PICKS);
		await vi.advanceTimersByTimeAsync(0);
		expect(screen.getByText('Starting…')).toBeTruthy();
		vi.useRealTimers();
	});

	it('shows Running once the recorded outcome and the task’s own status say so', async () => {
		vi.useFakeTimers();
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const ondecided = vi.fn();
		render(PlanPanel, base({ approvePlan, outcome, ondecided, status: 'RUNNING', pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Running.')).toBeTruthy();
		expect(ondecided).toHaveBeenCalled();
		vi.useRealTimers();
	});

	it('shows plan-changed instead of the generic refusal text', async () => {
		vi.useFakeTimers();
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		const outcome = vi.fn(async () => ({ state: 'refused' as const, unchanged: false, reason: 'plan-changed' }));
		render(PlanPanel, base({ approvePlan, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Plan changed; review the latest version.')).toBeTruthy();
		vi.useRealTimers();
	});

	it('keeps the plan for later, back in the backlog', async () => {
		vi.useFakeTimers();
		const keepPlan = vi.fn(async () => receipt('keep-plan'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		render(PlanPanel, base({ keepPlan, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		expect(keepPlan).toHaveBeenCalledWith('1', 'key-1', 1);
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByRole('status').textContent).toBe(
			'Kept for later: the task is back in the backlog. Approve it, or ask for changes, whenever you are ready.'
		);
		vi.useRealTimers();
	});

	it('shows a kept revision as kept, still approvable, without Keep for later', async () => {
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		render(PlanPanel, base({ plan: taskPlan({ keptAt: '2026-12-06T11:00:00Z' }), status: 'BACKLOG', approvePlan, keepPlan: vi.fn() }));
		expect(screen.getByRole('status').textContent).toBe(
			'Kept for later: the task is back in the backlog. Approve it, or ask for changes, whenever you are ready.'
		);
		expect(screen.queryByRole('button', { name: 'Keep for later' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1, NO_PICKS);
	});

	it('sends Request changes text through planNow', async () => {
		const planNow = vi.fn(async () => receipt('plan-now'));
		render(PlanPanel, base({ planNow }));
		await fireEvent.click(screen.getByRole('button', { name: 'Request changes' }));
		await fireEvent.input(screen.getByLabelText('What should change?'), { target: { value: 'Drop the CLI exclusion.' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(planNow).toHaveBeenCalledWith('1', 'key-1', 'Drop the CLI exclusion.');
	});

	it('disables Send until the composed text is non-blank', async () => {
		render(PlanPanel, base({ planNow: vi.fn(async () => receipt('plan-now')) }));
		await fireEvent.click(screen.getByRole('button', { name: 'Request changes' }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Send' }).disabled).toBe(true);
	});

	it('shows a children plan’s "Approve and dispatch" and its rows', () => {
		render(PlanPanel, base({ plan: childrenPlan() }));
		expect(screen.getByRole('button', { name: 'Approve and dispatch' })).toBeTruthy();
		expect(screen.getByText('2 tasks · sequential · A starts first.')).toBeTruthy();
	});

	it('approves exactly the children plan’s revision', async () => {
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		render(PlanPanel, base({ plan: childrenPlan({ revision: 2 }), approvePlan }));
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 2, undefined);
	});

	it('hides the actions and shows the outcome once the revision is already approved', () => {
		const approval: PlanApproval = {
			revision: 1,
			approvedAt: '2026-01-01T00:00:00Z',
			resolved: [],
			applied: true,
			originalTitle: null,
			originalDescription: null,
			originalDescriptionFormat: null
		};
		render(PlanPanel, base({ approval, status: 'RUNNING' }));
		expect(screen.queryByRole('button', { name: 'Approve and dispatch' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Keep for later' })).toBeNull();
		expect(screen.getByText('Running.')).toBeTruthy();
	});

	it('offers no action while the task is archived', () => {
		render(PlanPanel, base({ archived: true, approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Approve and dispatch' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Keep for later' }).disabled).toBe(true);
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

		it('approves a memory pick that differs from the revision', async () => {
			const approvePlan = vi.fn(async () => receipt('approve-plan'));
			const plan = taskPlan({ task: { agent: null, effort: null, cores: null, memory: 'memory:4' } });
			render(PlanPanel, gordon({ plan, approvePlan, picks: { ...NO_PICKS, memory: 'memory:16' } }));
			await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
			expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1, { ...NO_PICKS, memory: 'memory:16' });
		});

		it('approves with the picks that differ from the revision', async () => {
			const approvePlan = vi.fn(async () => receipt('approve-plan'));
			const plan = taskPlan({ task: { agent: 'claude-opus', effort: 'high', cores: null, memory: null } });
			render(PlanPanel, gordon({ plan, approvePlan, picks: { agent: 'gpt-sol', effort: 'high', cores: 'cores:8', memory: null } }));
			await fireEvent.click(screen.getByRole('button', { name: 'Approve and dispatch' }));
			expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1, { agent: 'gpt-sol', effort: null, cores: 'cores:8', memory: null });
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

	it('hides every action once changes are requested, while the command is sent and once recorded', async () => {
		vi.useFakeTimers();
		const planNow = vi.fn(async () => receipt('plan-now'));
		let state: 'waiting' | 'recorded' = 'waiting';
		const outcome = vi.fn(async () => ({ state }));
		render(PlanPanel, base({ planNow, outcome, approvePlan: vi.fn(), keepPlan: vi.fn(), pollMs: 1000, pollLimitMs: 3000 }));
		await requestChanges();
		await vi.advanceTimersByTimeAsync(0);
		expect(actionsShown()).toEqual([]);
		expect(screen.getByText('Sending…')).toBeTruthy();
		state = 'recorded';
		await vi.advanceTimersByTimeAsync(1000);
		expect(actionsShown()).toEqual([]);
		expect(screen.getByRole('status').textContent).toBe(SENT_TEXT);
		vi.useRealTimers();
	});

	it('gives the actions back once the requested changes are refused', async () => {
		vi.useFakeTimers();
		const planNow = vi.fn(async () => receipt('plan-now'));
		const outcome = vi.fn(async () => ({ state: 'refused' as const, unchanged: false, reason: 'not-backlog' }));
		render(PlanPanel, base({ planNow, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await requestChanges();
		await vi.advanceTimersByTimeAsync(1000);
		expect(actionsShown()).toEqual(ACTIONS);
		vi.useRealTimers();
	});

	it('gives the actions back once the revised plan replaces the revision changes were requested on', async () => {
		vi.useFakeTimers();
		const planNow = vi.fn(async () => receipt('plan-now'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const { rerender } = render(PlanPanel, base({ planNow, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await requestChanges();
		await vi.advanceTimersByTimeAsync(1000);
		expect(actionsShown()).toEqual([]);
		await rerender(base({ planNow, outcome, plan: taskPlan({ revision: 2 }), planning: planning('PLAN_READY'), pollMs: 1000, pollLimitMs: 3000 }));
		expect(actionsShown()).toEqual(ACTIONS);
		vi.useRealTimers();
	});

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER'])(
		'hides every action while the latest planning request is %s, with nothing sent this visit',
		(state) => {
			render(PlanPanel, base({ planning: planning(state), approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
			expect(actionsShown()).toEqual([]);
			expect(screen.getByRole('status').textContent).toBe(AWAITED_TEXT);
		}
	);

	it.each<PlanningState>(['WAITING_FOR_SESSION', 'PLANNING', 'NEEDS_YOUR_ANSWER'])(
		'hides every action without claiming changes were requested while a first plan-now is still %s after proposing revision 1',
		(state) => {
			render(PlanPanel, base({ planning: planning(state, undefined, 0), approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
			expect(actionsShown()).toEqual([]);
			expect(screen.getByRole('status').textContent).toBe(FINISHING_TEXT);
		}
	);

	it('offers every action once the first plan-now that proposed revision 1 is ready', async () => {
		const props = { approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() };
		const { rerender } = render(PlanPanel, base({ ...props, planning: planning('PLANNING', undefined, 0) }));
		await rerender(base({ ...props, planning: planning('PLAN_READY', '2026-12-30T00:01:00Z', 0) }));
		expect(actionsShown()).toEqual(ACTIONS);
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('reads revision 2 as finishing, not as changes requested, while the open request was made on revision 1', () => {
		render(PlanPanel, base({ plan: taskPlan({ revision: 2 }), planning: planning('PLANNING', undefined, 1), approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
		expect(screen.getByRole('status').textContent).toBe(FINISHING_TEXT);
	});

	it.each<PlanningState>(['PLAN_READY', 'FAILED'])('offers every action while the latest planning request is %s', (state) => {
		render(PlanPanel, base({ planning: planning(state), approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
		expect(actionsShown()).toEqual(ACTIONS);
	});
	it('gives the actions back once the requested changes fail', async () => {
		vi.useFakeTimers();
		const planNow = vi.fn(async () => receipt('plan-now'));
		const outcome = vi.fn(async () => ({ state: 'failed' as const, reason: 'run-failed' }));
		render(PlanPanel, base({ planNow, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await requestChanges();
		await vi.advanceTimersByTimeAsync(1000);
		expect(actionsShown()).toEqual(ACTIONS);
		vi.useRealTimers();
	});

	it.each<PlanningState>(['SUPERSEDED', 'FAILED'])(
		'gives the actions back once the recorded request for changes is %s in the same visit',
		async (state) => {
			vi.useFakeTimers();
			const planNow = vi.fn(async () => receipt('plan-now'));
			const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
			const props = { planNow, outcome, pollMs: 1000, pollLimitMs: 3000 };
			const { rerender } = render(PlanPanel, base({ ...props, planning: planning('PLAN_READY') }));
			await requestChanges();
			await vi.advanceTimersByTimeAsync(1000);
			expect(actionsShown()).toEqual([]);
			expect(screen.getByRole('status').textContent).toBe(SENT_TEXT);
			await rerender(base({ ...props, planning: planning('PLANNING', '2026-12-30T00:01:00Z') }));
			expect(actionsShown()).toEqual([]);
			await rerender(base({ ...props, planning: planning(state, '2026-12-30T00:02:00Z') }));
			expect(actionsShown()).toEqual(ACTIONS);
			expect(screen.queryByRole('status')).toBeNull();
			vi.useRealTimers();
		}
	);

	it('keeps the actions hidden after the request is recorded until the planning request moves on', async () => {
		vi.useFakeTimers();
		const planNow = vi.fn(async () => receipt('plan-now'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		const props = { planNow, outcome, pollMs: 1000, pollLimitMs: 3000 };
		const { rerender } = render(PlanPanel, base({ ...props, planning: planning('FAILED') }));
		await requestChanges();
		await vi.advanceTimersByTimeAsync(1000);
		await rerender(base({ ...props, planning: planning('FAILED') }));
		expect(actionsShown()).toEqual([]);
		vi.useRealTimers();
	});
});
