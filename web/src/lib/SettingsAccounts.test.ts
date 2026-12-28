import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import SettingsPage from './SettingsPage.svelte';
import type { SettingsPage as Page } from './settings';
import { DEFAULT_ACCOUNT_REASON } from './settingsaccounts';
import { accountSetting, fakeApi, globalSettings, page } from './settings.fixture';
import { fakeTokensApi } from './apitokens.fixture';

const NOW = Date.parse('2026-12-07T13:00:00Z');

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

async function mount(first: Page = page()) {
	const fake = fakeApi(first);
	render(SettingsPage, { project: 'gordon', api: fake.api, tokens: fakeTokensApi().api, now: () => NOW });
	await settle();
	return fake;
}

function row(name: string): HTMLElement {
	return screen.getByRole<HTMLInputElement>('checkbox', { name }).closest('li')!;
}

function toggle(name: string): HTMLInputElement {
	return within(row(name)).getByRole<HTMLInputElement>('checkbox', { name });
}

function until(name: string): HTMLInputElement {
	return within(row(name)).getByLabelText<HTMLInputElement>(`${name} enabled until`);
}

function state(name: string): string {
	return within(row(name)).getByText(/^(on|off|on until|ended on)/).textContent!;
}

describe('global subscription account settings', () => {
	it('shows each account on, off, on until its end, or ended on its end', async () => {
		await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true, enabled: true, enabledUntil: null, offered: true }),
						accountSetting({ name: 'secondary', default: false, enabled: true, enabledUntil: '2027-01-29', offered: true }),
						accountSetting({ name: 'tertiary', default: false, enabled: true, enabledUntil: '2025-01-01', offered: false }),
						accountSetting({ name: 'quaternary', default: false, enabled: false, enabledUntil: null, offered: false }),
						accountSetting({ name: 'quinary', default: false, enabled: false, enabledUntil: '2027-01-29', offered: false })
					]
				})
			})
		);
		expect(state('primary')).toBe('on');
		expect(state('secondary')).toBe('on until 2027-01-29');
		expect(state('tertiary')).toBe('ended on 2025-01-01');
		expect(state('quaternary')).toBe('off');
		expect(state('quinary')).toBe('off');
	});

	it("disables the default account's toggle and end date, and says why", async () => {
		await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false })
					]
				})
			})
		);
		expect(toggle('primary').disabled).toBe(true);
		expect(until('primary').disabled).toBe(true);
		expect(toggle('secondary').disabled).toBe(false);
		expect(until('secondary').disabled).toBe(false);
		expect(screen.getByText(DEFAULT_ACCOUNT_REASON)).toBeTruthy();
	});

	it('turns a non-default account off, sending every account so the others stay as they are', async () => {
		const { globalSaves } = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false, enabledUntil: '2027-06-01' })
					]
				})
			})
		);
		await fireEvent.click(toggle('secondary'));
		await settle();
		expect(globalSaves.at(-1)).toEqual({
			autoMerge: true,
			accounts: [
				{ name: 'primary', enabled: true, enabledUntil: null },
				{ name: 'secondary', enabled: false, enabledUntil: '2027-06-01' }
			]
		});
		expect(state('secondary')).toBe('off');
	});

	it('keeps a third account as stored when another one is changed', async () => {
		const { globalSaves } = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false }),
						accountSetting({ name: 'tertiary', default: false, enabled: false, enabledUntil: '2027-03-01' })
					]
				})
			})
		);
		await fireEvent.click(toggle('secondary'));
		await settle();
		expect(globalSaves.at(-1)).toEqual({
			autoMerge: true,
			accounts: [
				{ name: 'primary', enabled: true, enabledUntil: null },
				{ name: 'secondary', enabled: false, enabledUntil: null },
				{ name: 'tertiary', enabled: false, enabledUntil: '2027-03-01' }
			]
		});
	});

	it('sets a non-default account end date', async () => {
		const { globalSaves } = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false })
					]
				})
			})
		);
		await fireEvent.change(until('secondary'), { target: { value: '2027-02-14' } });
		await settle();
		expect(globalSaves.at(-1)).toEqual({
			autoMerge: true,
			accounts: [
				{ name: 'primary', enabled: true, enabledUntil: null },
				{ name: 'secondary', enabled: true, enabledUntil: '2027-02-14' }
			]
		});
		expect(state('secondary')).toBe('on until 2027-02-14');
	});

	it('clears a stored end date back to no end', async () => {
		const { globalSaves } = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false, enabledUntil: '2027-02-14' })
					]
				})
			})
		);
		await fireEvent.change(until('secondary'), { target: { value: '' } });
		await settle();
		expect(globalSaves.at(-1)?.accounts).toEqual([
			{ name: 'primary', enabled: true, enabledUntil: null },
			{ name: 'secondary', enabled: true, enabledUntil: null }
		]);
	});

	it('puts the toggle back when its save fails, and says why', async () => {
		const fake = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false })
					]
				})
			})
		);
		vi.mocked(fake.api.updateGlobal).mockRejectedValueOnce(new ApiError('database unavailable'));
		await fireEvent.click(toggle('secondary'));
		await settle();
		expect(toggle('secondary').checked).toBe(true);
		expect(screen.getByRole('alert').textContent).toBe('Could not save the global settings: database unavailable');
	});

	it('puts the end date back when its save fails, and says why', async () => {
		const fake = await mount(
			page({
				global: globalSettings({
					accounts: [
						accountSetting({ name: 'primary', default: true }),
						accountSetting({ name: 'secondary', default: false, enabledUntil: '2027-02-14' })
					]
				})
			})
		);
		vi.mocked(fake.api.updateGlobal).mockRejectedValueOnce(new ApiError('database unavailable'));
		await fireEvent.change(until('secondary'), { target: { value: '2027-06-01' } });
		await settle();
		expect(until('secondary').value).toBe('2027-02-14');
		expect(screen.getByRole('alert').textContent).toBe('Could not save the global settings: database unavailable');
	});

	it('shows no accounts section when the global settings offer none', async () => {
		await mount(page({ global: globalSettings({ accounts: [] }) }));
		expect(screen.queryByText('Subscription accounts')).toBeNull();
	});
});
