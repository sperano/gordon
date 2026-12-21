// The palette choice: blue (app.css's own tokens) unless the owner picked
// another, which is stored in localStorage and applied as data-palette on
// <html> (app.css's :root[data-palette=...] rules). The choice may also be
// random: one of PALETTES, drawn again on every page load. Independent of
// the light or dark choice (theme.ts). public/theme-init.js applies the
// stored choice before the first paint and must read the same key and
// values.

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

/** The choice that draws one of PALETTES on every page load. */
export const RANDOM_PALETTE = 'random';

/** What the owner may pick: a palette, or a random one. */
export const PALETTE_CHOICES = [...PALETTES, RANDOM_PALETTE] as const;
export type PaletteChoice = (typeof PALETTE_CHOICES)[number];

export const PALETTE_CHOICE_LABELS: Record<PaletteChoice, string> = {
	...PALETTE_LABELS,
	[RANDOM_PALETTE]: 'Random'
};

/** value as a choice; the default when it is not one of PALETTE_CHOICES. */
export function toPaletteChoice(value: string | null | undefined): PaletteChoice {
	return (PALETTE_CHOICES as readonly string[]).includes(value ?? '') ? (value as PaletteChoice) : DEFAULT_PALETTE;
}

/** One of PALETTES, drawn with random (a number in [0, 1), as
 * Math.random returns). */
export function randomPalette(random: () => number = Math.random): Palette {
	const index = Math.floor(random() * PALETTES.length);
	return PALETTES[Math.min(Math.max(index, 0), PALETTES.length - 1)];
}

/** The palette a choice shows: itself, or a random draw for RANDOM_PALETTE. */
export function resolvePalette(choice: PaletteChoice, random: () => number = Math.random): Palette {
	return choice === RANDOM_PALETTE ? randomPalette(random) : choice;
}

/** The choice stored under PALETTE_STORAGE_KEY; the default when none is,
 * when the value is not one of PALETTE_CHOICES, or when storage cannot be
 * read. */
export function readPaletteChoice(storage: Pick<Storage, 'getItem'> | undefined): PaletteChoice {
	try {
		return toPaletteChoice(storage?.getItem(PALETTE_STORAGE_KEY));
	} catch {
		return DEFAULT_PALETTE;
	}
}

/** Stores the choice; the default removes it. A storage that refuses the
 * write keeps the choice for this page only. */
export function storePaletteChoice(
	storage: Pick<Storage, 'setItem' | 'removeItem'> | undefined,
	choice: PaletteChoice
): void {
	try {
		if (choice === DEFAULT_PALETTE) {
			storage?.removeItem(PALETTE_STORAGE_KEY);
		} else {
			storage?.setItem(PALETTE_STORAGE_KEY, choice);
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

/** Calls onChange with the new choice whenever another tab stores one. */
export function watchPaletteChoice(target: Window, onChange: (choice: PaletteChoice) => void): () => void {
	const listener = (e: StorageEvent) => {
		if (e.key === PALETTE_STORAGE_KEY || e.key === null) {
			onChange(toPaletteChoice(e.newValue));
		}
	};
	target.addEventListener('storage', listener);
	return () => target.removeEventListener('storage', listener);
}
