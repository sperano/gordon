// An agent's subtasks on its parent's page: the proposals waiting for the
// owner's go, what happened to each subtask, the wake the agent waits for,
// and the go or no-go the owner sends (approveSubtasks, rejectSubtasks).
import { graphql, type Fetch } from './api';
import type { Outcome } from './commands';
import type { TaskMode } from './inbox';

export const AGENT_SUBTASKS_FIELDS = `agentSubtasks {
    proposals { id title standalone mode state task blockedBy outcome failure cores memory agent }
    wake { id members }
  }`;

/** A task's own proposal, when it is an agent's subtask. */
export const OWN_PROPOSAL_FIELDS = 'ownProposal { id state standalone parent { id title } }';

export const APPROVE_MUTATION = `mutation Approve($id: ID!, $key: String!, $proposals: [ID!]!, $start: Boolean) {
  approveSubtasks(id: $id, key: $key, proposals: $proposals, start: $start) { task command duplicate }
}`;

export const REJECT_MUTATION = `mutation Reject($id: ID!, $key: String!, $proposals: [ID!]!) {
  rejectSubtasks(id: $id, key: $key, proposals: $proposals) { task command duplicate }
}`;

/** The most proposals one approveSubtasks or rejectSubtasks names
 * (event.MaxProposalsPerCommand): the API refuses a longer list. */
export const MAX_PROPOSALS_PER_DECISION = 64;

/** A proposal's state: PROPOSED waits for the owner's go; FAILED could
 * not be created. */
export type ProposalState = 'PROPOSED' | 'APPROVED' | 'REJECTED' | 'FAILED';

export interface SubtaskProposal {
	id: string;
	title: string;
	/** A standalone task an ask filed from the task: related to it, not its
	 * subtask; approved, it waits in its backlog until the owner starts it. */
	standalone?: boolean;
	mode: TaskMode;
	state: ProposalState;
	/** The created task, null until the worker created it. */
	task: string | null;
	/** The proposals of the same parent it waits for. */
	blockedBy: string[];
	/** What happened to it once settled, null while not. */
	outcome: string | null;
	/** Why a FAILED one could not be created. */
	failure?: string | null;
	/** Its cores and memory choices (names), null for none: its task's once created, else the agent's. */
	cores?: string | null;
	memory?: string | null;
	/** Its task's agent, null before the task exists or for one without an agent (the project's default). */
	agent?: string | null;
}

/** The proposal an agent's subtask was created for: approveSubtasks and
 * rejectSubtasks on its parent take its id. */
export interface OwnProposal {
	id: string;
	state: ProposalState;
	/** The task whose agent proposed it; null when Gordon holds no such task.
	 * Archived, it still takes the go or no-go: the proposal's subtask is a
	 * live task. */
	parent: { id: string; title: string } | null;
	/** The task is a standalone task an ask filed from parent, not its subtask. */
	standalone?: boolean;
}

export interface PendingWake {
	id: string;
	/** The proposals it waits for. */
	members: string[];
}

export interface AgentSubtasks {
	proposals: SubtaskProposal[];
	wake: PendingWake | null;
}

/** The owner's go (approve), the go that also starts the parent's chain
 * (start: one approveSubtasks with start), or the no-go. */
export type Decision = 'approve' | 'start' | 'reject';

export interface DecisionReceipt {
	task: string;
	command: string;
	duplicate: boolean;
}

/** Sends the owner's decision on task id's proposals, the ones the owner
 * saw (at least one: the API refuses an empty list), under the
 * idempotency key. */
export async function sendDecision(
	fetchFn: Fetch,
	decision: Decision,
	id: string,
	key: string,
	proposals: string[]
): Promise<DecisionReceipt> {
	if (proposals.length === 0) {
		throw new Error('no proposal to decide');
	}
	const vars = { id, key, proposals };
	if (decision !== 'reject') {
		const go = { ...vars, start: decision === 'start' };
		return (await graphql<{ approveSubtasks: DecisionReceipt }>(fetchFn, APPROVE_MUTATION, go)).approveSubtasks;
	}
	return (await graphql<{ rejectSubtasks: DecisionReceipt }>(fetchFn, REJECT_MUTATION, vars)).rejectSubtasks;
}

/** The outcomes of a subtask closed (done or won't do) before the
 * owner's go: a go no longer changes anything. */
const CLOSED_OUTCOMES: readonly string[] = ['done', 'wont_do'];

/** Whether a proposal still waits for the owner's go: proposed, and its
 * task not closed meanwhile. */
export function awaitsGo(p: SubtaskProposal): boolean {
	return p.state === 'PROPOSED' && !CLOSED_OUTCOMES.includes(p.outcome ?? '');
}

