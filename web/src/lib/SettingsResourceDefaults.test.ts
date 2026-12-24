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

function select(label: string): HTMLSelectElement {
	return screen.getByLabelText<HTMLSelectElement>(label);
}

/** The options of the select labelled label, the chosen one marked. */
function options(label: string): string[] {
	return [...select(label).options].map((o) => (o.selected ? `[${o.textContent}]` : o.textContent!));
}

/** Picks the option labelled option in the select labelled label. */
async function pick(label: string, option: string) {
	const s = select(label);
	s.selectedIndex = [...s.options].findIndex((o) => o.textContent === option);
	await fireEvent.change(s);
	await settle();
}

describe('cores and memory default settings', () => {
	it("shows a project following the global defaults, which follow the deployment's", async () => {
		await mount();
		expect(options('Default cores')).toEqual(['[Global setting (cores:2 (2 cores))]', 'cores:2 (2 cores)', 'cores:8 (8 cores)']);
		expect(options('Default memory')).toEqual([
			"[Global setting (the agent's own pod size)]",
			'memory:4 (4Gi)',
			'memory:16 (16Gi)'
		]);
		expect(options('Global default cores')[0]).toBe('[Deployment default (cores:2 (2 cores))]');
		expect(options('Global default memory')[0]).toBe("[Deployment default (the agent's own pod size)]");
	});

	it("names the global setting a project follows, and the project's own choice", async () => {
		await mount(
			page({
				settings: settings({ resourceDefaults: { cores: 'cores:2', memory: null } }),
				global: globalSettings({ resourceDefaults: { cores: 'cores:8', memory: 'memory:16' } })
			})
		);
		expect(options('Default cores')).toEqual(['Global setting (cores:8 (8 cores))', '[cores:2 (2 cores)]', 'cores:8 (8 cores)']);
		expect(options('Default memory')[0]).toBe('[Global setting (memory:16 (16Gi))]');
		expect(options('Global default cores')[2]).toBe('[cores:8 (8 cores)]');
	});

	it("saves the project's defaults, and null to follow the global setting again", async () => {
		const { saves } = await mount();
		await pick('Default cores', 'cores:8 (8 cores)');
		await pick('Default memory', 'memory:16 (16Gi)');
		await pick('Default cores', 'Global setting (cores:2 (2 cores))');
		expect(saves.map((s) => [s.draft.defaultCores, s.draft.defaultMemory])).toEqual([
			['cores:8', null],
			['cores:8', 'memory:16'],
			[null, 'memory:16']
		]);
	});

	it('keeps a stored default the configuration no longer lists, and refuses to save it', async () => {
		const { saves } = await mount(page({ settings: settings({ resourceDefaults: { cores: 'cores:99', memory: null } }) }));
		expect(options('Default cores')[1]).toBe('[cores:99 (no longer configured)]');
		await pick('Default memory', 'memory:4 (4Gi)');
		expect(saves).toEqual([]);
		expect(screen.getByText('cores:99 is no longer configured: pick another.')).toBeTruthy();
	});

	it('refuses to save a stored memory default the configuration no longer lists', async () => {
		const { saves } = await mount(page({ settings: settings({ resourceDefaults: { cores: null, memory: 'memory:99' } }) }));
		expect(options('Default memory')[1]).toBe('[memory:99 (no longer configured)]');
		await pick('Default cores', 'cores:8 (8 cores)');
		expect(saves).toEqual([]);
		expect(screen.getByText('memory:99 is no longer configured: pick another.')).toBeTruthy();
	});

	it("saves a global default at once with the stored auto merge, and the project's choice names it", async () => {
		const { globalSaves } = await mount();
		await pick('Global default memory', 'memory:4 (4Gi)');
		expect(globalSaves).toEqual([{ autoMerge: true, resourceDefaults: { cores: null, memory: 'memory:4' } }]);
		expect(options('Default memory')[0]).toBe('[Global setting (memory:4 (4Gi))]');
		await pick('Global default memory', "Deployment default (the agent's own pod size)");
		expect(globalSaves.at(-1)).toEqual({ autoMerge: true, resourceDefaults: { cores: null, memory: null } });
	});

	it('puts a global default back when its save fails, and says why', async () => {
		const fake = await mount();
		vi.mocked(fake.api.updateGlobal).mockRejectedValueOnce(new ApiError('database unavailable'));
		await pick('Global default cores', 'cores:8 (8 cores)');
		expect(select('Global default cores').value).toBe('');
		expect(screen.getByRole('alert').textContent).toBe('Could not save the global settings: database unavailable');
	});

	it('shows no default controls when the deployment gives the web app no choices', async () => {
		await mount(page({ global: globalSettings({ coreChoices: [], memoryChoices: [] }) }));
		expect(screen.queryByLabelText('Default cores')).toBeNull();
		expect(screen.queryByLabelText('Global default memory')).toBeNull();
	});
});
