// The global chat: the one task whose thread is the owner's conversation
// with the global Session (its page is /chat), and the Session's template,
// which Settings chooses when Gordon owns the Session.
import { graphql, type Fetch } from './api';

/** The global chat's page. */
export const CHAT_HREF = '/chat';

/** How often the chat's header reads the Session again while it is switching templates. */
export const SWITCH_POLL_MS = 5_000;

/** A Session template the global chat may run. */
export interface GlobalChatTemplate {
	/** What setGlobalChatTemplate takes. */
	name: string;
	/** The agent variant the Session runs. */
	variant: string;
	/** The variant's model, from routing. */
	model: string;
}

/** The global chat's Session, when Gordon creates it from a template. */
export interface GlobalChatSession {
	/** The templates Settings offers, in the configuration's order. */
	templates: GlobalChatTemplate[];
	chosen: GlobalChatTemplate;
	/** The template Gordon last saw running; null before it saw one. */
	running: GlobalChatTemplate | null;
	/** True while the Session does not run the chosen template yet. */
	switching: boolean;
	/** When the choice was last made; null while it was never made. */
	updatedAt: string | null;
}

export interface GlobalChat {
	/** The global chat task's Gordon id. */
	id: string;
	/** Null when the Session is deployed with Kelos: no template is chosen here. */
	session: GlobalChatSession | null;
}

const TEMPLATE_FIELDS = 'name variant model';
const CHAT_FIELDS = `id
    session {
      templates { ${TEMPLATE_FIELDS} }
      chosen { ${TEMPLATE_FIELDS} }
      running { ${TEMPLATE_FIELDS} }
      switching
      updatedAt
    }`;

export const GLOBAL_CHAT_QUERY = `query GlobalChat {
  globalChat {
    ${CHAT_FIELDS}
  }
}`;

export const SET_TEMPLATE_MUTATION = `mutation SetGlobalChatTemplate($template: String!) {
  setGlobalChatTemplate(template: $template) {
    ${CHAT_FIELDS}
  }
}`;

/** What the chat page, its header and Settings read and send. */
export interface GlobalChatApi {
	load(): Promise<GlobalChat>;
	/** Chooses the Session's template by name; answers the chat as Gordon then holds it. */
	setTemplate(template: string): Promise<GlobalChat>;
}

export function globalChatApi(fetchFn: Fetch): GlobalChatApi {
	return {
		load: async () => (await graphql<{ globalChat: GlobalChat }>(fetchFn, GLOBAL_CHAT_QUERY)).globalChat,
		setTemplate: async (template) =>
			(await graphql<{ setGlobalChatTemplate: GlobalChat }>(fetchFn, SET_TEMPLATE_MUTATION, { template }))
				.setGlobalChatTemplate
	};
}

/** A template as the chat's header names it: its variant, then its model. */
export function templateLabel(t: GlobalChatTemplate): string {
	return `${t.variant} · ${t.model}`;
}

/** What the chat's header says of the Session: the model running, and the one it is switching to. */
export interface ModelLine {
	/** The template running; null before Gordon saw one. */
	running: GlobalChatTemplate | null;
	/** The template chosen while the Session does not run it yet; null otherwise. */
	switchingTo: GlobalChatTemplate | null;
}

export function modelLine(session: GlobalChatSession): ModelLine {
	return { running: session.running, switchingTo: session.switching ? session.chosen : null };
}
