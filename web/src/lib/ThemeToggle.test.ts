import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import { THEME_STORAGE_KEY } from './theme';
import ThemeToggle from './ThemeToggle.svelte';

const root = document.documentElement;

afterEach(() => {
	localStorage.clear();
	delete root.dataset.theme;
});

function checked(): string[] {
	return screen
		.getAllByRole('radio')
		.filter((r) => (r as HTMLInputElement).checked)
		.map((r) => (r as HTMLInputElement).value);
}

describe('ThemeToggle', () => {
	it('offers system, light and dark, with system checked by default', () => {
		render(ThemeToggle);
		expect(screen.getByRole('group', { name: 'Theme' })).toBeTruthy();
		expect(screen.getAllByRole('radio').map((r) => (r as HTMLInputElement).value)).toEqual([
			'system',
			'light',
			'dark'
		]);
		expect(checked()).toEqual(['system']);
	});

	it('checks the stored choice', () => {
		localStorage.setItem(THEME_STORAGE_KEY, 'dark');
		render(ThemeToggle);
		expect(checked()).toEqual(['dark']);
	});

	it('applies and stores a choice, and system forgets it', async () => {
		render(ThemeToggle);
		await fireEvent.click(screen.getByLabelText('Dark'));
		expect(root.dataset.theme).toBe('dark');
		expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark');
		expect(checked()).toEqual(['dark']);

		await fireEvent.click(screen.getByLabelText('Light'));
		expect(root.dataset.theme).toBe('light');
		expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');

		await fireEvent.click(screen.getByLabelText('System'));
		expect(root.hasAttribute('data-theme')).toBe(false);
		expect(localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();
		expect(checked()).toEqual(['system']);
	});

	it("follows a choice another tab stores", async () => {
		render(ThemeToggle);
		window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: 'light' }));
		await Promise.resolve();
		expect(root.dataset.theme).toBe('light');
		expect(checked()).toEqual(['light']);
	});
});
