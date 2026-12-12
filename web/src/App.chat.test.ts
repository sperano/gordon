import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import App from './App.svelte';
import type { Fetch } from './lib/api';

const EMPTY = { waitingOnYou: [], readyToMerge: [], review: [], accounts: [] };
const fetchFn: Fetch = async (input) =>
	input === '/v2/chat'
		? new Response(JSON.stringify({ entries: [] }), { status: 200 })
		: new Response(JSON.stringify({ data: {} }), { status: 200 });

function mount() {
	const go = vi.fn();
	render(App, {
		pathname: '/nowhere',
		go,
		load: async () => EMPTY,
		loadLimits: async () => ({ accounts: [], github: [] }),
		loadProjects: async () => [],
		loadBuildsStatus: async () => 'OFF' as const,
		fetchFn,
		newKey: () => 'key-1',
		now: () => 0
	});
	return go;
}

async function settle() {
	await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
}

describe('App global chat', () => {
	it('opens from its nav button and names its shortcut', async () => {
		mount();
		const button = screen.getByRole('button', { name: 'Chat' });
		expect(button.getAttribute('aria-keyshortcuts')).toBe('c');
		await fireEvent.click(button);
		await settle();
		expect(screen.getByRole('dialog', { name: 'Chat' })).toBeTruthy();
		expect(document.activeElement).toBe(screen.getByRole('textbox', { name: 'Message' }));
	});

	it('opens on bare c, ignores c in an editable field, and hides on Escape', async () => {
		mount();
		await fireEvent.keyDown(document.body, { key: 'c' });
		await settle();
		const area = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.keyDown(area, { key: 'Escape' });
		expect(screen.queryByRole('dialog')).toBeNull();
		const editable = document.createElement('textarea');
		document.body.append(editable);
		editable.focus();
		await fireEvent.keyDown(editable, { key: 'c' });
		expect(screen.queryByRole('dialog')).toBeNull();
		editable.remove();
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])('leaves c with %o to the browser', async (modifier) => {
		mount();
		await fireEvent.keyDown(document.body, { key: 'c', ...modifier });
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it('blocks the page shortcuts while open', async () => {
		const go = mount();
		await fireEvent.keyDown(document.body, { key: 'c' });
		await settle();
		await fireEvent.keyDown(document.body, { key: 'i' });
		await fireEvent.keyDown(document.body, { key: '/' });
		await fireEvent.keyDown(document.body, { key: 'n' });
		expect(go).not.toHaveBeenCalled();
		expect(screen.getAllByRole('dialog')).toHaveLength(1);
	});
});
