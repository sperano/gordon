// The settings page for the tests: gordon's page, with an ask lane, and
// an API whose calls are recorded.
import { vi } from 'vitest';
import type { AskLane, GlobalSettings, Settings, SettingsApi, SettingsDraft, SettingsPage } from './settings';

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
		updatedAt: READ_AT,
		updatedBy: 'eric',
		...over
	};
}

export function globalSettings(over: Partial<GlobalSettings> = {}): GlobalSettings {
	return { autoMerge: true, autoMergeConfigured: true, updatedAt: READ_AT, updatedBy: null, ...over };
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
		global: globalSettings(),
		...over
	};
}

/** An API answering first, then the page as each save left it; saves
 * records every update. */
export function fakeApi(first: SettingsPage | null = page()) {
	const saves: { project: string; draft: SettingsDraft; readAt: string }[] = [];
	const globalSaves: boolean[] = [];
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
				updatedAt: SAVED_AT,
				updatedBy: 'eric'
			});
			current = current && { ...current, settings: saved };
			return saved;
		}),
		updateGlobal: vi.fn(async (autoMerge: boolean) => {
			globalSaves.push(autoMerge);
			const saved = globalSettings({ autoMerge, updatedAt: SAVED_AT, updatedBy: 'eric' });
			current = current && { ...current, global: saved };
			return saved;
		})
	};
	return { api, saves, globalSaves, set: (p: SettingsPage | null) => (current = p) };
}
