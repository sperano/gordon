import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import AttachmentsCard from './AttachmentsCard.svelte';
import type { AttachApi } from './attachments';
import type { Attachment } from './thread';
import { MAX_ATTACHMENTS, MAX_UPLOAD_BYTES, type UploadReceipt } from './uploads';

const SHOT: Attachment = {
	id: '3',
	vikunjaId: 8,
	fileName: 'shot.png',
	contentType: 'image/png',
	size: 2048,
	createdAt: '2026-12-01T10:00:00Z',
	author: 'eric',
	url: '/api/attachments/3',
	missing: null
};

function png(name: string, size = 3): File {
	return new File(['x'.repeat(size)], name, { type: 'image/png' });
}

/** An API that stores each file as upload 41, 42, … and attaches them. */
function fakeApi() {
	let next = 41;
	const api = {
		upload: vi.fn(async (file: File): Promise<UploadReceipt> => ({ id: String(next++), fileName: file.name, size: file.size })),
		attach: vi.fn(async (_task: string, _uploads: string[]): Promise<Attachment[]> => [])
	};
	return api satisfies AttachApi;
}

function mount(props: { api?: AttachApi; archived?: boolean; attachments?: Attachment[] }) {
	const onattached = vi.fn();
	render(AttachmentsCard, { task: '7', attachments: props.attachments ?? [], api: props.api, archived: props.archived, onattached });
	return { onattached };
}

async function pick(...files: File[]) {
	await fireEvent.change(screen.getByLabelText<HTMLInputElement>('Attach files'), { target: { files } });
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function alerts(): string[] {
	return screen.queryAllByRole('alert').map((a) => a.textContent ?? '');
}

describe('AttachmentsCard', () => {
	it('uploads the picked files, attaches them to the task in order, then reads again', async () => {
		const api = fakeApi();
		const { onattached } = mount({ api });
		expect(screen.getByText('None.')).toBeTruthy();
		await pick(png('a.png'), png('b.png'));
		expect(api.upload.mock.calls.map(([f]) => f.name)).toEqual(['a.png', 'b.png']);
		expect(api.attach.mock.calls).toEqual([['7', ['41', '42']]]);
		expect(onattached).toHaveBeenCalledTimes(1);
		expect(alerts()).toEqual([]);
	});

	it('lists the attachments, a link for each stored one', () => {
		mount({ attachments: [SHOT, { ...SHOT, id: '4', fileName: 'gone.png', url: null, missing: 'not_found' }] });
		expect(screen.getByRole('link', { name: 'shot.png' }).getAttribute('href')).toBe('/api/attachments/3');
		expect(screen.getByText('gone.png')).toBeTruthy();
		expect(screen.queryByLabelText('Attach files')).toBeNull();
	});

	it('is not shown without attachments nor a way to attach', () => {
		mount({});
		expect(screen.queryByRole('region', { name: 'Attachments' })).toBeNull();
	});

	it('takes no file on an archived task', () => {
		mount({ api: fakeApi(), archived: true, attachments: [SHOT] });
		expect(screen.getByRole('link', { name: 'shot.png' })).toBeTruthy();
		expect(screen.queryByLabelText('Attach files')).toBeNull();
	});

	it('refuses an empty file, one too large, and the files past the limit, and attaches the rest', async () => {
		const api = fakeApi();
		mount({ api });
		const many = Array.from({ length: MAX_ATTACHMENTS + 1 }, (_, i) => png(`${i}.png`));
		await pick(png('empty.png', 0), new File([new Uint8Array(MAX_UPLOAD_BYTES + 1)], 'big.png'), ...many);
		expect(alerts()).toEqual([
			'empty.png is empty',
			'big.png is over 10 MiB',
			`${MAX_ATTACHMENTS}.png: a task takes at most ${MAX_ATTACHMENTS} attachments`
		]);
		expect(api.upload).toHaveBeenCalledTimes(MAX_ATTACHMENTS);
		expect(api.attach.mock.calls[0][1]).toHaveLength(MAX_ATTACHMENTS);
	});

	it('attaches the files that uploaded and says which did not', async () => {
		const api = fakeApi();
		api.upload.mockImplementationOnce(async () => {
			throw new ApiError('the upload is empty');
		});
		const { onattached } = mount({ api });
		await pick(png('bad.png'), png('good.png'));
		expect(alerts()).toEqual(['Could not attach bad.png: the upload is empty']);
		expect(api.attach.mock.calls).toEqual([['7', ['41']]]);
		expect(onattached).toHaveBeenCalledTimes(1);
	});

	it('says why the attach was refused, and reads the attachments again', async () => {
		const api = fakeApi();
		api.attach.mockRejectedValueOnce(new ApiError('the task is archived: it takes no change'));
		const { onattached } = mount({ api });
		await pick(png('a.png'));
		expect(alerts()).toEqual(['Could not attach the files: the task is archived: it takes no change']);
		expect(onattached).toHaveBeenCalledTimes(1);
	});

	it('attaches nothing when no file uploaded', async () => {
		const api = fakeApi();
		api.upload.mockRejectedValue(new ApiError('Gordon is unreachable'));
		const { onattached } = mount({ api });
		await pick(png('a.png'));
		expect(alerts()).toEqual(['Could not attach a.png: Gordon is unreachable']);
		expect(api.attach).not.toHaveBeenCalled();
		expect(onattached).not.toHaveBeenCalled();
	});
});
