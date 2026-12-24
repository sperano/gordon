import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import SettingsPage from './SettingsPage.svelte';
import type { SettingsPage as Page } from './settings';
import { fakeApi, globalSettings, page, settings } from './settings.fixture';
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

function autoMergeSelect(): HTMLSelectElement {
	return screen.getByLabelText<HTMLSelectElement>('Auto merge');
}

/** The auto-merge choice's options, by label, the chosen one marked. */
function choices(): string[] {
	return [...autoMergeSelect().options].map((o) => (o.selected ? `[${o.textContent}]` : o.textContent!));
}

/** Picks the auto-merge choice labelled label. */
async function pick(label: string) {
	const select = autoMergeSelect();
	select.selectedIndex = [...select.options].findIndex((o) => o.textContent === label);
	await fireEvent.change(select);
	await settle();
}

function globalBox(): HTMLInputElement {
	return screen.getByRole<HTMLInputElement>('checkbox', { name: 'Auto merge new tasks' });
}

describe('auto-merge settings', () => {
	it("shows a project following the global setting, and names the global setting's value", async () => {
		await mount(page({ global: globalSettings({ autoMerge: false }) }));
		expect(choices()).toEqual(['[Global setting (off)]', 'On', 'Off']);
		expect(globalBox().checked).toBe(false);
	});

	it("shows a project's own setting", async () => {
		await mount(page({ settings: settings({ autoMerge: false }) }));
		expect(choices()).toEqual(['Global setting (on)', 'On', '[Off]']);
	});

	it("saves the project's choice, and null to follow the global setting again", async () => {
		const { saves } = await mount();
		await pick('On');
		expect(saves.at(-1)!.draft.autoMerge).toBe(true);
		await pick('Off');
		expect(saves.at(-1)!.draft.autoMerge).toBe(false);
		await pick('Global setting (on)');
		expect(saves.map((s) => s.draft.autoMerge)).toEqual([true, false, null]);
	});

	it("saves the global setting at once, and the project's choice names its new value", async () => {
		const { globalSaves } = await mount();
		await fireEvent.click(globalBox());
		await settle();
		expect(globalSaves).toEqual([{ autoMerge: false }]);
		expect(globalBox().checked).toBe(false);
		expect(choices()[0]).toBe('[Global setting (off)]');
		expect(screen.getByText('Saved the global settings.')).toBeTruthy();
	});

	it('keeps the global setting as stored when its save fails, and says why', async () => {
		const fake = await mount();
		vi.mocked(fake.api.updateGlobal).mockRejectedValueOnce(new ApiError('database unavailable'));
		await fireEvent.click(globalBox());
		await settle();
		expect(globalBox().checked).toBe(true);
		expect(screen.getByRole('alert').textContent).toBe('Could not save the global settings: database unavailable');
	});

	it('says no task takes auto merge while no label is configured', async () => {
		await mount(page({ global: globalSettings({ autoMergeConfigured: false }) }));
		expect(screen.getByText(/No auto-merge label is configured/)).toBeTruthy();
		await settle();
	});

	it('leaves the configured note out while a label is configured', async () => {
		await mount();
		expect(screen.queryByText(/No auto-merge label is configured/)).toBeNull();
	});
});
