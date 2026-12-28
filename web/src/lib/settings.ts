// The project settings page's data: a configured project's settings, what
// an edit of them may take, its ask lane as the transcripts show it, and
// the one mutation that replaces the settings.
import { graphql, type Fetch } from './api';
import type { TaskMode } from './inbox';
import type { NewTaskAgent } from './newtask';
import type { CoreChoice, MemoryChoice } from './thread';

/** The settings' own fields, in both the read and the edit's answer. To
 * add a setting: its name here, in Settings, in SettingsDraft with
 * draftOf and inputOf, and its control in SettingsForm (a change
 * event of the form saves). */
const SETTINGS_FIELDS =
	'project color defaultAgent defaultMode defaultEffort reviewers concurrencySlots fixSuggestions autoMerge ' +
	'resourceDefaults { cores memory } updatedAt updatedBy';

/** The global settings' fields, in the read and the edit's answer. */
const GLOBAL_FIELDS =
	'autoMerge autoMergeConfigured resourceDefaults { cores memory } ' +
	'coreChoices { name cores default } memoryChoices { name memory default } ' +
	'accounts { name enabled enabledUntil default offered } updatedAt updatedBy';

/** The named theme colors a project may keep: the palette before RGB
 * colors. New picks are RGB (isRgbColor). */
export const PROJECT_COLORS = ['violet', 'teal', 'orange', 'pink', 'blue', 'green'] as const;

/** An RGB project color as an HTML color input gives it: lowercase #rrggbb. */
const RGB_COLOR = /^#[0-9a-f]{6}$/;

/** Whether color is an RGB project color (#rrggbb, lowercase). */
export function isRgbColor(color: string): boolean {
	return RGB_COLOR.test(color);
}

/** Whether color is a named theme color. */
export function isThemeColor(color: string): boolean {
	return PROJECT_COLORS.includes(color as (typeof PROJECT_COLORS)[number]);
}

export const SETTINGS_QUERY = `query ProjectSettings($project: String) {
  projectSettings(project: $project) {
    project repository workspace projects modes reviewers maxConcurrencySlots colorPresets
    settings { ${SETTINGS_FIELDS} }
    agents { name efforts }
    askLane {
      session agent turnTimeoutSeconds
      lastAsk { task at status }
      lastReply { task at status }
    }
  }
  projectList { name archived }
  globalSettings { ${GLOBAL_FIELDS} }
}`;

export const UPDATE_MUTATION = `mutation UpdateProjectSettings($project: String!, $settings: ProjectSettingsInput!, $ifUpdatedAt: Time) {
  updateProjectSettings(project: $project, settings: $settings, ifUpdatedAt: $ifUpdatedAt) { ${SETTINGS_FIELDS} }
}`;

export const UPDATE_GLOBAL_MUTATION = `mutation UpdateGlobalSettings($settings: GlobalSettingsInput!) {
  updateGlobalSettings(settings: $settings) { ${GLOBAL_FIELDS} }
}`;

/** The cores and memory defaults of the project or global settings: each
 * the name of a configured choice, null for none (a project's follows
 * the global one, the global one the deployment's). */
export interface ResourceDefaults {
	cores: string | null;
	memory: string | null;
}

/** The settings that are no project's. */
export interface GlobalSettings {
	/** Whether a new task whose creation does not say takes auto merge,
	 * in every project that sets none of its own. */
	autoMerge: boolean;
	/** Whether the trusted auto-merge label is configured: without it no
	 * task takes auto merge. */
	autoMergeConfigured: boolean;
	/** The cores and memory defaults of every project that sets none. */
	resourceDefaults: ResourceDefaults;
	/** The configured choices a default may name, the deployment's
	 * default marked; empty when the deployment gives the web app none. */
	coreChoices: CoreChoice[];
	memoryChoices: MemoryChoice[];
	/** Every subscription account a runner of the routing configuration
	 * lists, by name, with the owner's setting of it. */
	accounts: AccountSetting[];
	updatedAt: string;
	updatedBy: string | null;
}

