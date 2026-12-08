import { describe, expect, it } from 'vitest';
import { attachmentNote } from './attachments';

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
