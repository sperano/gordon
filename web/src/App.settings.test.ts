// The settings page and the new-project form from the shell, through the
// web API's transport.
import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';
import { OPTIONS } from './lib/newproject.fixture';
import { tokens } from './lib/apitokens.fixture';
import { projectEntry } from './lib/board.fixture';
import { globalSettings, page, settings } from './lib/settings.fixture';
import { globalChat } from './lib/globalchat.fixture';
import { HIDE_ARCHIVED_STORAGE_KEY } from './lib/sidebarprefs';
import { memoryStore } from './lib/storage.fixture';

/** No project has a chat, so the shell sends no chat read through fetchFn. */
const loadChatProjects = async (): Promise<string[]> => [];

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });

interface Body {
	query: string;
	variables: Record<string, unknown>;
}

/** A web API answering the settings and new-project queries, recording
 * each body, and the API tokens and tags sections', recording those apart. */
function api(savedColor: (draft: string) => string = (draft) => draft) {
	const bodies: Body[] = [];
	const tokenBodies: Body[] = [];
	const tagBodies: Body[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		const body = JSON.parse(init.body as string) as Body;
		if (body.query.includes('apiTokens')) {
			tokenBodies.push(body);
			return new Response(JSON.stringify({ data: { apiTokens: tokens() } }), { status: 200 });
		}
		if (body.query.includes('globalChat')) {
			return new Response(JSON.stringify({ data: { globalChat: globalChat() } }), { status: 200 });
		}
		if (body.query.includes('query Tags')) {
			tagBodies.push(body);
			return new Response(JSON.stringify({ data: { tags: [{ name: 'web', color: '#000001', tasks: 2 }] } }), {
				status: 200
			});
		}
		bodies.push(body);
		let data: unknown;
		if (body.query.includes('updateProjectSettings')) {
			const draft = (body.variables.settings as Parameters<typeof settings>[0]) ?? {};
			data = {
				updateProjectSettings: settings({
					...draft,
					color: savedColor(draft.color ?? ''),
					updatedAt: '2026-12-07T12:00:00Z'
				})
			};
		} else if (body.query.includes('projectSettings')) {
			data = {
				projectSettings: page({ project: (body.variables.project as string | null) ?? 'gordon' }),
				projectList: [],
				globalSettings: globalSettings()
			};
		} else if (body.query.includes('newProjectOptions')) {
			data = { newProjectOptions: OPTIONS };
		} else {
			data = { onboardProject: { project: 'hollingsworth', command: 'create-task', duplicate: false } };
		}
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, tokenBodies, tagBodies, fetchFn };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function mount(
	pathname: string,
	fetchFn: Fetch,
	projectEntries = [] as ReturnType<typeof projectEntry>[],
	store: Storage = memoryStore(),
	extra: { go?: (href: string) => void; hash?: string } = {}
) {
	const load = vi.fn(async () => EMPTY);
	render(App, {
		loadLimits,
		loadProjects: async () => projectEntries,
		pathname,
		load,
		now: () => Date.parse('2026-12-07T13:00:00Z'),
		fetchFn,
		loadChatProjects,
		newKey: () => 'key-1',
		store,
		...extra
	});
	return load;
}

describe('App settings', () => {
	it('links the settings from the navigation', async () => {
		const { fetchFn } = api();
		mount('/', fetchFn);
		await settle();
		const link = screen.getByRole('link', { name: 'Settings' });
		expect(link.getAttribute('href')).toBe('/settings');
		expect(link.getAttribute('aria-current')).toBeNull();
	});

	it.each([
		['/settings', 'gordon/Settings', null],
		['/settings/wiki', 'wiki/Settings', 'wiki']
	])('shows the settings at %s without reading the inbox', async (path, heading, project) => {
		const { bodies, fetchFn } = api();
		const load = mount(path, fetchFn);
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(heading);
		expect(screen.getByRole('link', { name: 'Settings' }).getAttribute('aria-current')).toBe('page');
		expect(bodies.map((b) => b.variables)).toEqual([{ project }]);
		expect(screen.getByRole('form', { name: `${project ?? 'gordon'} settings` })).toBeTruthy();
		expect(load).not.toHaveBeenCalled();
	});

	it('loads the project picked on the settings page through its go', async () => {
		const { fetchFn } = api();
		const go = vi.fn();
		mount('/settings/gordon', fetchFn, [], memoryStore(), { go });
		await settle();
		await fireEvent.change(screen.getByLabelText('Project'), { target: { value: 'wiki' } });
		expect(go.mock.calls).toEqual([['/settings/wiki']]);
	});

	it('shows the global settings at /settings#global', async () => {
		const { fetchFn } = api();
		const scroll = vi.spyOn(Element.prototype, 'scrollIntoView');
		try {
			mount('/settings', fetchFn, [], memoryStore(), { hash: '#global' });
			await settle();
			expect(scroll.mock.contexts).toEqual([document.getElementById('global')]);
		} finally {
			scroll.mockRestore();
		}
	});

	it('shows the API tokens on the settings page', async () => {
		const { tokenBodies, fetchFn } = api();
		mount('/settings', fetchFn);
		await settle();
		expect(tokenBodies).toHaveLength(1);
		expect(screen.getByRole('region', { name: 'API tokens' }).textContent).toContain('laptop');
	});

	it('shows the tags on the settings page', async () => {
		const { tagBodies, fetchFn } = api();
		mount('/settings', fetchFn);
		await settle();
		expect(tagBodies).toHaveLength(1);
		expect((screen.getByLabelText('Name of web') as HTMLInputElement).value).toBe('web');
	});

	it('shows the global chat section on the settings page, its chosen model selected', async () => {
		const { fetchFn } = api();
		mount('/settings', fetchFn);
		await settle();
		const section = screen.getByRole('region', { name: 'Global chat' });
		const select = within(section).getByRole('combobox', { name: 'Model' }) as HTMLSelectElement;
		expect(select.value).toBe('claude');
	});

	it('saves an edit through the mutation as it is made, against the time the settings were read', async () => {
		const { bodies, fetchFn } = api();
		mount('/settings/gordon', fetchFn);
		await settle();
		await fireEvent.change(screen.getByLabelText('Mode'), { target: { value: 'ASK' } });
		await settle();
		expect(bodies[1].query).toContain('updateProjectSettings');
		expect(bodies[1].variables).toEqual({
			project: 'gordon',
			settings: { color: '', defaultAgent: 'gpt-sol', defaultMode: 'ASK', defaultEffort: 'high', reviewers: ['pr-challenger'], concurrencySlots: 2, fixSuggestions: true, autoMerge: null, resourceDefaults: { cores: null, memory: null }, sessionAgents: { chat: null, plan: null } },
			ifUpdatedAt: '2026-12-07T10:00:00.123456Z'
		});
		expect(screen.getByRole('status').textContent).toContain('Saved');
	});

	it('updates the sidebar when a project color is added or changed', async () => {
		const draftAddedColor = '#123abc';
		const savedAddedColor = '#abcdef';
		const draftChangedColor = '#456789';
		const savedChangedColor = '#fedcba';
		const savedColors = new Map([
			[draftAddedColor, savedAddedColor],
			[draftChangedColor, savedChangedColor]
		]);
		const { fetchFn } = api((draft) => savedColors.get(draft) ?? draft);
		mount('/settings/gordon', fetchFn, [projectEntry('gordon'), projectEntry('vigie')]);
		await settle();
		const projectRegion = screen.getByRole('region', { name: 'Projects' });
		const gordonLink = projectRegion.querySelector<HTMLAnchorElement>('a[href="/board/gordon"]')!;
		const vigieLink = projectRegion.querySelector<HTMLAnchorElement>('a[href="/board/vigie"]')!;
		expect(gordonLink.querySelector('.swatch')).toBeNull();
		expect(vigieLink.querySelector('.swatch')).toBeNull();

		const custom = screen.getByLabelText(/Custom/);
		await fireEvent.input(custom, { target: { value: draftAddedColor } });
		await fireEvent.change(custom);
		await settle();
		expect(gordonLink.querySelector<HTMLElement>('.swatch')?.style.background).toBe('rgb(171, 205, 239)');
		expect(vigieLink.querySelector('.swatch')).toBeNull();

		await fireEvent.input(custom, { target: { value: draftChangedColor } });
		await fireEvent.change(custom);
		await settle();
		expect(gordonLink.querySelector<HTMLElement>('.swatch')?.style.background).toBe('rgb(254, 220, 186)');
		expect(vigieLink.querySelector('.swatch')).toBeNull();

		await fireEvent.click(screen.getByLabelText('None'));
		await settle();
		expect(gordonLink.querySelector('.swatch')).toBeNull();
		expect(vigieLink.querySelector('.swatch')).toBeNull();
	});

	it('typing n in a settings field opens no quick add', async () => {
		const { fetchFn } = api();
		mount('/settings/gordon', fetchFn);
		await settle();
		await fireEvent.keyDown(screen.getByLabelText('Parallel slots'), { key: 'n' });
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it('shows the new-project form at /projects/new and sends its answers', async () => {
		const { bodies, fetchFn } = api();
		mount('/projects/new', fetchFn);
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('New project');
		expect(screen.getByRole('link', { name: 'Settings' }).getAttribute('aria-current')).toBe('page');
		await fireEvent.input(screen.getByLabelText('Repository name'), { target: { value: 'courge' } });
		await fireEvent.click(screen.getByRole('radio', { name: 'Existing: adopt it as it is' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Start onboarding' }));
		await settle();
		expect(bodies[1].query).toContain('onboardProject');
		expect(bodies[1].variables).toEqual({
			key: 'key-1',
			start: true,
			project: { name: 'courge', existing: true, agentConfigs: null, ciChecks: null }
		});
		expect(screen.getByRole('status').textContent).toContain('Onboard sperano/courge');
	});

	it('hides the archived projects from the sidebar from the settings page, and keeps the choice', async () => {
		const { fetchFn } = api();
		const store = memoryStore();
		mount('/settings/gordon', fetchFn, [projectEntry('gordon'), projectEntry('old', { archived: true })], store);
		await settle();
		const listed = () => within(screen.getByRole('region', { name: 'Projects' })).getAllByRole('link').map((a) => a.textContent);
		const box = screen.getByRole('checkbox', { name: 'Hide the archived projects' }) as HTMLInputElement;
		expect(box.checked).toBe(false);
		expect(listed()).toEqual(['gordon', 'old']);
		await fireEvent.click(box);
		expect(listed()).toEqual(['gordon']);
		expect(store.getItem(HIDE_ARCHIVED_STORAGE_KEY)).toBe('true');
		await fireEvent.click(box);
		expect(listed()).toEqual(['gordon', 'old']);
		expect(store.getItem(HIDE_ARCHIVED_STORAGE_KEY)).toBe('false');
	});

	it('reads the kept choice when the app starts', async () => {
		const { fetchFn } = api();
		const store = memoryStore({ [HIDE_ARCHIVED_STORAGE_KEY]: 'true' });
		mount('/settings/gordon', fetchFn, [projectEntry('gordon'), projectEntry('old', { archived: true })], store);
		await settle();
		const sidebar = screen.getByRole('region', { name: 'Projects' });
		expect(within(sidebar).getAllByRole('link').map((a) => a.textContent)).toEqual(['gordon']);
		const box = screen.getByRole('checkbox', { name: 'Hide the archived projects' }) as HTMLInputElement;
		expect(box.checked).toBe(true);
	});
});
