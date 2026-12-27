import { describe, expect, it } from 'vitest';
import { withoutHiddenNotices } from './hiddennotices';
import { entry } from './thread.fixture';

const proposed = entry(1, {
	source: 'gordon',
	kind: 'notice',
	author: 'gordon',
	detail: 'subtasks-proposed',
	body: 'SUBTASKS PROPOSED: AGENT `claude` PROPOSES 1 SUBTASK THAT WAITS FOR YOUR GO.'
});

describe('withoutHiddenNotices', () => {
	it('hides the subtasks-proposed notice', () => {
		expect(withoutHiddenNotices([proposed])).toEqual([]);
	});

	it('keeps the entries around it, in order', () => {
		const before = entry(2, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'start' });
		const after = entry(3, { source: 'vikunja', kind: 'owner_message', detail: '' });
		expect(withoutHiddenNotices([before, proposed, after])).toEqual([before, after]);
	});

	it('shows the tasks-proposed notice', () => {
		const tasks = { ...proposed, detail: 'tasks-proposed' };
		expect(withoutHiddenNotices([tasks])).toEqual([tasks]);
	});

	it('shows the subtasks-settled notice', () => {
		const settled = { ...proposed, detail: 'subtasks-settled' };
		expect(withoutHiddenNotices([settled])).toEqual([settled]);
	});

	it('shows a message that is not a notice but carries the detail', () => {
		const reply = { ...proposed, kind: 'agent_reply' };
		expect(withoutHiddenNotices([reply])).toEqual([reply]);
	});

	it('shows a notice of the kind from another source', () => {
		const imported = { ...proposed, source: 'vikunja' };
		expect(withoutHiddenNotices([imported])).toEqual([imported]);
	});
});
