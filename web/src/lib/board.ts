// The board page's data: one project's tasks (every project's but the
// archived ones' without one) in a column per Gordon status, the agents'
// subtasks awaiting the owner's go in a column of their own, each task's
// parent for its color stripe, its agent pull requests for its links,
// and the two commands a drag sends.
import { graphql, type Fetch } from './api';
import type { PullRequest, TaskStatus, TaskSummary } from './thread';

export const BOARD_QUERY = `query Board($project: String) {
  board(project: $project) {
    project
    columns { status total tasks { ...BoardTask } }
    needsApproval { total tasks { ...BoardTask } }
    parents { task parent { id title } }
    pullRequests { task pullRequests { repository number url } }
  }
  projectList { name favorite archived color }
}
fragment BoardTask on TaskSummary {
  id project title status mode agent effort local manualSteps origin archived createdAt updatedAt priority awaitingApproval tags { name color }
}`;

export const START_MUTATION = `mutation Start($id: ID!, $key: String!) {
  startTask(id: $id, key: $key) { task command duplicate }
}`;

export const CLOSE_MUTATION = `mutation Close($id: ID!, $key: String!) {
  closeTask(id: $id, key: $key) { task command duplicate }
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

/** The board's agents' subtasks awaiting the owner's go, whatever their
 * status: out of their status's column. */
export interface BoardLane {
	/** Every task of the lane; tasks holds the most recent of them. */
	total: number;
	tasks: TaskSummary[];
}

export type BoardParentTask = Pick<TaskSummary, 'id' | 'title'>;

export interface Board {
	project: string | null;
	columns: BoardColumn[];
	needsApproval: BoardLane;
	parents: { task: string; parent: BoardParentTask }[];
	/** The tasks' agent pull requests: an entry per task with any, each
	 * task's highest number first. */
	pullRequests: { task: string; pullRequests: PullRequest[] }[];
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

/** A command a drag sends. */
export type BoardCommand = 'start' | 'close';

export interface CommandReceipt {
	task: string;
	command: BoardCommand;
	duplicate: boolean;
}

/** Sends command on task id under the idempotency key: the worker
 * decides it from the fresh task. */
export async function sendCommand(fetchFn: Fetch, command: BoardCommand, id: string, key: string): Promise<CommandReceipt> {
	if (command === 'start') {
		return (await graphql<{ startTask: CommandReceipt }>(fetchFn, START_MUTATION, { id, key })).startTask;
	}
	return (await graphql<{ closeTask: CommandReceipt }>(fetchFn, CLOSE_MUTATION, { id, key })).closeTask;
}

/** The statuses whose tasks are closed: nothing starts or closes them
 * from the board. */
const CLOSED: TaskStatus[] = ['DONE', 'WONT_DO'];

/** The command dropping a task of status from on column to sends: a
 * start on running, a close on done, for an open task not already
 * there; null anywhere else (no other column takes a drop). */
export function dropCommand(from: TaskStatus, to: TaskStatus): BoardCommand | null {
	if (CLOSED.includes(from) || from === to) {
		return null;
	}
	if (to === 'RUNNING') {
		return 'start';
	}
	if (to === 'DONE') {
		return 'close';
	}
	return null;
}

/** Whether task can be dragged: an open one that is neither archived
 * (read-only) nor awaiting the owner's go (approved on its page, it
 * starts in its turn). */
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

/** The board page of project (every project's for null). */
export function boardHref(project: string | null): string {
	return project === null ? '/board' : `/board/${encodeURIComponent(project)}`;
}

/** What the page says once a command is stored. */
export function commandMessage(command: BoardCommand, task: Pick<TaskSummary, 'title'>, duplicate: boolean): string {
	const verb = command === 'start' ? 'Start' : 'Close';
	return duplicate ? `${verb} of “${task.title}” was already sent.` : `${verb} of “${task.title}” sent.`;
}

/** Every task of the board: the sum of its columns' and its lane's totals. */
export function taskCount(b: Board): number {
	return b.columns.reduce((n, c) => n + c.total, b.needsApproval.total);
}

/** The status of task id on the board; undefined when no column holds it
 * (one awaiting approval included). */
export function statusOf(b: Board, id: string): TaskStatus | undefined {
	return (
		b.needsApproval.tasks.find((t) => t.id === id)?.status ??
		b.columns.find((c) => c.tasks.some((t) => t.id === id))?.status
	);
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
