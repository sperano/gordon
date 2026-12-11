import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import SettingsForm from './SettingsForm.svelte';
import type { Settings, SettingsDraft } from './settings';
import { page, SAVED_AT, settings } from './settings.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe('SettingsForm', () => {
	const PRESETS = ['#e53935', '#039be5'];

	function colorForm(color: string) {
		const sent: SettingsDraft[] = [];
		const save = async (draft: SettingsDraft) => {
			sent.push(draft);
			return settings({ color: draft.color, updatedAt: SAVED_AT });
		};
		const form = render(SettingsForm, {
			page: page({ colorPresets: PRESETS }),
			settings: settings({ color }),
			save,
			onreload: () => {},
			now: () => Date.parse(SAVED_AT)
		});
		return { sent, form };
	}

	async function saveForm() {
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
	}

	it('assigns a preset, a free pick, and clears the project color', async () => {
		const { sent } = colorForm('');
		await fireEvent.click(screen.getByLabelText('#039be5'));
		await saveForm();
		await fireEvent.input(screen.getByLabelText(/Custom/), { target: { value: '#ABCDEF' } });
		expect(screen.getByText('#abcdef').tagName).toBe('CODE');
		expect(screen.getByLabelText(/Custom/).closest('label')?.classList.contains('chosen')).toBe(true);
		await saveForm();
		await fireEvent.click(screen.getByLabelText('None'));
		await saveForm();
		expect(sent.map((draft) => draft.color)).toEqual(['#039be5', '#abcdef', '']);
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('offers the presets in order and no named theme color to an RGB project', () => {
		colorForm('#039be5');
		const radios = screen.getAllByRole('radio').filter((r) => (r as HTMLInputElement).name.endsWith('-color'));
		expect(radios.map((r) => (r as HTMLInputElement).value)).toEqual(['', ...PRESETS]);
		expect((screen.getByLabelText('#039be5') as HTMLInputElement).checked).toBe(true);
		expect((screen.getByLabelText(/Custom/) as HTMLInputElement).value).toBe('#039be5');
		expect(screen.getByLabelText(/Custom/).closest('label')?.classList.contains('chosen')).toBe(false);
	});

	it('keeps the named theme color a project has, until it is changed and saved', async () => {
		const { sent } = colorForm('blue');
		expect((screen.getByLabelText('blue') as HTMLInputElement).checked).toBe(true);
		await fireEvent.click(screen.getByLabelText('#e53935'));
		expect(screen.getByLabelText('blue')).toBeTruthy();
		await saveForm();
		expect(sent.map((draft) => draft.color)).toEqual(['#e53935']);
		expect(screen.queryByLabelText('blue')).toBeNull();
	});

	it('keeps every field read-only while a save is sent', async () => {
		let answer!: (s: Settings) => void;
		const sent: SettingsDraft[] = [];
		const save = (draft: SettingsDraft) => {
			sent.push(draft);
			return new Promise<Settings>((resolve) => (answer = resolve));
		};
		render(SettingsForm, { page: page(), settings: settings(), save, onreload: () => {}, now: () => Date.parse(SAVED_AT) });
		await fireEvent.change(screen.getByLabelText('Mode'), { target: { value: 'PLAN' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		const form = screen.getByRole('form', { name: 'gordon settings' });
		const controls = [...form.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input, select')];
		expect(controls.length).toBeGreaterThan(0);
		expect(controls.filter((c) => !c.matches(':disabled')).map((c) => c.id || c.value)).toEqual([]);
		answer(settings({ defaultMode: 'PLAN', updatedAt: SAVED_AT }));
		await settle();
		expect(sent.map((d) => d.defaultMode)).toEqual(['PLAN']);
		expect(controls.filter((c) => c.matches(':disabled')).map((c) => c.id || c.value)).toEqual([]);
		expect(screen.getByLabelText<HTMLSelectElement>('Mode').value).toBe('PLAN');
	});
});
