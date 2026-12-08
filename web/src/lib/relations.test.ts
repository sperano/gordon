import { describe, expect, it, vi } from 'vitest';
import type { Fetch } from './api';
import type { Outcome } from './commands';
import type { RelationTask } from './newtask';
import type { Tracked } from './outbox.svelte';
import {
	changeLabel,
	changeOf,
	changeState,
	inFlight,
	OUTCOME_QUERY,
	relatedBy,
	relationProblem,
	relationRefusal,
	relationsApi,
	relationSlot,
	SET_RELATION_MUTATION,
	taskSearch,
	type RelationChange
} from './relations';
import type { Relations } from './thread';
import { related } from './thread.fixture';

const RELATIONS: Relations = {
	parents: [related('2', 'Parent')],
	subtasks: [related('3', 'Child')],
	blockedBy: [related('4', 'Blocker')],
	blocking: [related('5', 'Held')],
	related: [related('6', 'Cousin')]
};

function answering(...data: unknown[]) {
	const sent: { query: string; variables: unknown }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		sent.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data: data.shift() }), { status: 200 });
	};
	return { fetchFn, sent };
}

describe('relationsApi', () => {
	it('sends setRelation with the kind, the other task and remove', async () => {
		const receipt = { task: '1', command: 'set-relation', duplicate: false };
		const { fetchFn, sent } = answering({ setRelation: receipt }, { setRelation: receipt });
		const api = relationsApi(fetchFn);
		expect(await api.set('1', 'k1', 'BLOCKED_BY', '4', false)).toEqual(receipt);
		await api.set('1', 'k2', 'SUBTASK', '3', true);
		expect(sent).toEqual([
			{ query: SET_RELATION_MUTATION, variables: { id: '1', key: 'k1', kind: 'BLOCKED_BY', other: '4', remove: false } },
			{ query: SET_RELATION_MUTATION, variables: { id: '1', key: 'k2', kind: 'SUBTASK', other: '3', remove: true } }
		]);
	});

	it("reads a command's outcome as the thread page reads the transcript's", async () => {
		const { fetchFn, sent } = answering(
			{ commandOutcome: { state: 'WAITING', unchanged: false, reason: null } },
			{ commandOutcome: { state: 'RECORDED', unchanged: false, reason: null } },
			{ commandOutcome: { state: 'REFUSED', unchanged: false, reason: 'relation-cycle' } },
			{ commandOutcome: { state: 'REFUSED', unchanged: true, reason: 'relation-set' } }
		);
		const api = relationsApi(fetchFn);
		const got: Outcome[] = [];
		for (let i = 0; i < 4; i++) {
			got.push(await api.outcome('1', 'k1'));
		}
		expect(got).toEqual([
			{ state: 'waiting' },
			{ state: 'recorded' },
			{ state: 'refused', unchanged: false, reason: 'relation-cycle' },
			{ state: 'refused', unchanged: true, reason: 'relation-set' }
		]);
		expect(sent[0]).toEqual({ query: OUTCOME_QUERY, variables: { id: '1', key: 'k1' } });
	});
});

describe('relatedBy', () => {
	it('reads each kind from its group', () => {
		expect(relatedBy(RELATIONS, 'PARENT').map((t) => t.id)).toEqual(['2']);
		expect(relatedBy(RELATIONS, 'SUBTASK').map((t) => t.id)).toEqual(['3']);
		expect(relatedBy(RELATIONS, 'BLOCKED_BY').map((t) => t.id)).toEqual(['4']);
		expect(relatedBy(RELATIONS, 'BLOCKING').map((t) => t.id)).toEqual(['5']);
		expect(relatedBy(RELATIONS, 'RELATED').map((t) => t.id)).toEqual(['6']);
	});
});

describe('relationProblem', () => {
	it.each([
		['itself', 'RELATED', '1', 'A task cannot relate to itself.'],
		['a relation it has', 'BLOCKED_BY', '4', '#4 is already blocking this task.'],
		["its subtask as its parent", 'PARENT', '3', "#3 is this task's subtask: it cannot also be this task's parent. Remove that relation first."],
		['its blocker as blocked by it', 'BLOCKING', '4', '#4 is blocking this task: it cannot also be blocked by this task. Remove that relation first.']
	] as const)('refuses %s', (_name, kind, other, want) => {
		expect(relationProblem('1', RELATIONS, kind, other)).toBe(want);
	});

	it('sends a new relation, a second kind to a related task included', () => {
		expect(relationProblem('1', RELATIONS, 'BLOCKED_BY', '9')).toBeUndefined();
		expect(relationProblem('1', RELATIONS, 'RELATED', '4')).toBeUndefined();
		expect(relationProblem('1', RELATIONS, 'BLOCKED_BY', '6')).toBeUndefined();
	});
});

