import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { AttachApi } from './attachments';
import type { MessageMode } from './commands';
import type { PasteTarget } from './pasteattach.svelte';
import ReplyBox from './ReplyBox.svelte';
import type { Attachment } from './thread';
import { MAX_ATTACHMENTS, MAX_UPLOAD_BYTES, type UploadReceipt } from './uploads';

function stored(id: string, uploadId: string, fileName: string): Attachment {
	return {
		id,
		uploadId,
		fileName,
		contentType: 'image/png',
		size: 3,
		createdAt: '2026-12-13T00:00:00Z',
		author: 'eric',
		url: `/api/attachments/${id}`,
		missing: null
	};
}

/** The ids of count attachments the task holds already. */
function ids(count: number): string[] {
	return Array.from({ length: count }, (_, i) => `${i + 1}`);
}

function file(name: string, type = 'image/png', size = 3): File {
	return new File(['x'.repeat(size)], name, { type });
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
			uploads.map((u) => stored(`${Number(u) + 100}`, u, names.get(u) ?? `upload ${u}`))
		)
	};
}

function setup(paste?: PasteTarget, modes: MessageMode[] = ['ASK', 'DO', 'NOTE']) {
	const onsend = vi.fn();
	const props = { project: 'gordon', modes, pending: [], onsend, onretry: vi.fn(), ondiscard: vi.fn(), paste };
	const { rerender } = render(ReplyBox, props);
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	/** The task's attachments read again: the box is given target in place of paste. */
	const reread = (target: PasteTarget) => rerender({ ...props, paste: target });
	return { onsend, box, reread };
}

async function pasteInto(box: HTMLTextAreaElement, at: number, ...files: File[]): Promise<boolean> {
	box.setSelectionRange(at, at);
	const pasted = await fireEvent.paste(box, { clipboardData: { files } });
	await act(() => Promise.resolve());
	return pasted;
}

async function type(box: HTMLTextAreaElement, text: string) {
	await fireEvent.input(box, { target: { value: text } });
}

