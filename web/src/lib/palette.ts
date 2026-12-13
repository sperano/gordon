// The palette choice: blue (app.css's own tokens) unless the owner picked
// another, which is stored in localStorage and applied as data-palette on
// <html> (app.css's :root[data-palette=...] rules). Independent of the
// light or dark choice (theme.ts). public/theme-init.js applies the stored
// palette before the first paint and must read the same key and values.

export const PALETTE_STORAGE_KEY = 'gordon.palette';

/** The palette with nothing stored: app.css's :root tokens. */
export const DEFAULT_PALETTE = 'blue';

export const PALETTES = [DEFAULT_PALETTE, 'red', 'orange', 'green', 'teal', 'purple', 'pink'] as const;
export type Palette = (typeof PALETTES)[number];

export const PALETTE_LABELS: Record<Palette, string> = {
	blue: 'Blue',
	red: 'Red',
	orange: 'Orange',
	green: 'Green',
	teal: 'Teal',
	purple: 'Purple',
	pink: 'Pink'
};

/** value as a palette; the default when it is not one of PALETTES. */
export function toPalette(value: string | null | undefined): Palette {
	return (PALETTES as readonly string[]).includes(value ?? '') ? (value as Palette) : DEFAULT_PALETTE;
}

/** The palette stored under PALETTE_STORAGE_KEY; the default when none is,
 * when the value is not one of PALETTES, or when storage cannot be read. */
export function readPalette(storage: Pick<Storage, 'getItem'> | undefined): Palette {
	try {
		return toPalette(storage?.getItem(PALETTE_STORAGE_KEY));
	} catch {
		return DEFAULT_PALETTE;
	}
}

/** Stores the choice; the default removes it. A storage that refuses the
 * write keeps the choice for this page only. */
export function storePalette(storage: Pick<Storage, 'setItem' | 'removeItem'> | undefined, palette: Palette): void {
	try {
		if (palette === DEFAULT_PALETTE) {
			storage?.removeItem(PALETTE_STORAGE_KEY);
		} else {
			storage?.setItem(PALETTE_STORAGE_KEY, palette);
		}
	} catch {
		// Not persisted; still applied.
	}
}

/** Sets data-palette on root, or clears it for the default. */
export function applyPalette(root: HTMLElement, palette: Palette): void {
	if (palette === DEFAULT_PALETTE) {
		delete root.dataset.palette;
	} else {
		root.dataset.palette = palette;
	}
}

/** Calls onChange with the new palette whenever another tab stores one. */
export function watchPalette(target: Window, onChange: (palette: Palette) => void): () => void {
	const listener = (e: StorageEvent) => {
		if (e.key === PALETTE_STORAGE_KEY || e.key === null) {
			onChange(toPalette(e.newValue));
		}
	};
	target.addEventListener('storage', listener);
	return () => target.removeEventListener('storage', listener);
}
