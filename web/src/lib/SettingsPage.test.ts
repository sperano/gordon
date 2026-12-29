import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import SettingsPage from './SettingsPage.svelte';
import type { SettingsPage as Page } from './settings';
import { askLane, fakeApi, page, READ_AT, SAVED_AT, settings } from './settings.fixture';
import { fakeTokensApi } from './apitokens.fixture';
import { globalChat } from './globalchat.fixture';

const NOW = Date.parse('2026-12-07T13:00:00Z');

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

async function mount(first: Page | null = page(), project: string | null = 'gordon') {
	const fake = fakeApi(first);
	render(SettingsPage, { project, api: fake.api, tokens: fakeTokensApi().api, now: () => NOW });
	await settle();
	return fake;
}

function field<T extends HTMLElement = HTMLInputElement>(name: string): T {
	return screen.getByLabelText<T>(name);
}

function button(name: string): HTMLButtonElement {
	return screen.getByRole<HTMLButtonElement>('button', { name });
}

async function choose(name: string, value: string) {
	await fireEvent.change(field<HTMLSelectElement>(name), { target: { value } });
}

function efforts(): string[] {
	return within(screen.getByRole('group', { name: 'Effort' }))
		.queryAllByRole('radio')
		.map((r) => r.parentElement!.textContent!.trim());
}

