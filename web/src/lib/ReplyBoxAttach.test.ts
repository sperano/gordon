import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { AttachApi } from './attachments';
import type { PasteTarget } from './pasteattach.svelte';
import ReplyBox from './ReplyBox.svelte';
import type { Attachment } from './thread';
import { MAX_ATTACHMENTS, type UploadReceipt } from './uploads';

function file(name: string, type = 'image/png'): File {
	return new File(['xxx'], name, { type });
}

/** An API storing uploads 41, 42, ... and attaching upload n as attachment n + 100. */
function fakeAttach(): AttachApi & { upload: ReturnType<typeof vi.fn>; attach: ReturnType<typeof vi.fn> } {
	let n = 41;
	const names = new Map<string, string>();
	return {
		upload: vi.fn(async (f: File): Promise<UploadReceipt> => {
			const id = `${n++}`;
			names.set(id, f.name);
			return { id, fileName: f.name, size: f.size };
		}),
		attach: vi.fn(async (_task: string, uploads: string[]) =>
			uploads.map(
				(u): Attachment => ({
					id: `${Number(u) + 100}`,
					uploadId: u,
					fileName: names.get(u) ?? `upload ${u}`,
					contentType: 'image/png',
					size: 3,
					createdAt: '2026-12-13T00:00:00Z',
					author: 'eric',
					url: `/api/attachments/${Number(u) + 100}`,
					missing: null
				})
			)
		)
	};
}

function setup(paste?: PasteTarget) {
	const onsend = vi.fn();
	render(ReplyBox, { project: 'gordon', modes: ['ASK', 'NOTE'], pending: [], onsend, onretry: vi.fn(), ondiscard: vi.fn(), paste });
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	return { onsend, box };
}

/** Picks files with the Attach button's file input. */
async function pick(...files: File[]) {
	const input = screen.getByLabelText<HTMLInputElement>('Attach files');
	Object.defineProperty(input, 'files', { value: files, configurable: true });
	await fireEvent.change(input);
	await act(() => Promise.resolve());
}

async function dropOn(box: HTMLTextAreaElement, types: string[], files: File[]): Promise<boolean> {
	const dropped = await fireEvent.drop(box, { dataTransfer: { types, files } });
	await act(() => Promise.resolve());
	return dropped;
}

describe('ReplyBox attached files', () => {
	it('opens the file picker from Attach', async () => {
		setup({ task: '5', api: fakeAttach(), attached: [] });
		const input = screen.getByLabelText<HTMLInputElement>('Attach files');
		const click = vi.spyOn(input, 'click');
		await fireEvent.click(screen.getByRole('button', { name: 'Attach' }));
		expect(click).toHaveBeenCalledTimes(1);
		expect(input.multiple).toBe(true);
	});

	it('attaches the picked files to the task, names each image at the caret, and sends it', async () => {
		const api = fakeAttach();
		const onattached = vi.fn();
		const { onsend, box } = setup({ task: '5', api, attached: [], onattached });
		await fireEvent.input(box(), { target: { value: 'Look' } });
		box().setSelectionRange(4, 4);
		await pick(file('shot.png'), file('log.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']], ['5', ['42']]]));
		expect(box().value).toBe('Look\n\n![shot.png](/api/attachments/141)\n\n');
		expect(onattached).toHaveBeenCalledTimes(2);
		expect(screen.getByLabelText<HTMLInputElement>('Attach files').value).toBe('');
		await fireEvent.click(screen.getByRole('button', { name: 'Note' }));
		expect(onsend.mock.calls).toEqual([['NOTE', 'Look\n\n![shot.png](/api/attachments/141)\n\n']]);
	});

	it('refuses a picked file past the task limit, and says why', async () => {
		const api = fakeAttach();
		const attached = Array.from({ length: MAX_ATTACHMENTS }, (_, i) => `${i + 1}`);
		setup({ task: '5', api, attached });
		await pick(file('one.txt', 'text/plain'));
		expect(api.upload).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toContain(`${MAX_ATTACHMENTS}`);
	});

	it('attaches files dropped on the message, in place of the browser opening them', async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: [] });
		expect(await fireEvent.dragOver(box(), { dataTransfer: { types: ['Files'], files: [] } })).toBe(false);
		expect(await dropOn(box(), ['Files'], [file('drop.png')])).toBe(false);
		await vi.waitFor(() => expect(box().value).toBe('![drop.png](/api/attachments/141)\n\n'));
		expect(api.attach.mock.calls).toEqual([['5', ['41']]]);
	});

	it('leaves a drop of text to the field', async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: [] });
		expect(await fireEvent.dragOver(box(), { dataTransfer: { types: ['text/plain'], files: [] } })).toBe(true);
		expect(await dropOn(box(), ['text/plain'], [])).toBe(true);
		expect(api.upload).not.toHaveBeenCalled();
	});

	it('leaves a dropped file to the browser, and offers no Attach, without a task to attach to', async () => {
		const { box } = setup();
		expect(screen.queryByRole('button', { name: 'Attach' })).toBeNull();
		expect(await dropOn(box(), ['Files'], [file('drop.png')])).toBe(true);
		expect(box().value).toBe('');
	});
});
