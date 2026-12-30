// A chat header's Restart session button: confirmed first, sent once
// under one key, its failure said and retried under the same key.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ChatRestart from './ChatRestart.svelte';
import type { Receipt } from './commands';

const RECEIPT: Receipt = { task: '1000009', command: 'restart-session', duplicate: false };

function setup(session: string | null, restart: (key: string) => Promise<Receipt>) {
	let n = 0;
	const newKey = vi.fn(() => `k${++n}`);
	render(ChatRestart, { session, restart, newKey });
	return { newKey };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('ChatRestart', () => {
	it('asks to confirm, naming the Session, before it sends anything', async () => {
		const restart = vi.fn(async () => RECEIPT);
		setup('ask-sillage', restart);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		const confirm = screen.getByRole('group', { name: 'Confirm the restart' });
		expect(confirm.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'Restart Session ask-sillage? A turn under way is cut off; the conversation and the workspace are kept. Restart Cancel'
		);
		expect(restart).not.toHaveBeenCalled();
	});

	it("names the chat's Session when it does not know its name", async () => {
		setup(null, vi.fn(async () => RECEIPT));
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		expect(screen.getByRole('group', { name: 'Confirm the restart' }).textContent).toContain(
			"Restart the chat's Session?"
		);
	});

	it('sends nothing when cancelled', async () => {
		const restart = vi.fn(async () => RECEIPT);
		setup('ask-sillage', restart);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByRole('group', { name: 'Confirm the restart' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Restart session' })).toBeTruthy();
		expect(restart).not.toHaveBeenCalled();
	});

	it('sends the restart once, disabled while it is sent, then says it was sent', async () => {
		let answer: (r: Receipt) => void = () => undefined;
		const restart = vi.fn(() => new Promise<Receipt>((r) => (answer = r)));
		setup('ask-sillage', restart);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		const sending = screen.getByRole('button', { name: 'Restarting…' }) as HTMLButtonElement;
		expect(sending.disabled).toBe(true);
		expect((screen.getByRole('button', { name: 'Cancel' }) as HTMLButtonElement).disabled).toBe(true);
		await fireEvent.click(sending);
		expect(restart.mock.calls).toEqual([['k1']]);
		answer(RECEIPT);
		await settle();
		expect(screen.getByRole('status').textContent).toBe('Restart sent: the thread says when it is done.');
		expect(screen.getByRole('button', { name: 'Restart session' })).toBeTruthy();
	});

	it('says why a send failed and retries it under the same key', async () => {
		const restart = vi
			.fn<(key: string) => Promise<Receipt>>()
			.mockRejectedValueOnce(new Error('network down'))
			.mockResolvedValueOnce(RECEIPT);
		const { newKey } = setup('ask-sillage', restart);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not restart Session ask-sillage: network down');
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		expect(restart.mock.calls).toEqual([['k1'], ['k1']]);
		expect(newKey).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('Restart sent: the thread says when it is done.');
	});

	it('keeps the key of a failed send across a Cancel', async () => {
		const restart = vi
			.fn<(key: string) => Promise<Receipt>>()
			.mockRejectedValueOnce(new Error('timed out'))
			.mockResolvedValueOnce(RECEIPT);
		const { newKey } = setup('ask-sillage', restart);
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByRole('alert')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
		await settle();
		expect(restart.mock.calls).toEqual([['k1'], ['k1']]);
		expect(newKey).toHaveBeenCalledTimes(1);
	});

	it('sends a later restart under a new key', async () => {
		const restart = vi.fn(async () => RECEIPT);
		setup('ask-sillage', restart);
		for (let i = 0; i < 2; i++) {
			await fireEvent.click(screen.getByRole('button', { name: 'Restart session' }));
			await fireEvent.click(screen.getByRole('button', { name: 'Restart' }));
			await settle();
		}
		expect(restart.mock.calls).toEqual([['k1'], ['k2']]);
	});
});
