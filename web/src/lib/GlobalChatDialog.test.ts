import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import GlobalChatDialog from './GlobalChatDialog.svelte';
import { CHAT_POLL_MS, type ChatApi, type ChatPage } from './chat';

const PAGE: ChatPage = {
	entries: [
		{ id: 1, role: 'owner', body: 'What is **next**?', at: '2026-12-12T10:00:00Z' },
		{ id: 2, role: 'assistant', author: 'gpt-sol', body: 'The build.', at: '2026-12-12T10:00:01Z' }
	]
};

function fakeApi(...answers: (ChatPage | Error)[]) {
	const api: ChatApi = {
		load: vi.fn(async () => {
			const answer = answers.length > 1 ? answers.shift()! : answers[0] ?? { entries: [] };
			if (answer instanceof Error) throw answer;
			return answer;
		}),
		send: vi.fn(async () => {})
	};
	return api;
}

async function settle() {
	await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
}

describe('GlobalChatDialog', () => {
	it('is a focused modal and renders both sides as Markdown', async () => {
		const api = fakeApi(PAGE);
		render(GlobalChatDialog, { api, onclose: () => {} });
		await settle();
		const dialog = screen.getByRole('dialog', { name: 'Chat' });
		expect(dialog.getAttribute('aria-modal')).toBe('true');
		expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Message' }));
		const log = within(dialog).getByRole('log', { name: 'Conversation' });
		expect(log.textContent).toContain('What is next?');
		expect(log.querySelector('strong')?.textContent).toBe('You');
		expect(log.textContent).toContain('gpt-sol');
	});

	it('sends on Ctrl+Enter and reads the snapshot again', async () => {
		const api = fakeApi({ entries: [] }, PAGE);
		render(GlobalChatDialog, { api, newKey: () => 'key-1', onclose: () => {} });
		await settle();
		const area = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		await fireEvent.input(area, { target: { value: 'What next?' } });
		await fireEvent.keyDown(area, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(api.send).toHaveBeenCalledWith('key-1', 'What next?');
		expect(api.load).toHaveBeenCalledTimes(2);
		expect(area.value).toBe('');
	});

	it('queues the post-send read behind an in-flight poll', async () => {
		let resolve!: (page: ChatPage) => void;
		const first = new Promise<ChatPage>((done) => {
			resolve = done;
		});
		const api = fakeApi(PAGE);
		vi.mocked(api.load).mockImplementationOnce(() => first);
		render(GlobalChatDialog, { api, newKey: () => 'key-1', onclose: () => {} });
		const area = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		await fireEvent.input(area, { target: { value: 'What next?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(api.load).toHaveBeenCalledTimes(1);
		resolve({ entries: [] });
		await settle();
		expect(api.load).toHaveBeenCalledTimes(2);
	});

	it('validates blank text and retries an uncertain send under the same key', async () => {
		const api = fakeApi({ entries: [] });
		vi.mocked(api.send).mockRejectedValueOnce(new Error('offline'));
		let keys = 0;
		render(GlobalChatDialog, { api, newKey: () => `key-${++keys}`, onclose: () => {} });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(screen.getByRole('alert').textContent).toBe('Write a message first.');
		const area = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.input(area, { target: { value: 'Try it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Not sent: offline');
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await settle();
		expect(vi.mocked(api.send).mock.calls).toEqual([
			['key-1', 'Try it'],
			['key-1', 'Try it']
		]);
	});

	it('shows a read failure and retries it', async () => {
		const api = fakeApi(new Error('database unavailable'), PAGE);
		render(GlobalChatDialog, { api, onclose: () => {} });
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not read the conversation: database unavailable');
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('log').textContent).toContain('The build.');
	});

	it('closes on Escape, its button and the backdrop', async () => {
		const onclose = vi.fn();
		render(GlobalChatDialog, { api: fakeApi({ entries: [] }), onclose });
		await settle();
		await fireEvent.keyDown(screen.getByRole('textbox', { name: 'Message' }), { key: 'Escape' });
		await fireEvent.click(screen.getByRole('button', { name: 'Close' }));
		await fireEvent.click(document.querySelector('.backdrop')!);
		expect(onclose).toHaveBeenCalledTimes(3);
	});

	it('polls while mounted and stops when unmounted', async () => {
		const api = fakeApi({ entries: [] });
		let poll!: () => void;
		const stop = vi.fn();
		const schedule = vi.fn((read: () => void) => {
			poll = read;
			return stop;
		});
		const mounted = render(GlobalChatDialog, { api, onclose: () => {}, poll: schedule });
		await settle();
		expect(api.load).toHaveBeenCalledTimes(1);
		poll();
		await settle();
		expect(api.load).toHaveBeenCalledTimes(2);
		mounted.unmount();
		expect(schedule).toHaveBeenCalledWith(expect.any(Function), CHAT_POLL_MS);
		expect(stop).toHaveBeenCalledOnce();
	});
});
