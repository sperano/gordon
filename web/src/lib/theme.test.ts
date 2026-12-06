import { afterEach, describe, expect, it, vi } from 'vitest';
import { applyTheme, localStore, readTheme, storeTheme, THEME_STORAGE_KEY, watchTheme } from './theme';

function memory(initial: Record<string, string> = {}) {
	const items = new Map(Object.entries(initial));
	return {
		items,
		getItem: (k: string) => items.get(k) ?? null,
		setItem: (k: string, v: string) => void items.set(k, v),
		removeItem: (k: string) => void items.delete(k)
	};
}

const refusing = {
	getItem: () => {
		throw new Error('SecurityError');
	},
	setItem: () => {
		throw new Error('QuotaExceededError');
	},
	removeItem: () => {
		throw new Error('SecurityError');
	}
};

describe('readTheme', () => {
	it('reads a stored light or dark', () => {
		expect(readTheme(memory({ [THEME_STORAGE_KEY]: 'light' }))).toBe('light');
		expect(readTheme(memory({ [THEME_STORAGE_KEY]: 'dark' }))).toBe('dark');
	});

	it('is system with nothing stored, an unknown value, no storage or a refusing one', () => {
		expect(readTheme(memory())).toBe('system');
		expect(readTheme(memory({ [THEME_STORAGE_KEY]: 'sepia' }))).toBe('system');
		expect(readTheme(memory({ [THEME_STORAGE_KEY]: 'system' }))).toBe('system');
		expect(readTheme(undefined)).toBe('system');
		expect(readTheme(refusing)).toBe('system');
	});
});

describe('storeTheme', () => {
	it('stores light and dark under the key', () => {
		const s = memory();
		storeTheme(s, 'dark');
		expect([...s.items]).toEqual([[THEME_STORAGE_KEY, 'dark']]);
		storeTheme(s, 'light');
		expect([...s.items]).toEqual([[THEME_STORAGE_KEY, 'light']]);
	});

	it('removes the key for system', () => {
		const s = memory({ [THEME_STORAGE_KEY]: 'dark', other: 'kept' });
		storeTheme(s, 'system');
		expect([...s.items]).toEqual([['other', 'kept']]);
	});

	it('swallows a refused write and a missing storage', () => {
		expect(() => storeTheme(refusing, 'dark')).not.toThrow();
		expect(() => storeTheme(refusing, 'system')).not.toThrow();
		expect(() => storeTheme(undefined, 'dark')).not.toThrow();
	});
});

describe('applyTheme', () => {
	it('sets data-theme for light and dark and clears it for system', () => {
		const root = document.createElement('html');
		applyTheme(root, 'dark');
		expect(root.getAttribute('data-theme')).toBe('dark');
		applyTheme(root, 'light');
		expect(root.getAttribute('data-theme')).toBe('light');
		applyTheme(root, 'system');
		expect(root.hasAttribute('data-theme')).toBe(false);
	});
});

describe('watchTheme', () => {
	afterEach(() => vi.restoreAllMocks());

	function fire(key: string | null, newValue: string | null) {
		window.dispatchEvent(new StorageEvent('storage', { key, newValue }));
	}

	it("reports another tab's choice until stopped", () => {
		const seen: string[] = [];
		const stop = watchTheme(window, (t) => seen.push(t));
		fire(THEME_STORAGE_KEY, 'dark');
		fire(THEME_STORAGE_KEY, null);
		fire(THEME_STORAGE_KEY, 'bogus');
		fire(null, null);
		fire('other', 'light');
		stop();
		fire(THEME_STORAGE_KEY, 'light');
		expect(seen).toEqual(['dark', 'system', 'system', 'system']);
	});
});

describe('localStore', () => {
	afterEach(() => vi.restoreAllMocks());

	it('is window.localStorage when it can be read', () => {
		expect(localStore()).toBe(window.localStorage);
	});

	it('is undefined when reading localStorage throws, so the choice falls back to system', () => {
		vi.spyOn(window, 'localStorage', 'get').mockImplementation(() => {
			throw new Error('SecurityError');
		});
		expect(localStore()).toBeUndefined();
		expect(readTheme(localStore())).toBe('system');
	});
});
