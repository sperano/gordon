// The board page's data: one project's tasks (every project's but the
// archived ones' without one) in a column per Gordon status, the tasks
// awaiting the owner's go (agents' subtasks and unapproved plans), those
// whose plan is being drafted and those waiting on another task each in a
// lane of their own, each task's
// parent for its color stripe, its agent pull requests for its links, its
// planning badge and its exact wait reason, and the commands a card's
// direct action or a drag sends.
import { graphql, type Fetch } from './api';
import { PLAN_NOW_MUTATION, type Receipt } from './commands';
import { DONT_START } from './boardaction';
import { DISPATCH } from './inbox';
import type { PlanningActivity } from './planning';
import type { PullRequest, TaskStatus, TaskSummary } from './thread';

export const BOARD_QUERY = `query Board($project: String) {
  board(project: $project) {
    project
    columns { status total tasks { ...BoardTask } }
    needsApproval { total tasks { ...BoardTask } }
    planningLane { total tasks { ...BoardTask } }
    blocked { total tasks { ...BoardTask } }
    parents { task parent { id title } }
    pullRequests { task pullRequests { repository number url } }
    planning { task planning { state reason requestedAt updatedAt baseRevision } }
    queueBlockers { task blocker { id title } }
  }
  projectList { name favorite archived color }
}
fragment BoardTask on TaskSummary {
  id project title status mode agent effort cores memory local manualSteps origin archived createdAt updatedAt priority awaitingApproval planAwaitingApproval snoozedUntil snoozedUntilUnblocked openBlockers autoMerge tags { name color }
}`;

export const START_MUTATION = `mutation Start($id: ID!, $key: String!) {
  startTask(id: $id, key: $key) { task command duplicate }
}`;

export const CANCEL_MUTATION = `mutation Cancel($id: ID!, $key: String!) {
  cancelTask(id: $id, key: $key) { task command duplicate }
}`;

/** How often the page reads the board again while it is visible. */
export const REFRESH_MS = 30_000;

/** How often the page reads the board while a change it made (a drop,
 * a new task) has not shown yet: the worker applies it after it is stored. */
export const FOLLOW_MS = 2_000;
/** How many such reads before the page leaves the change to its periodic read. */
export const FOLLOW_READS = 30;

export interface BoardColumn {
	status: TaskStatus;
	/** Every task of the status; tasks holds the most recent of them. */
	total: number;
	tasks: TaskSummary[];
}

/** Tasks of the board out of their status's column: those awaiting the
 * owner's go, those whose plan is being drafted, or those waiting on
 * another task. */
export interface BoardLane {
	/** Every task of the lane; tasks holds the most recent of them. */
	total: number;
	tasks: TaskSummary[];
}

export type BoardParentTask = Pick<TaskSummary, 'id' | 'title'>;

export interface Board {
	project: string | null;
	columns: BoardColumn[];
	/** The tasks awaiting the owner's go, whatever their status: agents'
	 * proposed subtasks and tasks whose plan waits. */
	needsApproval: BoardLane;
	/** The Backlog and Waiting on you tasks whose planning request is
	 * under way (waiting for the project Session, or planning), but those
	 * of needsApproval: out of their status's column, and out of blocked. */
	planningLane: BoardLane;
	/** The Queued tasks an open task blocks, or snoozed until none does,
	 * but those of needsApproval and planningLane: out of their status's
	 * column, as they start by themselves once their blockers are done (the
	 * board's "starts after blockers" lane). A blocked Backlog or Waiting on
	 * you task stays in its column: only the owner starts it. */
	blocked: BoardLane;
	parents: { task: string; parent: BoardParentTask }[];
	/** The tasks' agent pull requests: an entry per task with any, each
	 * task's highest number first. */
	pullRequests: { task: string; pullRequests: PullRequest[] }[];
	/** The planning activity of the Backlog and Waiting on you tasks that
	 * have one: the planning badge, never a claim that a pod is running. */
	planning: { task: string; planning: PlanningActivity }[];
	/** The open blocker of each Queued task, and of each Backlog or Waiting
	 * on you task an open task blocks, that has one: its exact wait reason. A Queued task with no entry here waits for an
	 * execution slot, not a prerequisite (Gordon records no capacity-hold
	 * reason). */
	queueBlockers: { task: string; blocker: BoardParentTask }[];
}

