// The global chat as the web API answers it, for tests.
import type { GlobalChat, GlobalChatSession, GlobalChatTemplate } from './globalchat';

export const CLAUDE: GlobalChatTemplate = { name: 'claude', variant: 'claude-opus', model: 'claude-opus-5-5[1m]' };
export const CODEX: GlobalChatTemplate = { name: 'codex', variant: 'gpt-sol', model: 'gpt-5.5-codex' };

/** A Session running claude, chosen and settled, with codex offered too. */
export function session(over: Partial<GlobalChatSession> = {}): GlobalChatSession {
	return { templates: [CLAUDE, CODEX], chosen: CLAUDE, running: CLAUDE, switching: false, updatedAt: null, ...over };
}

export function globalChat(over: Partial<GlobalChat> = {}): GlobalChat {
	return { id: '1000004', session: session(), ...over };
}
