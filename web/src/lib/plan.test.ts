import { describe, expect, it } from 'vitest';
import {
	childLabel,
	planApprovedLine,
	planAwaitsDecision,
	planLayers,
	planOrdering,
	planRefusalText,
	planSummaryLine,
	resolveChoices,
	startsFirstLabel,
	type PlanApproval,
	type PlanChild,
	type PlanChoices
} from './plan';
import type { Outcome } from './commands';
import type { NewTaskProject } from './newtask';
import type { CoreChoice, MemoryChoice } from './thread';

function child(position: number, blockedBy: number[] = [], title = `Child ${position}`): PlanChild {
	return { position, title, brief: 'Do the thing.', choices: { agent: null, effort: null, cores: null, memory: null }, blockedBy };
}

describe('childLabel', () => {
	it('names the first 26 positions A through Z', () => {
		expect(childLabel(0)).toBe('A');
		expect(childLabel(25)).toBe('Z');
	});

	it('wraps past Z as a spreadsheet column (AA, AB)', () => {
		expect(childLabel(26)).toBe('AA');
		expect(childLabel(27)).toBe('AB');
	});
});

describe('planLayers', () => {
	it('puts every child with no blockers in the first layer', () => {
		const children = [child(0), child(1)];
		expect(planLayers(children)).toEqual([children]);
	});

	it('orders a sequential chain one child per layer', () => {
		const children = [child(0), child(1, [0]), child(2, [1])];
		expect(planLayers(children).map((layer) => layer.map((c) => c.position))).toEqual([[0], [1], [2]]);
	});

	it('groups a diamond’s parallel children into one shared layer', () => {
		const children = [child(0), child(1, [0]), child(2, [0]), child(3, [1, 2])];
		expect(planLayers(children).map((layer) => layer.map((c) => c.position))).toEqual([[0], [1, 2], [3]]);
	});

	it('drops a child a cycle leaves unreachable rather than looping forever', () => {
		const children = [child(0, [1]), child(1, [0])];
		expect(planLayers(children)).toEqual([]);
	});
});

describe('planOrdering', () => {
	it('reads none for zero or one child', () => {
		expect(planOrdering([])).toBe('none');
		expect(planOrdering([child(0)])).toBe('none');
	});

	it('reads parallel when no child is blocked', () => {
		expect(planOrdering([child(0), child(1)])).toBe('parallel');
	});

	it('reads sequential for a straight chain', () => {
		expect(planOrdering([child(0), child(1, [0]), child(2, [1])])).toBe('sequential');
	});

	it('reads mixed for a diamond', () => {
		expect(planOrdering([child(0), child(1, [0]), child(2, [0]), child(3, [1, 2])])).toBe('mixed');
	});
});

describe('startsFirstLabel', () => {
	it('names the one child with no blockers', () => {
		expect(startsFirstLabel([child(0), child(1, [0])])).toBe('A starts first');
	});

	it('names every child with no blockers, joined in prose', () => {
		expect(startsFirstLabel([child(0), child(1), child(2, [0, 1])])).toBe('A and B start first');
	});

	it('reads empty for no children', () => {
		expect(startsFirstLabel([])).toBe('');
	});
});

describe('planSummaryLine', () => {
	it('reads empty for no children', () => {
		expect(planSummaryLine([])).toBe('');
	});

	it('summarizes a sequential chain', () => {
		expect(planSummaryLine([child(0), child(1, [0]), child(2, [1])])).toBe('3 tasks · sequential · A starts first.');
	});

	it('summarizes one child without an ordering word', () => {
		expect(planSummaryLine([child(0)])).toBe('1 task · A starts first.');
	});
});

describe('resolveChoices', () => {
	const cores: CoreChoice[] = [{ name: 'cores-2', cores: 2, default: true }];
	const memory: MemoryChoice[] = [{ name: 'mem-8', memory: '8Gi', default: true }];
	const project: NewTaskProject = {
		project: 'gordon',
		defaultAgent: 'claude-sonnet',
		defaultMode: 'DO',
		defaultEffort: 'standard',
		modes: ['DO'],
		defaultAutoMerge: false,
		opsTargets: [],
		agents: [
			{ name: 'claude-sonnet', efforts: ['standard', 'high'], accounts: [] },
			{ name: 'claude-opus', efforts: ['high'], accounts: [] }
		],
		cores,
		memory
	};

	it('shows the revision’s own choices unresolved', () => {
		const choices: PlanChoices = { agent: 'claude-opus', effort: 'high', cores: 'cores-2', memory: 'mem-8' };
		expect(resolveChoices(choices, project, cores, memory)).toEqual({
			agent: 'claude-opus',
			effort: 'high',
			cores: '2 cores',
			memory: '8Gi'
		});
	});

	it('resolves a null agent and effort to the project’s default, never the bare word "Default"', () => {
		const choices: PlanChoices = { agent: null, effort: null, cores: null, memory: null };
		const resolved = resolveChoices(choices, project, cores, memory);
		expect(resolved.agent).toBe('claude-sonnet');
		expect(resolved.effort).toBe('standard');
		expect(resolved.cores).toBe('2 cores');
		expect(resolved.memory).toBe('8Gi');
	});

	it('resolves a chosen agent’s own effort when it is not the project’s default agent', () => {
		const choices: PlanChoices = { agent: 'claude-opus', effort: null, cores: null, memory: null };
		expect(resolveChoices(choices, project, cores, memory).effort).toBe('high');
	});

	it('falls back to naming that none is configured without the project’s options loaded yet', () => {
		const choices: PlanChoices = { agent: null, effort: null, cores: null, memory: null };
		const resolved = resolveChoices(choices, undefined, cores, memory);
		expect(resolved.agent).toBe('the default agent');
		expect(resolved.effort).toBe('default effort');
		expect(resolved.cores).toBe('2 cores');
	});
});

