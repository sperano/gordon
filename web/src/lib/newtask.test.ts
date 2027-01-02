import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	CREATE_OUTCOME_QUERY,
	createdMessage,
	createOutcome,
	createTask,
	createVariables,
	OPTIONS_QUERY,
	draftOf,
	draftProblem,
	defaultEffortOf,
	effortsOf,
	emptyDraft,
	flagged,
	lineBytes,
	lineProblems,
	loadRelationTasks,
	matchTasks,
	parseLine,
	PICKER_ROWS,
	PLAN_NOW,
	PROJECT_STORAGE_KEY,
	readProject,
	reproject,
	settle,
	TASKS_QUERY,
	storeProject,
	typedId,
	withoutChip,
	type Draft
} from './newtask';
import { chip, OPTIONS, parsed, TASKS } from './newtask.fixture';

/** A fetch answering data and recording the request bodies. */
function answering(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { fetchFn, bodies };
}

const DRAFT: Draft = {
	project: 'gordon',
	title: '  Fix it ',
	description: '*now* @x',
	agent: '',
	mode: 'DO',
	opsTarget: '',
	effort: '',
	cores: '',
	memory: '',
	account: '',
	local: false,
	manualSteps: true,
	autoMerge: false,
	relations: [],
	attachments: []
};

describe('createVariables', () => {
	it('leaves a default agent and effort out, so the worker takes the project\'s', () => {
		expect(createVariables(DRAFT, 'k', false)).toEqual({
			project: 'gordon',
			key: 'k',
			title: 'Fix it',
			description: '*now* @x',
			fields: { mode: 'DO', local: false, manualSteps: true, autoMerge: false, send: false }
		});
	});

	it('sends what the draft sets as typed fields', () => {
		const draft: Draft = {
			...DRAFT,
			agent: 'claude-opus',
			effort: 'max',
			cores: 'cores:8',
			memory: 'memory:16',
			autoMerge: true,
			priority: 'URGENT',
			relations: [
				{ kind: 'PARENT', task: '12', title: 'Add retry' },
				{ kind: 'BLOCKED_BY', task: '13', title: 'Retry the upload' }
			],
			attachments: [
				{ id: '41', fileName: 'a.png', size: 3 },
				{ id: '42', fileName: 'b.png', size: 4 }
			]
		};
		expect(createVariables(draft, 'k', true).fields).toEqual({
			mode: 'DO',
			local: false,
			manualSteps: true,
			autoMerge: true,
			send: true,
			agent: 'claude-opus',
			effort: 'max',
			cores: 'cores:8',
			memory: 'memory:16',
			priority: 'URGENT',
			relations: [
				{ kind: 'PARENT', other: '12' },
				{ kind: 'BLOCKED_BY', other: '13' }
			],
			attachments: ['41', '42']
		});
	});
});

describe('a new task\'s priority', () => {
	it('leaves normal out, so the task takes the default', () => {
		expect(createVariables({ ...DRAFT, priority: 'NORMAL' }, 'k', false).fields).not.toHaveProperty('priority');
		expect(createVariables(DRAFT, 'k', false).fields).not.toHaveProperty('priority');
	});

	it('sends another priority, with Plan too', () => {
		expect(createVariables({ ...DRAFT, priority: 'LOW' }, 'k', false).fields.priority).toBe('LOW');
		expect(createVariables({ ...DRAFT, priority: 'HIGH' }, 'k', PLAN_NOW).fields.priority).toBe('HIGH');
	});
});

