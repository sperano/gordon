import { act, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import SidebarProjects from './SidebarProjects.svelte';
import { projectEntry } from './board.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function section() {
	return screen.getByRole('region', { name: 'Projects' });
}

describe('SidebarProjects', () => {
	it("links every project to its board and marks the current one's", async () => {
		const load = vi.fn(async () => [projectEntry('gordon', { color: 'blue' }), projectEntry('a b'), projectEntry('wiki')]);
		const onprojects = vi.fn();
		render(SidebarProjects, { load, current: 'a b', onprojects });
		await settle();
		const links = within(section()).getAllByRole('link');
		expect(links.map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('aria-current')])).toEqual([
			['gordon', '/board/gordon', null],
			['a b', '/board/a%20b', 'page'],
			['wiki', '/board/wiki', null]
		]);
		expect(links[0].querySelector('.swatch')?.classList.contains('blue')).toBe(true);
		expect(links[1].querySelector('.swatch')).toBeNull();
		expect(links[2].querySelector('.swatch')).toBeNull();
		expect(load).toHaveBeenCalledTimes(1);
		expect(onprojects).toHaveBeenCalledWith([
			projectEntry('gordon', { color: 'blue' }),
			projectEntry('a b'),
			projectEntry('wiki')
		]);
	});

	it('marks no project current off a project board', async () => {
		render(SidebarProjects, { load: async () => [projectEntry('gordon')], current: null });
		await settle();
		expect(within(section()).getByRole('link', { name: 'gordon' }).getAttribute('aria-current')).toBeNull();
	});

	it('says when no project has tasks', async () => {
		render(SidebarProjects, { load: async () => [], current: null });
		await settle();
		expect(within(section()).queryAllByRole('link')).toEqual([]);
		expect(section().textContent).toContain('No project has tasks yet.');
	});

	it('says when the projects could not be read', async () => {
		render(SidebarProjects, {
			load: async () => {
				throw new Error('database unavailable');
			},
			current: null
		});
		await settle();
		expect(within(section()).queryAllByRole('link')).toEqual([]);
		expect(section().textContent).toContain('Projects not read.');
	});

	it('shows only its heading while the read is under way', () => {
		render(SidebarProjects, { load: () => new Promise<ReturnType<typeof projectEntry>[]>(() => {}), current: null });
		expect(section().textContent?.trim()).toBe('Projects');
	});

	it('hides the archived projects but the current one when asked', async () => {
		const load = async () => [
			projectEntry('gordon'),
			projectEntry('old', { archived: true }),
			projectEntry('gone', { archived: true })
		];
		render(SidebarProjects, { load, current: 'gone', hideArchived: true });
		await settle();
		expect(within(section()).getAllByRole('link').map((a) => a.textContent)).toEqual(['gordon', 'gone']);
	});

	it('says when every project is archived and hidden', async () => {
		render(SidebarProjects, {
			load: async () => [projectEntry('old', { archived: true })],
			current: null,
			hideArchived: true
		});
		await settle();
		expect(within(section()).queryAllByRole('link')).toEqual([]);
		expect(section().textContent).toContain('Every project is archived.');
	});

	it('lists the archived projects by default', async () => {
		render(SidebarProjects, { load: async () => [projectEntry('old', { archived: true })], current: null });
		await settle();
		expect(within(section()).getAllByRole('link').map((a) => a.textContent)).toEqual(['old']);
	});
});
