// The app's pages, by path. The web mode answers every extension-less path
// with the app, so a link is a plain href and a reload lands on the same
// page.

export type Route =
	| { page: 'inbox' }
	| { page: 'task'; id: string }
	| { page: 'graph'; id: string }
	| { page: 'board'; project: string | null }
	| { page: 'not-found' };

const TASK_PATH = /^\/tasks\/(\d+)\/?$/;
/** A parent task's page: its subtasks' graph and their last messages. */
const GRAPH_PATH = /^\/tasks\/(\d+)\/graph\/?$/;
/** /board is every project's board, /board/{project} one project's. */
const BOARD_PATH = /^\/board(?:\/([^/]+))?\/?$/;

/** The page pathname shows: the inbox at / and /inbox, a task at
 * /tasks/{id}, its parent page at /tasks/{id}/graph, a board at /board and /board/{project}. */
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
