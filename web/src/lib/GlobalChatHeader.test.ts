// The global chat's header: its switch poll keeps one limit for the whole switch.
import { act, render } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { CLAUDE, CODEX, globalChat, session } from './globalchat.fixture';
import GlobalChatHeader from './GlobalChatHeader.svelte';

const POLL_MS = 1_000;
const LIMIT_MS = 3_000;

describe('GlobalChatHeader', () => {
	it('gives up reading a switch that never ends once the limit passed, though every answer is new', async () => {
		vi.useFakeTimers();
		try {
			const load = vi.fn(async () =>
				globalChat({
					session: session({ chosen: CODEX, running: CLAUDE, switching: true })
				})
			);
			render(GlobalChatHeader, {
				api: { load, setTemplate: vi.fn() },
				pollMs: POLL_MS,
				pollLimitMs: LIMIT_MS
			});
			await act(() => vi.advanceTimersByTimeAsync(0));
			await act(() => vi.advanceTimersByTimeAsync(LIMIT_MS));
			expect(load).toHaveBeenCalledTimes(4);
			await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS));
			expect(load).toHaveBeenCalledTimes(4);
		} finally {
			vi.useRealTimers();
		}
	});
});