describe('planRefusalText', () => {
	it('reads plan-changed as its own sentence', () => {
		const o: Outcome = { state: 'refused', unchanged: false, reason: 'plan-changed' };
		expect(planRefusalText(o)).toBe('Plan changed; review the latest version.');
	});

	it('reads plan-approved and in-progress as their own sentences', () => {
		expect(planRefusalText({ state: 'refused', unchanged: true, reason: 'plan-approved' })).toBe(
			'Already approved: this revision of the plan was approved before.'
		);
		expect(planRefusalText({ state: 'refused', unchanged: false, reason: 'in-progress' })).toBe(
			'In progress: the task has started, so its plan can no longer be approved.'
		);
	});

	it('reads a reason named like an object property as the generic refusal text', () => {
		expect(planRefusalText({ state: 'refused', unchanged: false, reason: 'toString' })).toBe('refused: toString');
	});

	it('reads any other refusal as the generic refusal text', () => {
		const o: Outcome = { state: 'refused', unchanged: false, reason: 'task-done' };
		expect(planRefusalText(o)).toBe('refused: task-done');
	});

	it('reads a failure as the generic failure text', () => {
		const o: Outcome = { state: 'failed', reason: 'boom' };
		expect(planRefusalText(o)).toBe('failed: boom');
	});

	it('reads empty while waiting or once recorded', () => {
		expect(planRefusalText({ state: 'waiting' })).toBe('');
		expect(planRefusalText({ state: 'recorded' })).toBe('');
	});
});

describe('planApprovedLine', () => {
	it('names a children plan’s subtasks as queued, whatever the task’s own status', () => {
		expect(planApprovedLine('CHILDREN', 'BACKLOG', 0)).toBe('Approved: its subtasks are queued, and start as their dependencies allow.');
	});

	it('shows Starting… while the one-task plan’s task is still BACKLOG', () => {
		expect(planApprovedLine('TASK', 'BACKLOG', 0)).toBe('Starting…');
	});

	it('shows Running once the task’s status says so', () => {
		expect(planApprovedLine('TASK', 'RUNNING', 0)).toBe('Running.');
	});

	it('shows Queued, with its open blockers when any', () => {
		expect(planApprovedLine('TASK', 'QUEUED', 0)).toBe('Queued.');
		expect(planApprovedLine('TASK', 'QUEUED', 1)).toBe('Queued · blocked by 1 open task.');
		expect(planApprovedLine('TASK', 'QUEUED', 2)).toBe('Queued · blocked by 2 open tasks.');
	});

	it('shows the task’s own status once it has moved past running', () => {
		expect(planApprovedLine('TASK', 'WAITING_ON_YOU', 0)).toBe('Waiting on you.');
		expect(planApprovedLine('TASK', 'REVIEW', 0)).toBe('Review.');
		expect(planApprovedLine('TASK', 'READY_TO_MERGE', 0)).toBe('Ready to merge.');
		expect(planApprovedLine('TASK', 'DONE', 0)).toBe('Done.');
		expect(planApprovedLine('TASK', 'WONT_DO', 0)).toBe("Won't do.");
	});
});

describe('planAwaitsDecision', () => {
	const revision = { revision: 2 };
	const approved = (r: number): PlanApproval => ({
		revision: r,
		approvedAt: '2026-12-28T00:00:00Z',
		resolved: [],
		applied: true,
		originalTitle: null,
		originalDescription: null,
		originalDescriptionFormat: null
	});

	it('waits on a revision no approval names', () => {
		expect(planAwaitsDecision(revision, null)).toBe(true);
		expect(planAwaitsDecision(revision, approved(1))).toBe(true);
	});

	it('does not wait without a plan or once its revision is approved', () => {
		expect(planAwaitsDecision(null, null)).toBe(false);
		expect(planAwaitsDecision(revision, approved(2))).toBe(false);
	});
});
