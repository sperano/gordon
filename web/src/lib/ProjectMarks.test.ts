import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ProjectMarks from './ProjectMarks.svelte';
import type { ProjectEntry } from './board';
import { projectEntry } from './board.fixture';

const PROJECTS: ProjectEntry[] = [
	projectEntry('wiki', { favorite: true }),
	projectEntry('gordon'),
	projectEntry('old', { favorite: true, archived: true }),
	projectEntry('stale', { archived: true })
];

function renderNav(current: string | null, busy = false) {
	const onmark = vi.fn();
	render(ProjectMarks, { projects: PROJECTS, current, busy, onmark });
	return onmark;
}

describe('ProjectMarks', () => {
	it('offers no mark on the every-project board', () => {
		renderNav(null);
		expect(screen.queryByRole('button')).toBeNull();
	});

	it("offers a live project's marks and sends their opposite", async () => {
		const onmark = renderNav('gordon');
		const buttons = screen.getAllByRole('button').map((b) => b.textContent);
		expect(buttons).toEqual(['Add to favorites', 'Archive project']);
		await fireEvent.click(screen.getByRole('button', { name: 'Add to favorites' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Archive project' }));
		expect(onmark.mock.calls).toEqual([
			['favorite', 'gordon', true],
			['archived', 'gordon', true]
		]);
	});

	it("notes an archived project and offers to unarchive it", async () => {
		const onmark = renderNav('old');
		expect(screen.getByText('Archived: its tasks stay off the every-project board.')).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Remove from favorites' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Unarchive project' }));
		expect(onmark.mock.calls).toEqual([
			['favorite', 'old', false],
			['archived', 'old', false]
		]);
	});

	it('disables the marks while one is sent', () => {
		renderNav('gordon', true);
		expect(screen.getAllByRole('button').map((b) => (b as HTMLButtonElement).disabled)).toEqual([true, true]);
	});

	it('shows no archived note for a live project', () => {
		renderNav('gordon');
		expect(screen.queryByText(/Archived:/)).toBeNull();
	});

	it('shows nothing for a project that is not listed', () => {
		const { container } = render(ProjectMarks, { projects: PROJECTS, current: 'nope', onmark: vi.fn() });
		expect(container.textContent).toBe('');
		expect(screen.queryByRole('navigation')).toBeNull();
	});
});
