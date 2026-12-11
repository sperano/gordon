import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import SettingsForm from './SettingsForm.svelte';
import type { Settings, SettingsDraft } from './settings';
import { page, SAVED_AT, settings } from './settings.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('SettingsForm', () => {
	it('assigns and clears the project color', async () => {
		const sent: SettingsDraft[] = [];
		const save = async (draft: SettingsDraft) => {
			sent.push(draft);
			return settings({ color: draft.color, updatedAt: SAVED_AT });
		};
		render(SettingsForm, { page: page(), settings: settings(), save, onreload: () => {}, now: () => Date.parse(SAVED_AT) });
		await fireEvent.click(screen.getByLabelText('blue'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		await fireEvent.click(screen.getByLabelText('None'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(sent.map((draft) => draft.color)).toEqual(['blue', '']);
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('keeps every field read-only while a save is sent', async () => {
		let answer!: (s: Settings) => void;
		const sent: SettingsDraft[] = [];
		const save = (draft: SettingsDraft) => {
			sent.push(draft);
			return new Promise<Settings>((resolve) => (answer = resolve));
		};
		render(SettingsForm, { page: page(), settings: settings(), save, onreload: () => {}, now: () => Date.parse(SAVED_AT) });
		await fireEvent.change(screen.getByLabelText('Mode'), { target: { value: 'DISCUSS' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		const form = screen.getByRole('form', { name: 'gordon settings' });
		const controls = [...form.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input, select')];
		expect(controls.length).toBeGreaterThan(0);
		expect(controls.filter((c) => !c.matches(':disabled')).map((c) => c.id || c.value)).toEqual([]);
		answer(settings({ defaultMode: 'DISCUSS', updatedAt: SAVED_AT }));
		await settle();
		expect(sent.map((d) => d.defaultMode)).toEqual(['DISCUSS']);
		expect(controls.filter((c) => c.matches(':disabled')).map((c) => c.id || c.value)).toEqual([]);
		expect(screen.getByLabelText<HTMLSelectElement>('Mode').value).toBe('DISCUSS');
	});
});
