import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import TagEditor from './TagEditor.svelte';
import { MAX_TASK_TAGS, type Tag, type TagsApi, type TagsState, type TaskTag } from './tags';
import { thread } from './thread.fixture';

const WEB = { name: 'web', color: '#000001' };

/** What a test's API does differently: refuse each set with fail, list
 * known, refuse the nth list when listFails(n). */
interface Over {
	fail?: string;
	known?: Tag[];
	listFails?: (n: number) => boolean;
}

/** An API recording each set and list, answering a set with the names it was sent. */
function api(calls: unknown[], over: Over = {}): TagsApi & { lists: number } {
	const a = {
		lists: 0,
		list: async () => {
			a.lists++;
			if (over.listFails?.(a.lists)) throw new Error('database unavailable');
			return over.known ?? [];
		},
		set: async (id: string, tags: string[]) => {
			calls.push([id, tags]);
			if (over.fail) throw new Error(over.fail);
			return { id, tags: tags.map((name) => ({ name, color: '#000009' })) };
		},
		update: async () => {
			throw new Error('not used');
		},
		remove: async () => false
	};
	return a;
}

function setup(tags: TaskTag[], over: Over = {}) {
	const calls: unknown[] = [];
	const changes: TagsState[] = [];
	const a = api(calls, over);
	const r = render(TagEditor, { task: { ...thread().task, tags }, api: a, onchange: (s: TagsState) => changes.push(s) });
	/** Renders the task with the tags the last write answered. */
	const answer = () => r.rerender({ task: { ...thread().task, tags: changes[changes.length - 1].tags } });
	return { calls, changes, api: a, answer };
}

async function settle() {
	await new Promise((r) => setTimeout(r, 0));
}

describe('TagEditor', () => {
	it('shows each tag with its colour', () => {
		setup([WEB]);
		const chip = screen.getByTitle('Tag web');
		expect(chip.textContent).toBe('web');
		expect((chip.querySelector('.swatch') as HTMLElement).style.background).toBe('rgb(0, 0, 1)');
	});

	it('adds a tag by its normalized name and passes the answer on', async () => {
		const { calls, changes } = setup([WEB]);
		const field = screen.getByRole('combobox', { name: 'Add a tag' }) as HTMLInputElement;
		await fireEvent.input(field, { target: { value: ' Infra ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(calls).toEqual([['1', ['web', 'infra']]]);
		expect(changes).toEqual([{ id: '1', tags: [{ name: 'web', color: '#000009' }, { name: 'infra', color: '#000009' }] }]);
		expect(field.value).toBe('');
	});

	it('writes nothing for a tag the task already carries', async () => {
		const { calls } = setup([WEB]);
		const field = screen.getByRole('combobox', { name: 'Add a tag' }) as HTMLInputElement;
		await fireEvent.input(field, { target: { value: 'WEB' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(calls).toEqual([]);
		expect(field.value).toBe('');
	});

	it('offers no add for a blank name', async () => {
		setup([]);
		expect((screen.getByRole('button', { name: 'Add' }) as HTMLButtonElement).disabled).toBe(true);
	});

	it('takes a tag off', async () => {
		const { calls } = setup([{ name: 'api', color: '#000002' }, WEB]);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove tag web' }));
		await settle();
		expect(calls).toEqual([['1', ['api']]]);
	});

	it('shows a refused write and keeps the name typed', async () => {
		const { changes } = setup([], { fail: 'a tag is 1 to 32 characters' });
		const field = screen.getByRole('combobox', { name: 'Add a tag' }) as HTMLInputElement;
		await fireEvent.input(field, { target: { value: 'x' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('a tag is 1 to 32 characters');
		expect(changes).toEqual([]);
		expect(field.value).toBe('x');
	});

	it('suggests a tag it wrote once the task no longer carries it', async () => {
		const { calls, answer } = setup([WEB]);
		const offered = () => [...document.querySelectorAll('datalist option')].map((o) => (o as HTMLOptionElement).value);
		await fireEvent.input(screen.getByRole('combobox', { name: 'Add a tag' }), { target: { value: 'UI' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		await answer();
		expect(offered()).toEqual([]);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove tag ui' }));
		await settle();
		await answer();
		expect(calls).toEqual([
			['1', ['web', 'ui']],
			['1', ['web']]
		]);
		expect(offered()).toEqual(['ui']);
	});

	it('reads the existing tags once, on first focus, and offers those the task lacks', async () => {
		const known = [
			{ name: 'api', color: '#000002', tasks: 1 },
			{ name: 'web', color: '#000001', tasks: 3 }
		];
		const { api } = setup([WEB], { known });
		expect(api.lists).toBe(0);
		const field = screen.getByRole('combobox', { name: 'Add a tag' });
		await fireEvent.focus(field);
		await fireEvent.focus(field);
		await settle();
		expect(api.lists).toBe(1);
		const options = [...document.querySelectorAll('datalist option')].map((o) => (o as HTMLOptionElement).value);
		expect(options).toEqual(['api']);
	});

	it('still adds a tag when the list cannot be read, and reads it again on the next focus', async () => {
		const known = [{ name: 'api', color: '#000002', tasks: 1 }];
		const { api, calls } = setup([], { known, listFails: (n) => n === 1 });
		const field = screen.getByRole('combobox', { name: 'Add a tag' }) as HTMLInputElement;
		await fireEvent.focus(field);
		await settle();
		expect(api.lists).toBe(1);
		expect(document.querySelectorAll('datalist option').length).toBe(0);
		await fireEvent.input(field, { target: { value: 'infra' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(calls).toEqual([['1', ['infra']]]);
		await fireEvent.focus(field);
		await settle();
		expect(api.lists).toBe(2);
		const options = [...document.querySelectorAll('datalist option')].map((o) => (o as HTMLOptionElement).value);
		expect(options).toEqual(['api']);
	});

	it('takes a name longer than 32 UTF-16 units but within 32 characters', async () => {
		const { calls } = setup([]);
		const name = '🏷'.repeat(32);
		const field = screen.getByRole('combobox', { name: 'Add a tag' }) as HTMLInputElement;
		expect(field.hasAttribute('maxlength')).toBe(false);
		await fireEvent.input(field, { target: { value: name } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await settle();
		expect(calls).toEqual([['1', [name]]]);
	});

	it('still offers an add with one tag short of the most', () => {
		setup(Array.from({ length: MAX_TASK_TAGS - 1 }, (_, i) => ({ name: `t${i}`, color: '#000001' })));
		expect(screen.getByRole('combobox', { name: 'Add a tag' })).toBeTruthy();
	});

	it('offers no add once the task carries the most tags', () => {
		setup(Array.from({ length: MAX_TASK_TAGS }, (_, i) => ({ name: `t${i}`, color: '#000001' })));
		expect(screen.queryByRole('combobox', { name: 'Add a tag' })).toBeNull();
	});
});
