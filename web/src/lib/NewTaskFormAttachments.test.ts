import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';
import { MAX_ATTACHMENTS, MAX_UPLOAD_BYTES, type UploadReceipt } from './uploads';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function mount(upload?: (file: File) => Promise<UploadReceipt>) {
	const { api, created } = fakeApi();
	render(NewTaskForm, {
		options: OPTIONS,
		initial: emptyDraft(OPTIONS, 'gordon'),
		create: api.create,
		upload: upload ?? api.upload,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys()
	});
	return { api, created };
}

function png(name: string, size = 3): File {
	return new File(['x'.repeat(size)], name, { type: 'image/png' });
}

function fileInput(): HTMLInputElement {
	return screen.getByLabelText<HTMLInputElement>('Attach files');
}

async function pick(...files: File[]) {
	await fireEvent.change(fileInput(), { target: { files } });
	await settle();
}

function listed(): string[] {
	return [...document.querySelectorAll('.attachments li')].map((li) => li.textContent!.replace(/\s+/g, ' ').trim());
}

async function saveAs(idea: string) {
	await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: idea } });
	await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
	await settle();
}

describe('NewTaskForm attachments', () => {
	it('uploads each picked file, lists it, and sends the stored ones by id', async () => {
		const { api, created } = mount();
		expect(
			screen.getByText(
				'One idea, no separate title: its provisional title is "…", the first non-blank line. ' +
					'Markdown, saved as written: no token is read here. Paste screenshots to attach them and show them in the description, or drop files to attach them.'
			)
		).toBeTruthy();
		await pick(png('a.png'), png('b.png', 2048));
		expect(api.upload.mock.calls.map(([f]) => f.name)).toEqual(['a.png', 'b.png']);
		expect(listed()).toEqual(['a.png 3 B ×', 'b.png 2 KiB ×']);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove a.png' }));
		expect(listed()).toEqual(['b.png 2 KiB ×']);
		await saveAs('With a shot');
		expect(created[0].draft.attachments).toEqual([{ id: '42', fileName: 'b.png', size: 2048 }]);
		expect(listed()).toEqual([]);
	});

	it('attaches a pasted file instead of pasting it, and a dropped one', async () => {
		const { api, created } = mount();
		const pasted = await fireEvent.paste(screen.getByLabelText('Idea'), { clipboardData: { files: [png('image.png')] } });
		expect(pasted).toBe(false);
		const dropped = await fireEvent.drop(screen.getByRole('form', { name: 'New task' }), {
			dataTransfer: { files: [png('drop.png')], types: ['Files'] }
		});
		expect(dropped).toBe(false);
		await settle();
		expect(api.upload.mock.calls.map(([f]) => f.name)).toEqual(['image.png', 'drop.png']);
		await saveAs('Two');
		expect(created[0].draft.attachments.map((a) => a.id)).toEqual(['41', '42']);
	});

	it('accepts a file dragged over the form, and leaves other drags alone', async () => {
		mount();
		const form = screen.getByRole('form', { name: 'New task' });
		expect(await fireEvent.dragOver(form, { dataTransfer: { types: ['Files'] } })).toBe(false);
		expect(await fireEvent.dragOver(form, { dataTransfer: { types: ['text/plain'] } })).toBe(true);
	});

	it('lists the same refusal twice', async () => {
		const { api } = mount();
		await pick(new File([], 'image.png'), new File([], 'image.png'));
		expect(api.upload).not.toHaveBeenCalled();
		expect(screen.getAllByRole('alert').map((a) => a.textContent)).toEqual(['image.png is empty', 'image.png is empty']);
	});

	it('leaves a text paste alone', async () => {
		const { api } = mount();
		const pasted = await fireEvent.paste(screen.getByLabelText('Idea'), { clipboardData: { files: [] } });
		expect(pasted).toBe(true);
		expect(api.upload).not.toHaveBeenCalled();
	});

	it('refuses an empty file, one too large and one past the limit without uploading them', async () => {
		const { api } = mount();
		const many = Array.from({ length: MAX_ATTACHMENTS + 1 }, (_, i) => png(`${i}.png`));
		await pick(new File([], 'empty.png'), { name: 'big.png', size: MAX_UPLOAD_BYTES + 1, type: 'image/png' } as File, ...many);
		expect(api.upload).toHaveBeenCalledTimes(MAX_ATTACHMENTS);
		expect(screen.getAllByRole('alert').map((a) => a.textContent)).toEqual([
			'empty.png is empty',
			'big.png is over 10 MiB',
			`${MAX_ATTACHMENTS}.png: a task takes at most ${MAX_ATTACHMENTS} attachments`
		]);
	});

	it('says why an upload failed and keeps the others', async () => {
		const upload = vi.fn(async (file: File) => {
			if (file.name === 'bad.png') {
				throw new ApiError('request body too large');
			}
			return { id: '7', fileName: file.name, size: file.size };
		});
		const { created } = mount(upload);
		await pick(png('bad.png'), png('good.png'));
		expect(screen.getByRole('alert').textContent).toBe('Could not attach bad.png: request body too large');
		await saveAs('One');
		expect(created[0].draft.attachments).toEqual([{ id: '7', fileName: 'good.png', size: 3 }]);
	});

	it('saves nothing while a file is uploading', async () => {
		let finish: (r: UploadReceipt) => void = () => {};
		const upload = vi.fn(() => new Promise<UploadReceipt>((r) => (finish = r)));
		const { created } = mount(upload);
		await pick(png('slow.png'));
		expect(listed()).toEqual(['slow.png uploading…']);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Save for later' }).disabled).toBe(true);
		await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: 'Wait' } });
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Wait for the attachments to finish uploading.');
		finish({ id: '9', fileName: 'slow.png', size: 3 });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'Chat now' }));
		await settle();
		expect(created[0]).toMatchObject({ send: true, draft: { attachments: [{ id: '9', fileName: 'slow.png', size: 3 }] } });
	});
});
