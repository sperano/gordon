import { describe, expect, it } from 'vitest';
import { summary } from './board.fixture';
import type { Outcome } from './commands';
import { graphChangeLabel, graphChangeState, graphProblem, relationSentence, type GraphChange } from './graphedit';
import type { GraphEdge } from './parent';

const A = summary({ id: '11', title: 'A' });
const B = summary({ id: '12', title: 'B' });
const C = summary({ id: '13', title: 'C' });
/** B waits for A, C waits for B. */
const EDGES: GraphEdge[] = [
	{ task: '12', blockedBy: '11' },
	{ task: '13', blockedBy: '12' }
];

describe('relationSentence', () => {
	it('says what each kind means between the two tasks', () => {
		expect(relationSentence('BLOCKED_BY', A, B)).toBe('“A” waits for “B”');
		expect(relationSentence('PARENT', A, B)).toBe('“B” is the parent of “A”');
		expect(relationSentence('RELATED', A, B)).toBe('“A” and “B” are related');
	});
});

describe('graphProblem', () => {
	it('refuses a task related to itself, whatever the kind', () => {
		expect(graphProblem('RELATED', A, A, { edges: EDGES })).toBe('A task cannot relate to itself.');
	});

	it('refuses an edge already drawn and one that closes a cycle, directly or through others', () => {
		expect(graphProblem('BLOCKED_BY', B, A, { edges: EDGES })).toBe('“B” already waits for “A”.');
		expect(graphProblem('BLOCKED_BY', A, B, { edges: EDGES })).toBe(
			'“A” cannot wait for “B”: “B” already waits for it. That would close a cycle.'
		);
		expect(graphProblem('BLOCKED_BY', A, C, { edges: EDGES })).toContain('That would close a cycle.');
	});

	it('sends a new edge, and leaves a parent or a related relation to the worker', () => {
		expect(graphProblem('BLOCKED_BY', C, A, { edges: EDGES })).toBeUndefined();
		expect(graphProblem('PARENT', A, B, { edges: EDGES })).toBeUndefined();
		expect(graphProblem('RELATED', B, A, { edges: EDGES })).toBeUndefined();
	});
});

describe('a graph change', () => {
	const add: GraphChange = { kind: 'BLOCKED_BY', task: '13', taskTitle: 'C', other: '11', title: 'A', remove: false };
	const recorded: Outcome = { state: 'recorded' };

	it('is named by its sentence', () => {
		expect(graphChangeLabel(add)).toBe('“C” waits for “A”');
		expect(graphChangeLabel({ ...add, remove: true })).toBe('Remove: “C” waits for “A”');
	});

	it('is shown once its edge is drawn, or gone for a removal', () => {
		const drawn = [...EDGES, { task: '13', blockedBy: '11' }];
		expect(graphChangeState({ state: 'sending' }, { state: 'waiting' }, add, EDGES)).toBe('sending');
		expect(graphChangeState({ state: 'failed' }, { state: 'waiting' }, add, EDGES)).toBe('failed');
		expect(graphChangeState({ state: 'stored' }, { state: 'waiting' }, add, EDGES)).toBe('deciding');
		expect(graphChangeState({ state: 'stored' }, { state: 'refused', unchanged: false, reason: 'relation-cycle' }, add, EDGES)).toBe('refused');
		expect(graphChangeState({ state: 'stored' }, { state: 'failed', reason: 'dead-lettered' }, add, EDGES)).toBe('refused');
		expect(graphChangeState({ state: 'stored' }, { state: 'unknown' }, add, EDGES)).toBe('unknown');
		expect(graphChangeState({ state: 'stored' }, recorded, add, EDGES)).toBe('accepted');
		expect(graphChangeState({ state: 'stored' }, recorded, add, drawn)).toBe('shown');
		expect(graphChangeState({ state: 'stored' }, recorded, { ...add, remove: true }, drawn)).toBe('accepted');
		expect(graphChangeState({ state: 'stored' }, recorded, { ...add, remove: true }, EDGES)).toBe('shown');
	});

	it('stays accepted for a kind the graph does not draw', () => {
		expect(graphChangeState({ state: 'stored' }, recorded, { ...add, kind: 'PARENT' }, EDGES)).toBe('accepted');
		expect(graphChangeState({ state: 'stored' }, recorded, { ...add, kind: 'RELATED' }, EDGES)).toBe('accepted');
	});
});