describe('SettingsPage', () => {
	it('shows the project\'s settings, who edited them and when', async () => {
		const { api } = await mount();
		expect(api.load).toHaveBeenCalledWith('gordon');
		expect(screen.getByRole('heading', { level: 2, name: 'gordon · project settings' })).toBeTruthy();
		expect(field<HTMLSelectElement>('Implementation agent').value).toBe('gpt-sol');
		expect(field<HTMLSelectElement>('Mode').value).toBe('DO');
		expect([...field<HTMLSelectElement>('Mode').options].map((o) => o.textContent)).toEqual(['chat', 'do']);
		expect(efforts()).toEqual(["The agent's own", 'low', 'medium', 'high', 'xhigh']);
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'high' }).checked).toBe(true);
		expect(field('Parallel slots').value).toBe('2');
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'pr-challenger' }).checked).toBe(true);
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'idiomatic-go' }).checked).toBe(false);
		const form = screen.getByRole('form', { name: 'gordon settings' });
		expect(form.textContent).toContain('Last edited by eric');
		const time = form.querySelector('time')!;
		expect(time.getAttribute('datetime')).toBe(READ_AT);
		expect(time.textContent).toBe('2h ago');
		expect(time.getAttribute('title')).toBe('Dec 7, 2026, 10:00 UTC');
		expect(form.textContent!.replace(/\s+/g, ' ')).toContain('the save is refused and nothing is written');
		expect(screen.getByText(/sperano\/gordon/)).toBeTruthy();
	});

	it('picks the project from a menu of every configured one, and links the new-project form', async () => {
		await mount();
		const picker = field<HTMLSelectElement>('Project');
		expect([...picker.options].map((o) => o.value)).toEqual(['gordon', 'wiki']);
		expect(picker.value).toBe('gordon');
		expect(screen.queryByRole('navigation', { name: 'Projects' })).toBeNull();
		expect(screen.getByRole('link', { name: 'New project' }).getAttribute('href')).toBe('/projects/new');
	});

	it('loads the settings page of the project picked', async () => {
		const go = vi.fn();
		render(SettingsPage, { project: 'gordon', api: fakeApi(page()).api, tokens: fakeTokensApi().api, now: () => NOW, go });
		await settle();
		await choose('Project', 'wiki');
		expect(go.mock.calls).toEqual([['/settings/wiki']]);
	});

	it('links each section shown, global settings included, to an element of the page', async () => {
		await mount();
		const nav = screen.getByRole('navigation', { name: 'Settings sections' });
		const links = within(nav).getAllByRole('link');
		expect(links.map((l) => [l.textContent, l.getAttribute('href')])).toEqual([
			['Project settings', '#project'],
			['Global settings', '#global'],
			['Sidebar', '#sidebar'],
			['API tokens', '#api-tokens']
		]);
		expect(document.getElementById('project')!.querySelector('h2')!.textContent).toBe('gordon · project settings');
		expect(document.getElementById('global')!.querySelector('h2')!.textContent).toBe('Global settings');
		expect(document.getElementById('sidebar')!.querySelector('h2')!.textContent).toBe('Sidebar');
		expect(document.getElementById('api-tokens')!.querySelector('h2')!.textContent).toBe('API tokens');
	});

	it('links the global chat and tags sections when both are shown, in the page\'s order', async () => {
		const chat = { load: vi.fn(async () => globalChat()), setTemplate: vi.fn() };
		const tags = { list: vi.fn(async () => []), set: vi.fn(), update: vi.fn(), remove: vi.fn() };
		render(SettingsPage, { project: 'gordon', api: fakeApi(page()).api, tokens: fakeTokensApi().api, now: () => NOW, globalChat: chat, tags });
		await settle();
		const nav = screen.getByRole('navigation', { name: 'Settings sections' });
		expect(within(nav).getAllByRole('link').map((l) => [l.textContent, l.getAttribute('href')])).toEqual([
			['Project settings', '#project'],
			['Global settings', '#global'],
			['Global chat', '#global-chat'],
			['Tags', '#tags'],
			['Sidebar', '#sidebar'],
			['API tokens', '#api-tokens']
		]);
		expect(document.getElementById('global-chat')!.querySelector('h2')!.textContent).toBe('Global chat');
		expect(document.getElementById('tags')!.querySelector('h2')!.textContent).toBe('Tags');
	});

	it('shows the section the address names once the page is read', async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			render(SettingsPage, { project: 'gordon', api: fakeApi(page()).api, tokens: fakeTokensApi().api, now: () => NOW, hash: '#global' });
			await settle();
			expect(scroll.mock.contexts).toEqual([document.getElementById('global')]);
		} finally {
			scroll.mockRestore();
		}
	});

	it('scrolls nowhere without a fragment', async () => {
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			await mount();
			expect(scroll).not.toHaveBeenCalled();
		} finally {
			scroll.mockRestore();
		}
	});

	it('says settings never edited were seeded', async () => {
		await mount(page({ settings: settings({ updatedBy: null }) }));
		expect(screen.getByRole('form', { name: 'gordon settings' }).textContent).toContain('Never edited: these are the defaults the worker seeded');
	});

	it('saves a change as it is made, with no Save or Reset to press', async () => {
		const { saves } = await mount();
		expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Reset' })).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('');
		await choose('Mode', 'ASK');
		await settle();
		expect(saves.map((s) => s.draft.defaultMode)).toEqual(['ASK']);
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('saves the slots once the field is left, not while they are typed', async () => {
		const { saves } = await mount();
		const slots = field('Parallel slots');
		await fireEvent.input(slots, { target: { value: '' } });
		await fireEvent.input(slots, { target: { value: '5' } });
		await settle();
		expect(saves).toEqual([]);
		expect(screen.queryByRole('alert')).toBeNull();
		await fireEvent.change(slots, { target: { value: '5' } });
		await settle();
		expect(saves.map((s) => s.draft.concurrencySlots)).toEqual([5]);
	});

	it('sends nothing for a change put back before it is committed', async () => {
		const { saves } = await mount();
		const slots = field('Parallel slots');
		await fireEvent.input(slots, { target: { value: '7' } });
		await fireEvent.input(slots, { target: { value: '2' } });
		await fireEvent.change(slots, { target: { value: '2' } });
		await settle();
		expect(saves).toEqual([]);
		expect(screen.getByRole('status').textContent).toBe('');
	});

	it('follows the agent: its efforts, and an effort it does not take is dropped', async () => {
		await mount();
		await choose('Implementation agent', 'deepseek');
		expect(efforts()).toEqual([]);
		expect(screen.getByText('deepseek takes no effort setting.')).toBeTruthy();
		await choose('Implementation agent', 'claude-opus');
		expect(efforts()).toEqual(["The agent's own", 'low', 'medium', 'high', 'xhigh', 'max']);
		expect(screen.getByRole<HTMLInputElement>('radio', { name: "The agent's own" }).checked).toBe(true);
	});

	it('saves each change against the settings the last save returned', async () => {
		const { saves } = await mount();
		await choose('Implementation agent', 'claude-opus');
		await settle();
		await choose('Mode', 'ASK');
		await settle();
		await fireEvent.click(screen.getByRole('radio', { name: 'max' }));
		await settle();
		await fireEvent.input(field('Parallel slots'), { target: { value: '5' } });
		await fireEvent.change(field('Parallel slots'), { target: { value: '5' } });
		await settle();
		await fireEvent.click(screen.getByRole('checkbox', { name: 'idiomatic-go' }));
		await settle();
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Fix review suggestions' }));
		await settle();
		expect(saves.map((s) => s.readAt)).toEqual([READ_AT, SAVED_AT, SAVED_AT, SAVED_AT, SAVED_AT, SAVED_AT]);
		// claude-opus takes high too: the agent's change keeps the effort.
		expect(saves[0].draft.defaultEffort).toBe('high');
		expect(saves.at(-1)).toEqual({
			project: 'gordon',
			draft: {
				color: '',
				defaultAgent: 'claude-opus',
				defaultMode: 'ASK',
				defaultEffort: 'max',
				reviewers: ['pr-challenger', 'idiomatic-go'],
				concurrencySlots: 5,
				fixSuggestions: false,
				autoMerge: null,
				defaultCores: null,
				defaultMemory: null,
				chatAgent: null,
				planAgent: null
			},
			readAt: SAVED_AT
		});
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
		expect(screen.getByRole('form', { name: 'gordon settings' }).querySelector('time')!.getAttribute('datetime')).toBe(SAVED_AT);
	});

	it('refuses bad slots beside the field without sending', async () => {
		const { saves } = await mount();
		const slots = field('Parallel slots');
		await fireEvent.input(slots, { target: { value: '101' } });
		await fireEvent.change(slots, { target: { value: '101' } });
		await settle();
		expect(saves).toEqual([]);
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toBe('Give a whole number from 0 (unbounded) to 100.');
		expect(slots.getAttribute('aria-invalid')).toBe('true');
		expect(slots.getAttribute('aria-describedby')).toBe(alert.id);
	});

	it('puts the API\'s refusal beside the field it names', async () => {
		const { api } = await mount();
		vi.mocked(api.update).mockRejectedValueOnce(
			new ApiError('invalid project settings: default_effort "high": agent gpt-sol takes ["low"]')
		);
		await choose('Mode', 'ASK');
		await settle();
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toBe('default_effort "high": agent gpt-sol takes ["low"]');
		expect(screen.getByRole('group', { name: 'Effort' }).getAttribute('aria-describedby')).toBe(alert.id);
		expect(field<HTMLSelectElement>('Mode').value).toBe('ASK');
	});

	it('offers a reload when the settings were edited elsewhere, and reads them again', async () => {
		const { api, set } = await mount();
		vi.mocked(api.update).mockRejectedValueOnce(
			new ApiError('the settings were edited since you read them: reload, then edit again')
		);
		await choose('Mode', 'ASK');
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not save the settings: the settings were edited since you read them');
		set(page({ settings: settings({ defaultAgent: 'claude-opus', updatedBy: 'someone' }) }));
		await fireEvent.click(button('Reload the settings'));
		await settle();
		expect(api.load).toHaveBeenCalledTimes(2);
		expect(field<HTMLSelectElement>('Implementation agent').value).toBe('claude-opus');
		expect(field<HTMLSelectElement>('Mode').value).toBe('DO');
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('shows another failure without a reload, keeping the edit, and saves it again on demand', async () => {
		const { api, saves } = await mount();
		vi.mocked(api.update).mockRejectedValueOnce(new ApiError('database unavailable'));
		await choose('Mode', 'ASK');
		await settle();
		expect(screen.getByRole('alert').querySelector('p')!.textContent).toBe('Could not save the settings: database unavailable');
		expect(screen.queryByRole('button', { name: 'Reload the settings' })).toBeNull();
		expect(field<HTMLSelectElement>('Mode').value).toBe('ASK');
		expect(saves).toEqual([]);
		await fireEvent.click(button('Retry the save'));
		await settle();
		expect(saves.map((s) => [s.draft.defaultMode, s.readAt])).toEqual([['ASK', READ_AT]]);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('status').textContent).toBe('Saved gordon settings.');
	});

	it('keeps an agent the configuration lost on show, and asks for another', async () => {
		const { saves } = await mount(page({ settings: settings({ defaultAgent: 'retired', defaultEffort: null }) }));
		expect(field<HTMLSelectElement>('Implementation agent').value).toBe('retired');
		await choose('Mode', 'ASK');
		await settle();
		expect(saves).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('retired is not a configured agent: pick one.');
	});

	it('shows the ask lane as configured and as the transcripts have it, with nothing to press', async () => {
		await mount();
		const lane = screen.getByRole('region', { name: 'Warm pod (chat lane)' });
		const rows = [...lane.querySelectorAll('dt')].map((dt) => [dt.textContent, dt.nextElementSibling!.textContent!.replace(/\s+/g, ' ').trim()]);
		expect(rows).toEqual([
			['Session', 'ask-gordon'],
			['Agent', 'claude-fable'],
			['Turn timeout', '30 minutes'],
			['Last chat message', '4h ago on task 12'],
			['Last reply', '5h ago on task 11, interrupted']
		]);
		expect(within(lane).getByRole('link', { name: 'task 12' }).getAttribute('href')).toBe('/tasks/12');
		expect([...lane.querySelectorAll('time')].map((t) => t.getAttribute('title'))).toEqual(['Dec 7, 2026, 09:00 UTC', 'Dec 7, 2026, 08:00 UTC']);
		expect(lane.textContent).toContain('Whether the pod is running, idle or suspended is not shown');
		expect(within(lane).queryAllByRole('button')).toEqual([]);
		expect(lane.querySelectorAll('input, select, textarea')).toHaveLength(0);
	});

	it('says so when the lane never answered, and when the project has none', async () => {
		await mount(page({ askLane: askLane({ lastAsk: null, lastReply: null }) }));
		const lane = screen.getByRole('region', { name: 'Warm pod (chat lane)' });
		expect(lane.textContent).toMatch(/Last chat message\s*none yet/);
		expect(lane.textContent).toMatch(/Last reply\s*none yet/);
	});

	it('explains a project without an ask lane, in the lane and beside the mode', async () => {
		await mount(page({ askLane: null }));
		expect(screen.getByRole('region', { name: 'Warm pod (chat lane)' }).textContent).toContain('gordon has no chat lane');
		const hint = screen.getByText('No chat lane here: with chat, a new task takes do.');
		expect(field('Mode').getAttribute('aria-describedby')).toBe(hint.id);
	});

	it('says so for a project the worker has not seeded, with no form', async () => {
		await mount(page({ settings: null }));
		expect(screen.getByText(/gordon has no settings yet/)).toBeTruthy();
		expect(screen.queryByRole('form', { name: 'gordon settings' })).toBeNull();
		expect(screen.getByRole('region', { name: 'Warm pod (chat lane)' })).toBeTruthy();
		expect(screen.getByRole('region', { name: 'API tokens' })).toBeTruthy();
	});

	it('says so when no project is configured', async () => {
		const { api } = await mount(null, null);
		expect(api.load).toHaveBeenCalledWith(null);
		expect(screen.getByText('No project is configured: there are no settings to show.')).toBeTruthy();
		// The tokens are no project's: their section stays.
		expect(screen.getByRole('form', { name: 'Mint a token' })).toBeTruthy();
	});

	it('shows a failed read and reads again on demand', async () => {
		const fake = fakeApi();
		vi.mocked(fake.api.load).mockRejectedValueOnce(new ApiError('no such project'));
		render(SettingsPage, { project: 'nowhere', api: fake.api, tokens: fakeTokensApi().api, now: () => NOW });
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not read the settings: no such project');
		await fireEvent.click(button('Try again'));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByRole('form', { name: 'gordon settings' })).toBeTruthy();
	});

	it('shows the tags section only with its API', async () => {
		await mount();
		expect(screen.queryByRole('heading', { name: 'Tags' })).toBeNull();
		cleanup();
		const tags = { list: vi.fn(async () => []), set: vi.fn(), update: vi.fn(), remove: vi.fn() };
		render(SettingsPage, { project: 'gordon', api: fakeApi().api, tokens: fakeTokensApi().api, now: () => NOW, tags });
		await settle();
		expect(screen.getByRole('heading', { name: 'Tags' })).toBeTruthy();
		expect(tags.list).toHaveBeenCalledTimes(1);
	});

	it("offers the project settings' color presets on each tag", async () => {
		const tags = {
			list: vi.fn(async () => [{ name: 'web', color: '#000001', tasks: 1 }]),
			set: vi.fn(),
			update: vi.fn(),
			remove: vi.fn()
		};
		const api = fakeApi(page({ colorPresets: ['#000011', '#000022'] })).api;
		render(SettingsPage, { project: 'gordon', api, tokens: fakeTokensApi().api, now: () => NOW, tags });
		await settle();
		const picks = screen.getAllByRole('button', { name: /^Color #0000\d\d for web$/ });
		expect(picks.map((b) => b.getAttribute('title'))).toEqual(['#000011', '#000022']);
	});
});
