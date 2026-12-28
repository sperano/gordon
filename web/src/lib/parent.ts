// The parent page's data: a task, its subtasks with their last message,
// the blocked-by edges between them, and the graph's layout. The page
// replaces the chain: edges are explicit, anything without one runs in
// parallel.
import { graphql, type Fetch } from './api';
import { isHtml, sanitize, withoutComments, type HtmlNode } from './html';
import { isMarkdownNotice, noticeLines } from './notice';
import { planAwaitsDecision } from './plan';
import { AGENT_SUBTASKS_FIELDS, type AgentSubtasks } from './subtasks';
import type { Entry, TaskStatus, TaskSummary } from './thread';
import { taskNumber } from './tasknumber';

export const PARENT_QUERY = `query Parent($id: ID!) {
  task(id: $id) {
    ${AGENT_SUBTASKS_FIELDS}
    plan { revision }
    planApproval { revision }
  }
  taskGraph(id: $id) {
    task { ...GraphTask }
    subtasks { ...GraphTask }
    edges { task blockedBy }
    lastMessages { task entry { id at source kind author reviewer detail ref body } }
    schedule { parallel slots { slots used } nodes { task state waitingOn overlapsWith } }
  }
}
fragment GraphTask on TaskSummary {
  id project title status mode agent effort local manualSteps archived createdAt updatedAt
}`;

/** How often the page reads the graph again while it is visible. */
export const REFRESH_MS = 30_000;

/** A blocked-by relation: task waits for blockedBy. */
export interface GraphEdge {
	task: string;
	blockedBy: string;
}

export interface TaskMessage {
	task: string;
	entry: Entry;
}

/** A subtask's state as the scheduler sees it from the ledger. */
export type ScheduleState = 'FINISHED' | 'IN_FLIGHT' | 'BLOCKED' | 'CYCLE' | 'READY' | 'PROPOSED';

export interface ScheduleNode {
	task: string;
	state: ScheduleState;
	waitingOn: string[];
	/** The subtasks whose open pull requests change some of the same files. */
	overlapsWith: string[];
}

/** A card's overlap mark: the other subtasks' numbers (taskNumber), null for none. */
export function overlapText(ids: string[], byId: Map<string, TaskSummary>): string | null {
	if (ids.length === 0) {
		return null;
	}
	const names = ids.map((id) => {
		const t = byId.get(id);
		return t ? taskNumber(t) : id;
	});
	return `Same files as ${names.join(', ')}`;
}

/** How the chain runs its subtasks, and its project's slots (0: unbounded). */
export interface ChainSchedule {
	parallel: boolean;
	slots: { slots: number; used: number };
	nodes: ScheduleNode[];
}

export interface TaskGraph {
	task: TaskSummary;
	subtasks: TaskSummary[];
	edges: GraphEdge[];
	lastMessages: TaskMessage[];
	schedule: ChainSchedule;
	/** The subtasks the task's agent created and the wake it waits for. */
	agentSubtasks?: AgentSubtasks;
	/** Whether the task's own plan revision waits for the owner's decision (planAwaitsDecision). */
	planPending?: boolean;
}

/** The task fields the parent query reads besides its graph. */
interface ParentTask {
	agentSubtasks: AgentSubtasks;
	plan: { revision: number } | null;
	planApproval: { revision: number } | null;
}

const SCHEDULE_LABELS: Record<ScheduleState, string> = {
	FINISHED: 'Finished',
	IN_FLIGHT: 'In flight',
	BLOCKED: 'Blocked',
	CYCLE: 'On a cycle',
	READY: 'Ready',
	PROPOSED: 'Proposed: waits for your go'
};

export function scheduleLabel(state: ScheduleState): string {
	return SCHEDULE_LABELS[state];
}

/** The header's line on how the subtasks run: one at a time, or side by
 * side within the project's slots. */
export function scheduleText(s: ChainSchedule): string {
	if (!s.parallel) {
		return 'One subtask at a time';
	}
	if (s.slots.slots === 0) {
		return `Side by side · ${s.slots.used} running, no slot limit`;
	}
	return `Side by side · ${s.slots.used} of ${s.slots.slots} slots in use`;
}

