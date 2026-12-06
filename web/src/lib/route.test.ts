import { describe, expect, it } from 'vitest';
import { routeOf } from './route';

describe('routeOf', () => {
	it.each(['/', '/inbox', '/inbox/'])('shows the inbox at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'inbox' });
	});

	it.each([
		['/tasks/132', '132'],
		['/tasks/7/', '7']
	])('shows the task of %s', (path, id) => {
		expect(routeOf(path)).toEqual({ page: 'task', id });
	});

	it.each(['/tasks/', '/tasks/abc', '/tasks/1/x', '/board', '/inboxes'])('has no page at %s', (path) => {
		expect(routeOf(path)).toEqual({ page: 'not-found' });
	});
});
