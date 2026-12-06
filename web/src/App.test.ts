import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import App from './App.svelte';

describe('App', () => {
	it('renders the shell with the theme switch in the navigation', () => {
		render(App);
		const nav = screen.getByRole('navigation', { name: 'Gordon' });
		expect(nav.textContent).toContain('one app, one ledger');
		expect(nav.querySelector('fieldset legend')?.textContent).toBe('Theme');
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('gordon');
		expect(screen.getByRole('main').textContent).toContain('Nothing to show yet');
	});
});
