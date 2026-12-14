import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import SidebarPrefsCard from './SidebarPrefsCard.svelte';

function box() {
	return screen.getByRole('checkbox', {
		name: 'Hide the archived projects'
	}) as HTMLInputElement;
}

describe('SidebarPrefsCard', () => {
	it.each([true, false])('ticks the box as the choice is (%s)', (hide) => {
		render(SidebarPrefsCard, { hideArchived: hide, onhidearchived: vi.fn() });
		expect(screen.getByRole('region', { name: 'Sidebar' })).toBeTruthy();
		expect(box().checked).toBe(hide);
	});

	it('reports each change of the box', async () => {
		const onhidearchived = vi.fn();
		render(SidebarPrefsCard, { hideArchived: false, onhidearchived });
		await fireEvent.click(box());
		expect(onhidearchived).toHaveBeenLastCalledWith(true);
		await fireEvent.click(box());
		expect(onhidearchived).toHaveBeenLastCalledWith(false);
		expect(onhidearchived).toHaveBeenCalledTimes(2);
	});
});
