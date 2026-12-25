// The chats' unread answers: the inbox lists a chat whose agent replied
// past the owner's read mark (unreadChats), and the chat's page moves
// the mark to its last entry while the tab is visible (markChatRead).
import { graphql, type Fetch } from './api';
import { chatHref } from './projectchat';

export const MARK_CHAT_READ = `mutation MarkChatRead($task: ID!, $upTo: ID!) {
  markChatRead(task: $task, upTo: $upTo)
}`;

/** The unreadChats fields the inbox reads. */
export const UNREAD_CHAT_FIELDS = 'task kind project title unread lastReplyAt';

/** A chat with replies the owner has not read. */
export interface UnreadChat {
	/** The chat task's Gordon id. */
	task: string;
	kind: 'GLOBAL_CHAT' | 'PROJECT_CHAT';
	/** The project whose chat it is; null for the global chat. */
	project: string | null;
	title: string;
	/** How many agent replies are unread. */
	unread: number;
	lastReplyAt: string;
}

/** Marks a chat task's replies read up to its entry upTo. */
export type MarkChatRead = (task: string, upTo: string) => Promise<boolean>;

/** markChatRead bound to fetchFn. */
export function markChatReadApi(fetchFn: Fetch): MarkChatRead {
	return async (task, upTo) =>
		(await graphql<{ markChatRead: boolean }>(fetchFn, MARK_CHAT_READ, { task, upTo })).markChatRead;
}

/** The page of an unread chat: /chat, or /chat/{project}. */
export function unreadChatHref(chat: Pick<UnreadChat, 'project'>): string {
	return chatHref(chat.project);
}

/** How the inbox counts a chat's unread replies. */
export function unreadLabel(n: number): string {
	return n === 1 ? '1 new answer' : `${n} new answers`;
}

/** The highest stored entry id among entries, 0 for none: a stored
 * entry's id is a positive integer, an entry not stored yet has none. */
export function latestEntryId(entries: { id: string }[]): number {
	return entries.reduce((top, e) => {
		const id = Number(e.id);
		return Number.isSafeInteger(id) && id > top ? id : top;
	}, 0);
}

/** What visibility the marker reads: the document by default. */
export interface Visibility {
	readonly visibilityState: DocumentVisibilityState;
	addEventListener(type: 'visibilitychange', listener: () => void): void;
	removeEventListener(type: 'visibilitychange', listener: () => void): void;
}

/** Moves a chat's read mark to the last entry its page shows, only
 * while the tab is visible (a reply that arrives in a hidden tab is not
 * read until the tab is shown), each entry at most once: a failed mark
 * is sent again with the next entries or the next showing. */
export class ChatReadMarker {
	#mark: MarkChatRead;
	#doc: Visibility;
	/** The latest entry seen per chat, and the one marked. */
	#seen = new Map<string, number>();
	#marked = new Map<string, number>();

	constructor(mark: MarkChatRead, doc: Visibility = document) {
		this.#mark = mark;
		this.#doc = doc;
	}

	/** Notes the entries the chat task's page shows, and marks them. */
	seen(task: string, entries: { id: string }[]): void {
		this.#seen.set(task, latestEntryId(entries));
		this.#flush(task);
	}

	/** Marks again when the tab is shown; answers the detach. */
	attach(): () => void {
		const onVisible = () => {
			for (const task of this.#seen.keys()) {
				this.#flush(task);
			}
		};
		this.#doc.addEventListener('visibilitychange', onVisible);
		return () => this.#doc.removeEventListener('visibilitychange', onVisible);
	}

	#flush(task: string): void {
		const upTo = this.#seen.get(task) ?? 0;
		const marked = this.#marked.get(task) ?? 0;
		if (this.#doc.visibilityState === 'hidden' || upTo <= marked) {
			return;
		}
		this.#marked.set(task, upTo);
		this.#mark(task, String(upTo)).catch(() => {
			if (this.#marked.get(task) === upTo) {
				this.#marked.set(task, marked);
			}
		});
	}
}
