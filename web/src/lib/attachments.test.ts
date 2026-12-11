import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { ATTACH_MUTATION, attachApi, attachmentNote } from './attachments';
import { UPLOAD_PATH } from './uploads';

describe('attachmentNote', () => {
	it.each([
		[{ size: 2048, url: '/api/attachments/1', missing: null }, '2 KiB'],
		[{ size: 512, url: null, missing: 'too_large' as const }, '512 B · too large'],
		[{ size: 512, url: null, missing: 'not_found' as const }, '512 B · no longer in Vikunja'],
		[{ size: 512, url: null, missing: null }, '512 B · not stored']
	])('describes %j', (a, note) => {
		expect(attachmentNote(a)).toBe(note);
	});
});

describe('attachApi', () => {
	it('copies the uploads into the task by attachUploads and answers them', async () => {
		const stored = [
			{ id: '9', vikunjaId: null, fileName: 'a.png', contentType: 'image/png', size: 3, createdAt: '2026-12-10T09:00:00Z', author: 'eric', url: '/api/attachments/9', missing: null }
		];
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { attachUploads: stored } }), { status: 200 });
		};
		expect(await attachApi(fetchFn).attach('7', ['41', '42'])).toEqual(stored);
		expect(bodies).toEqual([{ query: ATTACH_MUTATION, variables: { id: '7', uploads: ['41', '42'] } }]);
	});

	it('stores a file as an upload', async () => {
		const paths: string[] = [];
		const fetchFn: Fetch = async (input) => {
			paths.push(String(input));
			return new Response(JSON.stringify({ id: '41', fileName: 'a.png', size: 1 }), { status: 201 });
		};
		expect(await attachApi(fetchFn).upload(new File(['x'], 'a.png'))).toEqual({ id: '41', fileName: 'a.png', size: 1 });
		expect(paths).toEqual([UPLOAD_PATH]);
	});
});
