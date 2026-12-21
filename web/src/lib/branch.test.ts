import { describe, expect, it } from 'vitest';
import {
	BRANCH_TITLE_CHARS,
	branchDraft,
	branchesOf,
	branchKey,
	isBranch,
	messageText,
	refTask
} from './branch';
import { createVariables } from './newtask';
import { OPTIONS } from './newtask.fixture';
import { entry, thread } from './thread.fixture';

const TASK = thread().task;

describe('messageText', () => {
	it("reduces Vikunja's HTML to its text and keeps anything else as written", () => {
		expect(messageText({ source: 'vikunja', body: '<p>Cover the <b>cap</b></p><ul><li>one</li><li>two</li></ul><script>x</script>' })).toBe(
			'Cover the cap\none\ntwo'
		);
		expect(messageText({ source: 'vikunja', body: '**Cover** the cap:\n\n- one\n- <b>two</b>\n<!-- m -->' })).toBe(
			'**Cover** the cap:\n\n- one\n- <b>two</b>'
		);
		expect(messageText({ source: 'gordon', body: ' **why** <p>\n' })).toBe('**why** <p>');
		expect(messageText({ source: 'gordon', kind: 'agent_reply', body: '**why** <p>' })).toBe('**why** <p>');
		expect(messageText({ source: 'gordon', kind: 'notice', body: '<p>HOLD <code>x</code></p>' })).toBe('HOLD x');
		expect(messageText({ source: 'gordon', kind: 'notice', body: 'HOLD `x`\n\n<!-- m -->' })).toBe('HOLD x');
		expect(messageText({ source: 'gordon', kind: 'notice', body: 'MERGED [\\#3 Title](https://x).\n\n- one \\*\n- two' })).toBe(
			'MERGED #3 Title.\none *\ntwo'
		);
	});
});

describe('branchDraft', () => {
	const from = entry(31, { source: 'gordon', author: 'claude-opus', kind: 'agent_reply', body: '## Cover the backoff cap\n\nThe cap is never tested.' });

	it("starts in the task's project, titled by the message's first line, quoting it, the task as parent", () => {
		const draft = branchDraft(OPTIONS, TASK, from);
		expect(draft).toMatchObject({
			project: 'gordon',
			title: 'Cover the backoff cap',
			description: '> ## Cover the backoff cap\n>\n> The cap is never tested.\n\nBranched from a message by claude-opus in “Add retry”.\n',
			mode: 'ASK',
			relations: [{ kind: 'PARENT', task: '1', title: 'Add retry' }],
			branchedFrom: { entry: '31', parent: '1' }
		});
	});

	it('drafts a plain new task of the first project from the global chat: no parent, so no branch', () => {
		const chat = { ...TASK, kind: 'GLOBAL_CHAT' as const, project: 'global', title: 'Global chat' };
		const draft = branchDraft([OPTIONS[1], OPTIONS[0]], chat, from);
		expect(draft).toMatchObject({
			project: OPTIONS[1].project,
			title: 'Cover the backoff cap',
			description: '> ## Cover the backoff cap\n>\n> The cap is never tested.\n\nBranched from a message by claude-opus in the global chat.\n',
			relations: []
		});
		expect(draft.branchedFrom).toBeUndefined();
		expect(isBranch(draft)).toBe(false);
	});

	it("drafts a plain new task of the chat's project from a project's chat: no parent, so no branch", () => {
		const chat = { ...TASK, kind: 'PROJECT_CHAT' as const, project: OPTIONS[1].project, title: 'chat' };
		const draft = branchDraft(OPTIONS, chat, from);
		expect(draft).toMatchObject({
			project: OPTIONS[1].project,
			title: 'Cover the backoff cap',
			description: `> ## Cover the backoff cap\n>\n> The cap is never tested.\n\nBranched from a message by claude-opus in the ${OPTIONS[1].project} chat.\n`,
			relations: []
		});
		expect(draft.branchedFrom).toBeUndefined();
		expect(isBranch(draft)).toBe(false);
	});

	it("titles and quotes a Markdown notice by its plain text", () => {
		const notice = entry(34, { source: 'gordon', author: 'gordon', kind: 'notice', body: 'MERGED [\\#3 Title](https://x).\n\n<!-- m -->' });
		const draft = branchDraft(OPTIONS, TASK, notice);
		expect(draft.title).toBe('MERGED #3 Title.');
		expect(draft.description.startsWith('> MERGED #3 Title.\n\nBranched from')).toBe(true);
	});

	it('titles and quotes a Vikunja body written as Markdown as written', () => {
		const comment = entry(35, { source: 'vikunja', author: 'agent', kind: 'comment', body: '## Cover the cap\n\n- one' });
		const draft = branchDraft(OPTIONS, TASK, comment);
		expect(draft.title).toBe('Cover the cap');
		expect(draft.description.startsWith('> ## Cover the cap\n>\n> - one\n\nBranched from')).toBe(true);
	});

	it('cuts a long first line and names the source of a message without an author', () => {
		const long = entry(32, { source: 'github', author: '', body: 'x'.repeat(BRANCH_TITLE_CHARS + 5) });
		const draft = branchDraft(OPTIONS, TASK, long);
		expect([...draft.title].length).toBe(BRANCH_TITLE_CHARS);
		expect(draft.title.endsWith('…')).toBe(true);
		expect(draft.description).toContain('by github in');
	});

	it("names a Gordon review's check, not the bot that posted it", () => {
		const finding = entry(33, { source: 'github', author: 'gordon-cole-ai[bot]', reviewer: 'review/idiomatic-go', kind: 'agent_reply', body: 'nit' });
		expect(branchDraft(OPTIONS, TASK, finding).description).toContain('by review/idiomatic-go in');
	});

	it('is sent as a branch only while the task is its one parent', () => {
		const draft = branchDraft(OPTIONS, TASK, from);
		expect(isBranch(draft)).toBe(true);
		expect(createVariables(draft, 'k', false).fields.branchedFrom).toBe('31');
		const other = { ...draft, relations: [{ kind: 'PARENT' as const, task: '9', title: 'Other' }] };
		const none = { ...draft, relations: [] };
		const two = { ...draft, relations: [...draft.relations, { kind: 'PARENT' as const, task: '9', title: 'Other' }] };
		for (const d of [other, none, two]) {
			expect(isBranch(d)).toBe(false);
			expect(createVariables(d, 'k', false).fields).not.toHaveProperty('branchedFrom');
		}
		expect(isBranch({ ...draft, branchedFrom: undefined })).toBe(false);
	});
});