/** A project with tasks and the owner's marks on it. */
export interface ProjectEntry {
	name: string;
	favorite: boolean;
	archived: boolean;
	/** A named theme color or a lowercase #rrggbb; empty when none is assigned. */
	color: string;
}

export interface BoardPage {
	board: Board;
	/** Every project with tasks, for the project picker: the favorites
	 * first, then the others, the archived ones last. */
	projects: ProjectEntry[];
}

/** Reads project's board (every project's but the archived ones' for
 * null) and the projects. */
export async function loadBoard(fetchFn: Fetch, project: string | null): Promise<BoardPage> {
	const data = await graphql<{ board: Board; projectList: ProjectEntry[] }>(fetchFn, BOARD_QUERY, { project });
	return { board: data.board, projects: data.projectList };
}

export const FAVORITE_MUTATION = `mutation Favorite($project: String!, $on: Boolean!) {
  setProjectFavorite(project: $project, favorite: $on) { name favorite archived color }
}`;

export const ARCHIVE_MUTATION = `mutation Archive($project: String!, $on: Boolean!) {
  setProjectArchived(project: $project, archived: $on) { name favorite archived color }
}`;

/** A mark the owner sets on a project. */
export type ProjectMark = 'favorite' | 'archived';

/** Sets mark of project to on; answers the project's marks. */
export async function markProject(fetchFn: Fetch, mark: ProjectMark, project: string, on: boolean): Promise<ProjectEntry> {
	if (mark === 'favorite') {
		return (await graphql<{ setProjectFavorite: ProjectEntry }>(fetchFn, FAVORITE_MUTATION, { project, on }))
			.setProjectFavorite;
	}
	return (await graphql<{ setProjectArchived: ProjectEntry }>(fetchFn, ARCHIVE_MUTATION, { project, on }))
		.setProjectArchived;
}

/** What the button setting mark of entry to its opposite says. */
export function markLabel(mark: ProjectMark, entry: ProjectEntry): string {
	if (mark === 'favorite') {
		return entry.favorite ? 'Remove from favorites' : 'Add to favorites';
	}
	return entry.archived ? 'Unarchive project' : 'Archive project';
}

/** A command a card's own direct action sends: Dispatch (startTask),
 * Plan (planNow) and a queued card's Don't start (cancelTask) send at
 * once, with no confirmation of their own (a saved idea with no plan
 * under way has none to lose, and a queued start has no run yet). Every
 * other command (closing, cancelling a run, or starting a task that
 * might have an unapproved plan) goes through the task drawer instead,
 * which shows what it would do first. */
export type BoardCommand = 'start' | 'planNow' | 'cancel';

export interface CommandReceipt {
	task: string;
	command: string;
	duplicate: boolean;
}

/** Sends command on task id under the idempotency key: the worker
 * decides it from the fresh task. */
export async function sendCommand(fetchFn: Fetch, command: BoardCommand, id: string, key: string): Promise<CommandReceipt> {
	if (command === 'start') {
		return (await graphql<{ startTask: CommandReceipt }>(fetchFn, START_MUTATION, { id, key })).startTask;
	}
	if (command === 'cancel') {
		return (await graphql<{ cancelTask: CommandReceipt }>(fetchFn, CANCEL_MUTATION, { id, key })).cancelTask;
	}
	return (await graphql<{ planNow: Receipt }>(fetchFn, PLAN_NOW_MUTATION, { id, key, text: null })).planNow;
}

/** The statuses whose tasks are closed: nothing starts them from the
 * board, and a closed task is never dragged. */
const CLOSED: TaskStatus[] = ['DONE', 'WONT_DO'];

/** The command dropping a task of status from on the Running column
 * sends: a start, for an open task not already started; null to any
 * other column (no other column takes a drop) or for a task already
 * closed. Running never sends this at once: it opens the task drawer on
 * the resolved settings first (BoardPage's dropOnColumn). */
export function dropCommand(from: TaskStatus, to: TaskStatus): 'start' | null {
	return !CLOSED.includes(from) && from !== to && to === 'RUNNING' ? 'start' : null;
}