/** Reads task id's graph; null when there is no such task. */
export async function loadParent(fetchFn: Fetch, id: string): Promise<TaskGraph | null> {
	const data = await graphql<{ task: ParentTask | null; taskGraph: TaskGraph | null }>(
		fetchFn,
		PARENT_QUERY,
		{ id }
	);
	if (!data.taskGraph) {
		return null;
	}
	return {
		...data.taskGraph,
		agentSubtasks: data.task?.agentSubtasks,
		planPending: data.task ? planAwaitsDecision(data.task.plan, data.task.planApproval) : false
	};
}

/** The parent page of a task (the app's route; see route.ts). */
export function graphHref(id: string): string {
	return `/tasks/${encodeURIComponent(id)}/graph`;
}

/** The statuses of a finished task: an edge to one no longer holds back. */
const CLOSED: TaskStatus[] = ['DONE', 'WONT_DO'];

export function isClosed(status: TaskStatus): boolean {
	return CLOSED.includes(status);
}

/** Each task's blockers, by task id, in edge order. */
export function blockersOf(edges: GraphEdge[]): Map<string, string[]> {
	const out = new Map<string, string[]>();
	for (const e of edges) {
		out.set(e.task, [...(out.get(e.task) ?? []), e.blockedBy]);
	}
	return out;
}

/** How a node is drawn: running now, waiting on an open blocker, or
 * neither (free to start, or finished). */
export type NodeTone = 'running' | 'waiting' | 'idle';

export function nodeTone(task: TaskSummary, blockers: string[], byId: Map<string, TaskSummary>): NodeTone {
	if (task.status === 'RUNNING') {
		return 'running';
	}
	if (isClosed(task.status)) {
		return 'idle';
	}
	const open = blockers.some((b) => {
		const t = byId.get(b);
		return t !== undefined && !isClosed(t.status);
	});
	return open ? 'waiting' : 'idle';
}

/**
 * Each task's column in the graph: 0 for a task no other subtask blocks,
 * else one more than its furthest blocker's, so every edge points right.
 * A cycle (the tracker allows one) is cut where the walk meets it again:
 * that edge is drawn but does not push the column.
 */
export function columnsOf(tasks: TaskSummary[], edges: GraphEdge[]): Map<string, number> {
	const blockers = blockersOf(edges);
	const known = new Set(tasks.map((t) => t.id));
	const column = new Map<string, number>();
	const walking = new Set<string>();
	const visit = (id: string): number => {
		const done = column.get(id);
		if (done !== undefined) {
			return done;
		}
		walking.add(id);
		let c = 0;
		for (const b of blockers.get(id) ?? []) {
			if (known.has(b) && !walking.has(b)) {
				c = Math.max(c, visit(b) + 1);
			}
		}
		walking.delete(id);
		column.set(id, c);
		return c;
	};
	for (const t of tasks) {
		visit(t.id);
	}
	return column;
}

/** The graph's geometry, in CSS pixels. */
export const NODE_WIDTH = 240;
export const NODE_HEIGHT = 112;
export const COLUMN_GAP = 72;
export const ROW_GAP = 24;

export interface PlacedNode {
	task: TaskSummary;
	x: number;
	y: number;
}

export interface PlacedEdge extends GraphEdge {
	/** From the blocker's right side to the blocked task's left side. */
	x1: number;
	y1: number;
	x2: number;
	y2: number;
}

export interface GraphLayout {
	nodes: PlacedNode[];
	edges: PlacedEdge[];
	width: number;
	height: number;
}

/** The graph laid out in columns (columnsOf), each column's tasks in
 * the order given, top down. An edge to a task not in tasks is left out. */
