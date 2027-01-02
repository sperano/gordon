import { describe, expect, it } from 'vitest';
import { blockedStart, cardActions, cardBadge, projectDefaults, resolvedChoices, resolvedSummary, startLabel } from './boardaction';
import { OPTIONS } from './newtask.fixture';
import type { PlanningActivity } from './planning';

const PLAN_AT = { requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z', baseRevision: 0 };
const planning = (state: PlanningActivity['state']): PlanningActivity => ({ state, reason: null, ...PLAN_AT });

describe('cardBadge', () => {
	it.each(['WAITING_FOR_SESSION', 'PLANNING', 'PLAN_READY'] as const)('shows no badge for a %s request: its lane or column says it', (state) => {
		expect(cardBadge({ status: 'BACKLOG' }, planning(state), undefined)).toBeUndefined();
	});

	it('badges a question in info tone', () => {
		expect(cardBadge({ status: 'WAITING_ON_YOU' }, planning('NEEDS_YOUR_ANSWER'), undefined)).toEqual({
			text: 'Needs your answer',
			tone: 'info'
		});
	});

	it('badges a failed request in warning tone', () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('FAILED'), undefined)).toEqual({ text: 'Planning failed', tone: 'warning' });
	});

	it('shows no badge for a superseded request', () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('SUPERSEDED'), undefined)).toBeUndefined();
	});

	it('badges a Backlog task whose plan was kept for later as Plan kept, in info tone', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardBadge({ status: 'BACKLOG' }, kept, undefined)).toEqual({ text: 'Plan kept', tone: 'info' });
	});

	it('shows no Plan kept badge once the kept task left the backlog', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardBadge({ status: 'RUNNING' }, kept, undefined)).toBeUndefined();
	});

	it("names a Queued task's open blocker, its exact wait reason", () => {
		expect(cardBadge({ status: 'QUEUED' }, undefined, { id: '9', title: 'Locale infrastructure' })).toEqual({
			text: 'Blocked by Locale infrastructure',
			tone: 'warning'
		});
	});

	it('says a Queued card of the lane starts when its blocker is done, naming it when the board has it', () => {
		expect(cardBadge({ status: 'QUEUED' }, undefined, { id: '9', title: 'Locale infrastructure' }, true)).toEqual({
			text: 'Starts when Locale infrastructure is done',
			tone: 'warning'
		});
		expect(cardBadge({ status: 'QUEUED' }, undefined, undefined, true)).toEqual({ text: 'Starts when unblocked', tone: 'warning' });
	});

	it('counts the open blockers beyond the one a Queued card of the lane names', () => {
		expect(cardBadge({ status: 'QUEUED', openBlockers: 3 }, undefined, { id: '9', title: 'Locale' }, true)).toEqual({
			text: 'Starts when Locale is done (+2 more)',
			tone: 'warning'
		});
		expect(cardBadge({ status: 'QUEUED', openBlockers: 1 }, undefined, { id: '9', title: 'Locale' }, true)?.text).toBe(
			'Starts when Locale is done'
		);
	});

	it.each(['WAITING_ON_YOU', 'BACKLOG'] as const)('names what blocks a %s card, which only the owner starts', (status) => {
		expect(cardBadge({ status }, undefined, { id: '9', title: 'Locale infrastructure' })).toEqual({
			text: 'Blocked by Locale infrastructure',
			tone: 'warning'
		});
		expect(cardBadge({ status, openBlockers: 2 }, undefined, { id: '9', title: 'Locale' })?.text).toBe('Blocked by Locale (+1 more)');
	});

	it('lets a snooze badge win over the blocker of a card outside the lane', () => {
		const until = '2026-12-31T12:00:00Z';
		const day = new Date(until).toLocaleDateString(undefined, { dateStyle: 'medium' });
		expect(cardBadge({ status: 'BACKLOG', snoozedUntil: until }, undefined, { id: '9', title: 'Locale' })?.text).toBe(
			`Snoozed until ${day}`
		);
	});

	it('badges a timed snooze with the day it ends, in neutral tone', () => {
		const until = '2026-12-31T12:00:00Z';
		const day = new Date(until).toLocaleDateString(undefined, { dateStyle: 'medium' });
		expect(cardBadge({ status: 'WAITING_ON_YOU', snoozedUntil: until }, undefined, undefined)).toEqual({
			text: `Snoozed until ${day}`,
			tone: 'neutral'
		});
		expect(cardBadge({ status: 'WAITING_ON_YOU', snoozedUntil: null }, undefined, undefined)).toBeUndefined();
	});

	it.each(['QUEUED', 'RUNNING', 'REVIEW', 'READY_TO_MERGE', 'BACKLOG', 'WAITING_ON_YOU'] as const)(
		'shows no badge for a plain %s card: its column says it',
		(status) => {
			expect(cardBadge({ status }, undefined, undefined)).toBeUndefined();
		}
	);
});

