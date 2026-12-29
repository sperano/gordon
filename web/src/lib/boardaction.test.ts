import { describe, expect, it } from 'vitest';
import { cardActions, cardBadge, projectDefaults, resolvedChoices, resolvedSummary } from './boardaction';
import { OPTIONS } from './newtask.fixture';
import type { PlanningActivity } from './planning';

const PLAN_AT = { requestedAt: '2026-12-06T10:00:00Z', updatedAt: '2026-12-06T10:00:00Z' };
const planning = (state: PlanningActivity['state']): PlanningActivity => ({ state, reason: null, ...PLAN_AT });

describe('cardBadge', () => {
	it('badges an active or queued planning request, never as a running pod', () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('WAITING_FOR_SESSION'), undefined)).toEqual({
			text: 'Waiting for project Session',
			tone: 'neutral'
		});
		expect(cardBadge({ status: 'RUNNING' }, planning('PLANNING'), undefined)?.text).toBe('Planning · Session');
	});

	it('badges a plan ready or a question, in info tone', () => {
		expect(cardBadge({ status: 'WAITING_ON_YOU' }, planning('PLAN_READY'), undefined)).toEqual({
			text: 'Plan ready',
			tone: 'info'
		});
		expect(cardBadge({ status: 'WAITING_ON_YOU' }, planning('NEEDS_YOUR_ANSWER'), undefined)?.tone).toBe('info');
	});

	it('badges a failed request in warning tone', () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('FAILED'), undefined)).toEqual({ text: 'Planning failed', tone: 'warning' });
	});

	it('shows no badge for a superseded request: the status badge below applies instead', () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('SUPERSEDED'), undefined)).toBeUndefined();
	});

	it('badges a Backlog task whose plan was kept for later as Plan kept, in info tone', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardBadge({ status: 'BACKLOG' }, kept, undefined)).toEqual({ text: 'Plan kept', tone: 'info' });
	});

	it('shows no Plan kept badge once the kept task left the backlog: its status badge applies', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardBadge({ status: 'RUNNING' }, kept, undefined)).toEqual({ text: 'Implementation', tone: 'info' });
	});

	it("names a Queued task's open blocker, its exact wait reason", () => {
		expect(cardBadge({ status: 'QUEUED' }, undefined, { id: '9', title: 'Locale infrastructure' })).toEqual({
			text: 'Blocked by Locale infrastructure',
			tone: 'warning'
		});
	});

	it('says a blocked Queued card starts by itself, naming its blocker when the board has it', () => {
		expect(cardBadge({ status: 'QUEUED' }, undefined, { id: '9', title: 'Locale infrastructure' }, true)).toEqual({
			text: 'Starts when unblocked: Locale infrastructure',
			tone: 'warning'
		});
		expect(cardBadge({ status: 'QUEUED' }, undefined, undefined, true)).toEqual({ text: 'Starts when unblocked', tone: 'warning' });
	});

	it.each(['WAITING_ON_YOU', 'BACKLOG'] as const)('says a blocked %s card still needs the owner\'s go', (status) => {
		expect(cardBadge({ status }, undefined, { id: '9', title: 'Locale infrastructure' }, true)).toEqual({
			text: 'Needs your go once unblocked',
			tone: 'warning'
		});
	});

	it("keeps a blocked card's planning badge: the lane already says it is blocked", () => {
		expect(cardBadge({ status: 'BACKLOG' }, planning('PLANNING'), undefined, true)?.text).toBe('Planning · Session');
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

	it('reads a Queued task with no blocker as waiting for a slot, not a dependency', () => {
		expect(cardBadge({ status: 'QUEUED' }, undefined, undefined)).toEqual({
			text: 'Waiting for an execution slot',
			tone: 'neutral'
		});
	});

	it.each([
		['RUNNING', 'Implementation', 'info'],
		['REVIEW', 'Pull request open', 'info'],
		['READY_TO_MERGE', 'Ready to merge', 'success']
	] as const)('badges %s as %s', (status, text, tone) => {
		expect(cardBadge({ status }, undefined, undefined)).toEqual({ text, tone });
	});

	it('shows no badge for a plain Backlog or Waiting on you card', () => {
		expect(cardBadge({ status: 'BACKLOG' }, undefined, undefined)).toBeUndefined();
		expect(cardBadge({ status: 'WAITING_ON_YOU' }, undefined, undefined)).toBeUndefined();
	});
});

