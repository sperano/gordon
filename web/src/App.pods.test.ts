import { act, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { PodsStatus } from './lib/pods';
import { pod, podsOf } from './lib/pods.fixture';

const EMPTY = { waitingOnYou: [], readyToMerge: [], review: [], accounts: [] };
const loadLimits = async () => ({ accounts: [], github: [] });
const load = async () => EMPTY;
const loadBuildsStatus = async () => 'OFF' as const;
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
			loadBuildsStatus,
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
			loadBuildsStatus,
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
			loadBuildsStatus,
			loadPodsStatus: async () => 'UP',
			loadPods
		});
		await settle();
		expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Pods');
		expect(screen.getByRole('link', { name: 'Pods' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByRole('heading', { level: 2 }).textContent).toBe('1 pod in agents');
		expect(loadPods).toHaveBeenCalledTimes(1);
	});
});
