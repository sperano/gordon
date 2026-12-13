import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function mount() {
	const { api, created } = fakeApi();
	render(NewTaskForm, {
		options: OPTIONS,
		initial: emptyDraft(OPTIONS, 'gordon'),
		create: api.create,
		upload: api.upload,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys()
	});
	return { api, created };
}

function description(): HTMLTextAreaElement {
	return screen.getByLabelText<HTMLTextAreaElement>('Description');
}

function file(name: string, type = 'image/png'): File {
	return new File(['png'], name, { type });
}

async function pasteAt(text: string, at: number, ...files: File[]) {
	await fireEvent.input(description(), { target: { value: text } });
	description().setSelectionRange(at, at);
	await fireEvent.paste(description(), { clipboardData: { files } });
	await settle();
}

function previews(): (string | null)[] {
	return [...document.querySelectorAll('.attachments img')].map((i) => i.getAttribute('alt'));
}

describe('NewTaskForm pasted screenshots', () => {
	it('names a pasted image where it was pasted, shows it, and sends the reference', async () => {
		const { created } = mount();
		await pasteAt('See this', 3, file('image.png'));
		expect(description().value).toBe('See\n\n![image.png](/api/uploads/41)\n\n this');
		await vi.waitFor(() => expect(previews()).toEqual(['image.png']));
		expect(document.querySelector<HTMLImageElement>('.attachments img')?.src).toMatch(/^data:image\/png;base64,/);
		await fireEvent.input(screen.getByLabelText('Title'), { target: { value: 'Shot' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft.description).toBe('See\n\n![image.png](/api/uploads/41)\n\n this');
	});

	it('names several pasted images in order', async () => {
		mount();
		await pasteAt('', 0, file('one.png'), file('two.png'));
		expect(description().value).toBe('![one.png](/api/uploads/41)\n\n![two.png](/api/uploads/42)\n\n');
	});

	it('takes a removed image out of the description and its preview away', async () => {
		mount();
		await pasteAt('A', 1, file('one.png'), file('two.png'));
		await vi.waitFor(() => expect(previews()).toEqual(['one.png', 'two.png']));
		await fireEvent.click(screen.getByRole('button', { name: 'Remove one.png' }));
		expect(description().value).toBe('A\n\n![two.png](/api/uploads/42)\n\n');
		expect(previews()).toEqual(['two.png']);
	});

	it('attaches a pasted file that is no image, and a dropped image, without naming them', async () => {
		const { api } = mount();
		await pasteAt('text', 4, file('notes.txt', 'text/plain'));
		await fireEvent.drop(screen.getByRole('form', { name: 'New task' }), {
			dataTransfer: { files: [file('drop.png')], types: ['Files'] }
		});
		await settle();
		expect(api.upload.mock.calls.map(([f]) => f.name)).toEqual(['notes.txt', 'drop.png']);
		expect(description().value).toBe('text');
		expect(previews()).toEqual([]);
	});
});
