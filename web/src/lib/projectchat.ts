// A project's chat: the one task of a project whose thread is the
// owner's conversation with the project's ask Session, about no task in
// particular (its page is /chat/{project}). Gordon creates it on its
// first open.
import { graphql, type Fetch } from './api';
import { CHAT_HREF } from './globalchat';

/** A project's chat page; the global chat's for null. */
export function chatHref(project: string | null): string {
	return project === null ? CHAT_HREF : `${CHAT_HREF}/${encodeURIComponent(project)}`;
}

export interface ProjectChat {
	/** The chat task's Gordon id. */
	id: string;
	project: string;
	/** The name of the project's ask Session, which answers it. */
	session: string;
	/** The agent variant the Session runs. */
	variant: string;
}

export const CHAT_PROJECTS_QUERY = `query ChatProjects {
  chatProjects
}`;

export const OPEN_PROJECT_CHAT_MUTATION = `mutation OpenProjectChat($project: String!) {
  openProjectChat(project: $project) {
    id
    project
    session
    variant
  }
}`;

/** What the chat page and a project chat's header read. */
export interface ProjectChatApi {
	/** The projects that have a chat (an ask Session), in the configuration's order. */
	projects(): Promise<string[]>;
	/** The project's chat, created on its first open. */
	open(project: string): Promise<ProjectChat>;
}

/**
 * The web API's project chats. Each answer is kept for the API's life,
 * so the shell, the chat page and its header, which all read them, send
 * each request once; a failed one is forgotten, so the next call sends
 * it again.
 */
export function projectChatApi(fetchFn: Fetch): ProjectChatApi {
	let projects: Promise<string[]> | undefined;
	const opened = new Map<string, Promise<ProjectChat>>();
	return {
		projects: () => {
			projects ??= remembered(
				graphql<{ chatProjects: string[] }>(fetchFn, CHAT_PROJECTS_QUERY).then((d) => d.chatProjects),
				() => (projects = undefined)
			);
			return projects;
		},
		open: (project) => {
			let chat = opened.get(project);
			if (!chat) {
				chat = remembered(
					graphql<{ openProjectChat: ProjectChat }>(fetchFn, OPEN_PROJECT_CHAT_MUTATION, { project }).then(
						(d) => d.openProjectChat
					),
					() => opened.delete(project)
				);
				opened.set(project, chat);
			}
			return chat;
		}
	};
}

/** p, calling forget once it fails. */
function remembered<T>(p: Promise<T>, forget: () => void): Promise<T> {
	p.catch(forget);
	return p;
}