describe('an ops task', () => {
	it('sends its target with mode OPS, never with another mode', () => {
		expect(createVariables({ ...DRAFT, mode: 'OPS', opsTarget: 'AWS' }, 'k', true).fields).toEqual({
			mode: 'OPS', opsTarget: 'AWS', local: false, manualSteps: true, autoMerge: false, send: true
		});
		expect(createVariables({ ...DRAFT, opsTarget: 'AWS' }, 'k', false).fields).not.toHaveProperty('opsTarget');
	});

	it('settles its target to one of the project\'s, and drops it with another mode', () => {
		expect(settle({ ...DRAFT, mode: 'OPS' }, OPTIONS).opsTarget).toBe('CLUSTER');
		expect(settle({ ...DRAFT, mode: 'OPS', opsTarget: 'AWS' }, OPTIONS).opsTarget).toBe('AWS');
		expect(settle({ ...DRAFT, mode: 'OPS', opsTarget: 'ANSIBLE' }, OPTIONS).opsTarget).toBe('CLUSTER');
		expect(settle({ ...DRAFT, mode: 'DO', opsTarget: 'AWS' }, OPTIONS).opsTarget).toBe('');
		// wiki offers no ops target: OPS falls back to its default mode, DO.
		expect(settle({ ...DRAFT, project: 'wiki', mode: 'OPS', opsTarget: 'AWS' }, OPTIONS)).toMatchObject({
			mode: 'DO', opsTarget: ''
		});
	});

	it('cannot be sent without a target', () => {
		expect(draftProblem({ ...DRAFT, mode: 'OPS' }, OPTIONS)).toBe('Pick an ops target.');
		expect(draftProblem({ ...DRAFT, mode: 'OPS', opsTarget: 'CLUSTER' }, OPTIONS)).toBe('');
	});
});

describe('the API calls', () => {
	it('creates a task through the mutation', async () => {
		const { fetchFn, bodies } = answering({ createTask: { project: 'gordon', command: 'create-task', duplicate: true } });
		expect(await createTask(fetchFn, DRAFT, 'k', false)).toEqual({ project: 'gordon', command: 'create-task', duplicate: true });
		expect(bodies[0].query).toContain('createTask(project: $project, key: $key, title: $title');
		expect(bodies[0].variables).toEqual(createVariables(DRAFT, 'k', false));
	});

	it('asks what became of a stored task, by project and key', async () => {
		const { fetchFn, bodies } = answering({ createTaskOutcome: { state: 'REFUSED', unchanged: false, reason: 'unknown-agent' } });
		expect(await createOutcome(fetchFn, 'gordon', 'k')).toEqual({ state: 'refused', unchanged: false, reason: 'unknown-agent' });
		expect(bodies[0]).toEqual({ query: CREATE_OUTCOME_QUERY, variables: { project: 'gordon', key: 'k' } });
	});

	it('reads the Gordon id of the task a createTask created', async () => {
		const { fetchFn } = answering({ createTaskOutcome: { state: 'RECORDED', unchanged: false, reason: null, task: '42' } });
		expect(await createOutcome(fetchFn, 'gordon', 'k')).toEqual({ state: 'recorded', task: '42' });
		expect(CREATE_OUTCOME_QUERY).toContain('{ state unchanged reason task }');
	});

	it('asks the API to parse a line, with the page\'s project', async () => {
		const { fetchFn, bodies } = answering({ parseQuickAdd: parsed('T @x') });
		expect((await parseLine(fetchFn, 'T @x', 'wiki')).line).toBe('T @x');
		expect(bodies[0].variables).toEqual({ line: 'T @x', project: 'wiki' });
	});

	it('reads the tasks a relation may name from every board column and lane, those awaiting approval first, then the planned ones, then the blocked ones', async () => {
		const planned = { id: '30', project: 'gordon', title: 'Plan the move', status: 'BACKLOG' as const };
		const { fetchFn, bodies } = answering({
			board: {
				columns: [{ tasks: [TASKS[0]] }, { tasks: [] }],
				needsApproval: { tasks: [TASKS[1]] },
				planningLane: { tasks: [planned] },
				blocked: { tasks: [TASKS[2]] }
			}
		});
		expect(await loadRelationTasks(fetchFn)).toEqual([TASKS[1], planned, TASKS[2], TASKS[0]]);
		expect(bodies[0].query).toBe(TASKS_QUERY);
		expect(TASKS_QUERY).toContain('columns { tasks { id project title status } }');
		expect(TASKS_QUERY).toContain('needsApproval { tasks { id project title status } }');
		expect(TASKS_QUERY).toContain('planningLane { tasks { id project title status } }');
		expect(TASKS_QUERY).toContain('blocked { tasks { id project title status } }');
	});
});