/** The owner's setting of a subscription account (GlobalSettings.accounts). */
export interface AccountSetting {
	name: string;
	/** Whether the owner left it on. */
	enabled: boolean;
	/** The last day it stays on (YYYY-MM-DD, America/Los_Angeles); null for no end. */
	enabledUntil: string | null;
	/** Whether it is a runner's default account, which cannot be turned off or given an end. */
	default: boolean;
	/** Whether it is offered now: enabled, and before the end of enabledUntil's day. */
	offered: boolean;
}

/** An account's setting, as an edit of the global settings sends it. */
export interface AccountSettingInput {
	name: string;
	enabled: boolean;
	enabledUntil: string | null;
}

export interface Settings {
	project: string;
	/** A #rrggbb or named theme color; empty when none is assigned. */
	color: string;
	defaultAgent: string;
	defaultMode: TaskMode;
	/** Null for the agent's own effort. */
	defaultEffort: string | null;
	reviewers: string[];
	/** 0 is unbounded. */
	concurrencySlots: number;
	/** A new task's fix-suggestions flag. */
	fixSuggestions: boolean;
	/** Whether a new task takes auto merge when its creation does not
	 * say; null follows the global setting. */
	autoMerge: boolean | null;
	/** The cores and memory defaults; each null follows the global one. */
	resourceDefaults: ResourceDefaults;
	updatedAt: string;
	/** Null for settings nobody edited since the worker seeded them. */
	updatedBy: string | null;
}

export interface AskTurn {
	task: string;
	at: string;
	/** How a reply's turn ended when it did not complete. */
	status: string | null;
}

export interface AskLane {
	session: string;
	agent: string;
	turnTimeoutSeconds: number;
	lastAsk: AskTurn | null;
	lastReply: AskTurn | null;
}

export interface SettingsPage {
	project: string;
	repository: string;
	workspace: string;
	/** Every configured project but the archived ones (the page's own stays). */
	projects: string[];
	/** Null until the worker has seeded the project's settings. */
	settings: Settings | null;
	agents: NewTaskAgent[];
	modes: TaskMode[];
	/** The configured reviewers. */
	reviewers: string[];
	maxConcurrencySlots: number;
	/** The #rrggbb colors offered before the free picker, in order. */
	colorPresets: string[];
	askLane: AskLane | null;
	/** The settings that are no project's: what a null autoMerge follows. */
	global: GlobalSettings;
}

/** The settings as the form edits them: '' is the agent's own effort,
 * and the slots are null while their field is empty. */
export interface SettingsDraft {
	color: string;
	defaultAgent: string;
	defaultMode: TaskMode;
	defaultEffort: string;
	reviewers: string[];
	concurrencySlots: number | null;
	fixSuggestions: boolean;
	autoMerge: boolean | null;
	/** Null follows the global setting. */
	defaultCores: string | null;
	defaultMemory: string | null;
}

/** The fields an error can sit beside. */
export type SettingsField = keyof SettingsDraft;

/** Reads project's settings page (the first configured project's for
 * null); null when no project is configured. Its project switch leaves
 * the archived projects out, but for the page's own, and lists them by
 * name. */
export async function loadSettings(fetchFn: Fetch, project: string | null): Promise<SettingsPage | null> {
	const data = await graphql<{
		projectSettings: Omit<SettingsPage, 'global'> | null;
		projectList: ArchivedMark[];
		globalSettings: GlobalSettings;
	}>(fetchFn, SETTINGS_QUERY, { project });
	const page = data.projectSettings;
	return (
		page && {
			...page,
			projects: projectsByName(unarchivedProjects(page.projects, data.projectList, page.project)),
			global: data.globalSettings
		}
	);
}

/** A project's archived mark, as projectList reads it. */
export interface ArchivedMark {
	name: string;
	archived: boolean;
}

/** projects without the archived ones, in their order; current stays
 * even when archived, so the switch still shows the page's project. */
export function unarchivedProjects(projects: string[], marks: ArchivedMark[], current: string): string[] {
	const archived = new Set(marks.filter((m) => m.archived).map((m) => m.name));
	return projects.filter((p) => p === current || !archived.has(p));
}

/** The locale names compare in, fixed so the order is the same in every
 * browser. */
