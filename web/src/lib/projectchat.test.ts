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

describe('projectChatApi answers', () => {
	it('reads the projects and opens each chat once, however often asked', async () => {
		const chat = { id: '7', project: 'gordon', session: 'ask-gordon', variant: 'claude-opus' };
		const { bodies, fetchFn } = recording({ chatProjects: ['gordon'], openProjectChat: chat });
		const api = projectChatApi(fetchFn);
		await Promise.all([api.projects(), api.projects(), api.open('gordon'), api.open('gordon')]);
		expect(await api.open('gordon')).toEqual(chat);
		expect(await api.projects()).toEqual(['gordon']);
		expect(bodies.map((b) => b.query)).toEqual([CHAT_PROJECTS_QUERY, OPEN_PROJECT_CHAT_MUTATION]);
		await api.open('sillage');
		expect(bodies.map((b) => b.variables)).toEqual([{}, { project: 'gordon' }, { project: 'sillage' }]);
	});

	it('sends a failed request again on the next call', async () => {
		const chat = { id: '7', project: 'gordon', session: 'ask-gordon', variant: 'claude-opus' };
		let fail = true;
		const bodies: string[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string).query);
			const answer = fail ? { errors: [{ message: 'down' }] } : { data: { chatProjects: ['gordon'], openProjectChat: chat } };
			return new Response(JSON.stringify(answer), { status: 200 });
		};
		const api = projectChatApi(fetchFn);
		await expect(api.projects()).rejects.toThrow('down');
		await expect(api.open('gordon')).rejects.toThrow('down');
		fail = false;
		expect(await api.projects()).toEqual(['gordon']);
		expect(await api.open('gordon')).toEqual(chat);
		expect(bodies).toEqual([CHAT_PROJECTS_QUERY, OPEN_PROJECT_CHAT_MUTATION, CHAT_PROJECTS_QUERY, OPEN_PROJECT_CHAT_MUTATION]);
	});
});

describe('chatHref', () => {
	it("is the global chat's page for no project, else the project's, its name encoded", () => {
		expect(chatHref(null)).toBe('/chat');
		expect(chatHref('gordon')).toBe('/chat/gordon');
		expect(chatHref('a b/c')).toBe('/chat/a%20b%2Fc');
	});
});
