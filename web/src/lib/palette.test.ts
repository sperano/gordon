import { describe, expect, it } from 'vitest';
import {
	applyPalette,
	DEFAULT_PALETTE,
	PALETTE_CHOICE_LABELS,
	PALETTE_CHOICES,
	PALETTE_LABELS,
	PALETTE_STORAGE_KEY,
	PALETTES,
	RANDOM_PALETTE,
	randomPalette,
	readPaletteChoice,
	resolvePalette,
	storePaletteChoice,
	toPaletteChoice,
	watchPaletteChoice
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

describe('PALETTE_CHOICES', () => {
	it('is the palettes then random, each labelled', () => {
		expect(RANDOM_PALETTE).toBe('random');
		expect(PALETTE_CHOICES).toEqual([...PALETTES, 'random']);
		expect(PALETTE_CHOICES.map((c) => PALETTE_CHOICE_LABELS[c])).toEqual([
			'Blue',
			'Red',
			'Orange',
			'Green',
			'Teal',
			'Purple',
			'Pink',
			'Random'
		]);
	});
});

describe('toPaletteChoice', () => {
	it('keeps a choice and turns anything else into blue', () => {
		expect(toPaletteChoice('green')).toBe('green');
		expect(toPaletteChoice('blue')).toBe('blue');
		expect(toPaletteChoice('random')).toBe('random');
		expect(toPaletteChoice('sepia')).toBe('blue');
		expect(toPaletteChoice('')).toBe('blue');
		expect(toPaletteChoice(null)).toBe('blue');
		expect(toPaletteChoice(undefined)).toBe('blue');
	});
});

describe('randomPalette', () => {
	it.each([
		[0, 'blue'],
		[0.1, 'blue'],
		[1 / 7, 'red'],
		[0.5, 'green'],
		[6 / 7, 'pink'],
		[0.999, 'pink']
	])('draws from %s the palette %s', (draw, palette) => {
		expect(randomPalette(() => draw)).toBe(palette);
	});

	it('clamps a draw outside [0, 1) to the first or last palette', () => {
		expect(randomPalette(() => 1)).toBe('pink');
		expect(randomPalette(() => -0.5)).toBe('blue');
	});
});

describe('resolvePalette', () => {
	it('keeps a palette without drawing, and draws for random', () => {
		const never = () => {
			throw new Error('drew');
		};
		expect(resolvePalette('teal', never)).toBe('teal');
		expect(resolvePalette('blue', never)).toBe('blue');
		expect(resolvePalette('random', () => 0.5)).toBe('green');
	});
});

describe('readPaletteChoice', () => {
	it('reads a stored palette or random', () => {
		expect(readPaletteChoice(memory({ [PALETTE_STORAGE_KEY]: 'purple' }))).toBe('purple');
		expect(readPaletteChoice(memory({ [PALETTE_STORAGE_KEY]: 'random' }))).toBe('random');
	});

	it('is blue with nothing stored, an unknown value, no storage or a refusing one', () => {
		expect(readPaletteChoice(memory())).toBe('blue');
		expect(readPaletteChoice(memory({ [PALETTE_STORAGE_KEY]: 'sepia' }))).toBe('blue');
		expect(readPaletteChoice(undefined)).toBe('blue');
		expect(readPaletteChoice(refusing)).toBe('blue');
	});
});

describe('storePaletteChoice', () => {
	it('stores a choice under the key and removes it for blue', () => {
		const s = memory({ other: 'kept' });
		storePaletteChoice(s, 'red');
		expect([...s.items]).toEqual([
			['other', 'kept'],
			[PALETTE_STORAGE_KEY, 'red']
		]);
		storePaletteChoice(s, 'random');
		expect([...s.items]).toEqual([
			['other', 'kept'],
			[PALETTE_STORAGE_KEY, 'random']
		]);
		storePaletteChoice(s, 'blue');
		expect([...s.items]).toEqual([['other', 'kept']]);
	});

	it('swallows a refused write and a missing storage', () => {
		expect(() => storePaletteChoice(refusing, 'red')).not.toThrow();
		expect(() => storePaletteChoice(refusing, 'blue')).not.toThrow();
		expect(() => storePaletteChoice(undefined, 'red')).not.toThrow();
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

describe('watchPaletteChoice', () => {
	function fire(key: string | null, newValue: string | null) {
		window.dispatchEvent(new StorageEvent('storage', { key, newValue }));
	}

	it("reports another tab's choice until stopped", () => {
		const seen: string[] = [];
		const stop = watchPaletteChoice(window, (p) => seen.push(p));
		fire(PALETTE_STORAGE_KEY, 'green');
		fire(PALETTE_STORAGE_KEY, 'random');
		fire(PALETTE_STORAGE_KEY, null);
		fire(PALETTE_STORAGE_KEY, 'bogus');
		fire(null, null);
		fire('gordon.theme', 'red');
		stop();
		fire(PALETTE_STORAGE_KEY, 'red');
		expect(seen).toEqual(['green', 'random', 'blue', 'blue', 'blue']);
	});
});
