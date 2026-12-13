import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import { PALETTE_STORAGE_KEY } from './palette';
import PaletteSelect from './PaletteSelect.svelte';

const root = document.documentElement;

afterEach(() => {
	localStorage.clear();
	delete root.dataset.palette;
});

function select(): HTMLSelectElement {
	return screen.getByLabelText('Colours') as HTMLSelectElement;
}

describe('PaletteSelect', () => {
	it('offers the seven palettes, with blue selected by default', () => {
		render(PaletteSelect);
		expect([...select().options].map((o) => [o.value, o.text])).toEqual([
			['blue', 'Blue'],
			['red', 'Red'],
			['orange', 'Orange'],
			['green', 'Green'],
			['teal', 'Teal'],
			['purple', 'Purple'],
			['pink', 'Pink']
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

	it('follows a palette another tab stores', async () => {
		render(PaletteSelect);
		window.dispatchEvent(new StorageEvent('storage', { key: PALETTE_STORAGE_KEY, newValue: 'purple' }));
		await Promise.resolve();
		expect(root.dataset.palette).toBe('purple');
		expect(select().value).toBe('purple');
	});
});
