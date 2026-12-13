import { describe, expect, it } from 'vitest';
import { askHold, isAskHoldNotice } from './askhold';
import { entry } from './thread.fixture';

const VALUE = '1001/web-k1';

/** Gordon's hold notice of the ask with value, the n-th (or delivered), with body. */
const hold = (id: number, segment: string, body: string, value = VALUE) =>
	entry(id, {
		source: 'gordon',
		kind: 'notice',
		author: 'gordon',
		detail: segment === 'delivered' ? 'ask-delivered' : 'ask-held',
		ref: 'session-gordon',
		key: `ask-held/session-gordon/${value}/${segment}`,
		body
	});

const RESUMING = 'The ask is held: Session session-gordon is resuming after its idle suspension.';

describe('askHold', () => {
	it('reads no hold without a hold notice of the ask', () => {
		expect(askHold(VALUE, [])).toBeUndefined();
		expect(askHold(VALUE, [hold(1, '1', RESUMING, '1001/web-k10'), hold(2, '1', RESUMING, '1001/web')])).toBeUndefined();
	});

	it('reads the latest hold notice, ended by the delivered notice', () => {
		const busy = hold(2, '2', 'The ask is held: Session session-gordon is busy with another turn.');
		expect(askHold(VALUE, [hold(1, '1', RESUMING)])).toEqual({
			label: 'relaunching session…',
			tone: 'info',
			text: RESUMING
		});
		expect(askHold(VALUE, [hold(1, '1', RESUMING), busy])?.label).toBe('session busy, waiting…');
		expect(
			askHold(VALUE, [hold(1, '1', RESUMING), hold(3, 'delivered', 'The ask reached Session session-gordon: it is no longer held.')])
		).toBeUndefined();
	});

	it('ignores a notice keyed like a hold but of another detail or kind, or with a deeper key', () => {
		const other = { ...hold(1, '1', RESUMING), detail: 'ask-stalled' };
		const reply = { ...hold(2, '1', RESUMING), kind: 'agent_reply' };
		const deeper = {
			...hold(3, '1', RESUMING),
			key: `ask-held/session-gordon/${VALUE}/1/2`
		};
		const noSession = {
			...hold(4, '1', RESUMING),
			key: `ask-held//${VALUE}/1`
		};
		expect(askHold(VALUE, [other, reply, deeper, noSession])).toBeUndefined();
	});

	it.each([
		['The ask is held: Session session-gordon is not ready (phase Pending, no pod).', 'relaunching session…', 'info'],
		['The ask is held: Session session-gordon is resuming after its idle suspension.', 'relaunching session…', 'info'],
		['The ask is held: Session session-gordon is busy with another turn.', 'session busy, waiting…', 'info'],
		['The ask is held: Gordon could not reach Session session-gordon in time.', 'retrying…', 'info'],
		["The ask is held: Gordon could not read Session session-gordon's journal in time.", 'retrying…', 'info'],
		['The ask is held: Session session-gordon does not exist.', 'held: no session', 'danger'],
		[
			"The ask is held: Session session-gordon is suspended by its spec (the owner's switch; Gordon does not resume it).",
			'held: session suspended',
			'danger'
		],
		['The ask is held: Session session-gordon failed. Session message: pod is not ready yet.', 'held: session failed', 'danger'],
		[
			'The ask is held: Session session-gordon is not ready (phase Pending). Session message: image pull failed.',
			'relaunching session…',
			'info'
		],
		['Something Gordon does not say yet.', 'held', 'neutral']
	])('reads %j as %j', (body, label, tone) => {
		expect(askHold(VALUE, [hold(1, '1', body)])).toEqual({
			label,
			tone,
			text: body
		});
	});

	it("gives the notice's plain text, its escapes gone", () => {
		const body = 'The ask is held: Session ask\\_gordon is busy with another turn.';
		expect(askHold(VALUE, [hold(1, '1', body)])).toEqual({
			label: 'session busy, waiting…',
			tone: 'info',
			text: 'The ask is held: Session ask_gordon is busy with another turn.'
		});
	});
});

describe('isAskHoldNotice', () => {
	it('matches the hold and delivered notices only', () => {
		expect(isAskHoldNotice({ kind: 'notice', detail: 'ask-held' })).toBe(true);
		expect(isAskHoldNotice({ kind: 'notice', detail: 'ask-delivered' })).toBe(true);
		expect(isAskHoldNotice({ kind: 'notice', detail: 'ask-stalled' })).toBe(false);
		expect(isAskHoldNotice({ kind: 'agent_reply', detail: 'ask-held' })).toBe(false);
	});
});
