import { describe, expect, it, vi } from 'vitest';
import {
	APPROVE_MUTATION,
	awaitsGo,
	changeLine,
	ownGo,
	proposalStatus,
	REJECT_MUTATION,
	rejectable,
	resourcesEditable,
	resourcesLine,
	sendDecision,
	stillProposed,
	waiting,
	wakeText,
	type AgentSubtasks,
	type OwnProposal,
	type SubtaskProposal
} from './subtasks';

function proposal(id: string, over: Partial<SubtaskProposal> = {}): SubtaskProposal {
	return { id, title: `P${id}`, mode: 'DO', state: 'PROPOSED', task: null, blockedBy: [], outcome: null, ...over };
}

const SUBTASKS: AgentSubtasks = {
	proposals: [
		proposal('1', { state: 'APPROVED', task: '21', outcome: 'done' }),
		proposal('2', { task: '22', blockedBy: ['1'] }),
		proposal('3', { state: 'REJECTED', outcome: 'rejected' })
	],
	wake: { id: '4', members: ['1', '2'] }
};

function answering(data: unknown) {
	return vi.fn(async (_input: string, _init: RequestInit) => new Response(JSON.stringify({ data })));
}

describe('subtasks', () => {
	it('lists the proposals still waiting for the go', () => {
		expect(waiting(SUBTASKS).map((p) => p.id)).toEqual(['2']);
		expect(waiting(undefined)).toEqual([]);
	});

	it('does not count a proposal whose subtask closed before the go as waiting', () => {
		expect(awaitsGo(proposal('5', { task: '25', outcome: 'done' }))).toBe(false);
		expect(awaitsGo(proposal('6', { task: '26', outcome: 'wont_do' }))).toBe(false);
		expect(awaitsGo(proposal('7', { task: '27' }))).toBe(true);
		expect(awaitsGo(proposal('8', { state: 'APPROVED', task: '28' }))).toBe(false);
		const closed = { proposals: [...SUBTASKS.proposals, proposal('5', { task: '25', outcome: 'done' })], wake: null };
		expect(waiting(closed).map((p) => p.id)).toEqual(['2']);
		expect(stillProposed(['5'], null, closed)).toBe(false);
	});

	it('offers a go on the task’s own proposal only when Gordon can take it', () => {
		const own: OwnProposal = { id: '8', state: 'PROPOSED', parent: { id: '3', title: 'Epic' } };
		expect(ownGo(own, false)).toBe('decide');
		expect(ownGo(own, true)).toBe('none');
		expect(ownGo({ ...own, state: 'APPROVED' }, false)).toBe('none');
		expect(ownGo(null, false)).toBe('none');
		expect(ownGo({ ...own, parent: null }, false)).toBe('decide');
	});

	it('tells whether a sent proposal still waits for the go', () => {
		const own: OwnProposal = { id: '8', state: 'PROPOSED', parent: { id: '3', title: 'Epic' } };
		const none: AgentSubtasks = { proposals: [], wake: null };
		expect(stillProposed(['8'], own, none)).toBe(true);
		expect(stillProposed(['8'], { ...own, state: 'APPROVED' }, none)).toBe(false);
		expect(stillProposed(['8'], null, none)).toBe(false);
		expect(stillProposed(['1', '2'], null, SUBTASKS)).toBe(true);
		expect(stillProposed(['1', '3'], null, SUBTASKS)).toBe(false);
		expect(stillProposed([], own, SUBTASKS)).toBe(false);
	});

	it('says a proposal’s state, else what happened to it', () => {
		expect(SUBTASKS.proposals.map(proposalStatus)).toEqual(['done', 'Waits for your go', 'rejected']);
		expect(proposalStatus(proposal('5', { state: 'APPROVED', outcome: 'waiting_on_you' }))).toBe('waiting on you');
	});

	it('says why a subtask could not be created', () => {
		const failed = proposal('6', { state: 'FAILED', outcome: 'not_created', failure: 'store unavailable' });
		expect(proposalStatus(failed)).toBe('not created: store unavailable');
		expect(proposalStatus({ ...failed, outcome: null })).toBe('Could not be created: store unavailable');
	});

	it('lets the owner reject an approved subtask not created yet', () => {
		expect(rejectable(proposal('7', { state: 'APPROVED' }))).toBe(true);
		expect(rejectable(proposal('8', { state: 'APPROVED', task: '28' }))).toBe(false);
		expect(rejectable(proposal('9'))).toBe(false);
		expect(rejectable(proposal('10', { state: 'FAILED' }))).toBe(false);
	});

	it('says what the agent waits for', () => {
		expect(wakeText(SUBTASKS)).toBe('The agent waits for “P2”: its next run starts once they are settled.');
		expect(wakeText({ ...SUBTASKS, wake: null })).toBeNull();
		const settled = { ...SUBTASKS, wake: { id: '4', members: ['1', '3'] } };
		expect(wakeText(settled)).toBe('The agent is woken now: every subtask it waits for is settled.');
	});

	it('sends the go, the go with start or the no-go for the proposals named, never for none', async () => {
		const receipt = { task: '10', command: 'approve-subtasks', duplicate: false };
		const go = answering({ approveSubtasks: receipt });
		expect(await sendDecision(go, 'approve', '10', 'k1', ['2'])).toEqual(receipt);
		expect(JSON.parse(go.mock.calls[0][1].body as string)).toEqual({
			query: APPROVE_MUTATION,
			variables: { id: '10', key: 'k1', proposals: ['2'], start: false }
		});
		const start = answering({ approveSubtasks: receipt });
		await sendDecision(start, 'start', '10', 'k4', ['2', '3']);
		expect(JSON.parse(start.mock.calls[0][1].body as string)).toEqual({
			query: APPROVE_MUTATION,
			variables: { id: '10', key: 'k4', proposals: ['2', '3'], start: true }
		});
		const no = answering({ rejectSubtasks: { ...receipt, command: 'reject-subtasks' } });
		await sendDecision(no, 'reject', '10', 'k2', ['1', '2']);
		expect(JSON.parse(no.mock.calls[0][1].body as string)).toEqual({
			query: REJECT_MUTATION,
			variables: { id: '10', key: 'k2', proposals: ['1', '2'] }
		});
		const none = answering({ rejectSubtasks: receipt });
		await expect(sendDecision(none, 'reject', '10', 'k3', [])).rejects.toThrow('no proposal to decide');
		expect(none).not.toHaveBeenCalled();
	});
});

