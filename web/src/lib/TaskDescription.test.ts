import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { MAX_DESCRIPTION_BYTES } from './description';
import TaskDescription from './TaskDescription.svelte';

function region(): HTMLElement {
	return screen.getByRole('region', { name: 'Idea' });
}

function editor(): HTMLTextAreaElement {
	return screen.getByRole('textbox', { name: 'Description (Markdown)' }) as HTMLTextAreaElement;
}

describe('TaskDescription', () => {
	it('shows Vikunja HTML made safe, and no edit without an editor', () => {
		render(TaskDescription, { description: '<p>From <strong>Vikunja</strong><script>x()</script></p>', format: 'HTML' });
		expect(region().querySelector('strong')?.textContent).toBe('Vikunja');
		expect(region().querySelector('script')).toBeNull();
		expect(screen.queryByRole('button')).toBeNull();
	});

	it('renders a Vikunja description holding no HTML as Markdown', () => {
		render(TaskDescription, { description: 'From *the API*', format: 'HTML' });
		expect(region().querySelector('em')?.textContent).toBe('the API');
	});

	it('renders Markdown as Markdown', () => {
		render(TaskDescription, { description: 'Edited *here*', format: 'MARKDOWN' });
		expect(region().querySelector('em')?.textContent).toBe('here');
	});

	it('boxes the description under an Idea heading, the editor included', async () => {
		render(TaskDescription, { description: 'Do it', format: 'MARKDOWN', onsave: vi.fn(async () => {}) });
		expect(region().classList.contains('surface')).toBe(true);
		expect(within(region()).getByRole('heading', { level: 3 }).textContent).toBe('Idea');
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		expect(within(region()).getByRole('form', { name: 'Edit the description' })).toBeTruthy();
		expect(within(region()).getByRole('heading', { level: 3 }).textContent).toBe('Idea');
	});

	it('shows nothing without a description or an editor', () => {
		render(TaskDescription, { description: null, format: 'HTML' });
		expect(screen.queryByRole('region', { name: 'Idea' })).toBeNull();
	});

	it('opens an HTML description as Markdown and saves the edit', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: '<p>Do <em>it</em></p>', format: 'HTML', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		expect(editor().value).toBe('Do *it*');
		await fireEvent.input(editor(), { target: { value: 'Do it **now**' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onsave).toHaveBeenCalledWith('Do it **now**');
		expect(screen.queryByRole('textbox')).toBeNull();
	});

	it('offers to add a description to a task without one', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: null, format: 'HTML', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Add a description' }));
		expect(editor().value).toBe('');
	});

	it('refuses a save once the editor was left without onsave, keeping the text', async () => {
		const onsave = vi.fn(async () => {});
		const { rerender } = render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(editor(), { target: { value: 'late' } });
		await rerender({ description: 'x', format: 'MARKDOWN', onsave: undefined });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onsave).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Not saved: the task is planned or started, so its description is locked.');
		expect(editor().value).toBe('late');
	});

	it('says the task is archived when it was archived while the editor was open', async () => {
		const onsave = vi.fn(async () => {});
		const { rerender } = render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(editor(), { target: { value: 'late' } });
		await rerender({ description: 'x', format: 'MARKDOWN', onsave: undefined, archived: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onsave).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Not saved: the task is archived, so its description is read-only.');
		expect(editor().value).toBe('late');
	});

	it('keeps the editor open with why a save failed', async () => {
		const onsave = vi.fn(async () => {
			throw new Error('the task is archived: it is read-only');
		});
		render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(screen.getByRole('alert').textContent).toBe('Not saved: the task is archived: it is read-only');
		expect(editor().value).toBe('x');
	});

	it('refuses a description over the bound without sending it', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(editor(), { target: { value: 'é'.repeat(MAX_DESCRIPTION_BYTES / 2 + 1) } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(screen.getByRole('alert').textContent).toBe('The description is over 16 KiB.');
		expect(onsave).not.toHaveBeenCalled();
	});

	it('saves a description exactly at the bound', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		const atBound = 'a'.repeat(MAX_DESCRIPTION_BYTES);
		await fireEvent.input(editor(), { target: { value: atBound } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onsave).toHaveBeenCalledWith(atBound);
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('saves on Ctrl+Enter and Meta+Enter', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: 'x', format: 'MARKDOWN', onsave });
		for (const modifier of [{ ctrlKey: true }, { metaKey: true }]) {
			await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
			await fireEvent.input(editor(), { target: { value: 'typed' } });
			await fireEvent.keyDown(editor(), { key: 'Enter', ...modifier });
			expect(screen.queryByRole('textbox')).toBeNull();
		}
		expect(onsave.mock.calls).toEqual([['typed'], ['typed']]);
	});

	it('leaves Enter alone and cancels on Escape', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: 'kept', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(editor(), { target: { value: 'changed' } });
		await fireEvent.keyDown(editor(), { key: 'Enter' });
		expect(editor().value).toBe('changed');
		await fireEvent.keyDown(editor(), { key: 'Escape' });
		expect(screen.queryByRole('textbox')).toBeNull();
		expect(onsave).not.toHaveBeenCalled();
		expect(region().textContent).toContain('kept');
	});

	it('cancels without saving', async () => {
		const onsave = vi.fn(async () => {});
		render(TaskDescription, { description: 'kept', format: 'MARKDOWN', onsave });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit description' }));
		await fireEvent.input(editor(), { target: { value: 'changed' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(onsave).not.toHaveBeenCalled();
		expect(region().textContent).toContain('kept');
	});
});