/** The proposals still waiting for the owner's go. */
export function waiting(a: AgentSubtasks | null | undefined): SubtaskProposal[] {
	return a?.proposals.filter(awaitsGo) ?? [];
}

/** What a task's page offers on its own proposal: the go or no-go
 * (decide), its parent archived or not, or nothing (none: no proposal
 * waiting, or the task itself closed or archived, so a go would change
 * nothing). */
export type OwnGo = 'decide' | 'none';

/** What the page of a task, closed or not, offers on its own proposal. */
export function ownGo(own: OwnProposal | null, closed: boolean): OwnGo {
	if (own?.state !== 'PROPOSED' || closed) {
		return 'none';
	}
	return 'decide';
}

/** Whether any of the sent proposals still waits for the owner's go in
 * what the page last read: the task's own proposal or its agent's. */
export function stillProposed(sent: string[], own: OwnProposal | null, agentSubtasks: AgentSubtasks): boolean {
	const open = new Set(waiting(agentSubtasks).map((p) => p.id));
	if (own?.state === 'PROPOSED') {
		open.add(own.id);
	}
	return sent.some((id) => open.has(id));
}

/** An approved proposal whose task is not created yet: the owner's no-go
 * still stops it. */
export function rejectable(p: SubtaskProposal): boolean {
	return p.state === 'APPROVED' && p.task === null;
}

const STATE_LABELS: Record<ProposalState, string> = {
	PROPOSED: 'Waits for your go',
	APPROVED: 'Approved',
	REJECTED: 'Rejected',
	FAILED: 'Could not be created'
};

/** A proposal's line: what happened to it, else its state; why, for
 * one that could not be created. */
export function proposalStatus(p: SubtaskProposal): string {
	const line = p.outcome ? p.outcome.replaceAll('_', ' ') : STATE_LABELS[p.state];
	return p.failure ? `${line}: ${p.failure}` : line;
}

/** The pending wake's line: what the agent waits for; null for none. */
export function wakeText(a: AgentSubtasks | null | undefined): string | null {
	if (!a?.wake) {
		return null;
	}
	const titles = new Map(a.proposals.map((p) => [p.id, p.title]));
	const open = a.wake.members.filter((m) => !a.proposals.find((p) => p.id === m)?.outcome);
	const names = open.map((m) => `“${titles.get(m) ?? m}”`);
	if (names.length === 0) {
		return 'The agent is woken now: every subtask it waits for is settled.';
	}
	return `The agent waits for ${names.join(', ')}: its next run starts once they are settled.`;
}

/** Whether the owner may change p's cores, memory and agent here: it waits
 * for the go and its task exists (setResources and setAgent act on the
 * task row). */
export function resourcesEditable(p: SubtaskProposal): boolean {
	return awaitsGo(p) && p.task !== null;
}

/** What a change sent on a proposal's task reads as. */
export interface ResourcesLine {
	tone: 'info' | 'success' | 'danger' | 'neutral';
	text: string;
}

/** A change the owner sends on a proposal's task: its resources or its agent. */
export type ProposalChange = 'resources' | 'agent';

/** How a change's lines name it: as a subject, in a phrase, and its verb's agreement. */
const CHANGE_WORDS: Record<ProposalChange, { subject: string; noun: string; were: string }> = {
	resources: { subject: 'Resources', noun: 'resources', were: 'were' },
	agent: { subject: 'Agent', noun: 'agent', were: 'was' }
};

/** The line a change on the proposal titled title shows, as its command's outcome o says. */
export function changeLine(change: ProposalChange, title: string, o: Outcome): ResourcesLine {
	const { subject, noun, were } = CHANGE_WORDS[change];
	switch (o.state) {
		case 'waiting':
			return { tone: 'info', text: `${subject} change for “${title}” sent: waiting for Gordon.` };
		case 'recorded':
			return { tone: 'success', text: `${subject} of “${title}” changed.` };
		case 'refused':
			return o.unchanged
				? { tone: 'neutral', text: `${subject} of “${title}” ${were} already as asked.` }
				: { tone: 'danger', text: `Gordon refused the ${noun} change for “${title}”: ${o.reason}.` };
		case 'failed':
			return { tone: 'danger', text: `The ${noun} change for “${title}” failed: ${o.reason}.` };
		case 'unknown':
			return { tone: 'neutral', text: `Gordon has not said what became of the ${noun} change for “${title}”: look at its task.` };
	}
}

/** The line a resources change on the proposal titled title shows, as its command's outcome o says. */
export function resourcesLine(title: string, o: Outcome): ResourcesLine {
	return changeLine('resources', title, o);
}
