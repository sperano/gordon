// The app's pages, by path. The web mode answers every extension-less path
// with the app, so a link is a plain href and a reload lands on the same
// page.

export type Route =
	| { page: 'inbox' }
	| { page: 'task'; id: string }
	| { page: 'graph'; id: string }
	| { page: 'history'; id: string }
	| { page: 'cost'; id: string }
	| { page: 'vikunja'; vikunjaId: number }
	| { page: 'board'; project: string | null }
	| { page: 'not-found' };

const TASK_PATH = /^\/tasks\/(\d+)\/?$/;
/** A parent task's page: its subtasks' graph and their last messages. */
const GRAPH_PATH = /^\/tasks\/(\d+)\/graph\/?$/;
/** A task's history: its transcript and runs on one time axis. */
const HISTORY_PATH = /^\/tasks\/(\d+)\/history\/?$/;
/** A task's cost: what its runs' runners reported. */
const COST_PATH = /^\/tasks\/(\d+)\/cost\/?$/;
/** An old Vikunja task link: /vikunja/tasks/{id}, a positive integer. */
const VIKUNJA_PATH = /^\/vikunja\/tasks\/([1-9]\d*)\/?$/;
/** /board is every project's board, /board/{project} one project's. */
const BOARD_PATH = /^\/board(?:\/([^/]+))?\/?$/;

/** The page pathname shows: the inbox at / and /inbox, a task at
 * /tasks/{id}, its parent page at /tasks/{id}/graph, its history at
 * /tasks/{id}/history, its cost at /tasks/{id}/cost, an old Vikunja link at /vikunja/tasks/{id}, a board at /board and /board/{project}. */
export function routeOf(pathname: string): Route {
	if (pathname === '/' || pathname === '/inbox' || pathname === '/inbox/') {
		return { page: 'inbox' };
	}
	const task = TASK_PATH.exec(pathname);
	if (task) {
		return { page: 'task', id: task[1] };
	}
	const graph = GRAPH_PATH.exec(pathname);
	if (graph) {
		return { page: 'graph', id: graph[1] };
	}
	const history = HISTORY_PATH.exec(pathname);
	if (history) {
		return { page: 'history', id: history[1] };
	}
	const cost = COST_PATH.exec(pathname);
	if (cost) {
		return { page: 'cost', id: cost[1] };
	}
	const vikunja = VIKUNJA_PATH.exec(pathname);
	if (vikunja && Number.isSafeInteger(Number(vikunja[1]))) {
		return { page: 'vikunja', vikunjaId: Number(vikunja[1]) };
	}
	const board = BOARD_PATH.exec(pathname);
	if (board) {
		const project = board[1] === undefined ? null : decodeSegment(board[1]);
		if (project !== '') {
			return { page: 'board', project };
		}
	}
	return { page: 'not-found' };
}

/** A path segment decoded; '' when it does not decode. */
function decodeSegment(segment: string): string {
	try {
		return decodeURIComponent(segment);
	} catch {
		return '';
	}
}
