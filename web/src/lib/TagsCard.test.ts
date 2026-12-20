import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import TagsCard from './TagsCard.svelte';
import type { Tag, TagsApi } from './tags';

async function settle() {
	await new Promise((r) => setTimeout(r, 0));
}

/** An API listing each answer of lists in turn (the last one again after), recording updates and removals. */
function api(lists: (Tag[] | Error)[], over: Partial<TagsApi> = {}) {
	let n = 0;
	const a = {
		list: vi.fn(async () => {
			const answer = lists[Math.min(n++, lists.length - 1)];
			if (answer instanceof Error) throw answer;
			return answer;
		}),
		set: vi.fn(),
		update: vi.fn(async (_name: string, newName: string, color: string | null) => ({
			name: newName,
			color: color ?? '#000000',
			tasks: 1
		})),
		remove: vi.fn(async () => true),
		...over
	};
	return a;
}

const WEB: Tag = { name: 'web', color: '#000001', tasks: 1 };
const API: Tag = { name: 'api', color: '#000002', tasks: 3 };

describe('TagsCard', () => {
	it('lists each tag with its colour, name and task count', async () => {
		render(TagsCard, { api: api([[API, WEB]]) });
		await settle();
		const rows = screen.getAllByRole('listitem');
		expect(rows.map((r) => (within(r).getByRole('textbox') as HTMLInputElement).value)).toEqual(['api', 'web']);
		expect(rows.map((r) => r.querySelector('.count')?.textContent)).toEqual(['3 tasks', '1 task']);
		expect((screen.getByLabelText('Colour of api') as HTMLInputElement).value).toBe('#000002');
	});

	it('says when there is no tag', async () => {
		render(TagsCard, { api: api([[]]) });
		await settle();
		expect(screen.getByText('No tag yet.')).toBeTruthy();
	});

	it('shows a failed read and reads again when asked', async () => {
		const a = api([new Error('database unavailable'), [WEB]]);
		render(TagsCard, { api: a });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tags: database unavailable');
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await settle();
		expect(a.list).toHaveBeenCalledTimes(2);
		expect(screen.queryByRole('alert')).toBeNull();
		expect((screen.getByLabelText('Name of web') as HTMLInputElement).value).toBe('web');
	});

	it('drops the rows read before when the read after a save fails', async () => {
		const a = api([[WEB], new Error('database unavailable'), [{ ...WEB, name: 'site' }]]);
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.input(screen.getByLabelText('Name of web'), { target: { value: 'site' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(a.update).toHaveBeenCalledWith('web', 'site', null);
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tags: database unavailable');
		expect(screen.queryByLabelText('Name of web')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await settle();
		expect((screen.getByLabelText('Name of site') as HTMLInputElement).value).toBe('site');
	});

	it('saves a new name and colour together, then reads the tags again', async () => {
		const a = api([[WEB], [{ name: 'front', color: '#abcdef', tasks: 1 }]]);
		render(TagsCard, { api: a });
		await settle();
		const save = screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement;
		expect(save.disabled).toBe(true);
		await fireEvent.input(screen.getByLabelText('Name of web'), { target: { value: 'Front' } });
		await fireEvent.input(screen.getByLabelText('Colour of web'), { target: { value: '#abcdef' } });
		expect(save.disabled).toBe(false);
		await fireEvent.click(save);
		await settle();
		expect(a.update).toHaveBeenCalledWith('web', 'Front', '#abcdef');
		expect(a.list).toHaveBeenCalledTimes(2);
		expect((screen.getByLabelText('Name of front') as HTMLInputElement).value).toBe('front');
	});

	it('keeps a saved row disabled until the tags are read again', async () => {
		const answers: ((tags: Tag[]) => void)[] = [];
		const a = api([], {
			list: vi.fn(() => new Promise<Tag[]>((resolve) => answers.push(resolve)))
		});
		render(TagsCard, { api: a });
		answers[0]([WEB]);
		await settle();
		const field = screen.getByLabelText('Name of web') as HTMLInputElement;
		await fireEvent.input(field, { target: { value: 'front' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(answers.length).toBe(2);
		expect(field.disabled).toBe(true);
		expect((screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true);
		answers[1]([{ ...WEB, name: 'front' }]);
		await settle();
		expect((screen.getByLabelText('Name of front') as HTMLInputElement).disabled).toBe(false);
		expect(a.update).toHaveBeenCalledTimes(1);
	});

	it('shows a refused save on its row', async () => {
		const a = api([[API, WEB]], {
			update: vi.fn(async () => {
				throw new Error('a tag of that name already exists');
			})
		});
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.input(screen.getByLabelText('Name of web'), { target: { value: 'api' } });
		const row = screen.getAllByRole('listitem')[1];
		await fireEvent.click(within(row).getByRole('button', { name: 'Save' }));
		await settle();
		expect(within(row).getByRole('alert').textContent).toBe('a tag of that name already exists');
		expect(a.list).toHaveBeenCalledTimes(2);
		expect(screen.getAllByRole('alert')).toHaveLength(1);
	});

	it('reads the tags again after a save refused for a tag renamed elsewhere, and says so', async () => {
		const a = api([[WEB], [{ ...WEB, name: 'site' }], []], {
			update: vi.fn(async () => {
				throw new Error('no such tag');
			})
		});
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.input(screen.getByLabelText('Name of web'), { target: { value: 'front' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(a.update).toHaveBeenCalledWith('web', 'front', null);
		expect(a.list).toHaveBeenCalledTimes(2);
		expect(screen.queryByLabelText('Name of web')).toBeNull();
		expect((screen.getByLabelText('Name of site') as HTMLInputElement).value).toBe('site');
		expect(screen.getByRole('alert').textContent).toBe('Could not change web: no such tag');
		await fireEvent.click(screen.getByRole('button', { name: 'Delete…' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('reads the tags again after a refused deletion', async () => {
		const a = api([[WEB], []], {
			remove: vi.fn(async () => {
				throw new Error('database unavailable');
			})
		});
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete…' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		await settle();
		expect(a.list).toHaveBeenCalledTimes(2);
		expect(screen.getByText('No tag yet.')).toBeTruthy();
		expect(screen.getByRole('alert').textContent).toBe('Could not change web: database unavailable');
	});

	it('deletes a tag only once asked twice, then reads the tags again', async () => {
		const a = api([[WEB], []]);
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete…' }));
		expect(screen.getByRole('alert').textContent).toBe('Take web off 1 task and delete it?');
		expect(a.remove).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		await settle();
		expect(a.remove).toHaveBeenCalledWith('web');
		expect(screen.getByText('No tag yet.')).toBeTruthy();
	});

	it('keeps a tag when its deletion is called off', async () => {
		const a = api([[API]]);
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete…' }));
		expect(screen.getByRole('alert').textContent).toBe('Take api off 3 tasks and delete it?');
		await fireEvent.click(screen.getByRole('button', { name: 'Keep' }));
		expect(screen.queryByRole('alert')).toBeNull();
		expect(a.remove).not.toHaveBeenCalled();
	});

	it('drops a read answered after a newer one', async () => {
		const answers: ((tags: Tag[]) => void)[] = [];
		const a = api([], {
			list: vi.fn(() => new Promise<Tag[]>((resolve) => answers.push(resolve)))
		});
		render(TagsCard, { api: a });
		answers[0]([API, WEB]);
		await settle();
		const rows = screen.getAllByRole('listitem');
		await fireEvent.input(within(rows[0]).getByRole('textbox'), { target: { value: 'back' } });
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Save' }));
		await settle();
		await fireEvent.input(within(rows[1]).getByRole('textbox'), { target: { value: 'front' } });
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Save' }));
		await settle();
		expect(answers.length).toBe(3);
		const fresh = [
			{ ...API, name: 'back' },
			{ ...WEB, name: 'front' }
		];
		answers[2](fresh);
		await settle();
		answers[1]([{ ...API, name: 'back' }, WEB]);
		await settle();
		const names = screen.getAllByRole('textbox').map((f) => (f as HTMLInputElement).value);
		expect(names).toEqual(['back', 'front']);
	});

	it('renames without sending the unchanged colour, so a recolour made elsewhere stays', async () => {
		const a = api([[WEB], [{ ...WEB, name: 'front', color: '#00000f' }]]);
		render(TagsCard, { api: a });
		await settle();
		await fireEvent.input(screen.getByLabelText('Name of web'), { target: { value: 'front' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(a.update).toHaveBeenCalledWith('web', 'front', null);
		expect((screen.getByLabelText('Colour of front') as HTMLInputElement).value).toBe('#00000f');
	});

	it('drops a failed read answered after a newer one', async () => {
		const answers: { resolve: (tags: Tag[]) => void; reject: (e: Error) => void }[] = [];
		const a = api([], {
			list: vi.fn(() => new Promise<Tag[]>((resolve, reject) => answers.push({ resolve, reject })))
		});
		render(TagsCard, { api: a });
		answers[0].resolve([API, WEB]);
		await settle();
		const rows = screen.getAllByRole('listitem');
		await fireEvent.input(within(rows[0]).getByRole('textbox'), { target: { value: 'back' } });
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Save' }));
		await settle();
		await fireEvent.input(within(rows[1]).getByRole('textbox'), { target: { value: 'front' } });
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Save' }));
		await settle();
		expect(answers.length).toBe(3);
		answers[2].resolve([
			{ ...API, name: 'back' },
			{ ...WEB, name: 'front' }
		]);
		await settle();
		answers[1].reject(new Error('database unavailable'));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getAllByRole('textbox').map((f) => (f as HTMLInputElement).value)).toEqual(['back', 'front']);
	});

	it('shows a colour changed elsewhere once the tags are read again', async () => {
		const a = api([
			[API, WEB],
			[API, { ...WEB, color: '#00000f' }]
		]);
		render(TagsCard, { api: a });
		await settle();
		const row = screen.getAllByRole('listitem')[0];
		await fireEvent.input(within(row).getByRole('textbox'), { target: { value: 'api2' } });
		await fireEvent.click(within(row).getByRole('button', { name: 'Save' }));
		await settle();
		expect((screen.getByLabelText('Colour of web') as HTMLInputElement).value).toBe('#00000f');
	});

	it('offers the presets before the free picker and saves the one picked', async () => {
		const a = api([[WEB]]);
		render(TagsCard, { api: a, presets: ['#000011', '#000022'] });
		await settle();
		const pick = screen.getByRole('button', { name: 'Colour #000022 for web' });
		const free = screen.getByLabelText('Colour of web');
		expect(pick.compareDocumentPosition(free) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(pick.getAttribute('aria-pressed')).toBe('false');
		await fireEvent.click(pick);
		expect(pick.getAttribute('aria-pressed')).toBe('true');
		expect((screen.getByLabelText('Colour of web') as HTMLInputElement).value).toBe('#000022');
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await settle();
		expect(a.update).toHaveBeenCalledWith('web', 'web', '#000022');
	});
});