describe('drafts', () => {
	it('starts empty at the project\'s defaults, in the first project without one', () => {
		expect(emptyDraft(OPTIONS, 'wiki')).toMatchObject({ project: 'wiki', mode: 'DO', agent: '', effort: '' });
		expect(emptyDraft(OPTIONS, null)).toMatchObject({ project: 'gordon', mode: 'ASK' });
		expect(emptyDraft(OPTIONS, 'gone')).toMatchObject({ project: 'gordon' });
		expect(emptyDraft([], null)).toMatchObject({ project: '', mode: 'DO', autoMerge: false });
	});

	it('takes auto merge on by default only where it is configured', () => {
		expect(emptyDraft(OPTIONS, 'wiki').autoMerge).toBe(true);
		const off = OPTIONS.map((o) => ({ ...o, defaultAutoMerge: false }));
		expect(emptyDraft(off, 'wiki').autoMerge).toBe(false);
	});

	it('takes from a parsed line what its tokens set, and leaves the defaults default', () => {
		const p = parsed('Fix @claude-opus *local *auto-merge cores:cores:8 mem:memory:16 #parent:12', {
			title: 'Fix',
			agent: 'claude-opus',
			mode: 'ASK',
			effort: null,
			cores: 'cores:8',
			memory: 'memory:16',
			local: true,
			autoMerge: true,
			relations: [{ kind: 'PARENT', task: '12', title: 'Add retry' }],
			chips: [
				chip({ text: '@claude-opus', value: 'claude-opus' }),
				chip({ kind: 'FLAG', text: '*local', value: 'local' }),
				chip({ kind: 'FLAG', text: '*auto-merge', value: 'auto-merge' })
				, chip({ kind: 'CORES', text: 'cores:cores:8', value: 'cores:8' })
				, chip({ kind: 'MEMORY', text: 'mem:memory:16', value: 'memory:16' })
			]
		});
		expect(draftOf(p, OPTIONS)).toEqual({
			project: 'gordon',
			title: 'Fix',
			description: '',
			agent: 'claude-opus',
			mode: 'ASK',
			opsTarget: '',
			effort: '',
			cores: 'cores:8',
			memory: 'memory:16',
			account: '',
			local: true,
			manualSteps: false,
			autoMerge: true,
			relations: [{ kind: 'PARENT', task: '12', title: 'Add retry' }],
			attachments: []
		});
		// The parse's agent and effort are the project's defaults: not pinned.
		expect(draftOf(parsed('Fix'), OPTIONS)).toMatchObject({ agent: '', effort: '', mode: 'ASK' });
	});

	it('never takes a flagged token\'s value', () => {
		const p = parsed('Fix @nobody', { title: 'Fix', ok: false, chips: [chip({ text: '@nobody', value: null, error: 'no agent "nobody"' })] });
		expect(draftOf(p, OPTIONS).agent).toBe('');
		expect(flagged(p)).toEqual(['@nobody: no agent "nobody"']);
		expect(lineProblems({ ...p, problems: ['the title is empty'] })).toEqual(['the title is empty', '@nobody: no agent "nobody"']);
	});

	it('settles a mode the project lacks and an effort the agent lacks', () => {
		const draft: Draft = {
			...DRAFT, mode: 'ASK', agent: 'gpt-sol', effort: 'xhigh', cores: 'cores:8', memory: 'memory:16'
		};
		expect(settle({ ...draft, project: 'wiki' }, OPTIONS)).toMatchObject({ mode: 'DO', effort: 'xhigh', cores: '', memory: '' });
		expect(settle({ ...draft, agent: 'deepseek' }, OPTIONS)).toMatchObject({ mode: 'ASK', effort: '' });
		// The default agent of wiki is claude-opus, which takes max.
		expect(settle({ ...draft, project: 'wiki', agent: '', effort: 'max' }, OPTIONS).effort).toBe('max');
		expect(settle({ ...draft, project: 'gone' }, OPTIONS)).toEqual({ ...draft, project: 'gone' });
	});

	it('settles a choice naming the default to none, which reads as the default', () => {
		const draft: Draft = {
			...DRAFT, project: 'gordon', mode: 'ASK', agent: 'gpt-sol', effort: 'high', cores: 'cores:2', memory: 'memory:16'
		};
		expect(settle(draft, OPTIONS)).toMatchObject({ agent: '', effort: '', cores: '', memory: '' });
		// Another agent takes no default effort: its high stays.
		expect(settle({ ...draft, agent: 'claude-opus' }, OPTIONS)).toMatchObject({ agent: 'claude-opus', effort: 'high' });
		expect(settle({ ...draft, cores: 'cores:8', memory: 'memory:4' }, OPTIONS)).toMatchObject({ cores: 'cores:8', memory: 'memory:4' });
		// wiki configures no default cores: its only choice stays a choice.
		expect(settle({ ...draft, project: 'wiki', agent: 'claude-opus', cores: 'cores:2' }, OPTIONS)).toMatchObject({
			agent: '', cores: 'cores:2'
		});
		expect(settle({ ...draft, agent: 'claude-opus', account: 'primary' }, OPTIONS).account).toBe('');
	});

	it('reads the default effort only for the default agent', () => {
		expect(defaultEffortOf(OPTIONS[0], '')).toBe('high');
		expect(defaultEffortOf(OPTIONS[0], 'gpt-sol')).toBe('high');
		expect(defaultEffortOf(OPTIONS[0], 'claude-opus')).toBeNull();
		expect(defaultEffortOf(OPTIONS[1], '')).toBeNull();
		expect(defaultEffortOf(undefined, '')).toBeNull();
	});

	it("takes the new project's auto-merge default when the project changes, settled", () => {
		const options = [{ ...OPTIONS[0], defaultAutoMerge: false }, { ...OPTIONS[1], defaultAutoMerge: true }];
		const draft: Draft = { ...DRAFT, mode: 'ASK', autoMerge: false };
		expect(reproject({ ...draft, project: 'wiki' }, options)).toMatchObject({ project: 'wiki', mode: 'DO', autoMerge: true });
		expect(reproject({ ...draft, autoMerge: true }, options)).toMatchObject({ project: 'gordon', autoMerge: false });
		expect(reproject({ ...draft, project: 'gone', autoMerge: true }, options).autoMerge).toBe(false);
	});

	it('lists the efforts of the agent, the default one for none', () => {
		expect(effortsOf(OPTIONS[0], '')).toEqual(['low', 'medium', 'high', 'xhigh']);
		expect(effortsOf(OPTIONS[0], 'deepseek')).toEqual([]);
		expect(effortsOf(undefined, 'gpt-sol')).toEqual([]);
	});

	it('says why a draft cannot be sent', () => {
		expect(draftProblem(DRAFT, OPTIONS)).toBe('');
		expect(draftProblem({ ...DRAFT, title: '  ', description: '  ' }, OPTIONS)).toBe('Write the idea.');
		expect(draftProblem({ ...DRAFT, project: 'gone' }, OPTIONS)).toBe('Pick a project.');
		const orphan = [{ ...OPTIONS[0], defaultAgent: null }];
		// Save for later (no send) takes a project with no default agent; starting it does not.
		expect(draftProblem(DRAFT, orphan)).toBe('');
		expect(draftProblem(DRAFT, orphan, true)).toBe('gordon has no default agent: pick one.');
		expect(draftProblem({ ...DRAFT, agent: 'gpt-sol' }, orphan, true)).toBe('');
	});
});

