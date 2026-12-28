import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import PlanPanel from './PlanPanel.svelte';
import type { Receipt } from './commands';
import type { PlanApproval, PlanRevision } from './plan';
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

function base(over: Record<string, unknown> = {}) {
	return {
		id: '1',
		status: 'WAITING_ON_YOU' as const,
		openBlockers: 0,
		archived: false,
		originalIdea: 'Let’s translate Gordon to Italian.',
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
		expect(screen.getByText(/Let’s translate Gordon to Italian\./)).toBeTruthy();
	});

	it('renders a Markdown original idea formatted, not as source', () => {
		render(PlanPanel, base({ originalIdea: 'Let’s use **bold** text.' }));
		expect(screen.getByText('bold').tagName).toBe('STRONG');
		expect(screen.queryByText(/\*\*bold\*\*/)).toBeNull();
	});

	it('renders an HTML original idea as elements, not as literal tags', () => {
		render(PlanPanel, base({ originalIdea: '<p>too much text</p><p>should be shorter.</p>', originalIdeaFormat: 'HTML' }));
		expect(screen.getAllByText(/too much text|should be shorter\./)).toHaveLength(2);
		expect(screen.queryByText(/<p>/)).toBeNull();
	});

	it('shows the original idea’s attached image by its reference', () => {
		render(
			PlanPanel,
			base({
				originalIdea: 'See the screenshot.\n\n![shot](/api/uploads/9)',
				attachments: [
					{
						id: '3',
						fileName: 'shot.png',
						contentType: 'image/png',
						size: 2048,
						createdAt: '2026-12-01T10:00:00Z',
						author: 'eric',
						url: '/api/attachments/3',
						missing: null,
						uploadId: '9'
					}
				]
			})
		);
		expect(screen.getByRole('img', { name: 'shot' }).getAttribute('src')).toBe('/api/attachments/3');
	});

	it('defaults the original idea to Markdown when no format is given', () => {
		render(PlanPanel, base({ originalIdea: 'Let’s use **bold** text.', originalIdeaFormat: undefined }));
		expect(screen.getByText('bold').tagName).toBe('STRONG');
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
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
		await fireEvent.click(screen.getByRole('button', { name: 'Approve and start' }));
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Plan changed; review the latest version.')).toBeTruthy();
		vi.useRealTimers();
	});

	it('keeps the plan as a draft', async () => {
		vi.useFakeTimers();
		const keepPlan = vi.fn(async () => receipt('keep-plan'));
		const outcome = vi.fn(async () => ({ state: 'recorded' as const }));
		render(PlanPanel, base({ keepPlan, outcome, pollMs: 1000, pollLimitMs: 3000 }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep for later' }));
		expect(keepPlan).toHaveBeenCalledWith('1', 'key-1', 1);
		await vi.advanceTimersByTimeAsync(1000);
		expect(screen.getByText('Kept as an unapproved draft.')).toBeTruthy();
		vi.useRealTimers();
	});

	it('sends Request changes text through planNow', async () => {
		const planNow = vi.fn(async () => receipt('plan-now'));
		render(PlanPanel, base({ planNow }));
		await fireEvent.click(screen.getByRole('button', { name: 'Request changes' }));
		await fireEvent.input(screen.getByLabelText('What should change?'), { target: { value: 'Drop the CLI exclusion.' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(planNow).toHaveBeenCalledWith('1', 'key-1', 'Drop the CLI exclusion.');
	});

	it('sends Edit plan text through planNow too, under its own label', async () => {
		const planNow = vi.fn(async () => receipt('plan-now'));
		render(PlanPanel, base({ planNow }));
		await fireEvent.click(screen.getByRole('button', { name: 'Edit plan' }));
		expect(screen.getByLabelText('Describe the edits')).toBeTruthy();
		await fireEvent.input(screen.getByLabelText('Describe the edits'), { target: { value: 'Rename the title.' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(planNow).toHaveBeenCalledWith('1', 'key-1', 'Rename the title.');
	});

	it('disables Send until the composed text is non-blank', async () => {
		render(PlanPanel, base({ planNow: vi.fn(async () => receipt('plan-now')) }));
		await fireEvent.click(screen.getByRole('button', { name: 'Request changes' }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Send' }).disabled).toBe(true);
	});

	it('shows a children plan’s "Approve plan and start" and its rows', () => {
		render(PlanPanel, base({ plan: childrenPlan() }));
		expect(screen.getByRole('button', { name: 'Approve plan and start' })).toBeTruthy();
		expect(screen.getByText('2 tasks · sequential · A starts first.')).toBeTruthy();
	});

	it('approves exactly the children plan’s revision', async () => {
		const approvePlan = vi.fn(async () => receipt('approve-plan'));
		render(PlanPanel, base({ plan: childrenPlan({ revision: 2 }), approvePlan }));
		await fireEvent.click(screen.getByRole('button', { name: 'Approve plan and start' }));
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
		expect(screen.queryByRole('button', { name: 'Approve and start' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Keep for later' })).toBeNull();
		expect(screen.getByText('Running.')).toBeTruthy();
	});

	it('offers no action while the task is archived', () => {
		render(PlanPanel, base({ archived: true, approvePlan: vi.fn(), keepPlan: vi.fn(), planNow: vi.fn() }));
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Approve and start' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Keep for later' }).disabled).toBe(true);
	});

	it('overrides the one-task plan’s agent on the task itself before approving', async () => {
		const onagent = vi.fn();
		render(PlanPanel, base({ agents: ['claude-opus'], onagent }));
		await fireEvent.change(screen.getByLabelText('Change agent'), { target: { value: 'claude-opus' } });
		expect(onagent).toHaveBeenCalledWith('claude-opus');
	});
});