describe('relationRefusal', () => {
	it('says the reasons a relation is refused with, and any other as given', () => {
		expect(relationRefusal({ state: 'refused', unchanged: false, reason: 'relation-cycle' })).toBe(
			'refused: it would close a cycle: the other task already depends on this one'
		);
		expect(relationRefusal({ state: 'refused', unchanged: true, reason: 'relation-set' })).toBe(
			'changed nothing: the task already was as asked'
		);
		expect(relationRefusal({ state: 'refused', unchanged: false, reason: 'elsewhere' })).toBe('refused: elsewhere');
	});
});

describe('a relation change', () => {
	const add: RelationChange = { kind: 'BLOCKED_BY', other: '9', title: 'New', remove: false };
	const remove: RelationChange = { kind: 'BLOCKED_BY', other: '4', title: 'Blocker', remove: true };
	const item = (state: Tracked['state'], outcome: Outcome, data: unknown = add): Tracked => ({
		key: 'k1',
		slot: relationSlot('BLOCKED_BY', '9'),
		label: '',
		text: '',
		state,
		duplicate: false,
		send: vi.fn(),
		outcome,
		inThread: false,
		data
	});

	it('is named by what it does', () => {
		expect(changeLabel(add)).toBe('Add blocked by #9');
		expect(changeLabel(remove)).toBe('Remove blocked by #4');
		expect(relationSlot('PARENT', '2')).toBe('relation:PARENT:2');
	});

	it('is read from a relation item only', () => {
		expect(changeOf(item('stored', { state: 'waiting' }))).toEqual(add);
		expect(changeOf({ slot: 'message', data: add })).toBeUndefined();
	});

	it('goes from sending to shown, by the request, the transcript and the relations read back', () => {
		const waiting: Outcome = { state: 'waiting' };
		const recorded: Outcome = { state: 'recorded' };
		expect(changeState(item('sending', waiting), add, RELATIONS)).toBe('sending');
		expect(changeState(item('failed', waiting), add, RELATIONS)).toBe('failed');
		expect(changeState(item('stored', waiting), add, RELATIONS)).toBe('deciding');
		expect(changeState(item('stored', { state: 'refused', unchanged: false, reason: 'relation-cycle' }), add, RELATIONS)).toBe('refused');
		expect(changeState(item('stored', { state: 'failed', reason: 'dead-lettered' }), add, RELATIONS)).toBe('refused');
		expect(changeState(item('stored', recorded), add, RELATIONS)).toBe('accepted');
		const read = { ...RELATIONS, blockedBy: [...RELATIONS.blockedBy, related('9', 'New')] };
		expect(changeState(item('stored', recorded), add, read)).toBe('shown');
		expect(changeState(item('stored', recorded), remove, RELATIONS)).toBe('accepted');
		expect(changeState(item('stored', recorded), remove, { ...RELATIONS, blockedBy: [] })).toBe('shown');
	});

	it('is in flight until it is shown, refused or failed', () => {
		expect((['sending', 'deciding', 'accepted', 'failed', 'refused', 'shown'] as const).map(inFlight)).toEqual([
			true, true, true, false, false, false
		]);
	});
});

describe('taskSearch', () => {
	const TASKS: RelationTask[] = [
		{ id: '12', project: 'gordon', title: 'Add retry', status: 'RUNNING' },
		{ id: '13', project: 'gordon', title: 'Retry the upload', status: 'BACKLOG' }
	];

	it('reads the recent tasks once, leaves the taken out and finds a typed id it lacks', async () => {
		const loadTasks = vi.fn(async () => TASKS);
		const loadTask = vi.fn(async (id: string) => (id === '99' ? { id: '99', project: 'wiki', title: 'Old', status: 'DONE' } : null));
		const search = taskSearch(loadTasks, loadTask);
		expect((await search('retry', [])).map((t) => t.id)).toEqual(['12', '13']);
		expect((await search('retry', ['12'])).map((t) => t.id)).toEqual(['13']);
		expect((await search('#99', [])).map((t) => t.id)).toEqual(['99']);
		expect(await search('99', ['99'])).toEqual([]);
		expect(await search('98', [])).toEqual([]);
		expect(loadTasks).toHaveBeenCalledTimes(1);
	});

	it('reads the tasks again after a failed read', async () => {
		const loadTasks = vi.fn<() => Promise<RelationTask[]>>().mockRejectedValueOnce(new Error('down')).mockResolvedValue(TASKS);
		const search = taskSearch(loadTasks, async () => null);
		await expect(search('retry', [])).rejects.toThrow('down');
		expect((await search('retry', [])).length).toBe(2);
	});
});
