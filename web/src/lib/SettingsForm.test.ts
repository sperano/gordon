import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import SettingsForm from './SettingsForm.svelte';
import type { Settings, SettingsDraft } from './settings';
import { page, READ_AT, SAVED_AT, settings } from './settings.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const NOW = () => Date.parse(SAVED_AT);

function mode(): HTMLSelectElement {
	return screen.getByLabelText<HTMLSelectElement>('Mode');
}

/** A save held until the test answers it, recording what was sent. */
function heldSave() {
	const sent: { draft: SettingsDraft; readAt: string }[] = [];
	const answers: ((s: Settings) => void)[] = [];
	const fails: ((e: Error) => void)[] = [];
	const save = (draft: SettingsDraft, readAt: string) => {
		sent.push({ draft, readAt });
		return new Promise<Settings>((resolve, reject) => {
			answers.push(resolve);
			fails.push(reject);
		});
	};
	return { sent, answers, fails, save };
}

describe('SettingsForm', () => {
	const PRESETS = ['#e53935', '#039be5'];

	function colorForm(color: string) {
		const sent: SettingsDraft[] = [];
		const save = async (draft: SettingsDraft) => {
			sent.push(draft);
			return settings({ color: draft.color, updatedAt: SAVED_AT });
		};
		render(SettingsForm, {
			page: page({ colorPresets: PRESETS }),
			settings: settings({ color }),
			save,
			onreload: () => {},
			now: NOW
		});
		return sent;
	}

	it('assigns a preset, a free pick, and clears the project color as it is picked', async () => {
		const sent = colorForm('');
		await fireEvent.click(screen.getByLabelText('#039be5'));
		await settle();
		await fireEvent.input(screen.getByLabelText(/Custom/), { target: { value: '#ABCDEF' } });
		expect(screen.getByText('#abcdef').tagName).toBe('CODE');
		expect(screen.getByLabelText(/Custom/).closest('label')?.classList.contains('chosen')).toBe(true);
		expect(sent.map((draft) => draft.color)).toEqual(['#039be5']);
		await fireEvent.change(screen.getByLabelText(/Custom/));
		await settle();
		await fireEvent.click(screen.getByLabelText('None'));
		await settle();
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

	it('keeps the named theme color a project has, until another is picked and saved', async () => {
		const held = heldSave();
		render(SettingsForm, {
			page: page({ colorPresets: PRESETS }),
			settings: settings({ color: 'blue' }),
			save: held.save,
			onreload: () => {},
			now: NOW
		});
		expect((screen.getByLabelText('blue') as HTMLInputElement).checked).toBe(true);
		await fireEvent.click(screen.getByLabelText('#e53935'));
		expect(held.sent.map((s) => s.draft.color)).toEqual(['#e53935']);
		expect(screen.getByLabelText('blue')).toBeTruthy();
		held.answers[0](settings({ color: '#e53935', updatedAt: SAVED_AT }));
		await settle();
		expect(screen.queryByLabelText('blue')).toBeNull();
	});

	it('saves the slots typed when Enter submits the form', async () => {
		const sent: SettingsDraft[] = [];
		const save = async (draft: SettingsDraft) => {
			sent.push(draft);
			return settings({ concurrencySlots: draft.concurrencySlots ?? 0, updatedAt: SAVED_AT });
		};
		render(SettingsForm, { page: page(), settings: settings(), save, onreload: () => {}, now: NOW });
		await fireEvent.input(screen.getByLabelText('Parallel slots'), { target: { value: '5' } });
		expect(sent).toEqual([]);
		await fireEvent.submit(screen.getByRole('form', { name: 'gordon settings' }));
		await settle();
		expect(sent.map((draft) => draft.concurrencySlots)).toEqual([5]);
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('keeps every field editable while a save is sent, and saves a change made meanwhile after it', async () => {
		const held = heldSave();
		render(SettingsForm, { page: page(), settings: settings(), save: held.save, onreload: () => {}, now: NOW });
		await fireEvent.change(mode(), { target: { value: 'PLAN' } });
		expect(screen.getByRole('status').textContent).toBe('Saving…');
		const form = screen.getByRole('form', { name: 'gordon settings' });
		const controls = [...form.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input, select')];
		expect(controls.filter((c) => c.matches(':disabled')).map((c) => c.id || c.value)).toEqual([]);
		await fireEvent.change(mode(), { target: { value: 'ASK' } });
		expect(held.sent).toHaveLength(1);
		held.answers[0](settings({ defaultMode: 'PLAN', updatedAt: SAVED_AT }));
		await settle();
		// The answer to the first save does not undo the change made since.
		expect(mode().value).toBe('ASK');
		expect(held.sent.map((s) => [s.draft.defaultMode, s.readAt])).toEqual([
			['PLAN', READ_AT],
			['ASK', SAVED_AT]
		]);
		held.answers[1](settings({ defaultMode: 'ASK', updatedAt: SAVED_AT }));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('sends no second save when a change made during a save brought it back', async () => {
		const held = heldSave();
		render(SettingsForm, { page: page(), settings: settings(), save: held.save, onreload: () => {}, now: NOW });
		await fireEvent.change(mode(), { target: { value: 'PLAN' } });
		await fireEvent.change(mode(), { target: { value: 'DO' } });
		await fireEvent.change(mode(), { target: { value: 'PLAN' } });
		held.answers[0](settings({ defaultMode: 'PLAN', updatedAt: SAVED_AT }));
		await settle();
		expect(held.sent.map((s) => s.draft.defaultMode)).toEqual(['PLAN']);
	});

	it('does not send a change made during a save that failed', async () => {
		const held = heldSave();
		render(SettingsForm, { page: page(), settings: settings(), save: held.save, onreload: () => {}, now: NOW });
		await fireEvent.change(mode(), { target: { value: 'PLAN' } });
		await fireEvent.change(mode(), { target: { value: 'ASK' } });
		held.fails[0](new Error('database unavailable'));
		await settle();
		expect(held.sent.map((s) => s.draft.defaultMode)).toEqual(['PLAN']);
		expect(screen.getByRole('alert').querySelector('p')!.textContent).toBe('Could not save the settings: database unavailable');
		expect(mode().value).toBe('ASK');
		expect(screen.getByRole('status').textContent).toBe('');
	});

	it('takes the saved settings as the draft when nothing changed during the save', async () => {
		const held = heldSave();
		render(SettingsForm, { page: page(), settings: settings(), save: held.save, onreload: () => {}, now: NOW });
		await fireEvent.change(mode(), { target: { value: 'PLAN' } });
		// Gordon answers with what it stored, which another field differs in.
		held.answers[0](settings({ defaultMode: 'PLAN', concurrencySlots: 3, updatedAt: SAVED_AT }));
		await settle();
		expect(screen.getByLabelText<HTMLInputElement>('Parallel slots').value).toBe('3');
		expect(held.sent).toHaveLength(1);
	});
});
