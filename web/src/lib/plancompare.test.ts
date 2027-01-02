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
				{ text: 'B · New-task dialog (after A)', state: 'added' }
			],
			changed: true
		});
		expect(d.find((f) => f.label === 'Runs with')!.after).toEqual([]);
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