const NAME_LOCALE = 'en';

/** projects sorted by name, ignoring case, for the project switch. */
export function projectsByName(projects: string[]): string[] {
	return [...projects].sort((a, b) => a.localeCompare(b, NAME_LOCALE, { sensitivity: 'base' }) || (a < b ? -1 : a > b ? 1 : 0));
}

export function draftOf(settings: Settings): SettingsDraft {
	return {
		color: settings.color,
		defaultAgent: settings.defaultAgent,
		defaultMode: settings.defaultMode,
		defaultEffort: settings.defaultEffort ?? '',
		reviewers: [...settings.reviewers],
		concurrencySlots: settings.concurrencySlots,
		fixSuggestions: settings.fixSuggestions,
		autoMerge: settings.autoMerge,
		defaultCores: settings.resourceDefaults.cores,
		defaultMemory: settings.resourceDefaults.memory
	};
}

/** The mutation's settings for draft: every field, since an edit
 * replaces them all. */
export function inputOf(draft: SettingsDraft): Record<string, unknown> {
	return {
		color: draft.color,
		defaultAgent: draft.defaultAgent,
		defaultMode: draft.defaultMode,
		defaultEffort: draft.defaultEffort === '' ? null : draft.defaultEffort,
		reviewers: draft.reviewers,
		concurrencySlots: draft.concurrencySlots,
		fixSuggestions: draft.fixSuggestions,
		autoMerge: draft.autoMerge,
		resourceDefaults: { cores: draft.defaultCores, memory: draft.defaultMemory }
	};
}

/** Replaces project's settings with draft, only if they are still as
 * they were read (readAt, their updatedAt): Gordon refuses an edit of
 * settings changed since. */
export async function updateSettings(fetchFn: Fetch, project: string, draft: SettingsDraft, readAt: string): Promise<Settings> {
	const data = await graphql<{ updateProjectSettings: Settings }>(fetchFn, UPDATE_MUTATION, {
		project,
		settings: inputOf(draft),
		ifUpdatedAt: readAt
	});
	return data.updateProjectSettings;
}

/** An edit of the global settings: it replaces auto merge, and the cores
 * and memory defaults when it has them (without, Gordon keeps the stored
 * ones). */
export interface GlobalSettingsEdit {
	autoMerge: boolean;
	resourceDefaults?: ResourceDefaults;
	/** The accounts' settings, each a runner lists, every one included:
	 * an account left out of a sent list is on, with no end. */
	accounts?: AccountSettingInput[];
}

/** Replaces the global settings with edit; the last write wins. */
export async function updateGlobalSettings(fetchFn: Fetch, edit: GlobalSettingsEdit): Promise<GlobalSettings> {
	const data = await graphql<{ updateGlobalSettings: GlobalSettings }>(fetchFn, UPDATE_GLOBAL_MUTATION, {
		settings: edit
	});
	return data.updateGlobalSettings;
}

/** A cores or memory choice as the settings list it. */
export interface ResourceChoice {
	name: string;
	/** What it means: the cores, or the memory limit. */
	size: string;
	/** Whether it is the deployment's default. */
	default: boolean;
}

/** The global settings' cores choices, as the settings list them. */
export function coreOptions(g: GlobalSettings): ResourceChoice[] {
	return g.coreChoices.map((c) => ({ name: c.name, size: `${c.cores} ${c.cores === 1 ? 'core' : 'cores'}`, default: c.default }));
}

/** The global settings' memory choices, as the settings list them. */
export function memoryOptions(g: GlobalSettings): ResourceChoice[] {
	return g.memoryChoices.map((c) => ({ name: c.name, size: c.memory, default: c.default }));
}

/** How an account's setting reads on its row: on, off, or on until / ended
 * on its last day. */
export function accountStateLabel(a: AccountSetting): string {
	if (!a.enabled) {
		return 'off';
	}
	if (a.enabledUntil) {
		return a.offered ? `on until ${a.enabledUntil}` : `ended on ${a.enabledUntil}`;
	}
	return 'on';
}

