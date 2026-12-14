import { fireEvent, render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import SortButton from './SortButton.svelte';

it('marks the direction it sorts in, hidden from its name', () => {
	render(SortButton, { label: 'CPU', direction: 'asc', onsort: () => {} });
	const b = screen.getByRole('button', { name: 'CPU' });
	expect(b.textContent).toBe('CPU ▲');
	b.remove();
	render(SortButton, { label: 'CPU', direction: 'desc', onsort: () => {} });
	expect(screen.getByRole('button', { name: 'CPU' }).textContent).toBe('CPU ▼');
});

it('shows the label alone when the table is sorted by another column, and sorts on a click', async () => {
	const onsort = vi.fn();
	render(SortButton, { label: 'Pods', direction: undefined, onsort });
	const b = screen.getByRole('button', { name: 'Pods' });
	expect(b.textContent!.trim()).toBe('Pods');
	await fireEvent.click(b);
	expect(onsort).toHaveBeenCalledTimes(1);
});
