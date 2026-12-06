import { act, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';

const EMPTY = { waitingOnYou: [], review: [] };

describe('App', () => {
	it('renders the shell with the theme switch and the inbox at /', async () => {
		const load = vi.fn(async () => EMPTY);
		render(App, { pathname: '/', load, now: () => 0 });
		await act(() => Promise.resolve());
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		expect(nav.textContent).toContain('one app, one ledger');
		expect(nav.querySelector('fieldset legend')?.textContent).toBe('Theme');
		const inboxLink = screen.getByRole('link', { name: 'Inbox' });
		expect(inboxLink.getAttribute('href')).toBe('/');
		expect(inboxLink.getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Inbox');
		expect(load).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('region', { name: 'Waiting on you' })).toBeTruthy();
	});

	it("shows a task's placeholder until the thread page exists, without reading the inbox", () => {
		const load = vi.fn(async () => EMPTY);
		render(App, { pathname: '/tasks/132', load, now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Task');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('Task 132');
		expect(screen.getByRole('link', { name: 'Inbox' }).getAttribute('aria-current')).toBeNull();
		expect(load).not.toHaveBeenCalled();
	});

	it('says no page has an unknown address', () => {
		render(App, { pathname: '/nowhere', load: vi.fn(async () => EMPTY), now: () => 0 });
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Not found');
		expect(screen.getByRole('main').textContent).toContain('No page has this address.');
	});
});
