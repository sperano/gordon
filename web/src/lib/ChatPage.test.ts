// The chat page: it reads the chat task's id, the global chat's or a
// project's, and shows its thread under a picker of every chat.
import { act, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import ChatPage from './ChatPage.svelte';
import { globalChat } from './globalchat.fixture';

const thread = createRawSnippet((id: () => string) => ({ render: () => `<p>thread ${id()}</p>` }));
const CHAT = { id: '9', project: 'sillage', session: 'ask-sillage', variant: 'claude-fable' };

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('ChatPage', () => {
	it("opens the project's chat, not the global one", async () => {
		const api = { load: vi.fn(async () => globalChat()), setTemplate: vi.fn() };
		const open = vi.fn(async () => CHAT);
		render(ChatPage, { api, projectChats: { projects: async () => [], open }, project: 'sillage', thread });
		await settle();
		expect(screen.getByText('thread 9')).toBeTruthy();
		expect(open.mock.calls).toEqual([['sillage']]);
		expect(api.load).not.toHaveBeenCalled();
		expect(screen.queryByRole('navigation', { name: 'Chats' })).toBeNull();
	});

	it('shows the chat without a picker when the projects cannot be read', async () => {
		const api = { load: vi.fn(async () => globalChat()), setTemplate: vi.fn() };
		const projects = vi.fn(async () => Promise.reject(new Error('down')));
		render(ChatPage, { api, projectChats: { projects, open: vi.fn() }, thread });
		await settle();
		expect(screen.getByText('thread 1000004')).toBeTruthy();
		expect(projects).toHaveBeenCalledOnce();
		expect(screen.queryByRole('navigation', { name: 'Chats' })).toBeNull();
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it("says a project's chat cannot be read without the project chat API", async () => {
		const api = { load: vi.fn(async () => globalChat()), setTemplate: vi.fn() };
		render(ChatPage, { api, project: 'sillage', thread });
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not read the sillage chat: no project chat API');
	});
});
