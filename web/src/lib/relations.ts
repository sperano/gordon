// Setting a task's relations from the app: the setRelation mutation (a
// command the worker decides from the fresh task and writes to Vikunja),
// what the page checks before it sends one, and what it shows of one
// until the task sync brings the relation back. Vikunja stays the source:
// nothing here is shown as a relation before Gordon's own rows hold it.
import { graphql, type Fetch } from './api';
import type { Outcome, Receipt } from './commands';
import { matchTasks, PICKER_ROWS, typedId, type RelationTask } from './newtask';
import type { Tracked } from './outbox.svelte';
import type { RelatedTask, Relations } from './thread';

/** How a task relates to another, as setRelation names it. */
export type EditKind = 'PARENT' | 'SUBTASK' | 'BLOCKED_BY' | 'BLOCKING' | 'RELATED';

export const EDIT_KINDS: EditKind[] = ['PARENT', 'SUBTASK', 'BLOCKED_BY', 'BLOCKING', 'RELATED'];

/** Each kind as the header names its group, and where the task's relations hold it. */
export const KIND_LABELS: Record<EditKind, string> = {
	PARENT: 'parent',
	SUBTASK: 'subtask',
	BLOCKED_BY: 'blocked by',
	BLOCKING: 'blocking',
	RELATED: 'related'
};

const KIND_GROUPS: Record<EditKind, keyof Relations> = {
	PARENT: 'parents',
	SUBTASK: 'subtasks',
	BLOCKED_BY: 'blockedBy',
	BLOCKING: 'blocking',
	RELATED: 'related'
};

/** The kind that says the opposite: a task cannot hold both to one task. */
const OPPOSITES: Partial<Record<EditKind, EditKind>> = {
	PARENT: 'SUBTASK',
	SUBTASK: 'PARENT',
	BLOCKED_BY: 'BLOCKING',
	BLOCKING: 'BLOCKED_BY'
};

export const SET_RELATION_MUTATION = `mutation SetRelation($id: ID!, $key: String!, $kind: RelationKind!, $other: ID!, $remove: Boolean!) {
  setRelation(id: $id, key: $key, kind: $kind, other: $other, remove: $remove) { task command duplicate }
}`;

export const OUTCOME_QUERY = `query CommandOutcome($id: ID!, $key: String!) {
  commandOutcome(id: $id, key: $key) { state unchanged reason }
}`;

interface ApiOutcome {
	state: 'WAITING' | 'RECORDED' | 'REFUSED';
	unchanged: boolean;
	reason: string | null;
}

/** What the relation editors read and send (the web API through fetch). */
export interface RelationsApi {
	/** Queues task id's relation of kind to other (Gordon ids), or its removal. */
	set(id: string, key: string, kind: EditKind, other: string, remove: boolean): Promise<Receipt>;
	/** What task id's transcript says of the command sent under key, for a page without the task's stream. */
	outcome(id: string, key: string): Promise<Outcome>;
}

export function outcomeFrom(o: ApiOutcome): Outcome {
	switch (o.state) {
		case 'WAITING':
			return { state: 'waiting' };
		case 'RECORDED':
			return { state: 'recorded' };
		case 'REFUSED':
			return { state: 'refused', unchanged: o.unchanged, reason: o.reason ?? '' };
	}
}

export function relationsApi(fetchFn: Fetch): RelationsApi {
	return {
		set: async (id, key, kind, other, remove) =>
			(await graphql<{ setRelation: Receipt }>(fetchFn, SET_RELATION_MUTATION, { id, key, kind, other, remove })).setRelation,
		outcome: async (id, key) =>
			outcomeFrom((await graphql<{ commandOutcome: ApiOutcome }>(fetchFn, OUTCOME_QUERY, { id, key })).commandOutcome)
	};
}

/** The tasks the task holds a relation of kind to. */
export function relatedBy(relations: Relations, kind: EditKind): RelatedTask[] {
	return relations[KIND_GROUPS[kind]];
}

function holds(relations: Relations, kind: EditKind, other: string): boolean {
	return relatedBy(relations, kind).some((t) => t.id === other);
}

/**
 * Why the page does not send task's relation of kind to other, from what
 * it shows; undefined when it sends it. The worker decides again from the
 * fresh task and Gordon's stored relations, and may still refuse.
 */