describe('cardActions', () => {
	const task = { id: '1', title: 'Fix it', status: 'BACKLOG' as const, mode: 'DO' as const, archived: false };

	it('offers Plan and Dispatch for a saved idea with no planning request', () => {
		expect(cardActions(task, undefined, undefined, undefined, true)).toEqual([
			{ kind: 'planNow', label: 'Plan' },
			{ kind: 'startNow', label: 'Dispatch' }
		]);
	});

	it('offers the same pair once a planning request is superseded: a fresh idea again', () => {
		expect(cardActions(task, planning('SUPERSEDED'), undefined, undefined, true)).toEqual([
			{ kind: 'planNow', label: 'Plan' },
			{ kind: 'startNow', label: 'Dispatch' }
		]);
	});

	it('offers nothing for a Backlog task whose plan was kept for later: its title opens it', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardActions(task, kept, undefined, undefined, true)).toEqual([]);
	});

	it('offers only Dispatch for a saved idea whose project has no ask lane, or while that is unknown', () => {
		expect(cardActions(task, undefined, undefined, undefined, false)).toEqual([{ kind: 'startNow', label: 'Dispatch' }]);
		expect(cardActions(task, undefined, undefined)).toEqual([{ kind: 'startNow', label: 'Dispatch' }]);
	});

	it.each([
		['an ops task', { mode: 'OPS' as const }],
		['an archived task', { archived: true }],
		['a deleted task', { deleted: true }]
	])('offers only Dispatch for %s, which Gordon refuses to plan', (_name, change) => {
		expect(cardActions({ ...task, ...change }, undefined, undefined, undefined, true)).toEqual([
			{ kind: 'startNow', label: 'Dispatch' }
		]);
	});

	it.each(['WAITING_FOR_SESSION', 'PLANNING', 'FAILED'] as const)('offers nothing while a request is %s', (state) => {
		expect(cardActions(task, planning(state), undefined)).toEqual([]);
	});

	it("offers View dependency naming a Queued task's open blocker, and Don't start", () => {
		const blocked = { ...task, status: 'QUEUED' as const };
		expect(cardActions(blocked, undefined, { id: '9', title: 'Foundation' })).toEqual([
			{ kind: 'link', label: 'View dependency', href: '/tasks/9' },
			{ kind: 'cancelStart', label: "Don't start" }
		]);
	});

	it("offers no Don't start for an archived Queued task", () => {
		const archived = { ...task, status: 'QUEUED' as const, archived: true };
		expect(cardActions(archived, undefined, { id: '9', title: 'Foundation' })).toEqual([
			{ kind: 'link', label: 'View dependency', href: '/tasks/9' }
		]);
	});

	it('names the Dispatch of a saved idea an open task blocks Start when unblocked', () => {
		expect(cardActions({ ...task, openBlockers: 1 }, undefined, undefined)).toEqual([{ kind: 'startNow', label: 'Start when unblocked' }]);
	});

	it.each(['QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE'] as const)(
		'offers nothing for a %s task with no dependency to link: its title opens it',
		(status) => {
			expect(cardActions({ ...task, status }, undefined, undefined)).toEqual([]);
		}
	);

	it.each(['PLAN_READY', 'NEEDS_YOUR_ANSWER'] as const)('offers nothing for Waiting on you with a %s request', (state) => {
		expect(cardActions({ ...task, status: 'WAITING_ON_YOU' }, planning(state), undefined)).toEqual([]);
	});

	it.each(['PLAN_READY', 'NEEDS_YOUR_ANSWER'] as const)('offers nothing for a Backlog task with a %s request', (state) => {
		expect(cardActions(task, planning(state), undefined)).toEqual([]);
	});

	it('offers Review parent plan, not View dependency, for a proposed subtask with an open blocker', () => {
		const proposed = { ...task, status: 'QUEUED' as const, awaitingApproval: true };
		expect(cardActions(proposed, undefined, { id: '8', title: 'Blocker' }, { id: '9', title: 'Italian support' })).toEqual([
			{ kind: 'link', label: 'Review parent plan', href: '/tasks/9' }
		]);
	});

	it("offers Review parent plan for an agent's proposed subtask, never Dispatch or Plan", () => {
		const proposed = { ...task, status: 'BACKLOG' as const, awaitingApproval: true };
		expect(cardActions(proposed, undefined, undefined, { id: '9', title: 'Italian support' })).toEqual([
			{ kind: 'link', label: 'Review parent plan', href: '/tasks/9' }
		]);
	});

	it('offers nothing for a standalone proposal with no parent: its title opens it', () => {
		const proposed = { ...task, status: 'BACKLOG' as const, awaitingApproval: true };
		expect(cardActions(proposed, undefined, undefined)).toEqual([]);
	});
});