describe('an account choice', () => {
	it('is sent as a field only when set, and the agents list their accounts', () => {
		expect(createVariables({ ...DRAFT, account: 'secondary' }, 'k', false).fields).toEqual({
			mode: 'DO', local: false, manualSteps: true, autoMerge: false, send: false, account: 'secondary'
		});
		expect(createVariables(DRAFT, 'k', false).fields).not.toHaveProperty('account');
		expect(OPTIONS_QUERY).toContain('agents { name efforts accounts { name default } }');
	});

	it('settles to the default when the agent does not list it, for the default agent too', () => {
		const draft: Draft = { ...DRAFT, agent: 'claude-opus', account: 'secondary' };
		expect(settle(draft, OPTIONS).account).toBe('secondary');
		expect(settle({ ...draft, agent: 'deepseek' }, OPTIONS).account).toBe('');
		expect(settle({ ...draft, agent: '' }, OPTIONS).account).toBe('');
		expect(settle({ ...draft, account: 'tertiary' }, OPTIONS).account).toBe('');
		// wiki's default agent, claude-opus, lists primary and secondary.
		const wiki: Draft = { ...DRAFT, project: 'wiki', agent: '', account: 'secondary' };
		expect(settle(wiki, OPTIONS).account).toBe('secondary');
		expect(settle({ ...wiki, account: 'tertiary' }, OPTIONS).account).toBe('');
	});
});