export function relationProblem(task: string, relations: Relations, kind: EditKind, other: string): string | undefined {
	if (other === task) {
		return 'A task cannot relate to itself.';
	}
	if (holds(relations, kind, other)) {
		return `#${other} is already ${describe(kind)}.`;
	}
	const opposite = OPPOSITES[kind];
	if (opposite && holds(relations, opposite, other)) {
		return `#${other} is ${describe(opposite)}: it cannot also be ${describe(kind)}. Remove that relation first.`;
	}
	return undefined;
}

/** A kind as a sentence's end: "#12 is already …". */
function describe(kind: EditKind): string {
	switch (kind) {
		case 'PARENT':
			return "this task's parent";
		case 'SUBTASK':
			return "this task's subtask";
		case 'BLOCKED_BY':
			return 'blocking this task';
		case 'BLOCKING':
			return 'blocked by this task';
		case 'RELATED':
			return 'related to this task';
	}
}

/** The decision's reasons a relation is refused with, as the page says them. */
const REASONS: Record<string, string> = {
	'relation-cycle': 'it would close a cycle: the other task already depends on this one',
	'relation-set': 'the task already was as asked',
	'task-done': 'the task is done'
};

/** What a refused relation reads as. */
export function relationRefusal(o: Extract<Outcome, { state: 'refused' }>): string {
	const why = REASONS[o.reason] ?? o.reason;
	return o.unchanged ? `changed nothing: ${why}` : `refused: ${why}`;
}

/** A relation asked for, as the outbox keeps it with its command. */
export interface RelationChange {
	kind: EditKind;
	/** The other task's Gordon id. */
	other: string;
	title: string;
	remove: boolean;
}

/** Starts the outbox slot of a relation's commands. */
export const RELATION_SLOT = 'relation:';

export function relationSlot(kind: EditKind, other: string): string {
	return `${RELATION_SLOT}${kind}:${other}`;
}

export function changeLabel(c: RelationChange): string {
	return `${c.remove ? 'Remove' : 'Add'} ${KIND_LABELS[c.kind]} #${c.other}`;
}

/** The change an outbox item carries; undefined for any other command. */
export function changeOf(item: Pick<Tracked, 'slot' | 'data'>): RelationChange | undefined {
	return item.slot.startsWith(RELATION_SLOT) ? (item.data as RelationChange | undefined) : undefined;
}

/**
 * How far a relation change got: on its way, not stored, waiting for the
 * worker, refused, accepted (Gordon queued the write to Vikunja; its own
 * rows lack the relation until the task sync reads it back), or shown.
 */
export type ChangeState = 'sending' | 'failed' | 'deciding' | 'refused' | 'accepted' | 'shown';

export function changeState(item: Tracked, change: RelationChange, relations: Relations): ChangeState {
	if (item.state !== 'stored') {
		return item.state;
	}
	switch (item.outcome.state) {
		case 'waiting':
			return 'deciding';
		case 'refused':
			return 'refused';
		case 'recorded':
			return holds(relations, change.kind, change.other) !== change.remove ? 'shown' : 'accepted';
	}
}

/** Whether a state is before the worker's decision: another change of the same relation waits for it. */
export function undecided(state: ChangeState): boolean {
	return state === 'sending' || state === 'deciding';
}

/** Whether a state is still on its way to being shown or refused. */
export function inFlight(state: ChangeState): boolean {
	return state === 'sending' || state === 'deciding' || state === 'accepted';
}

/** Finds the tasks a picker's text names, those in taken left out. */
export type TaskSearch = (query: string, taken: string[]) => Promise<RelationTask[]>;

/**
 * A picker's search: every project's recent tasks by title or id, read
 * once, and the task of a typed id the recent ones lack. A failed read is
 * tried again at the next search.
 */
export function taskSearch(loadTasks: () => Promise<RelationTask[]>, loadTask: (id: string) => Promise<RelationTask | null>): TaskSearch {
	let tasks: Promise<RelationTask[]> | undefined;
	return async (query, taken) => {
		tasks ??= loadTasks();
		let all: RelationTask[];
		try {
			all = await tasks;
		} catch (e) {
			tasks = undefined;
			throw e;
		}
		const found = matchTasks(all, query, taken);
		const id = typedId(query);
		if (id !== null && !taken.includes(id) && !found.some((t) => t.id === id)) {
			const task = await loadTask(id);
			if (task) {
				found.unshift(task);
			}
		}
		return found.slice(0, PICKER_ROWS);
	};
}

/** How often a page reads again while a relation it sent is not shown yet. */
export const RELATION_POLL_MS = 5_000;
/** How long it keeps reading: past it, the relation shows at the next visit. */
export const RELATION_POLL_LIMIT_MS = 5 * 60_000;
