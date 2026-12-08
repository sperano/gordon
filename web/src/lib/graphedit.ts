// The graph page's writes: dropping a subtask on another (or picking the
// two from lists) proposes a relation, shown for confirmation before
// anything is sent, then a setRelation command like the header's.
import type { Outcome } from './commands';
import type { Tracked } from './outbox.svelte';
import { propose, type GraphEdge, type TaskGraph } from './parent';
import type { ChangeState, RelationChange } from './relations';
import type { TaskSummary } from './thread';

/** The relations the graph page sets between two subtasks. */
export type GraphKind = 'BLOCKED_BY' | 'PARENT' | 'RELATED';

export const GRAPH_KINDS: GraphKind[] = ['BLOCKED_BY', 'PARENT', 'RELATED'];

export const GRAPH_KIND_LABELS: Record<GraphKind, string> = {
	BLOCKED_BY: 'Blocked by (the task waits for the other)',
	PARENT: 'Parent (the other becomes the task’s parent)',
	RELATED: 'Related (neither waits)'
};

type Titled = Pick<TaskSummary, 'title'>;

/** What a relation of kind from task to other means, as a sentence. */
export function relationSentence(kind: GraphKind, task: Titled, other: Titled): string {
	switch (kind) {
		case 'BLOCKED_BY':
			return `“${task.title}” waits for “${other.title}”`;
		case 'PARENT':
			return `“${other.title}” is the parent of “${task.title}”`;
		case 'RELATED':
			return `“${task.title}” and “${other.title}” are related`;
	}
}

/**
 * Why the page does not send the relation, from the graph it shows;
 * undefined when it sends it. A blocker is checked against the drawn
 * edges; the worker checks every kind again against the fresh task and
 * Gordon's stored relations.
 */
export function graphProblem(kind: GraphKind, task: TaskSummary, other: TaskSummary, graph: Pick<TaskGraph, 'edges'>): string | undefined {
	if (task.id === other.id) {
		return 'A task cannot relate to itself.';
	}
	if (kind !== 'BLOCKED_BY') {
		return undefined;
	}
	switch (propose(task.id, other.id, graph.edges)) {
		case 'exists':
			return `“${task.title}” already waits for “${other.title}”.`;
		case 'cycle':
			return `“${task.title}” cannot wait for “${other.title}”: “${other.title}” already waits for it. That would close a cycle.`;
		default:
			return undefined;
	}
}

/** A relation change of the graph page: RelationChange with the task it is set on. */
export interface GraphChange extends RelationChange {
	kind: GraphKind;
	/** The task the command is sent on (its Gordon id) and both titles, for the list. */
	task: string;
	taskTitle: string;
}

export function graphChangeLabel(c: GraphChange): string {
	const sentence = relationSentence(c.kind, { title: c.taskTitle }, { title: c.title });
	return c.remove ? `Remove: ${sentence}` : sentence;
}

function drawn(edges: GraphEdge[], c: GraphChange): boolean {
	return edges.some((e) => e.task === c.task && e.blockedBy === c.other);
}

/**
 * How far a change got. Only a blocked-by edge is drawn here, so only
 * one can be seen to have arrived; a parent or a related relation stays
 * accepted until dismissed (the tasks' threads show it).
 */
export function graphChangeState(item: Pick<Tracked, 'state'>, outcome: Outcome, c: GraphChange, edges: GraphEdge[]): ChangeState {
	if (item.state !== 'stored') {
		return item.state;
	}
	switch (outcome.state) {
		case 'waiting':
			return 'deciding';
		case 'refused':
		case 'failed':
			return 'refused';
		case 'unknown':
			return 'unknown';
		case 'recorded':
			return c.kind === 'BLOCKED_BY' && drawn(edges, c) !== c.remove ? 'shown' : 'accepted';
	}
}

/** How often the page asks what became of a command it sent. */
export const OUTCOME_POLL_MS = 1_500;
