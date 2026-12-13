import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';
import { ApiError } from './api';
import type { UploadReceipt } from './uploads';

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

	it('names pasted images in paste order and in place, whatever order their uploads finish in', async () => {
		const { api } = mount();
		const finish: ((r: UploadReceipt) => void)[] = [];
		api.upload.mockImplementation(() => new Promise<UploadReceipt>((r) => finish.push(r)));
		await pasteAt('ab', 1, file('one.png'), file('two.png'));
		expect(description().value).toBe(
			'a\n\n![Uploading one.png…](#pasting-0)\n\n![Uploading two.png…](#pasting-1)\n\nb'
		);
		await fireEvent.input(description(), { target: { value: `typed ${description().value}` } });
		finish[1]({ id: '52', fileName: 'two.png', size: 3 });
		finish[0]({ id: '51', fileName: 'one.png', size: 3 });
		await vi.waitFor(() =>
			expect(description().value).toBe('typed a\n\n![one.png](/api/uploads/51)\n\n![two.png](/api/uploads/52)\n\nb')
		);
	});

	it('takes a failed image placeholder out with its blank lines', async () => {
		const { api } = mount();
		api.upload.mockRejectedValueOnce(new ApiError('request body too large'));
		await pasteAt('ab', 1, file('bad.png'));
		await vi.waitFor(() => expect(screen.getByText('Could not attach bad.png: request body too large')).toBeTruthy());
		expect(description().value).toBe('a\n\nb');
	});

	it('shows no preview of an image removed before it was read', async () => {
		const { api } = mount();
		let finish: (r: UploadReceipt) => void = () => {};
		api.upload.mockImplementationOnce(() => new Promise<UploadReceipt>((r) => (finish = r)));
		await pasteAt('', 0, file('one.png'));
		finish({ id: '51', fileName: 'one.png', size: 3 });
		await act(() => Promise.resolve());
		await fireEvent.click(screen.getByRole('button', { name: 'Remove one.png' }));
		await settle();
		expect(previews()).toEqual([]);
		expect(description().value).toBe('');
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
