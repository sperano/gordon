// public/theme-init.js (copied into the build as is) runs before the app and must agree with theme.ts.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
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

	it('survives a storage that refuses reads', () => {
		vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
			throw new Error('SecurityError');
		});
		expect(run).not.toThrow();
		expect(document.documentElement.hasAttribute('data-theme')).toBe(false);
	});
});