describe('branchesOf', () => {
	const key = branchKey('gordon', 'b1');
	const command = entry(40, { source: 'gordon', kind: 'command', detail: 'create-task', ref: 'entry/31', body: 'Cover the cap', key });

	it('spells the key as the worker records it', () => {
		expect(key).toBe('command/project/gordon/web-b1');
	});

	it('is deciding for a branch sent from this page the thread does not hold', () => {
		const got = branchesOf([entry(31)], [{ entry: '31', key, title: 'Cover the cap' }]);
		expect(got.get('31')).toEqual([{ state: 'deciding', key, title: 'Cover the cap' }]);
	});

	it('is creating once the command is recorded, counted once with the page’s own', () => {
		const got = branchesOf([entry(31), command], [{ entry: '31', key, title: 'Cover the cap' }]);
		expect(got.get('31')).toEqual([{ state: 'creating', key, title: 'Cover the cap' }]);
	});

	it('links the task once it is created, by the title it was created with', () => {
		const created = entry(41, { source: 'gordon', kind: 'subtask_event', detail: 'branched', ref: 'task/77', body: 'Cover the cap', key: `${key}/created` });
		expect(branchesOf([entry(31), command, created]).get('31')).toEqual([
			{ state: 'created', key, title: 'Cover the cap', task: '77' }
		]);
	});

	it('says why a branch was refused, recorded or not', () => {
		const notice = entry(42, { source: 'gordon', kind: 'notice', detail: 'refused unknown-agent', key: `${key}/refused` });
		expect(branchesOf([entry(31), command, notice]).get('31')).toEqual([
			{ state: 'refused', key, title: 'Cover the cap', why: 'refused: unknown-agent' }
		]);
		expect(branchesOf([entry(31), notice], [{ entry: '31', key, title: 'Cover the cap' }]).size).toBe(0);
	});

	it('keeps each message’s branches apart and ignores other commands', () => {
		const second = { ...command, id: '43', ref: 'entry/32', key: branchKey('gordon', 'b2'), body: 'Second' };
		const close = entry(44, { source: 'gordon', kind: 'command', detail: 'close', key: 'command/task/1001/web-c' });
		const got = branchesOf([command, second, close]);
		expect([...got.keys()]).toEqual(['31', '32']);
		expect(got.get('32')?.[0].title).toBe('Second');
	});
});

describe('refTask', () => {
	it('reads the task of a task/<id> ref only', () => {
		expect(refTask('task/77')).toBe('77');
		expect(refTask('task/0')).toBeUndefined();
		expect(refTask('entry/31')).toBeUndefined();
		expect(refTask('https://example.org/task/7')).toBeUndefined();
	});
});
