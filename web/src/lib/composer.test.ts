import { describe, expect, it } from 'vitest';
import { ACTION_LABELS, CHAT_HINT, composerVerb, keyShortcuts, reviseHint, revisable, shortcutAction, type ReviseFacts } from './composer';
import type { PlanningActivity } from './planning';

function planning(state: PlanningActivity['state'], baseRevision: number): PlanningActivity {
	return { state, reason: null, requestedAt: '2026-12-28T00:00:00Z', updatedAt: '2026-12-28T00:00:00Z', baseRevision };
}

/** A plan proposed: revision 2 answered the request made on revision 1. */
function proposed(over: Partial<ReviseFacts> = {}): ReviseFacts {
	return {
		stage: 'PLAN',
		mode: 'DO',
		archived: false,
		plan: { revision: 2 },
		approval: null,
		planning: planning('PLAN_READY', 1),
		...over
	};
}

describe('revisable', () => {
	it('holds for a plan proposed that waits for the owner', () => {
		expect(revisable(proposed())).toBe(true);
	});

	it('holds for a plan kept for later, its request no longer open', () => {
		expect(revisable(proposed({ planning: planning('SUPERSEDED', 1) }))).toBe(true);
	});

	it('does not hold once the revision shown is approved', () => {
		expect(revisable(proposed({ approval: { revision: 2 } }))).toBe(false);
	});

	it('holds when an older revision is approved and a newer one is shown', () => {
		expect(revisable(proposed({ approval: { revision: 1 } }))).toBe(true);
	});

	it('does not hold while changes requested on the revision shown are awaited', () => {
		expect(revisable(proposed({ planning: planning('PLANNING', 2) }))).toBe(false);
	});

	it('does not hold while the Session is still finishing the revision shown', () => {
		expect(revisable(proposed({ planning: planning('PLANNING', 1) }))).toBe(false);
	});

	it('does not hold without a plan, off the Plan stage, on an archived task, or for an ops task', () => {
		expect(revisable(proposed({ plan: null }))).toBe(false);
		for (const stage of ['DRAFT', 'RUN', 'REVIEW', 'DONE', 'WONT_DO', undefined] as const) {
			expect(revisable(proposed({ stage }))).toBe(false);
		}
		expect(revisable(proposed({ archived: true }))).toBe(false);
		expect(revisable(proposed({ mode: 'OPS' }))).toBe(false);
	});
});

describe('composerVerb', () => {
	it('is Revise on a plan proposed, whatever the modes', () => {
		expect(composerVerb(true, ['ASK', 'NOTE'])).toBe('REVISE');
		expect(composerVerb(true, ['ASK', 'DO', 'NOTE'])).toBe('REVISE');
	});

	it('is Send to agent on a started task (the API offers do)', () => {
		expect(composerVerb(false, ['ASK', 'DO', 'NOTE'])).toBe('DO');
	});

	it('is none on any other task', () => {
		expect(composerVerb(false, ['ASK', 'NOTE'])).toBeUndefined();
		expect(composerVerb(false, [])).toBeUndefined();
	});
});

describe('shortcutAction', () => {
	it('is Chat where the task takes it, whatever the verb', () => {
		expect(shortcutAction('REVISE', ['ASK', 'NOTE'])).toBe('ASK');
		expect(shortcutAction('DO', ['ASK', 'DO', 'NOTE'])).toBe('ASK');
		expect(shortcutAction(undefined, ['ASK', 'NOTE'])).toBe('ASK');
	});

	it('is the verb with chat off, and nothing without a verb either', () => {
		expect(shortcutAction('DO', ['DO', 'NOTE'])).toBe('DO');
		expect(shortcutAction('REVISE', ['NOTE'])).toBe('REVISE');
		expect(shortcutAction(undefined, ['NOTE'])).toBeUndefined();
	});
});

describe('keyShortcuts', () => {
	it('names the chords that send the action', () => {
		expect(keyShortcuts('ASK', 'ASK', 'DO')).toBe('Control+Enter Meta+Enter');
		expect(keyShortcuts('DO', 'ASK', 'DO')).toBe('Control+Shift+Enter Meta+Shift+Enter');
		expect(keyShortcuts('DO', 'DO', 'DO')).toBe('Control+Enter Meta+Enter Control+Shift+Enter Meta+Shift+Enter');
	});

	it('is undefined for an action no chord sends', () => {
		expect(keyShortcuts('NOTE', 'ASK', 'DO')).toBeUndefined();
		expect(keyShortcuts('NOTE', undefined, undefined)).toBeUndefined();
	});
});

describe('composer words', () => {
	it('says what Revise drafts: the next revision, by the project Session', () => {
		expect(reviseHint('gordon', 2)).toBe('Revise: the gordon Session drafts v3 from your text.');
	});

	it('labels the buttons Note, Chat, Send to agent and Revise, never Ask', () => {
		expect(ACTION_LABELS).toEqual({ NOTE: 'Note', ASK: 'Chat', DO: 'Send to agent', REVISE: 'Revise' });
		expect(CHAT_HINT).toBe('Chat: the chat lane answers in seconds and changes nothing.');
	});
});