describe('resourcesEditable', () => {
	it('is a proposal waiting for the go whose task exists', () => {
		expect(resourcesEditable(proposal('1', { task: '21' }))).toBe(true);
		expect(resourcesEditable(proposal('1'))).toBe(false);
		expect(resourcesEditable(proposal('1', { task: '21', state: 'APPROVED' }))).toBe(false);
		expect(resourcesEditable(proposal('1', { task: '21', outcome: 'done' }))).toBe(false);
	});
});

describe('resourcesLine', () => {
	it('says each outcome of a resources change', () => {
		expect(resourcesLine('T', { state: 'waiting' })).toEqual({
			tone: 'info',
			text: 'Resources change for “T” sent: waiting for Gordon.'
		});
		expect(resourcesLine('T', { state: 'recorded' })).toEqual({ tone: 'success', text: 'Resources of “T” changed.' });
		expect(resourcesLine('T', { state: 'refused', unchanged: true, reason: 'x' })).toEqual({
			tone: 'neutral',
			text: 'Resources of “T” were already as asked.'
		});
		expect(resourcesLine('T', { state: 'refused', unchanged: false, reason: 'unknown-cores-choice' })).toEqual({
			tone: 'danger',
			text: 'Gordon refused the resources change for “T”: unknown-cores-choice.'
		});
		expect(resourcesLine('T', { state: 'failed', reason: 'gone' })).toEqual({
			tone: 'danger',
			text: 'The resources change for “T” failed: gone.'
		});
		expect(resourcesLine('T', { state: 'unknown' })).toEqual({
			tone: 'neutral',
			text: 'Gordon has not said what became of the resources change for “T”: look at its task.'
		});
	});
});

describe('changeLine', () => {
	it('says each outcome of an agent change', () => {
		expect(changeLine('agent', 'T', { state: 'waiting' })).toEqual({
			tone: 'info',
			text: 'Agent change for “T” sent: waiting for Gordon.'
		});
		expect(changeLine('agent', 'T', { state: 'recorded' })).toEqual({ tone: 'success', text: 'Agent of “T” changed.' });
		expect(changeLine('agent', 'T', { state: 'refused', unchanged: true, reason: 'x' })).toEqual({
			tone: 'neutral',
			text: 'Agent of “T” was already as asked.'
		});
		expect(changeLine('agent', 'T', { state: 'refused', unchanged: false, reason: 'unknown-agent' })).toEqual({
			tone: 'danger',
			text: 'Gordon refused the agent change for “T”: unknown-agent.'
		});
		expect(changeLine('agent', 'T', { state: 'failed', reason: 'gone' })).toEqual({
			tone: 'danger',
			text: 'The agent change for “T” failed: gone.'
		});
		expect(changeLine('agent', 'T', { state: 'unknown' })).toEqual({
			tone: 'neutral',
			text: 'Gordon has not said what became of the agent change for “T”: look at its task.'
		});
	});
});
