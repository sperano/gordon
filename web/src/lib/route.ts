// The app's pages, by path. The web mode answers every extension-less path
// with the app, so a link is a plain href and a reload lands on the same
// page.

export type Route = { page: 'inbox' } | { page: 'task'; id: string } | { page: 'not-found' };

const TASK_PATH = /^\/tasks\/(\d+)\/?$/;

/** The page pathname shows: the inbox at / and /inbox. */
export function routeOf(pathname: string): Route {
	if (pathname === '/' || pathname === '/inbox' || pathname === '/inbox/') {
		return { page: 'inbox' };
	}
	const task = TASK_PATH.exec(pathname);
	if (task) {
		return { page: 'task', id: task[1] };
	}
	return { page: 'not-found' };
}
