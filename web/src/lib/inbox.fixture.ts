// An inbox task for the tests: every field set, overridable.
import type { InboxTask } from './inbox';

export function task(over: Partial<InboxTask> = {}): InboxTask {
	return {
		id: '1',
		project: 'gordon',
		title: 'A task',
		status: 'WAITING_ON_YOU',
		mode: 'DO',
		agent: null,
		effort: null,
		local: false,
		manualSteps: false,
		origin: null,
		planAwaitingApproval: false,
		updatedAt: '2026-12-06T11:00:00Z',
		...over
	};
}
