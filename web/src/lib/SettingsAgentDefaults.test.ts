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

/** The help line the select labelled label is described by. */
function help(label: string): string {
	return document.getElementById(select(label).getAttribute('aria-describedby')!)!.textContent!;
}

/** The hint naming the Sessions answering now. */
function answering(): string {
	return screen.getByText(/Asks and the project chat go to/).textContent!.replace(/\s+/g, ' ').trim();
}

describe('default agent settings', () => {
	it("offers the project's Sessions, following the global setting by default", async () => {
		await mount();
		expect(options('Chat agent')).toEqual([
			'[Global setting (none: claude-fable, the ask Session)]',
			'claude-fable (ask-gordon)',
			'gpt-sol (ask-gordon-gpt)'
		]);
		expect(options('Planning agent')[0]).toBe('[Global setting (none: claude-fable, the ask Session)]');
		expect(answering()).toContain('go to ask-gordon (claude-fable), Plan and ask-first to ask-gordon (claude-fable).');
	});

	it('names a global agent the project follows, or why its ask Session answers instead', async () => {
		await mount(page({ global: globalSettings({ agentDefaults: { implementation: null, chat: 'gpt-sol', plan: 'deepseek' } }) }));
		expect(options('Chat agent')[0]).toBe('[Global setting (gpt-sol)]');
		expect(options('Planning agent')[0]).toBe('[Global setting (deepseek has no Session here: claude-fable, the ask Session)]');
		expect(answering()).toContain('go to ask-gordon-gpt (gpt-sol), Plan and ask-first to ask-gordon (claude-fable).');
	});

	it("saves the project's chat and planning agents, and null to follow the global one again", async () => {
		const { saves } = await mount();
		await pick('Chat agent', 'gpt-sol (ask-gordon-gpt)');
		await pick('Planning agent', 'claude-fable (ask-gordon)');
		await pick('Chat agent', 'Global setting (none: claude-fable, the ask Session)');
		expect(saves.map((s) => [s.draft.chatAgent, s.draft.planAgent])).toEqual([
			['gpt-sol', null],
			['gpt-sol', 'claude-fable'],
			[null, 'claude-fable']
		]);
		expect(answering()).toContain('go to ask-gordon (claude-fable), Plan and ask-first to ask-gordon (claude-fable).');
	});

	it('keeps a stored agent no Session runs any more, and refuses to save it', async () => {
		const { saves } = await mount(page({ settings: settings({ sessionAgents: { chat: 'deepseek', plan: null } }) }));
		expect(options('Chat agent')[1]).toBe('[deepseek (no Session runs it)]');
		await pick('Planning agent', 'gpt-sol (ask-gordon-gpt)');
		expect(saves).toEqual([]);
		expect(screen.getByText('No Session of this project runs deepseek: pick another.')).toBeTruthy();
	});

	it('shows no chat or planning control in a project without Sessions', async () => {
		await mount(page({ askLane: null, sessions: [] }));
		expect(screen.queryByLabelText('Chat agent')).toBeNull();
		expect(screen.getByText('No chat lane here: no Session answers asks or plans.')).toBeTruthy();
	});

	it('saves a global default agent at once with the others as stored, and the project follows it', async () => {
		const { globalSaves } = await mount();
		expect(options('Global implementation agent')).toEqual([
			'[Configuration default (claude-opus)]',
			'claude-fable',
			'claude-opus',
			'gpt-sol'
		]);
		await pick('Global chat agent', 'gpt-sol');
		expect(globalSaves).toEqual([{ autoMerge: true, agentDefaults: { implementation: null, chat: 'gpt-sol', plan: null } }]);
		expect(options('Chat agent')[0]).toBe('[Global setting (gpt-sol)]');
		await pick('Global implementation agent', 'claude-opus');
		expect(globalSaves.at(-1)).toEqual({
			autoMerge: true,
			agentDefaults: { implementation: 'claude-opus', chat: 'gpt-sol', plan: null }
		});
		await pick('Global chat agent', "None: each project's ask Session");
		expect(globalSaves.at(-1)?.agentDefaults).toEqual({ implementation: 'claude-opus', chat: null, plan: null });
	});

	it("names the agent each global default's none resolves to", async () => {
		await mount(page({ global: globalSettings({ defaultVariant: 'gpt-sol' }) }));
		expect(options('Global implementation agent')[0]).toBe('[Configuration default (gpt-sol)]');
		expect(help('Global implementation agent')).toMatch(/ None: the project's auto-assign agent, else gpt-sol\.$/);
		expect(options('Global chat agent')[0]).toBe("[None: each project's ask Session]");
		expect(options('Global planning agent')[0]).toBe("[None: each project's ask Session]");
	});

	it('describes each global default agent in its own help line', async () => {
		await mount();
		expect(help('Global implementation agent')).toBe(
			"The agent a new task takes in a project without settings, and the one a new project's settings start with. " +
				"A project with settings keeps its own default agent. None: the project's auto-assign agent, else claude-opus."
		);
		expect(help('Global chat agent')).toBe(
			"Answers a task's asks and the project chat, in every project whose own setting follows this one and that has " +
				"a Session running this agent; elsewhere the project's ask Session answers."
		);
		expect(help('Global planning agent')).toBe(
			'Answers Plan and ask-first, in every project whose own setting follows this one and that has a Session ' +
				"running this agent; elsewhere the project's ask Session answers."
		);
	});

	it('keeps a stored global agent the configuration lost on show', async () => {
		await mount(page({ global: globalSettings({ agentDefaults: { implementation: null, chat: null, plan: 'retired' } }) }));
		expect(options('Global planning agent')[1]).toBe('[retired (no longer configured)]');
	});

	it('puts a global default agent back when its save fails, and says why', async () => {
		const fake = await mount();
		vi.mocked(fake.api.updateGlobal).mockRejectedValueOnce(new ApiError('database unavailable'));
		await pick('Global planning agent', 'gpt-sol');
		expect(select('Global planning agent').value).toBe('');
		expect(screen.getByRole('alert').textContent).toBe('Could not save the global settings: database unavailable');
	});
});
