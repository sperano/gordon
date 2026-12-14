// The sidebar's preferences: whether its project list hides the archived
// projects, the owner's choice kept in localStorage (this browser's).
import type { ProjectEntry } from './board';

/** The localStorage key of the owner's choice ("true" hides the archived projects). */
export const HIDE_ARCHIVED_STORAGE_KEY = 'gordon.sidebar.hideArchived';

/** Whether the sidebar hides the archived projects before the owner chooses. */
export const DEFAULT_HIDE_ARCHIVED = false;

/** The owner's choice in store; the default when unset, unknown or unreadable. */
export function loadHideArchived(store: Storage | undefined): boolean {
	let value: string | null = null;
	try {
		value = store?.getItem(HIDE_ARCHIVED_STORAGE_KEY) ?? null;
	} catch {
		return DEFAULT_HIDE_ARCHIVED;
	}
	if (value === 'true' || value === 'false') {
		return value === 'true';
	}
	return DEFAULT_HIDE_ARCHIVED;
}

/** Keeps hide in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveHideArchived(store: Storage | undefined, hide: boolean) {
	try {
		store?.setItem(HIDE_ARCHIVED_STORAGE_KEY, String(hide));
	} catch {
		// The choice still applies to the page.
	}
}

/** The projects the sidebar lists: every one, or, when hideArchived, the
 * live ones and the current project even when it is archived, so the
 * board on screen keeps its highlighted link. */
export function sidebarProjects(projects: ProjectEntry[], hideArchived: boolean, current: string | null): ProjectEntry[] {
	return hideArchived ? projects.filter((p) => !p.archived || p.name === current) : projects;
}
