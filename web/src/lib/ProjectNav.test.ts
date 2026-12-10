import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ProjectNav from './ProjectNav.svelte';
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
	render(ProjectNav, { projects: PROJECTS, current, busy, onmark });
	return onmark;
}

/** Each link of the navigation named name: its accessible text, href and aria-current. */
function links(name: string) {
	return within(screen.getByRole('navigation', { name }))
		.getAllByRole('link')
		.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')]);
}

describe('ProjectNav', () => {
	it('lists the live projects in order, a star on the favorites, and the archived ones apart', () => {
		renderNav(null);
		expect(links('Projects')).toEqual([
			['All projects', '/board', 'page'],
			['★wiki', '/board/wiki', null],
			['gordon', '/board/gordon', null]
		]);
		expect(screen.getByRole('link', { name: 'wiki' })).toBeTruthy();
		expect(screen.getByText('Archived projects (2)')).toBeTruthy();
		expect(links('Archived projects')).toEqual([
			['★old', '/board/old', null],
			['stale', '/board/stale', null]
		]);
		expect(screen.getByText('Archived projects (2)').closest('details')!.open).toBe(false);
	});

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

	it("opens the archived list on an archived project's board and offers to unarchive it", async () => {
		const onmark = renderNav('old');
		expect(screen.getByText('Archived projects (2)').closest('details')!.open).toBe(true);
		expect(links('Archived projects')[0]).toEqual(['★old', '/board/old', 'page']);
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

	it('leaves the archived list out when no project is archived', () => {
		render(ProjectNav, { projects: [projectEntry('gordon')], current: 'gordon', onmark: vi.fn() });
		expect(screen.queryByText(/Archived projects/)).toBeNull();
		expect(screen.queryByText(/Archived:/)).toBeNull();
	});
});
