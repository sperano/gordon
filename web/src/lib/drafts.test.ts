import { describe, expect, it } from 'vitest';
import { draftEntry, unanswered, withDraft, type Draft } from './drafts';
import { entry } from './thread.fixture';

const draft = (key: string, body: string): Draft => ({ key, author: 'claude-opus', body, at: '2026-12-06T12:00:00Z' });

describe('withDraft', () => {
	it('replaces the draft of its key in place, and adds a new key at the end', () => {
		const a = draft('ask/a/1', 'Fir');
		const b = draft('ask/b/1', 'Oth');
		expect(withDraft([a, b], draft('ask/a/1', 'First'))).toEqual([draft('ask/a/1', 'First'), b]);
		expect(withDraft([a], b)).toEqual([a, b]);
	});
});

describe('unanswered', () => {
	it('leaves out the drafts whose reply entry is held', () => {
		const a = draft('ask/a/1', 'Fir');
		const b = draft('ask/b/1', 'Oth');
		expect(unanswered([a, b], [entry(3, { key: 'ask/a/1' }), entry(4, { key: null }), entry(5)])).toEqual([b]);
	});
});

describe('draftEntry', () => {
	it('is the reply entry the draft becomes', () => {
		expect(draftEntry(draft('ask/a/1', 'Fir'))).toEqual({
			id: 'draft:ask/a/1',
			at: '2026-12-06T12:00:00Z',
			source: 'gordon',
			kind: 'agent_reply',
			author: 'claude-opus',
			detail: 'ask',
			ref: '',
			body: 'Fir',
			key: 'ask/a/1'
		});
	});
});