/** Whether task can be dragged: an open one that is neither archived
 * (read-only) nor awaiting the owner's go (approved on its page, it
 * starts in its turn). A card of the blocked lane or of Needs approval
 * never drags either (BoardCard's blocked and fixed). */
export function draggable(task: Pick<TaskSummary, 'status' | 'archived' | 'awaitingApproval'>): boolean {
	return !task.archived && !task.awaitingApproval && !CLOSED.includes(task.status);
}

/** How many parent stripe colors app.css has (--color-parent-1 to -N). */
export const PARENT_TONES = 6;

/** The stripe color (1 to PARENT_TONES) of a parent, from its Gordon id,
 * so its subtasks share one color on every load. */
export function parentTone(parentId: string): number {
	return Number(BigInt(parentId) % BigInt(PARENT_TONES)) + 1;
}

/** Each task's parent, by task id. */
export function parentsByTask(board: Board): Map<string, BoardParentTask> {
	return new Map(board.parents.map((p) => [p.task, p.parent]));
}

/** Each task's agent pull requests, by task id: none for a task the
 * board lists none for. */
export function pullRequestsByTask(board: Board): Map<string, PullRequest[]> {
	return new Map(board.pullRequests.map((p) => [p.task, p.pullRequests]));
}

/** Each task's planning activity, by task id: none for a task never
 * planned, or whose column the board does not ask planning for. */
export function planningByTask(board: Board): Map<string, PlanningActivity> {
	return new Map(board.planning.map((p) => [p.task, p.planning]));
}

/** Each Queued or blocked task's open blocker, by task id: none for a task waiting
 * for an execution slot instead of a prerequisite, or blocked by nothing. */
export function blockerByTask(board: Board): Map<string, BoardParentTask> {
	return new Map(board.queueBlockers.map((b) => [b.task, b.blocker]));
}

/** The board page of project (every project's for null). */
export function boardHref(project: string | null): string {
	return project === null ? '/board' : `/board/${encodeURIComponent(project)}`;
}

/** How the page's notice names each direct action. */
const COMMAND_VERBS: Record<BoardCommand, string> = { start: DISPATCH, planNow: 'Plan', cancel: DONT_START };

/** What the page says once a card's direct action is stored. */
export function commandMessage(command: BoardCommand, task: Pick<TaskSummary, 'title'>, duplicate: boolean): string {
	const verb = COMMAND_VERBS[command];
	return duplicate ? `${verb} of “${task.title}” was already sent.` : `${verb} of “${task.title}” sent.`;
}

/** Every task of the board: the sum of its columns' and its lanes' totals. */
export function taskCount(b: Board): number {
	return b.columns.reduce((n, c) => n + c.total, b.needsApproval.total + b.planningLane.total + b.blocked.total);
}

/** The tasks the board read, its lanes' first, then its columns'. */
export function boardTasks(b: Board): TaskSummary[] {
	return [...b.needsApproval.tasks, ...b.planningLane.tasks, ...b.blocked.tasks, ...b.columns.flatMap((c) => c.tasks)];
}

/** task id on the board, fresh as of this read; undefined when no column
 * or lane holds it (a column past its most recent tasks does not). */
export function taskById(b: Board, id: string): TaskSummary | undefined {
	return boardTasks(b).find((t) => t.id === id);
}

/** The status of task id on the board; undefined when no column or lane
 * holds it. */
export function statusOf(b: Board, id: string): TaskStatus | undefined {
	return taskById(b, id)?.status;
}

/** Whether a task created in project shows on the board of boardProject:
 * its own project's, or every project's (null) unless projects lists it
 * archived. */
export function boardShows(boardProject: string | null, project: string, projects: readonly ProjectEntry[]): boolean {
	if (boardProject === null) {
		return !projects.some((p) => p.name === project && p.archived);
	}
	return boardProject === project;
}

/** What the page says when setting mark of project to on failed. */
export function markFailure(mark: ProjectMark, project: string, on: boolean, why: string): string {
	if (mark === 'favorite') {
		return on ? `Could not add ${project} to the favorites: ${why}` : `Could not remove ${project} from the favorites: ${why}`;
	}
	return on ? `Could not archive ${project}: ${why}` : `Could not unarchive ${project}: ${why}`;
}
