// The app's pages, by path. The web mode answers every extension-less path
// with the app, so a link is a plain href and a reload lands on the same
// page.

export type Route =
	| { page: 'inbox' }
	| { page: 'task'; id: string }
	| { page: 'graph'; id: string }
	| { page: 'history'; id: string }
	| { page: 'cost'; id: string }
	| { page: 'board'; project: string | null }
	| { page: 'list'; project: string | null }
	| { page: 'new' }
	| { page: 'settings'; project: string | null }
	| { page: 'new-project' }
	| { page: 'builds' }
	| { page: 'pods' }
	| { page: 'search' }
	| { page: 'help' }
	| { page: 'chat'; project: string | null }
	| { page: 'not-found' };

const TASK_PATH = /^\/tasks\/(\d+)\/?$/;
/** A parent task's page: its subtasks' graph and their last messages. */
const GRAPH_PATH = /^\/tasks\/(\d+)\/graph\/?$/;
/** A task's history: its transcript and runs on one time axis. */
const HISTORY_PATH = /^\/tasks\/(\d+)\/history\/?$/;
/** A task's cost: what its runs' runners reported. */
const COST_PATH = /^\/tasks\/(\d+)\/cost\/?$/;
/** /board is every project's board, /board/{project} one project's. */
const BOARD_PATH = /^\/board(?:\/([^/]+))?\/?$/;
/** /list is every project's task list, /list/{project} one project's. */
const LIST_PATH = /^\/list(?:\/([^/]+))?\/?$/;
/** /settings is the first configured project's settings, /settings/{project} one project's. */
const SETTINGS_PATH = /^\/settings(?:\/([^/]+))?\/?$/;
/** /chat is the global chat, /chat/{project} one project's chat. */
const CHAT_PATH = /^\/chat(?:\/([^/]+))?\/?$/;

/** The page pathname shows: the inbox at / and /inbox, a task at
 * /tasks/{id}, its parent page at /tasks/{id}/graph, its history at
 * /tasks/{id}/history, its cost at /tasks/{id}/cost, a board at /board
 * and /board/{project}, a task
 * list at /list and /list/{project}, the
 * new-task form at /new, a project's settings at /settings and
 * /settings/{project}, the new-project form at /projects/new, Gordon's
 * image builds at /builds, the agents' pods at /pods, the task search at /search (its query in the
 * address's search part, search.ts queryOf), the help page at /help, the global chat at /chat and a
 * project's chat at /chat/{project}. */
export function routeOf(pathname: string): Route {
	if (pathname === '/' || pathname === '/inbox' || pathname === '/inbox/') {
		return { page: 'inbox' };
	}
	if (pathname === '/new' || pathname === '/new/') {
		return { page: 'new' };
	}
	if (pathname === '/builds' || pathname === '/builds/') {
		return { page: 'builds' };
	}
	if (pathname === '/pods' || pathname === '/pods/') {
		return { page: 'pods' };
	}
	if (pathname === '/search' || pathname === '/search/') {
		return { page: 'search' };
	}
	if (pathname === '/help' || pathname === '/help/') {
		return { page: 'help' };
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
	const board = BOARD_PATH.exec(pathname);
	if (board) {
		const project = board[1] === undefined ? null : decodeSegment(board[1]);
		if (project !== '') {
			return { page: 'board', project };
		}
	}
	const list = LIST_PATH.exec(pathname);
	if (list) {
		const project = list[1] === undefined ? null : decodeSegment(list[1]);
		if (project !== '') {
			return { page: 'list', project };
		}
	}
	const chat = CHAT_PATH.exec(pathname);
	if (chat) {
		const project = chat[1] === undefined ? null : decodeSegment(chat[1]);
		if (project !== '') {
			return { page: 'chat', project };
		}
	}
	if (pathname === '/projects/new' || pathname === '/projects/new/') {
		return { page: 'new-project' };
	}
	const settings = SETTINGS_PATH.exec(pathname);
	if (settings) {
		const project = settings[1] === undefined ? null : decodeSegment(settings[1]);
		if (project !== '') {
			return { page: 'settings', project };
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

/** The route pattern of route a page view is counted under (the server's
 * internal/pageview/routes.json): its page with neither a task id nor a
 * project name, such as /tasks/:id/graph; null for a path the app has no
 * page for, which is not counted. */
export function patternOf(route: Route): string | null {
	switch (route.page) {
		case 'inbox':
			return '/inbox';
		case 'task':
			return '/tasks/:id';
		case 'graph':
		case 'history':
		case 'cost':
			return `/tasks/:id/${route.page}`;
		case 'board':
		case 'list':
		case 'settings':
		case 'chat':
			return route.project === null ? `/${route.page}` : `/${route.page}/:project`;
		case 'new':
			return '/new';
		case 'new-project':
			return '/projects/new';
		case 'builds':
		case 'pods':
		case 'search':
		case 'help':
			return `/${route.page}`;
		case 'not-found':
			return null;
	}
}
