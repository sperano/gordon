import { describe, expect, it } from 'vitest';
import { withoutRedundantPlanNow } from './planningentries';
import { entry, thread } from './thread.fixture';

const task = { ...thread().task, id: '5000' };
const creation = entry(1, {
	source: 'gordon',
	kind: 'owner_message',
	detail: 'plan-now',
	body: 'Describe the idea.',
	key: 'command/task/5000/gordon-plan-now'
});
const later = { ...creation, id: '2', body: 'Also weigh the cost.', key: 'command/task/5000/web-later' };

describe('withoutRedundantPlanNow', () => {
	it("hides the creation's Plan Now", () => {
		expect(withoutRedundantPlanNow(task, [creation])).toEqual([]);
	});

	it('hides a later Plan Now with no text', () => {
		const empty = { ...later, body: '  ' };
		expect(withoutRedundantPlanNow(task, [empty])).toEqual([]);
	});

	it("shows a later Plan Now with the owner's text", () => {
		expect(withoutRedundantPlanNow(task, [later])).toEqual([later]);
	});

	it("shows another task's creation Plan Now", () => {
		const other = { ...creation, key: 'command/task/6000/gordon-plan-now' };
		expect(withoutRedundantPlanNow(task, [other])).toEqual([other]);
	});

	it('shows other owner messages, even with no text, and keeps order', () => {
		const ask = { ...creation, id: '3', detail: 'ask', body: '', key: 'command/task/5000/gordon-plan-now' };
		const fromVikunja = { ...later, id: '4', source: 'vikunja' };
		const reply = { ...later, id: '5', kind: 'agent_reply' };
		expect(withoutRedundantPlanNow(task, [ask, creation, fromVikunja, reply])).toEqual([ask, fromVikunja, reply]);
	});

	it('shows a creation-keyed owner message of another source, kind or detail', () => {
		const vikunja = { ...creation, id: '6', source: 'vikunja' };
		const reply = { ...creation, id: '7', kind: 'agent_reply' };
		const other = { ...creation, id: '8', detail: 'ask' };
		expect(withoutRedundantPlanNow(task, [vikunja, reply, other])).toEqual([vikunja, reply, other]);
	});

	it('shows an empty owner message of another source or kind', () => {
		const vikunja = { ...later, id: '6', source: 'vikunja', body: '' };
		const reply = { ...later, id: '7', kind: 'agent_reply', body: '' };
		expect(withoutRedundantPlanNow(task, [vikunja, reply])).toEqual([vikunja, reply]);
	});
});
