import { describe, expect, it } from 'vitest';
import type { PlanRevision } from './plan';
import { choicesLine, comparePlans } from './plancompare';

const V1: PlanRevision = {
	revision: 1,
	title: 'Add retry',
	brief: 'Retry a failed call.\n\nKeep it small.',
	outcome: 'Transient failures recover.',
	scope: 'The client.',
	exclusions: ['The server.'],
	acceptanceCriteria: ['Retried up to 3 times.', 'Logged once.'],
	assumptions: [],
	openQuestions: ['Jitter?'],
	shape: 'TASK',
	task: { agent: 'claude-opus', effort: null, cores: null, memory: null },
	rationale: null,
	children: [],
	author: 'session',
	createdAt: null,
	keptAt: null
};

const V2: PlanRevision = {
	...V1,
	revision: 2,
	title: 'Add retry with backoff',
	brief: 'Retry a failed call.\n\nKeep it small.',
	acceptanceCriteria: ['Logged once.', 'Retried up to 5 times.'],
	openQuestions: [],
	task: { agent: 'claude-opus', effort: 'high', cores: null, memory: '8Gi' }
};

describe('comparePlans', () => {
	it('marks each field line kept, removed or added, a reordered item unchanged', () => {
		const d = comparePlans(V1, V2);
		expect(d.map((f) => [f.label, f.changed])).toEqual([
			['Title', true],
			['Outcome', false],
			['Scope', false],
			['Brief', false],
			['Acceptance', true],
			['Exclusions', false],
			['Open questions', true],
			['Shape', false],
			['Runs with', true]
		]);
		const acceptance = d.find((f) => f.label === 'Acceptance')!;
		expect(acceptance.before).toEqual([
			{ text: 'Retried up to 3 times.', state: 'removed' },
			{ text: 'Logged once.', state: 'same' }
		]);
		expect(acceptance.after).toEqual([
			{ text: 'Logged once.', state: 'same' },
			{ text: 'Retried up to 5 times.', state: 'added' }
		]);
		expect(d.find((f) => f.label === 'Open questions')).toEqual({
			label: 'Open questions',
			before: [{ text: 'Jitter?', state: 'removed' }],
			after: [],
			changed: true
		});
		expect(d.find((f) => f.label === 'Runs with')!.after).toEqual([
			{
				text: 'agent claude-opus · effort high · cores default · memory 8Gi',
				state: 'added'
			}
		]);
	});

	it('compares the shape and a children plan’s subtasks with their blockers, with no run choices', () => {
		const children: PlanRevision = {
			...V1,
			revision: 2,
			shape: 'CHILDREN',
			task: null,
			children: [
				{
					position: 0,
					title: 'Composer',
					brief: '',
					choices: V1.task!,
					blockedBy: []
				},
				{
					position: 1,
					title: 'New-task dialog',
					brief: '',
					choices: V1.task!,
					blockedBy: [0]
				}
			]
		};
		const d = comparePlans(V1, children);
		expect(d.find((f) => f.label === 'Shape')).toEqual({
			label: 'Shape',
			before: [{ text: 'One task', state: 'removed' }],
			after: [
				{ text: '2 subtasks', state: 'added' },
				{ text: 'A · Composer', state: 'added' },
				{ text: 'A runs with agent claude-opus · effort default · cores default · memory default', state: 'added' },
				{ text: 'B · New-task dialog (after A)', state: 'added' },
				{ text: 'B runs with agent claude-opus · effort default · cores default · memory default', state: 'added' }
			],
			changed: true
		});
		expect(d.find((f) => f.label === 'Runs with')!.after).toEqual([]);
	});

	it('marks a subtask whose brief or run choices alone changed', () => {
		const child = { position: 0, title: 'Composer', brief: 'Draw it.', choices: V1.task!, blockedBy: [] };
		const before: PlanRevision = { ...V1, shape: 'CHILDREN', task: null, children: [child] };
		const after: PlanRevision = {
			...before,
			revision: 2,
			children: [{ ...child, brief: 'Draw it\n  twice.', choices: { ...V1.task!, agent: 'codex' } }]
		};
		expect(comparePlans(before, after).find((f) => f.label === 'Shape')).toEqual({
			label: 'Shape',
			before: [
				{ text: '1 subtask', state: 'same' },
				{ text: 'A · Composer', state: 'same' },
				{ text: 'A brief · Draw it.', state: 'removed' },
				{ text: 'A runs with agent claude-opus · effort default · cores default · memory default', state: 'removed' }
			],
			after: [
				{ text: '1 subtask', state: 'same' },
				{ text: 'A · Composer', state: 'same' },
				{ text: 'A brief · Draw it twice.', state: 'added' },
				{ text: 'A runs with agent codex · effort default · cores default · memory default', state: 'added' }
			],
			changed: true
		});
	});

	it('shows the outcome, scope, brief and exclusions changing', () => {
		const after: PlanRevision = {
			...V1,
			revision: 2,
			outcome: 'Every transient failure recovers.',
			scope: 'The client and its tests.',
			brief: 'Retry a failed call.\n\nKeep it tiny.',
			exclusions: ['The proxy.']
		};
		const d = comparePlans(V1, after);
		const field = (label: string) => d.find((f) => f.label === label);
		expect(field('Outcome')).toEqual({
			label: 'Outcome',
			before: [{ text: 'Transient failures recover.', state: 'removed' }],
			after: [{ text: 'Every transient failure recovers.', state: 'added' }],
			changed: true
		});
		expect(field('Scope')).toEqual({
			label: 'Scope',
			before: [{ text: 'The client.', state: 'removed' }],
			after: [{ text: 'The client and its tests.', state: 'added' }],
			changed: true
		});
		expect(field('Brief')).toEqual({
			label: 'Brief',
			before: [
				{ text: 'Retry a failed call.', state: 'same' },
				{ text: 'Keep it small.', state: 'removed' }
			],
			after: [
				{ text: 'Retry a failed call.', state: 'same' },
				{ text: 'Keep it tiny.', state: 'added' }
			],
			changed: true
		});
		expect(field('Exclusions')).toEqual({
			label: 'Exclusions',
			before: [{ text: 'The server.', state: 'removed' }],
			after: [{ text: 'The proxy.', state: 'added' }],
			changed: true
		});
	});

	it('compares the brief in order: a moved line is removed and added', () => {
		const after: PlanRevision = { ...V1, revision: 2, brief: 'Keep it small.\n\nRetry a failed call.' };
		expect(comparePlans(V1, after).find((f) => f.label === 'Brief')).toEqual({
			label: 'Brief',
			before: [
				{ text: 'Retry a failed call.', state: 'removed' },
				{ text: 'Keep it small.', state: 'same' }
			],
			after: [
				{ text: 'Keep it small.', state: 'same' },
				{ text: 'Retry a failed call.', state: 'added' }
			],
			changed: true
		});
	});

	it('counts a repeated list item each time', () => {
		const before: PlanRevision = { ...V1, acceptanceCriteria: ['Logged once.', 'Logged once.'] };
		const after: PlanRevision = { ...V1, revision: 2, acceptanceCriteria: ['Logged once.'] };
		expect(comparePlans(before, after).find((f) => f.label === 'Acceptance')).toEqual({
			label: 'Acceptance',
			before: [
				{ text: 'Logged once.', state: 'same' },
				{ text: 'Logged once.', state: 'removed' }
			],
			after: [{ text: 'Logged once.', state: 'same' }],
			changed: true
		});
	});

	it('names a single subtask in the singular', () => {
		const one: PlanRevision = {
			...V1,
			shape: 'CHILDREN',
			task: null,
			children: [
				{
					position: 0,
					title: 'Only',
					brief: '',
					choices: V1.task!,
					blockedBy: []
				}
			]
		};
		expect(comparePlans(one, one).find((f) => f.label === 'Shape')!.after[0]).toEqual({ text: '1 subtask', state: 'same' });
	});
});

describe('choicesLine', () => {
	it('reads an inherited choice as default', () => {
		expect(choicesLine({ agent: null, effort: null, cores: '2', memory: null })).toBe(
			'agent default · effort default · cores 2 · memory default'
		);
	});
});
