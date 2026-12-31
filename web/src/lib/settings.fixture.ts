// The settings page for the tests: gordon's page, with an ask lane, and
// an API whose calls are recorded.
import { vi } from 'vitest';
import type {
	AccountSetting,
	AskLane,
	GlobalSettings,
	GlobalSettingsEdit,
	Settings,
	SettingsApi,
	SettingsDraft,
	SettingsPage
} from './settings';

const AGENTS = [
	{ name: 'claude-opus', efforts: ['low', 'medium', 'high', 'xhigh', 'max'], accounts: [] },
	{ name: 'deepseek', efforts: [], accounts: [] },
	{ name: 'gpt-sol', efforts: ['low', 'medium', 'high', 'xhigh'], accounts: [] }
];

export const READ_AT = '2026-12-07T10:00:00.123456Z';
export const SAVED_AT = '2026-12-07T12:00:00Z';

export function settings(over: Partial<Settings> = {}): Settings {
	return {
		project: 'gordon',
		color: '',
		defaultAgent: 'gpt-sol',
		defaultMode: 'DO',
		defaultEffort: 'high',
		reviewers: ['pr-challenger'],
		concurrencySlots: 2,
		fixSuggestions: true,
		autoMerge: null,
		resourceDefaults: { cores: null, memory: null },
		sessionAgents: { chat: null, plan: null },
		updatedAt: READ_AT,
		updatedBy: 'eric',
		...over
	};
}

export function globalSettings(over: Partial<GlobalSettings> = {}): GlobalSettings {
	return {
		autoMerge: true,
		autoMergeConfigured: true,
		resourceDefaults: { cores: null, memory: null },
		coreChoices: [
			{ name: 'cores:2', cores: 2, default: true },
			{ name: 'cores:8', cores: 8, default: false }
		],
		memoryChoices: [
			{ name: 'memory:4', memory: '4Gi', default: false },
			{ name: 'memory:16', memory: '16Gi', default: false }
		],
		accounts: [],
		agentDefaults: { implementation: null, chat: null, plan: null },
		agents: ['claude-fable', 'claude-opus', 'gpt-sol'],
		defaultVariant: 'claude-opus',
		updatedAt: READ_AT,
		updatedBy: null,
		...over
	};
}

export function accountSetting(over: Partial<AccountSetting> = {}): AccountSetting {
	return {
		name: 'primary',
		enabled: true,
		enabledUntil: null,
		default: true,
		offered: true,
		...over
	};
}

export function askLane(over: Partial<AskLane> = {}): AskLane {
	return {
		session: 'ask-gordon',
		agent: 'claude-fable',
		turnTimeoutSeconds: 1800,
		lastAsk: { task: '12', at: '2026-12-07T09:00:00Z', status: null },
		lastReply: { task: '11', at: '2026-12-07T08:00:00Z', status: 'interrupted' },
		...over
	};
}

export function page(over: Partial<SettingsPage> = {}): SettingsPage {
	return {
		project: 'gordon',
		repository: 'sperano/gordon',
		workspace: 'gordon',
		projects: ['gordon', 'wiki'],
		settings: settings(),
		agents: AGENTS,
		modes: ['ASK', 'DO'],
		reviewers: ['pr-challenger', 'idiomatic-go'],
		maxConcurrencySlots: 100,
		// Tests give their presets: a color here would fail the color lint.
		colorPresets: [],
		askLane: askLane(),
		sessions: [
			{ session: 'ask-gordon', agent: 'claude-fable' },
			{ session: 'ask-gordon-gpt', agent: 'gpt-sol' }
		],
		global: globalSettings(),
		...over
	};
}

/** An API answering first, then the page as each save left it; saves
 * records every update. */
export function fakeApi(first: SettingsPage | null = page()) {
	const saves: { project: string; draft: SettingsDraft; readAt: string }[] = [];
	const globalSaves: GlobalSettingsEdit[] = [];
	let current = first;
	const api: SettingsApi = {
		load: vi.fn(async () => current),
		update: vi.fn(async (project, draft, readAt) => {
			saves.push({ project, draft, readAt });
			const saved = settings({
				color: draft.color,
				defaultAgent: draft.defaultAgent,
				defaultMode: draft.defaultMode,
				defaultEffort: draft.defaultEffort === '' ? null : draft.defaultEffort,
				reviewers: draft.reviewers,
				concurrencySlots: draft.concurrencySlots ?? 0,
				fixSuggestions: draft.fixSuggestions,
				autoMerge: draft.autoMerge,
				resourceDefaults: { cores: draft.defaultCores, memory: draft.defaultMemory },
				sessionAgents: { chat: draft.chatAgent, plan: draft.planAgent },
				updatedAt: SAVED_AT,
				updatedBy: 'eric'
			});
			current = current && { ...current, settings: saved };
			return saved;
		}),
		updateGlobal: vi.fn(async (edit: GlobalSettingsEdit) => {
			globalSaves.push(edit);
			const keptResources = current?.global.resourceDefaults ?? globalSettings().resourceDefaults;
			const keptAccounts = current?.global.accounts ?? globalSettings().accounts;
			const keptAgents = current?.global.agentDefaults ?? globalSettings().agentDefaults;
			const saved = globalSettings({
				autoMerge: edit.autoMerge,
				resourceDefaults: edit.resourceDefaults ?? keptResources,
				accounts: edit.accounts
					? edit.accounts.map((a) => {
							const k = keptAccounts.find((k) => k.name === a.name);
							return { name: a.name, enabled: a.enabled, enabledUntil: a.enabledUntil, default: k?.default ?? false, offered: k?.offered ?? a.enabled };
						})
					: keptAccounts,
				agentDefaults: edit.agentDefaults ?? keptAgents,
				updatedAt: SAVED_AT,
				updatedBy: 'eric'
			});
			current = current && { ...current, global: saved };
			return saved;
		})
	};
	return { api, saves, globalSaves, set: (p: SettingsPage | null) => (current = p) };
}
