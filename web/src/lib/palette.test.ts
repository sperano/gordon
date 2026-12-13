import { describe, expect, it } from 'vitest';
import {
	applyPalette,
	DEFAULT_PALETTE,
	PALETTE_LABELS,
	PALETTE_STORAGE_KEY,
	PALETTES,
	readPalette,
	storePalette,
	toPalette,
	watchPalette
} from './palette';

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

describe('PALETTES', () => {
	it('is blue first, then six others, each labelled', () => {
		expect(DEFAULT_PALETTE).toBe('blue');
		expect(PALETTES).toEqual(['blue', 'red', 'orange', 'green', 'teal', 'purple', 'pink']);
		expect(PALETTES.map((p) => PALETTE_LABELS[p])).toEqual([
			'Blue',
			'Red',
			'Orange',
			'Green',
			'Teal',
			'Purple',
			'Pink'
		]);
	});
});

describe('toPalette', () => {
	it('keeps a palette and turns anything else into blue', () => {
		expect(toPalette('green')).toBe('green');
		expect(toPalette('blue')).toBe('blue');
		expect(toPalette('sepia')).toBe('blue');
		expect(toPalette('')).toBe('blue');
		expect(toPalette(null)).toBe('blue');
		expect(toPalette(undefined)).toBe('blue');
	});
});

describe('readPalette', () => {
	it('reads a stored palette', () => {
		expect(readPalette(memory({ [PALETTE_STORAGE_KEY]: 'purple' }))).toBe('purple');
	});

	it('is blue with nothing stored, an unknown value, no storage or a refusing one', () => {
		expect(readPalette(memory())).toBe('blue');
		expect(readPalette(memory({ [PALETTE_STORAGE_KEY]: 'sepia' }))).toBe('blue');
		expect(readPalette(undefined)).toBe('blue');
		expect(readPalette(refusing)).toBe('blue');
	});
});

describe('storePalette', () => {
	it('stores a palette under the key and removes it for blue', () => {
		const s = memory({ other: 'kept' });
		storePalette(s, 'red');
		expect([...s.items]).toEqual([
			['other', 'kept'],
			[PALETTE_STORAGE_KEY, 'red']
		]);
		storePalette(s, 'blue');
		expect([...s.items]).toEqual([['other', 'kept']]);
	});

	it('swallows a refused write and a missing storage', () => {
		expect(() => storePalette(refusing, 'red')).not.toThrow();
		expect(() => storePalette(refusing, 'blue')).not.toThrow();
		expect(() => storePalette(undefined, 'red')).not.toThrow();
	});
});

describe('applyPalette', () => {
	it('sets data-palette and clears it for blue', () => {
		const root = document.createElement('html');
		applyPalette(root, 'teal');
		expect(root.getAttribute('data-palette')).toBe('teal');
		applyPalette(root, 'pink');
		expect(root.getAttribute('data-palette')).toBe('pink');
		applyPalette(root, 'blue');
		expect(root.hasAttribute('data-palette')).toBe(false);
	});
});

describe('watchPalette', () => {
	function fire(key: string | null, newValue: string | null) {
		window.dispatchEvent(new StorageEvent('storage', { key, newValue }));
	}

	it("reports another tab's palette until stopped", () => {
		const seen: string[] = [];
		const stop = watchPalette(window, (p) => seen.push(p));
		fire(PALETTE_STORAGE_KEY, 'green');
		fire(PALETTE_STORAGE_KEY, null);
		fire(PALETTE_STORAGE_KEY, 'bogus');
		fire(null, null);
		fire('gordon.theme', 'red');
		stop();
		fire(PALETTE_STORAGE_KEY, 'red');
		expect(seen).toEqual(['green', 'blue', 'blue', 'blue']);
	});
});
