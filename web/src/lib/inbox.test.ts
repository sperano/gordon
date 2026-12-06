import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { age, inboxTitle, INBOX_QUERY, loadInbox, modeLabel, taskHref, type Inbox, type InboxTask } from './inbox';
import { task } from './inbox.fixture';

const NOW = Date.parse('2026-12-06T12:00:00Z');

describe('loadInbox', () => {
	it('sends the inbox query and returns its inbox', async () => {
		const inbox: Inbox = { waitingOnYou: [task()], review: [] };
		let sent: unknown;
		const fetchFn: Fetch = async (_input, init) => {
			sent = JSON.parse(init.body as string);
			return new Response(JSON.stringify({ data: { inbox } }), { status: 200 });
		};
		expect(await loadInbox(fetchFn)).toEqual(inbox);
		expect(sent).toEqual({ query: INBOX_QUERY, variables: {} });
	});
});

describe('INBOX_QUERY', () => {
	// The fields the rows read (InboxTask), each named in the query's
	// fragment, so a dropped or misspelt one fails here rather than
	// rendering blank.
	const ROW_FIELDS = [
		'id',
		'vikunjaId',
		'project',
		'title',
		'status',
		'mode',
		'agent',
		'effort',
		'local',
		'manualSteps',
		'updatedAt'
	] as const satisfies readonly (keyof InboxTask)[];

	it('selects both lists through the row fragment', () => {
		expect(INBOX_QUERY).toMatch(/\binbox\s*\{/);
		expect(INBOX_QUERY).toMatch(/\bwaitingOnYou\s*\{\s*\.\.\.InboxTask\s*\}/);
		expect(INBOX_QUERY).toMatch(/\breview\s*\{\s*\.\.\.InboxTask\s*\}/);
	});

	it('selects every field a row reads, and only those', () => {
		const fragment = /fragment InboxTask on TaskSummary\s*\{([^}]*)\}/.exec(INBOX_QUERY);
		expect(fragment).not.toBeNull();
		const fields = fragment![1].trim().split(/\s+/).sort();
		expect(fields).toEqual([...ROW_FIELDS].sort());
	});
});

describe('age', () => {
	it.each([
		['2026-12-06T11:59:30Z', 'just now'],
		['2026-12-06T12:05:00Z', 'just now'],
		['not a time', 'just now'],
		['2026-12-06T11:59:00Z', '1m ago'],
		['2026-12-06T11:00:01Z', '59m ago'],
		['2026-12-06T11:00:00Z', '1h ago'],
		['2026-12-05T12:00:01Z', '23h ago'],
		['2026-12-05T12:00:00Z', '1d ago'],
		['2026-11-26T12:00:00Z', '10d ago']
	])('reads %s as %s', (at, want) => {
		expect(age(at, NOW)).toBe(want);
	});
});

describe('modeLabel', () => {
	it.each([
		['DO', 'do'],
		['DISCUSS', 'discuss'],
		['AWS_APPLY', 'aws-apply'],
		['ANSIBLE_APPLY', 'ansible-apply']
	] as const)('writes %s as %s', (mode, want) => {
		expect(modeLabel(mode)).toBe(want);
	});
});

describe('taskHref', () => {
	it("links the task's thread page", () => {
		expect(taskHref({ id: '132' })).toBe('/tasks/132');
	});
});

describe('inboxTitle', () => {
	it('is the app name before the inbox is read or when it is empty', () => {
		expect(inboxTitle(undefined)).toBe('gordon');
		expect(inboxTitle({ waitingOnYou: [], review: [] })).toBe('gordon');
	});

	it('counts both lists', () => {
		expect(inboxTitle({ waitingOnYou: [task({ id: '1' }), task({ id: '2' })], review: [task({ id: '3' })] })).toBe(
			'(3) gordon'
		);
	});
});
