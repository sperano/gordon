// The theme choice: the system's scheme (prefers-color-scheme) unless the
// owner picked light or dark, which is stored in localStorage and applied
// as data-theme on <html> (app.css lets it win over the system's).
// public/theme-init.js applies the stored choice before the first paint and
// must read the same key and values.

export const THEME_STORAGE_KEY = 'gordon.theme';

export const THEMES = ['system', 'light', 'dark'] as const;
export type Theme = (typeof THEMES)[number];

/** The choice stored under THEME_STORAGE_KEY; system when none is, when the
 * value is not one of THEMES, or when storage cannot be read. */
export function readTheme(storage: Pick<Storage, 'getItem'> | undefined): Theme {
	let value: string | null = null;
	try {
		value = storage?.getItem(THEME_STORAGE_KEY) ?? null;
	} catch {
		return 'system';
	}
	return value === 'light' || value === 'dark' ? value : 'system';
}

/** Stores the choice; system removes it, so the system decides again. A
 * storage that refuses the write (private mode, quota) keeps the choice for
 * this page only. */
export function storeTheme(storage: Pick<Storage, 'setItem' | 'removeItem'> | undefined, theme: Theme): void {
	try {
		if (theme === 'system') {
			storage?.removeItem(THEME_STORAGE_KEY);
		} else {
			storage?.setItem(THEME_STORAGE_KEY, theme);
		}
	} catch {
		// Not persisted; still applied.
	}
}

/** Sets or clears data-theme on root. */
export function applyTheme(root: HTMLElement, theme: Theme): void {
	if (theme === 'system') {
		delete root.dataset.theme;
	} else {
		root.dataset.theme = theme;
	}
}

/** Calls onChange with the new choice whenever another tab stores one. */
export function watchTheme(target: Window, onChange: (theme: Theme) => void): () => void {
	const listener = (e: StorageEvent) => {
		if (e.key === THEME_STORAGE_KEY || e.key === null) {
			onChange(e.newValue === 'light' || e.newValue === 'dark' ? e.newValue : 'system');
		}
	};
	target.addEventListener('storage', listener);
	return () => target.removeEventListener('storage', listener);
}

/** localStorage, or undefined where reading it throws (storage disabled). */
export function localStore(): Storage | undefined {
	try {
		return window.localStorage;
	} catch {
		return undefined;
	}
}
