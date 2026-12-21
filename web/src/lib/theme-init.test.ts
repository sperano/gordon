// public/theme-init.js (copied into the build as is) runs before the app and must agree with theme.ts.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_PALETTE, PALETTE_STORAGE_KEY, PALETTES, RANDOM_PALETTE, randomPalette } from './palette';
import { THEME_STORAGE_KEY } from './theme';

// vitest runs from web/ (npm test).
const script = readFileSync(join(process.cwd(), 'public', 'theme-init.js'), 'utf8');

function run() {
	new Function(script)();
}

describe('theme-init.js', () => {
	afterEach(() => {
		vi.restoreAllMocks();
		localStorage.clear();
		delete document.documentElement.dataset.theme;
		delete document.documentElement.dataset.palette;
	});

	it.each(['light', 'dark'])('applies a stored %s', (theme) => {
		localStorage.setItem(THEME_STORAGE_KEY, theme);
		run();
		expect(document.documentElement.dataset.theme).toBe(theme);
	});

	it.each([null, 'system', 'sepia'])('leaves the system to decide for %s', (stored) => {
		if (stored !== null) {
			localStorage.setItem(THEME_STORAGE_KEY, stored);
		}
		run();
		expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
	});

	it.each(PALETTES.filter((p) => p !== DEFAULT_PALETTE))('applies a stored %s palette', (palette) => {
		localStorage.setItem(PALETTE_STORAGE_KEY, palette);
		run();
		expect(document.documentElement.dataset.palette).toBe(palette);
	});

	it.each([null, DEFAULT_PALETTE, 'sepia'])('leaves the default colors for a stored %s palette', (stored) => {
		if (stored !== null) {
			localStorage.setItem(PALETTE_STORAGE_KEY, stored);
		}
		run();
		expect(document.documentElement.hasAttribute('data-palette')).toBe(false);
	});

	it.each(PALETTES.map((palette, i) => [palette, (i + 0.5) / PALETTES.length]))(
		'draws %s for a stored random from Math.random %s, as randomPalette does',
		(palette, draw) => {
			vi.spyOn(Math, 'random').mockReturnValue(draw);
			localStorage.setItem(PALETTE_STORAGE_KEY, RANDOM_PALETTE);
			run();
			expect(randomPalette(() => draw)).toBe(palette);
			expect(document.documentElement.dataset.palette).toBe(palette === DEFAULT_PALETTE ? undefined : palette);
		}
	);

	it('clamps a draw of 1 to the last palette for a stored random', () => {
		vi.spyOn(Math, 'random').mockReturnValue(1);
		localStorage.setItem(PALETTE_STORAGE_KEY, RANDOM_PALETTE);
		run();
		expect(document.documentElement.dataset.palette).toBe('pink');
	});

	it('applies a stored theme and palette together', () => {
		localStorage.setItem(THEME_STORAGE_KEY, 'dark');
		localStorage.setItem(PALETTE_STORAGE_KEY, 'teal');
		run();
		expect(document.documentElement.dataset.theme).toBe('dark');
		expect(document.documentElement.dataset.palette).toBe('teal');
	});

	it('survives a storage that refuses reads', () => {
		vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
			throw new Error('SecurityError');
		});
		expect(run).not.toThrow();
		expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
		expect(document.documentElement.hasAttribute('data-palette')).toBe(false);
	});
});
