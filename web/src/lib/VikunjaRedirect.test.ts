import { act, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import VikunjaRedirect from './VikunjaRedirect.svelte';

describe('VikunjaRedirect', () => {
	it("replaces the location with the Gordon task's page", async () => {
		const load = vi.fn(async () => '55');
		const replace = vi.fn();
		render(VikunjaRedirect, { vikunjaId: 42, load, replace });
		await act(() => Promise.resolve());
		expect(load).toHaveBeenCalledWith(42);
		expect(replace).toHaveBeenCalledWith('/tasks/55');
	});

	it('says when Gordon has no such task, and stays where it is', async () => {
		const replace = vi.fn();
		render(VikunjaRedirect, { vikunjaId: 42, load: async () => null, replace });
		await act(() => Promise.resolve());
		expect(screen.getByText(/No Gordon task for Vikunja task 42/)).toBeTruthy();
		expect(replace).not.toHaveBeenCalled();
	});

	it('shows a failed read', async () => {
		const replace = vi.fn();
		render(VikunjaRedirect, { vikunjaId: 42, load: () => Promise.reject(new Error('down')), replace });
		await act(() => Promise.resolve());
		expect(screen.getByRole('alert').textContent).toContain('down');
		expect(replace).not.toHaveBeenCalled();
	});
});
