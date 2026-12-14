import { describe, expect, it } from 'vitest';
import { projectEntry } from './board.fixture';
import { memoryStore } from './storage.fixture';
import { HIDE_ARCHIVED_STORAGE_KEY, loadHideArchived, saveHideArchived, sidebarProjects } from './sidebarprefs';

describe('loadHideArchived', () => {
	it.each([
		['true', true],
		['false', false]
	])('reads %s', (value, hide) => {
		expect(loadHideArchived(memoryStore({ [HIDE_ARCHIVED_STORAGE_KEY]: value }))).toBe(hide);
	});

	it('shows the archived projects when unset, unknown, unreadable or without a store', () => {
		expect(loadHideArchived(memoryStore())).toBe(false);
		expect(loadHideArchived(memoryStore({ [HIDE_ARCHIVED_STORAGE_KEY]: 'yes' }))).toBe(false);
		expect(loadHideArchived(memoryStore({ [HIDE_ARCHIVED_STORAGE_KEY]: 'true' }, true))).toBe(false);
		expect(loadHideArchived(undefined)).toBe(false);
	});
});

describe('saveHideArchived', () => {
	it('keeps the choice under its key', () => {
		const store = memoryStore();
		saveHideArchived(store, true);
		expect(store.getItem(HIDE_ARCHIVED_STORAGE_KEY)).toBe('true');
		saveHideArchived(store, false);
		expect(store.getItem(HIDE_ARCHIVED_STORAGE_KEY)).toBe('false');
	});

	it('ignores a store that refuses or is missing', () => {
		expect(() => saveHideArchived(memoryStore({}, true), true)).not.toThrow();
		expect(() => saveHideArchived(undefined, true)).not.toThrow();
	});
});

describe('sidebarProjects', () => {
	const projects = [projectEntry('gordon'), projectEntry('old', { archived: true }), projectEntry('wiki')];

	it('lists every project when the archived ones are shown', () => {
		expect(sidebarProjects(projects, false, null).map((p) => p.name)).toEqual(['gordon', 'old', 'wiki']);
	});

	it('drops the archived projects when hidden', () => {
		expect(sidebarProjects(projects, true, 'gordon').map((p) => p.name)).toEqual(['gordon', 'wiki']);
	});

	it('keeps the current project even when it is archived', () => {
		expect(sidebarProjects(projects, true, 'old').map((p) => p.name)).toEqual(['gordon', 'old', 'wiki']);
	});
});
