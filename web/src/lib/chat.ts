// The owner's one global conversation: a snapshot read while its window is
// open, and an idempotent message handed to its always-running Session.
import { ApiError, type Fetch } from './api';

export const CHAT_PATH = '/v2/chat';
export const CHAT_POLL_MS = 2_000;
export const CHAT_READ_TIMEOUT_MS = 5_000;

export type ChatRole = 'owner' | 'assistant';

export interface ChatEntry {
	id: number;
	role: ChatRole;
	author?: string;
	body: string;
	at: string;
}

export interface ChatPage {
	entries: ChatEntry[];
	next?: number;
}

export interface ChatApi {
	load: () => Promise<ChatPage>;
	send: (key: string, text: string) => Promise<void>;
}

/** Reads an error answer's message, or the status when it has none. */
async function failure(res: Response): Promise<string> {
	try {
		const answer = (await res.json()) as { error?: string };
		if (answer.error) {
			return answer.error;
		}
	} catch {
		// A non-JSON refusal is named by its status below.
	}
	return `HTTP ${res.status}`;
}

export function chatApi(fetchFn: Fetch): ChatApi {
	return {
		load: async () => {
			let res: Response;
			const controller = new AbortController();
			const timeout = setTimeout(() => controller.abort(), CHAT_READ_TIMEOUT_MS);
			try {
				res = await fetchFn(CHAT_PATH, {
					method: 'GET',
					headers: { Accept: 'application/json' },
					signal: controller.signal
				});
			} catch {
				throw new ApiError('Gordon is unreachable');
			} finally {
				clearTimeout(timeout);
			}
			if (!res.ok) {
				throw new ApiError(await failure(res));
			}
			try {
				return (await res.json()) as ChatPage;
			} catch {
				throw new ApiError('the answer is unreadable');
			}
		},
		send: async (key, text) => {
			let res: Response;
			try {
				res = await fetchFn(CHAT_PATH, {
					method: 'POST',
					headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'Idempotency-Key': key },
					body: JSON.stringify({ text })
				});
			} catch {
				throw new ApiError('Gordon is unreachable');
			}
			if (!res.ok) {
				throw new ApiError(await failure(res));
			}
		}
	};
}