/** Why the default account's toggle and end date are disabled. */
export const DEFAULT_ACCOUNT_REASON = "The runner's default account: it cannot be turned off or given an end date.";

/** accounts with name's setting replaced by enabled and enabledUntil, as
 * the mutation takes every account once (one left out would turn it back
 * on, with no end). */
export function withAccountSetting(
	accounts: AccountSetting[],
	name: string,
	enabled: boolean,
	enabledUntil: string | null
): AccountSettingInput[] {
	return accounts.map((a) => (a.name === name ? { name, enabled, enabledUntil } : { name: a.name, enabled: a.enabled, enabledUntil: a.enabledUntil }));
}

/** A choice's label: its name and what it means; a name the
 * configuration no longer lists says so. */
export function choiceLabel(name: string, choices: ResourceChoice[]): string {
	const c = choices.find((x) => x.name === name);
	return c ? `${c.name} (${c.size})` : `${name} (no longer configured)`;
}

/** The deployment's default among choices, as a label; what a run keeps
 * without one. */
export function deploymentDefaultLabel(choices: ResourceChoice[]): string {
	const d = choices.find((c) => c.default);
	return d ? choiceLabel(d.name, choices) : "the agent's own pod size";
}

/** The global default a run of a project setting none takes: the global
 * setting when the configuration lists it, else the deployment's. */
export function globalDefaultLabel(name: string | null, choices: ResourceChoice[]): string {
	return name !== null && choices.some((c) => c.name === name)
		? choiceLabel(name, choices)
		: deploymentDefaultLabel(choices);
}

/** The names a default's select offers: the configured choices, and the
 * stored one when the configuration no longer lists it, so the form
 * shows what is set. */
export function choiceNames(stored: string | null, choices: ResourceChoice[]): string[] {
	const names = choices.map((c) => c.name);
	return stored === null || names.includes(stored) ? names : [stored, ...names];
}

/** The project auto-merge choice's label for value: null names what it
 * follows, the global setting. */
export function autoMergeLabel(value: boolean | null, global: boolean): string {
	if (value === null) {
		return `Global setting (${global ? 'on' : 'off'})`;
	}
	return value ? 'On' : 'Off';
}

/** The efforts agent takes; [] for one that takes none, or that the
 * configuration no longer has. */
export function agentEfforts(page: SettingsPage, agent: string): string[] {
	return page.agents.find((a) => a.name === agent)?.efforts ?? [];
}

/** The draft after its agent changed: an effort the agent does not take
 * becomes the agent's own. */
export function settle(draft: SettingsDraft, page: SettingsPage): SettingsDraft {
	return agentEfforts(page, draft.defaultAgent).includes(draft.defaultEffort) ? draft : { ...draft, defaultEffort: '' };
}

/** The settings draft sends, its reviewers in a fixed order: they are a
 * set, so their order alone is no change. */
function comparable(draft: SettingsDraft): string {
	return JSON.stringify(inputOf({ ...draft, reviewers: [...draft.reviewers].sort() }));
}

/** Whether two drafts send the same settings. */
export function sameDraft(a: SettingsDraft, b: SettingsDraft): boolean {
	return comparable(a) === comparable(b);
}

/** Whether draft differs from the settings it was read from. */
export function changed(draft: SettingsDraft, settings: Settings): boolean {
	return !sameDraft(draft, draftOf(settings));
}

/** What the form can tell is wrong before sending, by field. Gordon
 * checks the edit again, against its configuration. */
