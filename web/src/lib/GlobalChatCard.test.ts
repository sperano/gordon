import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import GlobalChatCard from './GlobalChatCard.svelte';
import type { GlobalChat, GlobalChatApi } from './globalchat';
import { CODEX, globalChat, session } from './globalchat.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function setup(api: Partial<GlobalChatApi> = {}) {
	const full: GlobalChatApi = {
		load: vi.fn(async () => globalChat()),
		setTemplate: vi.fn(
			async (): Promise<GlobalChat> => globalChat({ session: session({ chosen: CODEX, switching: true }) })
		),
		...api
	};
	render(GlobalChatCard, { api: full });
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
		expect(screen.getByText('Switching restarts the global Session and drops its conversation; the thread stays.')).toBeTruthy();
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
			'Switching to gpt-sol · gpt-5.5-codex: asks wait until it is ready.'
		);
	});

	it('says why a switch failed and keeps the pick', async () => {
		setup({ setTemplate: vi.fn(async () => Promise.reject(new Error('no such global chat template: "codex"'))) });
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
		setup({ load: vi.fn(async () => Promise.reject(new Error('database unavailable'))) });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the global chat: database unavailable');
		expect(screen.queryByText('Reading the global chat…')).toBeNull();
	});
});
