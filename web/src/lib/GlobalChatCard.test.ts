import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import GlobalChatCard from './GlobalChatCard.svelte';
import type { GlobalChat, GlobalChatApi } from './globalchat';
import { CODEX, globalChat, session } from './globalchat.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const POLL_MS = 1_000;
const LIMIT_MS = 3_000;
const SWITCHING = globalChat({
	session: session({ chosen: CODEX, switching: true })
});

function setup(api: Partial<GlobalChatApi> = {}) {
	const full: GlobalChatApi = {
		load: vi.fn(async () => globalChat()),
		setTemplate: vi.fn(async (): Promise<GlobalChat> =>
			globalChat({ session: session({ chosen: CODEX, switching: true }) })
		),
		...api
	};
	render(GlobalChatCard, { api: full, pollMs: POLL_MS, pollLimitMs: LIMIT_MS });
	return full;
}

const select = () => screen.getByRole('combobox', { name: 'Model' }) as HTMLSelectElement;
const switchButton = () => screen.getByRole('button', { name: 'Switch' }) as HTMLButtonElement;

describe('GlobalChatCard', () => {
	it('offers every template by variant and model, the chosen one selected, and says what a switch drops', async () => {
		setup();
		await settle();
		expect([...select().options].map((o) => [o.value, o.textContent])).toEqual([
			['claude', 'claude-opus · claude-opus-5-5[1m]'],
			['codex', 'gpt-sol · gpt-5.5-codex']
		]);
		expect(select().value).toBe('claude');
		expect(switchButton().disabled).toBe(true);
		expect(
			screen.getByText('Switching restarts the global Session and drops its conversation; the thread stays.')
		).toBeTruthy();
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('switches to the template picked and shows the switch under way', async () => {
		const api = setup();
		await settle();
		await fireEvent.change(select(), { target: { value: 'codex' } });
		expect(switchButton().disabled).toBe(false);
		await fireEvent.click(switchButton());
		await settle();
		expect(api.setTemplate).toHaveBeenCalledWith('codex');
		expect(select().value).toBe('codex');
		expect(switchButton().disabled).toBe(true);
		expect(screen.getByRole('status').textContent).toBe(
			'Switching to gpt-sol · gpt-5.5-codex: messages wait until it is ready.'
		);
	});

	it('says why a switch failed and keeps the pick', async () => {
		setup({
			setTemplate: vi.fn(async () => Promise.reject(new Error('no such global chat template: "codex"')))
		});
		await settle();
		await fireEvent.change(select(), { target: { value: 'codex' } });
		await fireEvent.click(switchButton());
		await settle();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not switch the global chat: no such global chat template: "codex"'
		);
		expect(select().value).toBe('codex');
		expect(switchButton().disabled).toBe(false);
	});

	it('says the model is not chosen here when the Session is deployed with Kelos', async () => {
		setup({ load: vi.fn(async () => globalChat({ session: null })) });
		await settle();
		expect(screen.getByText('The global Session is deployed with Kelos: its model is not chosen here.')).toBeTruthy();
		expect(screen.queryByRole('combobox')).toBeNull();
	});

	it('says why the chat could not be read', async () => {
		setup({
			load: vi.fn(async () => Promise.reject(new Error('database unavailable')))
		});
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the global chat: database unavailable');
		expect(screen.queryByText('Reading the global chat…')).toBeNull();
	});

	it('keeps the select and Switch disabled until the switch answers', async () => {
		let answer!: (c: GlobalChat) => void;
		setup({
			setTemplate: vi.fn(() => new Promise<GlobalChat>((r) => (answer = r)))
		});
		await settle();
		await fireEvent.change(select(), { target: { value: 'codex' } });
		await fireEvent.click(switchButton());
		await settle();
		expect(select().disabled).toBe(true);
		expect(switchButton().disabled).toBe(true);
		answer(globalChat({ session: session({ chosen: CODEX, running: CODEX }) }));
		await settle();
		expect(select().disabled).toBe(false);
	});

	it('reads the Session again until the switch is over, then clears its status', async () => {
		vi.useFakeTimers();
		try {
			const done = globalChat({
				session: session({ chosen: CODEX, running: CODEX })
			});
			const api = setup({
				load: vi.fn().mockResolvedValueOnce(globalChat()).mockResolvedValue(done)
			});
			await act(() => vi.advanceTimersByTimeAsync(0));
			await fireEvent.change(select(), { target: { value: 'codex' } });
			await fireEvent.click(switchButton());
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(screen.getByRole('status').textContent).toBe(
				'Switching to gpt-sol · gpt-5.5-codex: messages wait until it is ready.'
			);
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(2);
			expect(screen.queryByRole('status')).toBeNull();
			expect(select().value).toBe('codex');
			await act(() => vi.advanceTimersByTimeAsync(3 * POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(2);
		} finally {
			vi.useRealTimers();
		}
	});

	it('gives up reading a switch that never ends once the limit passed, though every answer is new', async () => {
		vi.useFakeTimers();
		try {
			const api = setup({
				load: vi.fn(async () => globalChat({ session: session({ chosen: CODEX, switching: true }) }))
			});
			await act(() => vi.advanceTimersByTimeAsync(0));
			await act(() => vi.advanceTimersByTimeAsync(LIMIT_MS));
			expect(api.load).toHaveBeenCalledTimes(4);
			await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(4);
		} finally {
			vi.useRealTimers();
		}
	});

	it('reads a new switch again with a fresh limit after the last one gave up', async () => {
		vi.useFakeTimers();
		try {
			const api = setup({ load: vi.fn(async () => SWITCHING) });
			await act(() => vi.advanceTimersByTimeAsync(0));
			await act(() => vi.advanceTimersByTimeAsync(LIMIT_MS + POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(4);
			await fireEvent.change(select(), { target: { value: 'claude' } });
			await fireEvent.click(switchButton());
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(api.setTemplate).toHaveBeenCalledWith('claude');
			await act(() => vi.advanceTimersByTimeAsync(LIMIT_MS));
			expect(api.load).toHaveBeenCalledTimes(7);
			await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(7);
		} finally {
			vi.useRealTimers();
		}
	});

	it('gives a switch that starts after the last one was answered done its own limit', async () => {
		vi.useFakeTimers();
		try {
			const done = globalChat({ session: session({ chosen: CODEX, running: CODEX }) });
			const api = setup({
				load: vi.fn().mockResolvedValueOnce(SWITCHING).mockResolvedValueOnce(done).mockResolvedValue(SWITCHING)
			});
			await act(() => vi.advanceTimersByTimeAsync(0));
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(2);
			expect(screen.queryByRole('status')).toBeNull();
			await fireEvent.change(select(), { target: { value: 'claude' } });
			await fireEvent.click(switchButton());
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(screen.getByRole('status').textContent).toBe(
				'Switching to gpt-sol · gpt-5.5-codex: messages wait until it is ready.'
			);
			// The first switch ended at POLL_MS on a done answer, not its limit; this one's limit runs LIMIT_MS from its start.
			await act(() => vi.advanceTimersByTimeAsync(LIMIT_MS));
			expect(api.load).toHaveBeenCalledTimes(5);
			await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS));
			expect(api.load).toHaveBeenCalledTimes(5);
		} finally {
			vi.useRealTimers();
		}
	});

	it("clears the last switch's failure when the next switch is accepted", async () => {
		const api = setup({
			setTemplate: vi
				.fn()
				.mockRejectedValueOnce(new Error('a switch is under way'))
				.mockResolvedValue(globalChat({ session: session({ chosen: CODEX, running: CODEX }) }))
		});
		await settle();
		await fireEvent.change(select(), { target: { value: 'codex' } });
		await fireEvent.click(switchButton());
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not switch the global chat: a switch is under way');
		await fireEvent.click(switchButton());
		await settle();
		expect(api.setTemplate).toHaveBeenCalledTimes(2);
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it("keeps a switch's failure while the poll answers", async () => {
		vi.useFakeTimers();
		try {
			setup({
				load: vi.fn(async () => SWITCHING),
				setTemplate: vi.fn(async () => Promise.reject(new Error('a switch is under way')))
			});
			await act(() => vi.advanceTimersByTimeAsync(0));
			await fireEvent.change(select(), { target: { value: 'claude' } });
			await fireEvent.click(switchButton());
			await act(() => vi.advanceTimersByTimeAsync(2 * POLL_MS));
			expect(screen.getByRole('alert').textContent).toBe('Could not switch the global chat: a switch is under way');
		} finally {
			vi.useRealTimers();
		}
	});

	it('keeps an unsaved pick when a poll answers', async () => {
		vi.useFakeTimers();
		try {
			const pending = globalChat({ session: session({ switching: true }) });
			const load = vi.fn().mockResolvedValueOnce(pending).mockResolvedValue(globalChat());
			setup({ load });
			await act(() => vi.advanceTimersByTimeAsync(0));
			await fireEvent.change(select(), { target: { value: 'codex' } });
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
			expect(load).toHaveBeenCalledTimes(2);
			expect(select().value).toBe('codex');
		} finally {
			vi.useRealTimers();
		}
	});

	it('follows a choice made elsewhere when nothing was picked', async () => {
		vi.useFakeTimers();
		try {
			const pending = globalChat({ session: session({ switching: true }) });
			const moved = globalChat({
				session: session({ chosen: CODEX, running: CODEX })
			});
			const load = vi.fn().mockResolvedValueOnce(pending).mockResolvedValue(moved);
			setup({ load });
			await act(() => vi.advanceTimersByTimeAsync(0));
			expect(select().value).toBe('claude');
			await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
			expect(load).toHaveBeenCalledTimes(2);
			expect(select().value).toBe('codex');
		} finally {
			vi.useRealTimers();
		}
	});
});
