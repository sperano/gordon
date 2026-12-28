import { describe, expect, it } from 'vitest';
import {
	ASK_FIRST,
	askFirstOffered,
	createdMessage,
	createVariables,
	draftProblem,
	emptyDraft,
	foldTitle,
	MAX_ASK_FIRST_TITLE_BYTES,
	noticeTitle,
	type Draft
} from './newtask';
import { OPTIONS } from './newtask.fixture';

const DRAFT: Draft = { ...emptyDraft(OPTIONS, 'gordon'), title: '', description: "let's translate gordon\nto italian" };

describe('asking first', () => {
	it('sends askFirst and neither a mode, a send nor an ops target', () => {
		const v = createVariables({ ...DRAFT, mode: 'OPS', opsTarget: 'AWS', agent: 'claude-opus' }, 'k', ASK_FIRST);
		expect(v.fields).toEqual({ askFirst: true, agent: 'claude-opus', local: false, manualSteps: false, autoMerge: true });
		// The mutation's title is always the derived one, never the draft's own blank field.
		expect(v.title).toBe("let's translate gordon");
		expect(v.description).toBe("let's translate gordon\nto italian");
	});

	it('is offered only in a project with an ask lane', () => {
		expect(askFirstOffered(OPTIONS[0])).toBe(true);
		expect(askFirstOffered(OPTIONS[1])).toBe(false);
		expect(askFirstOffered(undefined)).toBe(false);
	});

	it('takes a description without a title, and says why a draft cannot be asked first', () => {
		expect(draftProblem(DRAFT, OPTIONS, ASK_FIRST)).toBe('');
		expect(draftProblem({ ...DRAFT, mode: 'OPS', opsTarget: '' }, OPTIONS, ASK_FIRST)).toBe('');
		// Saved for later, the description names the idea: no separate title is required.
		expect(draftProblem(DRAFT, OPTIONS)).toBe('');
		expect(draftProblem({ ...DRAFT, description: ' \n ' }, OPTIONS, ASK_FIRST)).toBe(
			'Write what to say: a title or a description.'
		);
		expect(draftProblem({ ...DRAFT, project: 'wiki' }, OPTIONS, ASK_FIRST)).toBe(
			'wiki has no chat lane: its tasks cannot be chatted first.'
		);
		const orphan = [{ ...OPTIONS[0], defaultAgent: null }];
		expect(draftProblem(DRAFT, orphan, ASK_FIRST)).toBe('gordon has no default agent: pick one.');
		expect(draftProblem({ ...DRAFT, project: 'gone' }, OPTIONS, ASK_FIRST)).toBe('Pick a project.');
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

	it('says the ask session answers or plans', () => {
		expect(createdMessage('T', 'gordon', ASK_FIRST, false)).toBe(
			'“T” is on its way to gordon: its chat session answers it or proposes a plan. It shows on the board once Gordon has created it.'
		);
	});
});
