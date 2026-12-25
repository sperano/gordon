import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { PodsStatus } from './lib/pods';
import { pod, podsOf } from './lib/pods.fixture';

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const load = async () => EMPTY;
const loadBuildsAvailable = async () => false;
const settle = () => act(() => new Promise((r) => setTimeout(r, 0)));

describe('App pods', () => {
	it.each<[PodsStatus, boolean]>([
		['OFF', false],
		['UP', true],
		['DOWN', true]
	])('with the pods %s shows their link: %s', async (status, shown) => {
		render(App, {
			loadLimits,
			load,
			pathname: '/',
			now: () => 0,
			loadBuildsAvailable,
			loadPodsStatus: async () => status
		});
		await settle();
		const link = screen.queryByRole('link', { name: 'Pods' });
		expect(link?.getAttribute('href')).toBe(shown ? '/pods' : undefined);
	});

	it('hides the link when the status cannot be read', async () => {
		const loadPodsStatus = vi.fn(async (): Promise<PodsStatus> => {
			throw new Error('database unavailable');
		});
		render(App, {
			loadLimits,
			load,
			pathname: '/',
			now: () => 0,
			loadBuildsAvailable,
			loadPodsStatus
		});
		await settle();
		expect(loadPodsStatus).toHaveBeenCalledTimes(1);
		expect(screen.queryByRole('link', { name: 'Pods' })).toBeNull();
	});

	it('shows the pods page at /pods, its link current', async () => {
		const loadPods = vi.fn(async () => podsOf([pod()]));
		render(App, {
			loadLimits,
			load,
			pathname: '/pods',
			now: () => Date.parse('2026-12-12T11:01:00Z'),
			loadBuildsAvailable,
			loadPodsStatus: async () => 'UP',
			loadPods
		});
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Pods');
		expect(screen.getByRole('link', { name: 'Pods' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('1 pod in agents');
		expect(loadPods).toHaveBeenCalledTimes(1);
	});

	it('names p on the Pods link', async () => {
		await mountKeys('/nowhere');
		const link = screen.getByRole('link', { name: 'Pods' });
		expect(link.getAttribute('aria-keyshortcuts')).toBe('p');
		expect(link.querySelector('kbd')?.textContent).toBe('p');
	});

	it.each(['/', '/board', '/builds', '/settings'])('goes to the pods page on p from %s', async (pathname) => {
		const go = await mountKeys(pathname);
		await fireEvent.keyDown(document.body, { key: 'p' });
		expect(go).toHaveBeenCalledExactlyOnceWith('/pods');
	});

	it('stays put on p at the pods page', async () => {
		const go = await mountKeys('/pods');
		await fireEvent.keyDown(document.body, { key: 'p' });
		expect(go).not.toHaveBeenCalled();
	});

	it('does nothing on p while the pods are off', async () => {
		const go = await mountKeys('/nowhere', 'OFF');
		await fireEvent.keyDown(document.body, { key: 'p' });
		expect(go).not.toHaveBeenCalled();
	});

	it('does nothing on p while the pods status cannot be read', async () => {
		const go = await mountKeys('/nowhere', new Error('database unavailable'));
		await fireEvent.keyDown(document.body, { key: 'p' });
		expect(go).not.toHaveBeenCalled();
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])(
		'leaves p with %o to the browser',
		async (modifier) => {
			const go = await mountKeys('/nowhere');
			await fireEvent.keyDown(document.body, { key: 'p', ...modifier });
			expect(go).not.toHaveBeenCalled();
		}
	);
});

/** Mounts the app at `pathname` with the pods `status` (an Error: unreadable); returns its go. */
async function mountKeys(pathname: string, status: PodsStatus | Error = 'UP') {
	const go = vi.fn();
	render(App, {
		loadLimits,
		load,
		pathname,
		go,
		now: () => 0,
		loadProjects: async () => [],
		loadBuildsAvailable,
		loadPodsStatus: async () => {
			if (status instanceof Error) {
				throw status;
			}
			return status;
		},
		loadPods: async () => podsOf([])
	});
	await settle();
	return go;
}
