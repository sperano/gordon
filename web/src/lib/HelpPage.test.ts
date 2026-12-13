import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import HelpPage from './HelpPage.svelte';
import { GLOBAL_SHORTCUTS } from './shortcuts';

describe('HelpPage', () => {
	it('links each section from its contents', () => {
		render(HelpPage);
		const contents = screen.getByRole('navigation', { name: 'Help contents' });
		const links = within(contents).getAllByRole('link');
		expect(links.map((a) => a.getAttribute('href'))).toEqual([
			'#tasks',
			'#start',
			'#messages',
			'#quick-add',
			'#pull-requests',
			'#subtasks',
			'#keys'
		]);
		for (const a of links) {
			const target = document.getElementById(a.getAttribute('href')!.slice(1));
			expect(target?.tagName).toBe('H2');
			expect(target?.textContent).toBe(a.textContent);
		}
	});

	it('lists every task status', () => {
		render(HelpPage);
		const terms = [...document.querySelectorAll('#tasks ~ dl')][0].querySelectorAll('dt');
		expect([...terms].map((t) => t.textContent)).toEqual([
			'backlog',
			'queued',
			'running',
			'waiting on you',
			'review',
			'ready to merge',
			'done',
			"won't do"
		]);
	});

	it('lists the keys the app binds, with the list keys', () => {
		render(HelpPage);
		const table = document.querySelector('#keys ~ table') as HTMLTableElement;
		const rows = [...table.tBodies[0].rows].map((r) => [r.cells[0].textContent, r.cells[1].textContent]);
		expect(rows.slice(0, GLOBAL_SHORTCUTS.length)).toEqual(GLOBAL_SHORTCUTS.map((s) => [s.keys, s.does]));
		expect(rows[GLOBAL_SHORTCUTS.length][0]).toBe('ArrowDown / j ArrowUp / k Home End');
	});
});