describe('the line', () => {
	it('makes a chip\'s token plain text by its span', () => {
		const line = 'Fix 🙂 @codex now';
		const start = line.indexOf('@codex');
		expect(withoutChip(line, chip({ start, end: start + 6, text: '@codex' }))).toBe('Fix 🙂 \\@codex now');
	});

	it('counts bytes as the API does', () => {
		expect(lineBytes('é🙂a')).toBe(7);
	});
});

describe('the relation picker', () => {
	it('matches a part of the title or the id, the id first, but the taken', () => {
		expect(matchTasks(TASKS, 'RETRY', []).map((t) => t.id)).toEqual(['12', '13']);
		expect(matchTasks(TASKS, 'retry', ['12']).map((t) => t.id)).toEqual(['13']);
		expect(matchTasks(TASKS, '#20', []).map((t) => t.id)).toEqual(['20']);
		expect(matchTasks([{ ...TASKS[0], title: 'Task 13' }, TASKS[1]], '13', []).map((t) => t.id)).toEqual(['13', '12']);
		expect(matchTasks(TASKS, '  ', [])).toEqual([]);
	});

	it('lists at most PICKER_ROWS tasks', () => {
		const many = Array.from({ length: PICKER_ROWS + 3 }, (_, i) => ({ ...TASKS[0], id: String(i + 1) }));
		expect(matchTasks(many, 'retry', [])).toHaveLength(PICKER_ROWS);
	});

	it('reads a typed id', () => {
		expect(typedId(' #99 ')).toBe('99');
		expect(typedId('99')).toBe('99');
		expect(typedId('0')).toBeNull();
		expect(typedId('9a')).toBeNull();
	});
});

describe('createdMessage', () => {
	it('says where the task goes and what follows', () => {
		expect(createdMessage('T', 'gordon', false, false)).toContain('it waits in the backlog');
		expect(createdMessage('T', 'gordon', true, false)).toContain('its first message follows');
		expect(createdMessage('T', 'gordon', true, true)).toContain('anything changed since was not sent');
	});
});

describe('the last project', () => {
	it('is stored and read back, and null when storage fails', () => {
		const held = new Map<string, string>();
		const storage = { getItem: (k: string) => held.get(k) ?? null, setItem: (k: string, v: string) => void held.set(k, v) };
		expect(readProject(storage)).toBeNull();
		storeProject(storage, 'wiki');
		expect(held.get(PROJECT_STORAGE_KEY)).toBe('wiki');
		expect(readProject(storage)).toBe('wiki');
		const broken = {
			getItem: () => {
				throw new Error('denied');
			},
			setItem: () => {
				throw new Error('denied');
			}
		};
		expect(readProject(broken)).toBeNull();
		expect(() => storeProject(broken, 'wiki')).not.toThrow();
		expect(readProject(undefined)).toBeNull();
	});
});
