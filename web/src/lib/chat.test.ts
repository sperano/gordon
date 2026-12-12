import { describe, expect, it, vi } from 'vitest';
import { CHAT_PATH, CHAT_READ_TIMEOUT_MS, chatApi } from './chat';
import { TIMEOUT_MESSAGE, type Fetch } from './api';

describe('chatApi', () => {
	it('reads the bounded conversation snapshot', async () => {
		const page = { entries: [{ id: 1, role: 'owner' as const, body: 'Hi', at: '2026-12-12T00:00:00Z' }] };
		const fetchFn = vi.fn<Fetch>(async () => new Response(JSON.stringify(page), { status: 200 }));
		expect(await chatApi(fetchFn).load()).toEqual(page);
		expect(fetchFn).toHaveBeenCalledWith(CHAT_PATH, {
			method: 'GET',
			headers: { Accept: 'application/json' },
			signal: expect.any(AbortSignal)
		});
	});

	it('bounds a stalled conversation read', async () => {
		vi.useFakeTimers();
		try {
			const fetchFn = vi.fn<Fetch>(async (_input, init) => {
				return await new Promise<Response>((_resolve, reject) => {
					init?.signal?.addEventListener('abort', () => reject(new Error('aborted')));
				});
			});
			const load = chatApi(fetchFn).load();
			const refusal = expect(load).rejects.toThrow(TIMEOUT_MESSAGE);
			await vi.advanceTimersByTimeAsync(CHAT_READ_TIMEOUT_MS);
			await refusal;
			expect(vi.getTimerCount()).toBe(0);
		} finally {
			vi.useRealTimers();
		}
	});

	it('bounds a stalled conversation response body', async () => {
		vi.useFakeTimers();
		try {
			const fetchFn: Fetch = async (_input, init) => {
				const body = new ReadableStream({
					start(controller) {
						init.signal?.addEventListener('abort', () => controller.error(new DOMException('aborted', 'AbortError')));
					}
				});
				return new Response(body, { status: 200 });
			};
			const load = chatApi(fetchFn).load();
			const refusal = expect(load).rejects.toThrow(TIMEOUT_MESSAGE);
			await vi.advanceTimersByTimeAsync(CHAT_READ_TIMEOUT_MS);
			await refusal;
			expect(vi.getTimerCount()).toBe(0);
		} finally {
			vi.useRealTimers();
		}
	});

	it('reports a timeout when a refusal response body stalls', async () => {
		vi.useFakeTimers();
		try {
			const refusedStatus = 500;
			const fetchFn: Fetch = async (_input, init) => {
				const body = new ReadableStream({
					start(controller) {
						init.signal?.addEventListener('abort', () => controller.error(new DOMException('aborted', 'AbortError')));
					}
				});
				return new Response(body, { status: refusedStatus });
			};
			const load = chatApi(fetchFn).load();
			const refusal = expect(load).rejects.toThrow(TIMEOUT_MESSAGE);
			await vi.advanceTimersByTimeAsync(CHAT_READ_TIMEOUT_MS);
			await refusal;
			expect(vi.getTimerCount()).toBe(0);
		} finally {
			vi.useRealTimers();
		}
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
