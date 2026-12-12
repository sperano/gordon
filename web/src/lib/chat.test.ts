import { describe, expect, it, vi } from 'vitest';
import { CHAT_PATH, chatApi } from './chat';
import type { Fetch } from './api';

describe('chatApi', () => {
	it('reads the bounded conversation snapshot', async () => {
		const page = { entries: [{ id: 1, role: 'owner' as const, body: 'Hi', at: '2026-12-12T00:00:00Z' }] };
		const fetchFn = vi.fn<Fetch>(async () => new Response(JSON.stringify(page), { status: 200 }));
		expect(await chatApi(fetchFn).load()).toEqual(page);
		expect(fetchFn).toHaveBeenCalledWith(CHAT_PATH, { method: 'GET', headers: { Accept: 'application/json' } });
	});

	it('sends an idempotent JSON message', async () => {
		const fetchFn = vi.fn<Fetch>(async () => new Response(null, { status: 202 }));
		await chatApi(fetchFn).send('key-1', 'Where is it?');
		expect(fetchFn).toHaveBeenCalledWith(CHAT_PATH, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', Accept: 'application/json', 'Idempotency-Key': 'key-1' },
			body: JSON.stringify({ text: 'Where is it?' })
		});
	});

	it('reports JSON refusals, unreadable answers and a failed connection', async () => {
		const refused: Fetch = async () => new Response(JSON.stringify({ error: 'chat is off' }), { status: 503 });
		await expect(chatApi(refused).load()).rejects.toThrow('chat is off');
		const unreadable: Fetch = async () => new Response('not json', { status: 200 });
		await expect(chatApi(unreadable).load()).rejects.toThrow('the answer is unreadable');
		const offline: Fetch = async () => {
			throw new Error('offline');
		};
		await expect(chatApi(offline).send('k', 'x')).rejects.toThrow('Gordon is unreachable');
	});
});
