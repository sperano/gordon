import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { age, inboxTitle, INBOX_QUERY, loadInbox, modeLabel, originLabel, sendLabel, taskHref, type Inbox, type InboxTask } from './inbox';
import type { UnreadChat } from './chatreads';
import { unreadChat } from './chatreads.fixture';
import { task } from './inbox.fixture';
import { account } from './limits.fixture';

const NOW = Date.parse('2026-12-06T12:00:00Z');

describe('loadInbox', () => {
	it('sends the inbox query and returns its inbox with the accounts and each ready task its pull requests', async () => {
		const pr = { repository: 'sperano/gordon', number: 66, url: 'https://github.com/sperano/gordon/pull/66' };
		const ready = [task({ id: '2', status: 'READY_TO_MERGE' }), task({ id: '3', status: 'READY_TO_MERGE' })];
		const inbox = {
			waitingOnYou: [task()],
			awaitingApproval: [task({ id: '4', status: 'BACKLOG' })],
			readyToMerge: ready,
			review: [],
			readyToMergePullRequests: [{ task: '2', pullRequests: [pr] }],
			unreadChats: [unreadChat()]
		};
		const accounts = [account()];
		let sent: unknown;
		const fetchFn: Fetch = async (_input, init) => {
			sent = JSON.parse(init.body as string);
			return new Response(JSON.stringify({ data: { inbox, accountLimits: accounts } }), { status: 200 });
		};
		const want: Inbox = {
			waitingOnYou: [task()],
			awaitingApproval: [task({ id: '4', status: 'BACKLOG' })],
			readyToMerge: [
				{ ...ready[0], pullRequests: [pr] },
				{ ...ready[1], pullRequests: [] }
			],
			review: [],
			unreadChats: [unreadChat()],
			accounts
		};
		expect(await loadInbox(fetchFn)).toEqual(want);
		expect(sent).toEqual({ query: INBOX_QUERY, variables: {} });
	});
});

describe('INBOX_QUERY', () => {
	// The fields the rows read (InboxTask), each named in the query's
	// fragment, so a dropped or misspelt one fails here rather than
	// rendering blank. pullRequests is not among them: loadInbox attaches
	// it from readyToMergePullRequests.
	const ROW_FIELDS = [
		'id',
		'project',
		'title',
		'status',
		'mode',
		'agent',
		'effort',
		'local',
		'manualSteps',
		'origin',
		'updatedAt',
		'planAwaitingApproval'
	] as const satisfies readonly (keyof InboxTask)[];

	it('selects both lists through the row fragment', () => {
		expect(INBOX_QUERY).toMatch(/\binbox\s*\{/);
		expect(INBOX_QUERY).toMatch(/\bwaitingOnYou\s*\{\s*\.\.\.InboxTask\s*\}/);
		expect(INBOX_QUERY).toMatch(/\breview\s*\{\s*\.\.\.InboxTask\s*\}/);
	});

	it('selects the tasks awaiting approval through the row fragment', () => {
		expect(INBOX_QUERY).toMatch(/\bawaitingApproval\s*\{\s*\.\.\.InboxTask\s*\}/);
	});

	it('selects the ready tasks with their pull requests', () => {
		expect(INBOX_QUERY).toMatch(/\breadyToMerge\s*\{\s*\.\.\.InboxTask\s*\}/);
		expect(INBOX_QUERY).toMatch(
			/\breadyToMergePullRequests\s*\{\s*task pullRequests \{ repository number url \}\s*\}/
		);
	});

	it('selects the unread chats with every field the rows read', () => {
		const fields = ['task', 'kind', 'project', 'title', 'unread', 'lastReplyAt'] as const satisfies readonly (keyof UnreadChat)[];
		expect(INBOX_QUERY).toMatch(new RegExp(`\\bunreadChats\\s*\\{\\s*${fields.join(' ')}\\s*\\}`));
	});

	it('selects the accounts with every field the inbox reads', () => {
		expect(INBOX_QUERY).toMatch(
			/\baccountLimits\s*\{\s*credential runner account default state lastSuccessAt\s*windows \{ type stoppedAt resetsAt resetKnown active \}\s*\}/
		);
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
		['ASK', 'chat'],
		['DO', 'do'],
		['AWS_APPLY', 'aws-apply'],
		['ANSIBLE_APPLY', 'ansible-apply']
	] as const)('writes %s as %s', (mode, want) => {
		expect(modeLabel(mode)).toBe(want);
	});
});

describe('sendLabel', () => {
	it.each([
		['ASK', 'Chat now'],
		['DO', 'Do now'],
		['OPS', 'Do now'],
		['AWS_APPLY', 'Do now'],
		['ANSIBLE_APPLY', 'Do now']
	] as const)('labels %s %s', (mode, want) => {
		expect(sendLabel(mode)).toBe(want);
	});
});

describe('originLabel', () => {
	it('writes CLUSTER_TRIAGE as cluster triage', () => {
		expect(originLabel('CLUSTER_TRIAGE')).toBe('cluster triage');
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
		expect(inboxTitle({ waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] })).toBe('gordon');
	});

	it('counts the four lists and the unread chats', () => {
		const inbox = {
			waitingOnYou: [task({ id: '1' }), task({ id: '2' })],
			awaitingApproval: [task({ id: '5', status: 'BACKLOG' })],
			readyToMerge: [task({ id: '4' })],
			review: [task({ id: '3' })],
			unreadChats: [unreadChat(), unreadChat({ task: '41', kind: 'GLOBAL_CHAT', project: null })],
			accounts: []
		};
		expect(inboxTitle(inbox)).toBe('(7) gordon');
	});

	it('counts a limited account in use, not an inactive or unknown one', () => {
		const accounts = [
			account(),
			account({ credential: 'codex-oauth', runner: 'codex', state: 'INACTIVE' }),
			account({ credential: 'other', state: 'UNKNOWN', windows: [] })
		];
		expect(inboxTitle({ waitingOnYou: [task()], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts })).toBe(
			'(2) gordon'
		);
	});
});
