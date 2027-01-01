import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import PlanPanel from './PlanPanel.svelte';
import type { Receipt } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
import type { PlanningActivity, PlanningState } from './planning';
import type { CoreChoice, MemoryChoice } from './thread';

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
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1);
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
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 1);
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
		expect(approvePlan).toHaveBeenCalledWith('1', 'key-1', 2);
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

	it('overrides the one-task plan’s agent on the task itself before approving', async () => {
		const onagent = vi.fn();
		render(PlanPanel, base({ agents: ['claude-opus'], onagent }));
		await fireEvent.change(screen.getByLabelText('Change agent'), { target: { value: 'claude-opus' } });
		expect(onagent).toHaveBeenCalledWith('claude-opus');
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
