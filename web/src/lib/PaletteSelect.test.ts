import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PALETTE_STORAGE_KEY } from './palette';
import PaletteSelect from './PaletteSelect.svelte';

const root = document.documentElement;

afterEach(() => {
	vi.restoreAllMocks();
	localStorage.clear();
	delete root.dataset.palette;
});

function select(): HTMLSelectElement {
	return screen.getByLabelText('Colors') as HTMLSelectElement;
}

describe('PaletteSelect', () => {
	it('offers the seven palettes and random, with blue selected by default', () => {
		render(PaletteSelect);
		expect([...select().options].map((o) => [o.value, o.text])).toEqual([
			['blue', 'Blue'],
			['red', 'Red'],
			['orange', 'Orange'],
			['green', 'Green'],
			['teal', 'Teal'],
			['purple', 'Purple'],
			['pink', 'Pink'],
			['random', 'Random']
		]);
		expect(select().value).toBe('blue');
	});

	it('selects the stored palette', () => {
		localStorage.setItem(PALETTE_STORAGE_KEY, 'green');
		render(PaletteSelect);
		expect(select().value).toBe('green');
	});

	it('applies and stores a choice, and blue forgets it', async () => {
		render(PaletteSelect);
		await fireEvent.change(select(), { target: { value: 'red' } });
		expect(root.dataset.palette).toBe('red');
		expect(localStorage.getItem(PALETTE_STORAGE_KEY)).toBe('red');

		await fireEvent.change(select(), { target: { value: 'blue' } });
		expect(root.hasAttribute('data-palette')).toBe(false);
		expect(localStorage.getItem(PALETTE_STORAGE_KEY)).toBeNull();
		expect(select().value).toBe('blue');
	});

	it('selects a stored random without drawing again', () => {
		const random = vi.spyOn(Math, 'random');
		localStorage.setItem(PALETTE_STORAGE_KEY, 'random');
		root.dataset.palette = 'orange';
		render(PaletteSelect);
		expect(select().value).toBe('random');
		expect(root.dataset.palette).toBe('orange');
		expect(random).not.toHaveBeenCalled();
	});

	it('stores random and applies a drawn palette', async () => {
		vi.spyOn(Math, 'random').mockReturnValue(0.5);
		render(PaletteSelect);
		await fireEvent.change(select(), { target: { value: 'random' } });
		expect(localStorage.getItem(PALETTE_STORAGE_KEY)).toBe('random');
		expect(root.dataset.palette).toBe('green');
		expect(select().value).toBe('random');
	});

	it('draws a palette when another tab stores random', async () => {
		vi.spyOn(Math, 'random').mockReturnValue(0.99);
		render(PaletteSelect);
		window.dispatchEvent(
			new StorageEvent('storage', {
				key: PALETTE_STORAGE_KEY,
				newValue: 'random'
			})
		);
		await Promise.resolve();
		expect(root.dataset.palette).toBe('pink');
		expect(select().value).toBe('random');
	});

	it('follows a palette another tab stores', async () => {
		render(PaletteSelect);
		window.dispatchEvent(
			new StorageEvent('storage', {
				key: PALETTE_STORAGE_KEY,
				newValue: 'purple'
			})
		);
		await Promise.resolve();
		expect(root.dataset.palette).toBe('purple');
		expect(select().value).toBe('purple');
	});
});