describe('projectDefaults', () => {
	it('records whether each project has an ask lane', () => {
		const defaults = projectDefaults(OPTIONS);
		expect(defaults.get('gordon')?.askLane).toBe(true);
		expect(defaults.get('wiki')?.askLane).toBe(false);
	});
});

describe('resolvedChoices', () => {
	const defaults = projectDefaults([
		{
			project: 'gordon',
			defaultAgent: 'claude-opus',
			defaultMode: 'DO',
			defaultEffort: 'high',
			modes: ['DO'],
			opsTargets: [],
			defaultAutoMerge: false,
			agents: [],
			cores: [
				{ name: 'small', cores: 1, default: false },
				{ name: 'standard', cores: 2, default: true }
			],
			memory: [{ name: 'standard', memory: '8Gi', default: true }]
		}
	]);

	it("resolves a task's own choices first", () => {
		const task = { project: 'gordon', agent: 'codex', effort: 'low', cores: 'small', memory: null };
		expect(resolvedChoices(task, defaults)).toEqual({
			agent: 'codex',
			effort: 'low',
			cores: { name: 'small', cores: 1, default: false },
			memory: { name: 'standard', memory: '8Gi', default: true }
		});
	});

	it("falls back to the project's default without an override", () => {
		const task = { project: 'gordon', agent: null, effort: null, cores: null, memory: null };
		expect(resolvedChoices(task, defaults)).toEqual({
			agent: 'claude-opus',
			effort: 'high',
			cores: { name: 'standard', cores: 2, default: true },
			memory: { name: 'standard', memory: '8Gi', default: true }
		});
	});

	it('resolves nothing for a project newTaskOptions does not name', () => {
		const task = { project: 'unconfigured', agent: null, effort: null, cores: null, memory: null };
		expect(resolvedChoices(task, defaults)).toEqual({ agent: null, effort: null, cores: null, memory: null });
	});
});

describe('resolvedSummary', () => {
	it('joins every resolved field it has', () => {
		expect(
			resolvedSummary({
				agent: 'codex',
				effort: 'high',
				cores: { name: 'standard', cores: 2, default: true },
				memory: { name: 'standard', memory: '8Gi', default: true }
			})
		).toBe('codex · high · 2 cores · 8Gi');
	});

	it('names the default agent and leaves out what resolved to nothing', () => {
		expect(resolvedSummary({ agent: null, effort: null, cores: null, memory: null })).toBe('default agent');
		expect(resolvedSummary({ agent: null, effort: null, cores: { name: 'small', cores: 1, default: false }, memory: null })).toBe(
			'default agent · 1 core'
		);
	});
});

describe('startLabel', () => {
	it('is Start when unblocked while an open task blocks the task, else Dispatch', () => {
		expect(startLabel({ openBlockers: 2 })).toBe('Start when unblocked');
		expect(startLabel({ openBlockers: 0 })).toBe('Dispatch');
		expect(startLabel({})).toBe('Dispatch');
	});
});

describe('blockedStart', () => {
	const specs = [
		{ command: 'startTask', label: 'Dispatch', hint: 'Dispatch it' },
		{ command: 'cancelTask', label: 'Cancel', hint: 'Stop it' }
	];

	it('renames only the start of a blocked task, with what it does', () => {
		expect(blockedStart(specs, 1)).toEqual([
			{
				command: 'startTask',
				label: 'Start when unblocked',
				hint: 'Queue the task: its agent starts by itself once every task blocking it is done'
			},
			{ command: 'cancelTask', label: 'Cancel', hint: 'Stop it' }
		]);
	});

	it('leaves the specs of a task nothing blocks as they are', () => {
		expect(blockedStart(specs, 0)).toBe(specs);
	});
});
