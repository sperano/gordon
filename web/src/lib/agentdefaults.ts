// The default agents of the settings page: the global implementation,
// chat and planning agents, and a project's chat and planning agents,
// each naming the agent of one of its ask Sessions.

/** A project's chat and planning agents; each null follows the global one. */
export interface SessionAgents {
	chat: string | null;
	plan: string | null;
}

/** The global default agents; each null for none. */
export interface AgentDefaults {
	/** The agent a new task takes in a project without settings, and the
	 * one a new project's settings are seeded with. */
	implementation: string | null;
	/** The agent answering asks and the project chat, where a Session of
	 * the project runs it. */
	chat: string | null;
	/** The agent answering plan-now and ask-first, as chat. */
	plan: string | null;
}

/** One of a project's ask Sessions and the agent it runs. */
export interface AskSessionChoice {
	session: string;
	agent: string;
}

/** Which of the two Session agents a control sets. */
export type SessionAgentKey = keyof SessionAgents;

/** The Session that answers for the levels, tried in order (the
 * project's, then the global one): the first a Session runs, else the
 * ask Session (the first); null without one. As Gordon picks it. */
export function answeringSession(levels: (string | null)[], sessions: AskSessionChoice[]): AskSessionChoice | null {
	for (const agent of levels) {
		const s = sessions.find((x) => x.agent === agent);
		if (s) {
			return s;
		}
	}
	return sessions[0] ?? null;
}

/** The label of a project's choice to follow the global agent: what it
 * answers with, and why when the global agent runs no Session here. */
export function inheritLabel(global: string | null, sessions: AskSessionChoice[]): string {
	const ask = sessions[0];
	if (!ask) {
		return 'Global setting';
	}
	if (global === null) {
		return `Global setting (none: ${ask.agent}, the ask Session)`;
	}
	if (sessions.some((s) => s.agent === global)) {
		return `Global setting (${global})`;
	}
	return `Global setting (${global} has no Session here: ${ask.agent}, the ask Session)`;
}

/** The agents a project's chat or planning select offers: its Sessions'
 * agents, and the stored one when no Session runs it any more, so the
 * form shows what is set. */
export function sessionAgentNames(stored: string | null, sessions: AskSessionChoice[]): string[] {
	const names = sessions.map((s) => s.agent);
	return stored === null || names.includes(stored) ? names : [stored, ...names];
}

/** A project's chat or planning option label: the agent and its
 * Session; one no Session runs says so. */
export function sessionAgentLabel(agent: string, sessions: AskSessionChoice[]): string {
	const s = sessions.find((x) => x.agent === agent);
	return s ? `${agent} (${s.session})` : `${agent} (no Session runs it)`;
}

/** Why a project's stored chat or planning agent cannot be saved; null
 * when a Session of the project runs it, or it follows the global one. */
export function sessionAgentProblem(agent: string | null, sessions: AskSessionChoice[]): string | null {
	if (agent === null || sessions.some((s) => s.agent === agent)) {
		return null;
	}
	return `No Session of this project runs ${agent}: pick another.`;
}

/** The agents a global default select offers: the configured ones, and
 * the stored one when the configuration no longer has it. */
export function globalAgentNames(stored: string | null, agents: string[]): string[] {
	return stored === null || agents.includes(stored) ? agents : [stored, ...agents];
}

/** A global default's option label; one the configuration no longer has
 * says so. */
export function globalAgentLabel(agent: string, agents: string[]): string {
	return agents.includes(agent) ? agent : `${agent} (no longer configured)`;
}
