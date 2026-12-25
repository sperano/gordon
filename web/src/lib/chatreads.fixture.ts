// An unread chat for the tests: every field set, overridable.
import type { UnreadChat } from './chatreads';

export function unreadChat(over: Partial<UnreadChat> = {}): UnreadChat {
	return {
		task: '40',
		kind: 'PROJECT_CHAT',
		project: 'sillage',
		title: 'sillage chat',
		unread: 2,
		lastReplyAt: '2026-12-06T11:30:00Z',
		...over
	};
}