describe('cardActions', () => {
	const task = { id: '1', title: 'Fix it', status: 'BACKLOG' as const, mode: 'DO' as const, archived: false };

	it('offers Plan Now and Start Now for a saved idea with no planning request', () => {
		expect(cardActions(task, undefined, undefined, [], undefined, true)).toEqual([
			{ kind: 'planNow', label: 'Plan Now' },
			{ kind: 'startNow', label: 'Start Now' }
		]);
	});

	it('offers the same pair once a planning request is superseded: a fresh idea again', () => {
		expect(cardActions(task, planning('SUPERSEDED'), undefined, [], undefined, true)).toEqual([
			{ kind: 'planNow', label: 'Plan Now' },
			{ kind: 'startNow', label: 'Start Now' }
		]);
	});

	it('offers Review plan, not Plan Now or Start Now, for a Backlog task whose plan was kept for later', () => {
		const kept: PlanningActivity = { ...planning('SUPERSEDED'), reason: 'kept' };
		expect(cardActions(task, kept, undefined, [], undefined, true)).toEqual([
			{ kind: 'link', label: 'Review plan', href: '/tasks/1' }
		]);
	});

	it('offers only Start Now for a saved idea whose project has no ask lane, or while that is unknown', () => {
		expect(cardActions(task, undefined, undefined, [], undefined, false)).toEqual([{ kind: 'startNow', label: 'Start Now' }]);
		expect(cardActions(task, undefined, undefined, [])).toEqual([{ kind: 'startNow', label: 'Start Now' }]);
	});

	it.each([
		['an ops task', { mode: 'OPS' as const }],
		['an archived task', { archived: true }],
		['a deleted task', { deleted: true }]
	])('offers only Start Now for %s, which Gordon refuses to plan', (_name, change) => {
		expect(cardActions({ ...task, ...change }, undefined, undefined, [], undefined, true)).toEqual([
			{ kind: 'startNow', label: 'Start Now' }
		]);
	});

	it('offers View planning while a request is queued or under way', () => {
		expect(cardActions(task, planning('WAITING_FOR_SESSION'), undefined, [])).toEqual([
			{ kind: 'link', label: 'View planning', href: '/tasks/1' }
		]);
		expect(cardActions(task, planning('PLANNING'), undefined, [])).toEqual([
			{ kind: 'link', label: 'View planning', href: '/tasks/1' }
		]);
	});

	it('offers Open task once a planning request failed: Plan Now is asked again from the task page', () => {
		expect(cardActions(task, planning('FAILED'), undefined, [])).toEqual([{ kind: 'link', label: 'Open task', href: '/tasks/1' }]);
	});

	it("offers View dependency naming a Queued task's open blocker", () => {
		const blocked = { ...task, status: 'QUEUED' as const };
		expect(cardActions(blocked, undefined, { id: '9', title: 'Foundation' }, [])).toEqual([
			{ kind: 'link', label: 'View dependency', href: '/tasks/9' }
		]);
	});

	it('offers Open task for a Queued task waiting on capacity, with no dependency to link', () => {
		const blocked = { ...task, status: 'QUEUED' as const };
		expect(cardActions(blocked, undefined, undefined, [])).toEqual([{ kind: 'link', label: 'Open task', href: '/tasks/1' }]);
	});

	it('offers View run for a Running task', () => {
		expect(cardActions({ ...task, status: 'RUNNING' }, undefined, undefined, [])).toEqual([
			{ kind: 'link', label: 'View run', href: '/tasks/1' }
		]);
	});

	it('offers Review plan or Answer for Waiting on you, by its planning state', () => {
		const waiting = { ...task, status: 'WAITING_ON_YOU' as const };
		expect(cardActions(waiting, planning('PLAN_READY'), undefined, [])).toEqual([
			{ kind: 'link', label: 'Review plan', href: '/tasks/1' }
		]);
		expect(cardActions(waiting, planning('NEEDS_YOUR_ANSWER'), undefined, [])).toEqual([
			{ kind: 'link', label: 'Answer', href: '/tasks/1' }
		]);
		expect(cardActions(waiting, undefined, undefined, [])).toEqual([{ kind: 'link', label: 'Open task', href: '/tasks/1' }]);
	});

	it.each(['REVIEW', 'READY_TO_MERGE'] as const)('offers View PR for %s, to its pull request', (status) => {
		expect(cardActions({ ...task, status }, undefined, undefined, [{ url: 'https://github.com/sperano/gordon/pull/1' }])).toEqual([
			{ kind: 'link', label: 'View PR', href: 'https://github.com/sperano/gordon/pull/1' }
		]);
	});

	it('offers Open task when a Review task has no pull request linked yet', () => {
		expect(cardActions({ ...task, status: 'REVIEW' }, undefined, undefined, [])).toEqual([
			{ kind: 'link', label: 'Open task', href: '/tasks/1' }
		]);
	});

	it("offers Review parent plan for an agent's proposed subtask, never Start Now or Plan Now", () => {
		const proposed = { ...task, status: 'BACKLOG' as const, awaitingApproval: true };
		expect(cardActions(proposed, undefined, undefined, [], { id: '9', title: 'Italian support' })).toEqual([
			{ kind: 'link', label: 'Review parent plan', href: '/tasks/9' }
		]);
	});

	it('offers Review proposal for a standalone proposal with no parent', () => {
		const proposed = { ...task, status: 'BACKLOG' as const, awaitingApproval: true };
		expect(cardActions(proposed, undefined, undefined, [])).toEqual([{ kind: 'link', label: 'Review proposal', href: '/tasks/1' }]);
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