describe('ReplyBox pasted files', () => {
	it('attaches a pasted screenshot to the task at once, names it where it was pasted, and sends it as a note', async () => {
		const api = fakeAttach();
		const onattached = vi.fn();
		const { onsend, box } = setup({ task: '5', api, attached: [], onattached });
		await fireEvent.click(screen.getByRole('radio', { name: 'note' }));
		await type(box(), 'Look');
		expect(await pasteInto(box(), 4, file('shot.png'))).toBe(false);
		await vi.waitFor(() => expect(box().value).toBe('Look\n\n![shot.png](/api/attachments/141)\n\n'));
		expect(api.attach.mock.calls).toEqual([['5', ['41']]]);
		expect(onattached).toHaveBeenCalledTimes(1);
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['NOTE', 'Look\n\n![shot.png](/api/attachments/141)\n\n']]);
	});

	it('says a pasted screenshot is attached and shown, only where it can be', () => {
		const hint = 'Paste a screenshot to attach it and show it in the message.';
		const { unmount } = render(ReplyBox, {
			project: 'gordon',
			modes: ['ASK'],
			pending: [],
			onsend: vi.fn(),
			onretry: vi.fn(),
			ondiscard: vi.fn()
		});
		expect(screen.queryByText(hint)).toBeNull();
		unmount();
		setup({ task: '5', api: fakeAttach(), attached: [] });
		expect(screen.getByText(hint)).toBeTruthy();
	});

	it('leaves a pasted file to the field without a task to attach to', async () => {
		const { box } = setup();
		expect(await pasteInto(box(), 0, file('shot.png'))).toBe(true);
		expect(box().value).toBe('');
	});

	it('leaves a paste of no file to the field', async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: [] });
		expect(await pasteInto(box(), 0)).toBe(true);
		expect(api.upload).not.toHaveBeenCalled();
	});

	it('sends nothing while a pasted file is being attached', async () => {
		let finish: (r: UploadReceipt) => void = () => {};
		const api = fakeAttach();
		api.upload.mockImplementationOnce(() => new Promise<UploadReceipt>((r) => (finish = r)));
		const { onsend, box } = setup({ task: '5', api, attached: [] });
		await type(box(), 'Look');
		await pasteInto(box(), 4, file('slow.png'));
		expect(box().value).toBe('Look\n\n![Uploading slow.png…](#pasting-0)\n\n');
		expect(screen.getByText(/Attaching…/)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(screen.getByRole('alert').textContent).toBe('Wait for the pasted files to be attached.');
		expect(onsend).not.toHaveBeenCalled();
		finish({ id: '50', fileName: 'slow.png', size: 3 });
		await vi.waitFor(() => expect(box().value).toBe('Look\n\n![upload 50](/api/attachments/150)\n\n'));
		expect(screen.queryByText(/Attaching…/)).toBeNull();
	});

	it('attaches a pasted file that is no image without naming it', async () => {
		const api = fakeAttach();
		const onattached = vi.fn();
		const { box } = setup({ task: '5', api, attached: [], onattached });
		await type(box(), 'Look');
		await pasteInto(box(), 4, file('notes.txt', 'text/plain'));
		await vi.waitFor(() => expect(onattached).toHaveBeenCalledTimes(1));
		expect(api.attach.mock.calls).toEqual([['5', ['41']]]);
		expect(box().value).toBe('Look');
	});

	it('says why a pasted file was not attached, and takes its placeholder out', async () => {
		const api = fakeAttach();
		api.upload.mockRejectedValueOnce(new ApiError('request body too large'));
		const onattached = vi.fn();
		const { box } = setup({ task: '5', api, attached: [], onattached });
		await type(box(), 'Look');
		await pasteInto(box(), 4, file('bad.png'));
		await vi.waitFor(() =>
			expect(screen.getByRole('alert').textContent).toBe('Could not attach bad.png: request body too large')
		);
		expect(box().value).toBe('Look');
		expect(onattached).not.toHaveBeenCalled();
	});

	it('refuses a pasted file over the upload limit without storing it', async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: [] });
		await pasteInto(box(), 0, file('big.png', 'image/png', MAX_UPLOAD_BYTES + 1));
		expect(screen.getByRole('alert').textContent).toBe('big.png is over 10 MiB');
		expect(api.upload).not.toHaveBeenCalled();
		expect(box().value).toBe('');
	});

	it('refuses the files of one paste past the attachment limit, and attaches the rest', async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: [] });
		const files = Array.from({ length: MAX_ATTACHMENTS + 1 }, (_, i) => file(`f${i}.txt`, 'text/plain'));
		await pasteInto(box(), 0, ...files);
		expect(screen.getByRole('alert').textContent).toBe(`f${MAX_ATTACHMENTS}.txt: a task takes at most ${MAX_ATTACHMENTS} attachments`);
		await vi.waitFor(() => expect(api.attach).toHaveBeenCalledTimes(MAX_ATTACHMENTS));
	});

	it("counts the task's attachments toward the limit", async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('one.txt', 'text/plain'), file('two.txt', 'text/plain'));
		expect(screen.getByRole('alert').textContent).toBe(`two.txt: a task takes at most ${MAX_ATTACHMENTS} attachments`);
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']]]));
		expect(api.upload).toHaveBeenCalledTimes(1);
	});

	it('counts the files of an earlier paste still being attached toward the limit', async () => {
		let finish: (r: UploadReceipt) => void = () => {};
		const api = fakeAttach();
		api.upload.mockImplementationOnce(() => new Promise<UploadReceipt>((r) => (finish = r)));
		const { box } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('slow.txt', 'text/plain'));
		await pasteInto(box(), 0, file('two.txt', 'text/plain'));
		expect(screen.getByRole('alert').textContent).toBe(`two.txt: a task takes at most ${MAX_ATTACHMENTS} attachments`);
		finish({ id: '50', fileName: 'slow.txt', size: 3 });
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['50']]]));
		expect(api.upload).toHaveBeenCalledTimes(1);
	});

	it("counts a pasted file attached since the task's attachments were read toward the limit", async () => {
		const api = fakeAttach();
		const { box } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('one.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']]]));
		await pasteInto(box(), 0, file('two.txt', 'text/plain'));
		expect(screen.getByRole('alert').textContent).toBe(`two.txt: a task takes at most ${MAX_ATTACHMENTS} attachments`);
		expect(api.upload).toHaveBeenCalledTimes(1);
	});

	it("counts a pasted file once the task's attachments list it, and not after it is deleted", async () => {
		const api = fakeAttach();
		const { box, reread } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 2) });
		await pasteInto(box(), 0, file('one.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']]]));
		await reread({ task: '5', api, attached: [...ids(MAX_ATTACHMENTS - 2), '141'] });
		await pasteInto(box(), 0, file('two.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']], ['5', ['42']]]));
		expect(screen.queryByRole('alert')).toBeNull();
		await reread({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 2) });
		await pasteInto(box(), 0, file('three.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']], ['5', ['42']], ['5', ['43']]]));
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('forgets a pasted file listed by one read of the attachments once a later read drops it', async () => {
		const api = fakeAttach();
		const { box, reread } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('one.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']]]));
		await reread({ task: '5', api, attached: [...ids(MAX_ATTACHMENTS - 1), '141'] });
		await reread({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('two.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']], ['5', ['42']]]));
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it("does not count another task's pasted files toward the limit", async () => {
		const api = fakeAttach();
		const { box, reread } = setup({ task: '5', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('one.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']]]));
		await reread({ task: '6', api, attached: ids(MAX_ATTACHMENTS - 1) });
		await pasteInto(box(), 0, file('two.txt', 'text/plain'));
		await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([['5', ['41']], ['6', ['42']]]));
		expect(screen.queryByRole('alert')).toBeNull();
	});
});
