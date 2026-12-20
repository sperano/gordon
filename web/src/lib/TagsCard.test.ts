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
		update: vi.fn(async (_name: string, newName: string, color: string) => ({ name: newName, color, tasks: 1 })),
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

	it('shows a failed read', async () => {
		render(TagsCard, { api: api([new Error('database unavailable')]) });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tags: database unavailable');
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
		expect(a.list).toHaveBeenCalledTimes(1);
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
});
