import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { CHAT_PROJECTS_QUERY, chatHref, OPEN_PROJECT_CHAT_MUTATION, projectChatApi } from './projectchat';

/** A fetch answering data, recording each request's body. */
function recording(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('projectChatApi', () => {
	it('reads the projects that have a chat', async () => {
		const { bodies, fetchFn } = recording({ chatProjects: ['gordon', 'sillage'] });
		expect(await projectChatApi(fetchFn).projects()).toEqual(['gordon', 'sillage']);
		expect(bodies).toEqual([{ query: CHAT_PROJECTS_QUERY, variables: {} }]);
	});

	it("opens a project's chat by name", async () => {
		const chat = { id: '7', project: 'gordon', session: 'ask-gordon', variant: 'claude-opus' };
		const { bodies, fetchFn } = recording({ openProjectChat: chat });
		expect(await projectChatApi(fetchFn).open('gordon')).toEqual(chat);
		expect(bodies).toEqual([{ query: OPEN_PROJECT_CHAT_MUTATION, variables: { project: 'gordon' } }]);
	});
});

describe('chatHref', () => {
	it("is the global chat's page for no project, else the project's, its name encoded", () => {
		expect(chatHref(null)).toBe('/chat');
		expect(chatHref('gordon')).toBe('/chat/gordon');
		expect(chatHref('a b/c')).toBe('/chat/a%20b%2Fc');
	});
});
