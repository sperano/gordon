import { describe, expect, it } from 'vitest';
import {
	askFirstOffered,
	emptyDraft,
	foldTitle,
	MAX_ASK_FIRST_TITLE_BYTES,
	noticeTitle,
	type Draft
} from './newtask';
import { OPTIONS } from './newtask.fixture';

const DRAFT: Draft = { ...emptyDraft(OPTIONS, 'gordon'), title: '', description: "let's translate gordon\nto italian" };

describe('the idea and its title', () => {
	it('offers the ask lane only in a project with one', () => {
		expect(askFirstOffered(OPTIONS[0])).toBe(true);
		expect(askFirstOffered(OPTIONS[1])).toBe(false);
		expect(askFirstOffered(undefined)).toBe(false);
	});


	it('names the task by its title, else its description\'s first line', () => {
		expect(noticeTitle({ ...DRAFT, title: '  Italian ' })).toBe('Italian');
		expect(noticeTitle({ ...DRAFT, description: '\n  Translate it  \nnow' })).toBe('Translate it');
		expect(noticeTitle({ ...DRAFT, description: '' })).toBe('');
	});

	it('cuts a description\'s long first line as Gordon cuts its title', () => {
		const exact = 'a'.repeat(MAX_ASK_FIRST_TITLE_BYTES);
		expect(noticeTitle({ ...DRAFT, description: exact })).toBe(exact);
		expect(noticeTitle({ ...DRAFT, description: exact + 'b' })).toBe('a'.repeat(247) + '…');
		// 'é' is two bytes: byte 247 falls inside the 124th, which is dropped whole.
		expect(noticeTitle({ ...DRAFT, description: 'é'.repeat(130) })).toBe('é'.repeat(123) + '…');
		expect(noticeTitle({ ...DRAFT, description: 'a'.repeat(246) + ' bcdef' })).toBe('a'.repeat(246) + '…');
	});

	it('folds a title into the idea text, for the full form\'s one field', () => {
		expect(foldTitle({ ...DRAFT, title: 'Fix it', description: '' })).toMatchObject({ title: '', description: 'Fix it' });
		expect(foldTitle({ ...DRAFT, title: 'Fix it', description: 'See @eric' })).toMatchObject({
			title: '',
			description: 'Fix it\n\nSee @eric'
		});
		expect(foldTitle({ ...DRAFT, title: '  ' })).toEqual({ ...DRAFT, title: '  ' });
	});
});