export function draftProblems(draft: SettingsDraft, page: SettingsPage): Partial<Record<SettingsField, string>> {
	const problems: Partial<Record<SettingsField, string>> = {};
	if (draft.color !== '' && !isThemeColor(draft.color) && !isRgbColor(draft.color)) {
		problems.color = `${draft.color} is not an available color: pick one.`;
	}
	if (!page.agents.some((a) => a.name === draft.defaultAgent)) {
		problems.defaultAgent = `${draft.defaultAgent || 'No agent'} is not a configured agent: pick one.`;
	}
	const slots = draft.concurrencySlots;
	if (slots === null || !Number.isInteger(slots) || slots < 0 || slots > page.maxConcurrencySlots) {
		problems.concurrencySlots = `Give a whole number from 0 (unbounded) to ${page.maxConcurrencySlots}.`;
	}
	if (draft.defaultCores !== null && !page.global.coreChoices.some((c) => c.name === draft.defaultCores)) {
		problems.defaultCores = `${draft.defaultCores} is no longer configured: pick another.`;
	}
	if (draft.defaultMemory !== null && !page.global.memoryChoices.some((c) => c.name === draft.defaultMemory)) {
		problems.defaultMemory = `${draft.defaultMemory} is no longer configured: pick another.`;
	}
	const gone = draft.reviewers.filter((r) => !page.reviewers.includes(r));
	if (gone.length > 0) {
		problems.reviewers = `${gone.join(', ')} ${gone.length === 1 ? 'is' : 'are'} no longer configured: untick ${gone.length === 1 ? 'it' : 'them'}.`;
	}
	return problems;
}

/** The API names the setting it refuses by its stored name. */
const REFUSED: [string, SettingsField][] = [
	['color', 'color'],
	['default_agent', 'defaultAgent'],
	['default_mode', 'defaultMode'],
	['default_effort', 'defaultEffort'],
	['reviewer', 'reviewers'],
	['concurrency_slots', 'concurrencySlots']
];

/** What starts the API's refusal of an edit's value. */
const REFUSAL_PREFIX = 'invalid project settings: ';

/** The field a failed save's message refuses, and the message without
 * its prefix; null for a failure that is no field's (the database, an
 * edit of settings changed since). */
export function refusedField(message: string): { field: SettingsField; text: string } | null {
	if (!message.startsWith(REFUSAL_PREFIX)) {
		return null;
	}
	const text = message.slice(REFUSAL_PREFIX.length);
	const found = REFUSED.find(([name]) => text.startsWith(name));
	return found ? { field: found[1], text } : null;
}

/** What the API answers to an edit of settings changed since they were
 * read: the form offers to reload. */
export function isConflict(message: string): boolean {
	return message.startsWith('the settings were edited since you read them');
}

/** The settings page of project (the first configured one for null). */
export function settingsHref(project: string | null): string {
	return project === null ? '/settings' : `/settings/${encodeURIComponent(project)}`;
}

export const NEW_PROJECT_HREF = '/projects/new';

/** One section of the settings page, as its head links it. */
export interface SettingsSection {
	/** The section's element id: the link's fragment. */
	id: string;
	label: string;
}

/** The settings page's sections, in the page's order: the global chat and
 * tags sections only when the page shows them. */
export function settingsSections(shown: { globalChat: boolean; tags: boolean }): SettingsSection[] {
	return [
		{ id: 'project', label: 'Project settings' },
		{ id: 'global', label: 'Global settings' },
		...(shown.globalChat ? [{ id: 'global-chat', label: 'Global chat' }] : []),
		...(shown.tags ? [{ id: 'tags', label: 'Tags' }] : []),
		{ id: 'sidebar', label: 'Sidebar' },
		{ id: 'api-tokens', label: 'API tokens' }
	];
}

const MINUTE_SECONDS = 60;

/** A turn timeout in words: whole minutes when it is, seconds otherwise. */
export function timeoutLabel(seconds: number): string {
	if (seconds % MINUTE_SECONDS === 0) {
		const minutes = seconds / MINUTE_SECONDS;
		return `${minutes} ${minutes === 1 ? 'minute' : 'minutes'}`;
	}
	return `${seconds} seconds`;
}

/** What the settings page reads and sends (the web API through fetch). */
export interface SettingsApi {
	load(project: string | null): Promise<SettingsPage | null>;
	update(project: string, draft: SettingsDraft, readAt: string): Promise<Settings>;
	updateGlobal(edit: GlobalSettingsEdit): Promise<GlobalSettings>;
}

export function settingsApi(fetchFn: Fetch): SettingsApi {
	return {
		load: (project) => loadSettings(fetchFn, project),
		update: (project, draft, readAt) => updateSettings(fetchFn, project, draft, readAt),
		updateGlobal: (edit) => updateGlobalSettings(fetchFn, edit)
	};
}
