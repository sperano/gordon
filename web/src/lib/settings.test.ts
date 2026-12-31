import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	agentEfforts,
	autoMergeLabel,
	changed,
	coreOptions,
	draftOf,
	draftProblems,
	globalDefaultLabel,
	inputOf,
	isConflict,
	loadSettings,
	refusedField,
	settingsHref,
	settingsSections,
	settle,
	timeoutLabel,
	projectsByName,
	unarchivedProjects,
	updateGlobalSettings,
	updateSettings
} from './settings';
import { globalSettings, page, READ_AT, settings } from './settings.fixture';

function answering(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('settings data', () => {
	it('reads a project\'s page, and the first project\'s for none', async () => {
		const { bodies, fetchFn } = answering({ projectSettings: page(), projectList: [] });
		expect((await loadSettings(fetchFn, 'gordon'))?.project).toBe('gordon');
		await loadSettings(fetchFn, null);
		expect(bodies.map((b) => b.variables)).toEqual([{ project: 'gordon' }, { project: null }]);
		expect(bodies[0].query).toContain('askLane');
	});

	it('reads the global settings with the page', async () => {
		const { global, ...project } = page();
		const { bodies, fetchFn } = answering({
			projectSettings: project,
			projectList: [],
			globalSettings: globalSettings({ autoMerge: false })
		});
		expect((await loadSettings(fetchFn, 'gordon'))?.global).toEqual(globalSettings({ autoMerge: false }));
		expect(global.autoMerge).toBe(true);
		expect(bodies[0].query).toContain(
			'globalSettings { autoMerge autoMergeConfigured resourceDefaults { cores memory } ' +
				'coreChoices { name cores default } memoryChoices { name memory default } ' +
				'accounts { name enabled enabledUntil default offered } agentDefaults { implementation chat plan } agents ' +
				'defaultVariant updatedAt updatedBy }'
		);
		expect(bodies[0].query).toContain('sessions { session agent }');
	});

	it('sends the global settings and answers the stored ones', async () => {
		const saved = globalSettings({ autoMerge: false, updatedBy: 'eric' });
		const { bodies, fetchFn } = answering({ updateGlobalSettings: saved });
		expect(await updateGlobalSettings(fetchFn, { autoMerge: false })).toEqual(saved);
		expect(bodies[0].query).toContain('updateGlobalSettings(settings: $settings)');
		expect(bodies[0].variables).toEqual({ settings: { autoMerge: false } });
	});

	it.each([
		[null, true, 'Global setting (on)'],
		[null, false, 'Global setting (off)'],
		[true, false, 'On'],
		[false, true, 'Off']
	])('labels the auto-merge choice %s with the global setting %s as %s', (value, global, label) => {
		expect(autoMergeLabel(value, global)).toBe(label);
	});

	it('answers null when no project is configured', async () => {
		expect(await loadSettings(answering({ projectSettings: null, projectList: [] }).fetchFn, null)).toBeNull();
	});

	it('leaves the archived projects out of the project switch', async () => {
		const { bodies, fetchFn } = answering({
			projectSettings: page({ projects: ['gordon', 'old', 'wiki'] }),
			projectList: [
				{ name: 'gordon', archived: false },
				{ name: 'old', archived: true },
				{ name: 'wiki', archived: false }
			]
		});
		expect((await loadSettings(fetchFn, 'gordon'))?.projects).toEqual(['gordon', 'wiki']);
		expect(bodies[0].query).toContain('projectList { name archived }');
	});

	it('keeps the page\'s own archived project in the switch it reads', async () => {
		const { fetchFn } = answering({
			projectSettings: page({ project: 'old', projects: ['gordon', 'old', 'older'] }),
			projectList: [
				{ name: 'gordon', archived: false },
				{ name: 'old', archived: true },
				{ name: 'older', archived: true }
			]
		});
		expect((await loadSettings(fetchFn, null))?.projects).toEqual(['gordon', 'old']);
	});

	it('lists the project switch by name, not in the order it reads', async () => {
		const { fetchFn } = answering({
			projectSettings: page({ projects: ['hollingsworth', 'nhl-api', 'gordon', 'cocovm', 'nhl'] }),
			projectList: []
		});
		expect((await loadSettings(fetchFn, 'gordon'))?.projects).toEqual(['cocovm', 'gordon', 'hollingsworth', 'nhl', 'nhl-api']);
	});

	it('sorts project names ignoring case, uppercase first on a tie, and leaves its input alone', () => {
		const projects = ['wiki', 'gordon', 'briq', 'Gordon'];
		expect(projectsByName(projects)).toEqual(['briq', 'Gordon', 'gordon', 'wiki']);
		expect(projects).toEqual(['wiki', 'gordon', 'briq', 'Gordon']);
	});

	it('keeps the page\'s own project in the switch when it is archived', () => {
		const marks = [
			{ name: 'old', archived: true },
			{ name: 'older', archived: true }
		];
		expect(unarchivedProjects(['gordon', 'old', 'older'], marks, 'old')).toEqual(['gordon', 'old']);
	});

	it('keeps a configured project that has no tasks, so no mark', () => {
		const marks = [{ name: 'gordon', archived: false }];
		expect(unarchivedProjects(['gordon', 'fresh'], marks, 'gordon')).toEqual(['gordon', 'fresh']);
	});

	it('sends every setting and the time they were read at', async () => {
		const { bodies, fetchFn } = answering({ updateProjectSettings: settings({ defaultAgent: 'deepseek' }) });
		const draft = { ...draftOf(settings()), defaultAgent: 'deepseek', defaultEffort: '', concurrencySlots: 7, fixSuggestions: false };
		expect((await updateSettings(fetchFn, 'gordon', draft, READ_AT)).defaultAgent).toBe('deepseek');
		expect(bodies[0].variables).toEqual({
			project: 'gordon',
			settings: { color: '', defaultAgent: 'deepseek', defaultMode: 'DO', defaultEffort: null, reviewers: ['pr-challenger'], concurrencySlots: 7, fixSuggestions: false, autoMerge: null, resourceDefaults: { cores: null, memory: null }, sessionAgents: { chat: null, plan: null } },
			ifUpdatedAt: READ_AT
		});
	});

	it('drafts the settings and sends them back unchanged', () => {
		const draft = draftOf(settings());
		expect(draft).toEqual({ color: '', defaultAgent: 'gpt-sol', defaultMode: 'DO', defaultEffort: 'high', reviewers: ['pr-challenger'], concurrencySlots: 2, fixSuggestions: true, autoMerge: null, defaultCores: null, defaultMemory: null, chatAgent: null, planAgent: null });
		expect(changed(draft, settings())).toBe(false);
		expect(draftOf(settings({ defaultEffort: null })).defaultEffort).toBe('');
		expect(inputOf(draftOf(settings({ defaultEffort: null }))).defaultEffort).toBeNull();
	});

	it.each([
		['the color', { color: 'teal' }],
		['the agent', { defaultAgent: 'claude-opus' }],
		['the mode', { defaultMode: 'ASK' as const }],
		['the effort', { defaultEffort: '' }],
		['the reviewers', { reviewers: [] }],
		['the slots', { concurrencySlots: 3 }],
		['the fix-suggestions flag', { fixSuggestions: false }],
		['the auto-merge setting', { autoMerge: true }],
		['the auto-merge setting turned off', { autoMerge: false }],
		['the chat agent', { chatAgent: 'gpt-sol' }],
		['the planning agent', { planAgent: 'claude-fable' }]
	])('sees a change of %s', (_what, over) => {
		expect(changed({ ...draftOf(settings()), ...over }, settings())).toBe(true);
	});

	it('sees no change in the reviewers ticked again in another order', () => {
		const read = settings({ reviewers: ['pr-challenger', 'idiomatic-go'] });
		expect(changed({ ...draftOf(read), reviewers: ['idiomatic-go', 'pr-challenger'] }, read)).toBe(false);
		expect(changed({ ...draftOf(read), reviewers: ['idiomatic-go'] }, read)).toBe(true);
	});

	it('gives an agent its efforts, and none to an unknown one', () => {
		expect(agentEfforts(page(), 'gpt-sol')).toEqual(['low', 'medium', 'high', 'xhigh']);
		expect(agentEfforts(page(), 'deepseek')).toEqual([]);
		expect(agentEfforts(page(), 'retired')).toEqual([]);
	});

	it('drops an effort the new agent does not take', () => {
		const draft = draftOf(settings({ defaultEffort: 'xhigh' }));
		expect(settle({ ...draft, defaultAgent: 'claude-opus' }, page()).defaultEffort).toBe('xhigh');
		expect(settle({ ...draft, defaultAgent: 'deepseek' }, page()).defaultEffort).toBe('');
	});

	it('finds nothing wrong with the settings as read', () => {
		expect(draftProblems(draftOf(settings()), page())).toEqual({});
	});

	it.each([['#0a1b2c'], ['teal']])('takes the color %s', (color) => {
		expect(draftProblems({ ...draftOf(settings()), color }, page())).toEqual({});
	});

	it.each([['#0A1B2C'], ['#abc'], ['0a1b2c'], ['#0a1b2c0']])('refuses the malformed RGB color %s', (color) => {
		expect(draftProblems({ ...draftOf(settings()), color }, page())).toEqual({
			color: `${color} is not an available color: pick one.`
		});
	});

	it('refuses a color outside the theme palette', () => {
		expect(draftProblems({ ...draftOf(settings()), color: 'red' }, page())).toEqual({
			color: 'red is not an available color: pick one.'
		});
	});

	it.each([[-1], [101], [2.5], [null], [Number.NaN]])('refuses %j slots', (slots) => {
		const problems = draftProblems({ ...draftOf(settings()), concurrencySlots: slots }, page());
		expect(problems).toEqual({ concurrencySlots: 'Give a whole number from 0 (unbounded) to 100.' });
	});

	it('takes 0 and the most slots', () => {
		for (const slots of [0, 100]) {
			expect(draftProblems({ ...draftOf(settings()), concurrencySlots: slots }, page())).toEqual({});
		}
	});

	it('names an agent and reviewers the configuration no longer has', () => {
		const draft = draftOf(settings({ defaultAgent: 'retired', reviewers: ['gone', 'pr-challenger', 'old'] }));
		expect(draftProblems(draft, page())).toEqual({
			defaultAgent: 'retired is not a configured agent: pick one.',
			reviewers: 'gone, old are no longer configured: untick them.'
		});
		expect(draftProblems(draftOf(settings({ reviewers: ['gone'] })), page()).reviewers).toBe('gone is no longer configured: untick it.');
	});

	it.each([
		['invalid project settings: color "red": want one of ["violet"]', 'color', 'color "red": want one of ["violet"]'],
		['invalid project settings: default_agent "x" is not a configured agent', 'defaultAgent', 'default_agent "x" is not a configured agent'],
		['invalid project settings: default_mode "ops": want one of [ask do]', 'defaultMode', 'default_mode "ops": want one of [ask do]'],
		['invalid project settings: default_effort "max": agent gpt-sol takes ["low"]', 'defaultEffort', 'default_effort "max": agent gpt-sol takes ["low"]'],
		['invalid project settings: reviewer "x" is named twice', 'reviewers', 'reviewer "x" is named twice'],
		['invalid project settings: concurrency_slots 101: want 0 (unbounded) to 100', 'concurrencySlots', 'concurrency_slots 101: want 0 (unbounded) to 100'],
		['invalid project settings: chat_agent "x": no ask Session of gordon runs it', 'chatAgent', 'chat_agent "x": no ask Session of gordon runs it'],
		['invalid project settings: plan_agent "x": no ask Session of gordon runs it', 'planAgent', 'plan_agent "x": no ask Session of gordon runs it']
	])('puts %j beside its field', (message, field, text) => {
		expect(refusedField(message)).toEqual({ field, text });
	});

	it.each(['database unavailable', 'invalid project settings: something new', 'the settings were edited since you read them: reload, then edit again'])(
		'gives %j no field',
		(message) => {
			expect(refusedField(message)).toBeNull();
		}
	);

	it('knows an edit of settings changed since', () => {
		expect(isConflict('the settings were edited since you read them: reload, then edit again')).toBe(true);
		expect(isConflict('database unavailable')).toBe(false);
	});

	it('links a project\'s settings', () => {
		expect(settingsHref(null)).toBe('/settings');
		expect(settingsHref('a b')).toBe('/settings/a%20b');
	});

	it.each([
		[1800, '30 minutes'],
		[60, '1 minute'],
		[90, '90 seconds']
	])('says a timeout of %i seconds as %s', (seconds, label) => {
		expect(timeoutLabel(seconds)).toBe(label);
	});

	it('says a single core in the singular', () => {
		const g = globalSettings({ coreChoices: [{ name: 'small', cores: 1, default: false }] });
		expect(coreOptions(g)).toEqual([{ name: 'small', size: '1 core', default: false }]);
	});

	it.each([
		['cores:8', 'cores:8 (8 cores)'],
		[null, 'cores:2 (2 cores)'],
		['cores:99', 'cores:2 (2 cores)']
	])("labels the global cores default %s, the deployment's for none or an unlisted one, as %s", (name, label) => {
		expect(globalDefaultLabel(name, coreOptions(globalSettings()))).toBe(label);
	});

	it('sends the global defaults with the rest of the global settings', async () => {
		const saved = globalSettings({ resourceDefaults: { cores: 'cores:8', memory: null } });
		const { bodies, fetchFn } = answering({ updateGlobalSettings: saved });
		const edit = { autoMerge: true, resourceDefaults: { cores: 'cores:8', memory: null } };
		expect(await updateGlobalSettings(fetchFn, edit)).toEqual(saved);
		expect(bodies[0].variables).toEqual({ settings: edit });
	});

	it('lists the global chat and tags sections only when the page shows them', () => {
		const ids = (globalChat: boolean, tags: boolean) => settingsSections({ globalChat, tags }).map((s) => s.id);
		expect(ids(true, true)).toEqual(['project', 'global', 'global-chat', 'tags', 'sidebar', 'api-tokens']);
		expect(ids(false, true)).toEqual(['project', 'global', 'tags', 'sidebar', 'api-tokens']);
		expect(ids(true, false)).toEqual(['project', 'global', 'global-chat', 'sidebar', 'api-tokens']);
		expect(settingsSections({ globalChat: true, tags: true }).map((s) => s.label)).toEqual([
			'Project settings',
			'Global settings',
			'Global chat',
			'Tags',
			'Sidebar',
			'API tokens'
		]);
	});
});