export function layout(tasks: TaskSummary[], edges: GraphEdge[]): GraphLayout {
	const columns = columnsOf(tasks, edges);
	const rows = new Map<number, number>();
	const at = new Map<string, PlacedNode>();
	for (const task of tasks) {
		const c = columns.get(task.id) ?? 0;
		const r = rows.get(c) ?? 0;
		rows.set(c, r + 1);
		at.set(task.id, { task, x: c * (NODE_WIDTH + COLUMN_GAP), y: r * (NODE_HEIGHT + ROW_GAP) });
	}
	const placed: PlacedEdge[] = [];
	for (const e of edges) {
		const from = at.get(e.blockedBy);
		const to = at.get(e.task);
		if (from && to) {
			placed.push({ ...e, x1: from.x + NODE_WIDTH, y1: from.y + NODE_HEIGHT / 2, x2: to.x, y2: to.y + NODE_HEIGHT / 2 });
		}
	}
	const width = Math.max(0, ...[...columns.values()].map((c) => (c + 1) * (NODE_WIDTH + COLUMN_GAP) - COLUMN_GAP));
	const height = Math.max(0, ...[...rows.values()].map((n) => n * (NODE_HEIGHT + ROW_GAP) - ROW_GAP));
	return { nodes: [...at.values()], edges: placed, width, height };
}

/** What dropping task on blocker would mean: nothing (the same task), an
 * edge already there, one that closes a cycle, or a new edge. */
export type Proposal = 'self' | 'exists' | 'cycle' | 'new';

export function propose(task: string, blocker: string, edges: GraphEdge[]): Proposal {
	if (task === blocker) {
		return 'self';
	}
	if (edges.some((e) => e.task === task && e.blockedBy === blocker)) {
		return 'exists';
	}
	return waitsFor(blocker, task, blockersOf(edges)) ? 'cycle' : 'new';
}

/** Whether from waits for to, directly or through other tasks. */
function waitsFor(from: string, to: string, blockers: Map<string, string[]>): boolean {
	const seen = new Set<string>();
	const stack = [from];
	while (stack.length > 0) {
		const id = stack.pop()!;
		for (const b of blockers.get(id) ?? []) {
			if (b === to) {
				return true;
			}
			if (!seen.has(b)) {
				seen.add(b);
				stack.push(b);
			}
		}
	}
	return false;
}

/** The longest excerpt of a message a card shows, in characters. */
export const EXCERPT_CHARS = 200;

/** A message's text on one line, cut to EXCERPT_CHARS: HTML (isHtml)
 * reduced to its text, a Markdown notice to its plain text (noticeLines),
 * other Markdown as written but its HTML comments. */
export function excerpt(entry: Pick<Entry, 'source' | 'body'> & Partial<Pick<Entry, 'kind'>>): string {
	const raw = isMarkdownNotice(entry)
		? noticeLines(entry.body).join(' ')
		: isHtml(entry)
			? textOf(sanitize(entry.body))
			: withoutComments(entry.body);
	const text = raw.replace(/\s+/g, ' ').trim();
	const chars = [...text];
	return chars.length > EXCERPT_CHARS ? `${chars.slice(0, EXCERPT_CHARS - 1).join('').trimEnd()}…` : text;
}

/** The inline elements, whose text runs on with their neighbours'. */
const INLINE = new Set(['a', 'strong', 'b', 'em', 'i', 'u', 's', 'del', 'code']);

/** The text of nodes, block elements apart by a space (paragraphs,
 * items), inline ones as written. */
function textOf(nodes: HtmlNode[]): string {
	return nodes
		.map((n) => {
			if (n.type === 'text') return n.text;
			const inner = textOf(n.children);
			return INLINE.has(n.tag) ? inner : ` ${inner} `;
		})
		.join('');
}

/** The header's counts: subtasks, then each status present, in status order. */
export function childCounts(subtasks: TaskSummary[]): { status: TaskStatus; count: number }[] {
	const order: TaskStatus[] = [
		'RUNNING',
		'WAITING_ON_YOU',
		'READY_TO_MERGE',
		'REVIEW',
		'QUEUED',
		'BACKLOG',
		'DONE',
		'WONT_DO'
	];
	return order
		.map((status) => ({ status, count: subtasks.filter((t) => t.status === status).length }))
		.filter((c) => c.count > 0);
}
