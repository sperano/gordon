import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import MenuButton, { type MenuItem } from './MenuButton.svelte';

function setup(items: MenuItem[]) {
	const onclose = vi.fn();
	render(MenuButton, { label: 'More ▾', menuLabel: 'More', items, onclose });
	const button = screen.getByRole('button', { name: 'More ▾' });
	return { onclose, button };
}

async function settle() {
	await act(() => Promise.resolve());
}

describe('MenuButton', () => {
	it('opens its menu under the button and closes it again from the button', async () => {
		const { button, onclose } = setup([{ id: 'a', label: 'Alpha', hint: 'Does alpha', onselect: vi.fn() }]);
		expect(button.getAttribute('aria-haspopup')).toBe('menu');
		expect(button.getAttribute('aria-expanded')).toBe('false');
		expect(screen.queryByRole('menu')).toBeNull();
		await fireEvent.click(button);
		expect(button.getAttribute('aria-expanded')).toBe('true');
		const item = screen.getByRole('menuitem', { name: 'Alpha' });
		expect(screen.getByRole('menu', { name: 'More' })).toBeTruthy();
		expect(item.getAttribute('title')).toBe('Does alpha');
		await fireEvent.click(button);
		expect(screen.queryByRole('menu')).toBeNull();
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('names its menu by the button without a menu label', async () => {
		render(MenuButton, { label: 'Task ▾', items: [{ id: 'a', label: 'Alpha', onselect: vi.fn() }] });
		await fireEvent.click(screen.getByRole('button', { name: 'Task ▾' }));
		expect(screen.getByRole('menu', { name: 'Task ▾' })).toBeTruthy();
	});

	it('closes once an item is chosen, the focus back on the button', async () => {
		const onselect = vi.fn();
		const { button, onclose } = setup([{ id: 'a', label: 'Alpha', onselect }]);
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('menuitem', { name: 'Alpha' }));
		await settle();
		expect(onselect).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('menu')).toBeNull();
		expect(onclose).toHaveBeenCalledTimes(1);
		expect(document.activeElement).toBe(button);
	});

	it('keeps the menu open after an item that keeps it open', async () => {
		const onselect = vi.fn();
		const { button, onclose } = setup([{ id: 'a', label: 'Move…', keepOpen: true, onselect }]);
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('menuitem', { name: 'Move…' }));
		expect(onselect).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('menu')).toBeTruthy();
		expect(onclose).not.toHaveBeenCalled();
	});

	it('does not choose a disabled item, which says why', async () => {
		const onselect = vi.fn();
		const { button } = setup([{ id: 'a', label: 'Compare', hint: 'Compares', disabled: 'Only one revision.', onselect }]);
		await fireEvent.click(button);
		const item = screen.getByRole('menuitem', { name: 'Compare' });
		expect(item.getAttribute('aria-disabled')).toBe('true');
		expect(item.getAttribute('title')).toBe('Only one revision.');
		await fireEvent.click(item);
		expect(onselect).not.toHaveBeenCalled();
		expect(screen.getByRole('menu')).toBeTruthy();
	});

	it('marks a danger item', async () => {
		const { button } = setup([
			{ id: 'a', label: 'Keep', onselect: vi.fn() },
			{ id: 'b', label: 'Delete', danger: true, onselect: vi.fn() }
		]);
		await fireEvent.click(button);
		expect(screen.getByRole('menuitem', { name: 'Keep' }).classList.contains('danger')).toBe(false);
		expect(screen.getByRole('menuitem', { name: 'Delete' }).classList.contains('danger')).toBe(true);
		expect(screen.getByRole('menuitem', { name: 'Keep' }).getAttribute('aria-disabled')).toBeNull();
	});

	it('closes on Escape, and Escape does nothing while closed', async () => {
		const { button, onclose } = setup([{ id: 'a', label: 'Alpha', onselect: vi.fn() }]);
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(onclose).not.toHaveBeenCalled();
		await fireEvent.click(button);
		await fireEvent.keyDown(window, { key: 'Enter' });
		expect(screen.getByRole('menu')).toBeTruthy();
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(screen.queryByRole('menu')).toBeNull();
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('closes on a click elsewhere on the page, not inside the menu', async () => {
		const { button, onclose } = setup([{ id: 'a', label: 'Alpha', disabled: 'no', onselect: vi.fn() }]);
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('menu'));
		expect(screen.getByRole('menu')).toBeTruthy();
		await fireEvent.click(document.body);
		expect(screen.queryByRole('menu')).toBeNull();
		expect(onclose).toHaveBeenCalledTimes(1);
	});

	it('leaves the focus where a click elsewhere put it', async () => {
		const { button } = setup([{ id: 'a', label: 'Alpha', onselect: vi.fn() }]);
		const input = document.createElement('input');
		document.body.append(input);
		try {
			await fireEvent.click(button);
			input.focus();
			await fireEvent.click(input);
			await settle();
			expect(screen.queryByRole('menu')).toBeNull();
			expect(document.activeElement).toBe(input);
		} finally {
			input.remove();
		}
	});

	it('stays open when the item clicked is gone from the page before the click reaches the window', async () => {
		// A browser redraws the menu between the item's listener and the window's: the item that
		// swapped the menu's items is no longer in it by then.
		const onselect = vi.fn(() => screen.getByRole('menuitem', { name: 'Move…' }).remove());
		const { button, onclose } = setup([{ id: 'a', label: 'Move…', keepOpen: true, onselect }]);
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('menuitem', { name: 'Move…' }));
		expect(onselect).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('menu')).toBeTruthy();
		expect(onclose).not.toHaveBeenCalled();
	});
});
