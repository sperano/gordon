import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { Outcome } from './commands';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, MAX_RELATIONS, PLAN_NOW, SEARCH_DEBOUNCE_MS, type Draft } from './newtask';
import { CREATE_POLL_MS, CREATED_NOTICE_MS } from './newtaskoutcome';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';
import { NOTICE_OUTRO_MS } from './motion';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function mount(initial: Draft = emptyDraft(OPTIONS, 'gordon'), notCarried: string[] = [], outcome?: (project: string, key: string) => Promise<Outcome>) {
	const { api, created } = fakeApi();
	const made: string[] = [];
	const stored: unknown[] = [];
	const { unmount } = render(NewTaskForm, {
		options: OPTIONS,
		initial,
		notCarried,
		create: api.create,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys(),
		outcome,
		oncreated: (p: string, s: unknown) => {
			made.push(p);
			stored.push(s);
		}
	});
	return { api, created, made, stored, unmount };
}

function field<T extends HTMLElement = HTMLInputElement>(name: string): T {
	return screen.getByLabelText<T>(name);
}

function efforts(): string[] {
	const group = screen.getByRole('group', { name: 'Effort' });
	return within(group)
		.queryAllByRole('radio')
		.map((r) => r.parentElement!.textContent!.trim());
}

async function choose(name: string, value: string) {
	await fireEvent.change(field<HTMLSelectElement>(name), { target: { value } });
}

/** Writes idea, the form's sole input (no separate title). */
async function writeIdea(text: string) {
	await fireEvent.input(field<HTMLTextAreaElement>('Idea'), { target: { value: text } });
}

describe('NewTaskForm', () => {
	it('opens at the project\'s defaults, the idea focused, and offers no attachment without an upload', () => {
		mount();
		expect(document.activeElement).toBe(field('Idea'));
		expect(field<HTMLSelectElement>('Project').value).toBe('gordon');
		expect(field<HTMLSelectElement>('Agent').selectedOptions[0].textContent).toBe('gpt-sol');
		// The default has no option of its own: none reads as it.
		expect([...field<HTMLSelectElement>('Agent').options].map((o) => o.textContent)).toEqual([
			'gpt-sol', 'claude-opus', 'deepseek'
		]);
		// No mode to pick: the buttons and the ops target decide it, a code task by default.
		expect(screen.queryByLabelText('Mode')).toBeNull();
		expect(field<HTMLSelectElement>('Ops target').value).toBe('');
		expect([...field<HTMLSelectElement>('Ops target').options].map((o) => o.textContent)).toEqual([
			'none (code task)', 'cluster', 'aws'
		]);
		expect([...field<HTMLSelectElement>('Cores').options].map((o) => o.textContent)).toEqual([
			'2 cores', '1 core', '8 cores'
		]);
		expect([...field<HTMLSelectElement>('Cores').options].map((o) => o.value)).toEqual(['', 'cores:1', 'cores:8']);
		expect([...field<HTMLSelectElement>('Memory').options].map((o) => o.textContent)).toEqual([
			'16Gi', '4Gi'
		]);
		expect([...field<HTMLSelectElement>('Memory').options].map((o) => o.value)).toEqual(['', 'memory:4']);
		expect(field<HTMLSelectElement>('Cores').value).toBe('');
		expect(field<HTMLSelectElement>('Memory').value).toBe('');
		expect(efforts()).toEqual(['high', 'low', 'medium', 'xhigh']);
		expect(document.querySelector('input[type="file"]')).toBeNull();
		expect(screen.getByText(/^One idea, no separate title/)).toBeTruthy();
	});

	it('shows the resolved defaults on the execution settings summary', async () => {
		mount();
		expect(screen.getByText('Execution settings: gpt-sol · 2 cores · 16Gi')).toBeTruthy();
		await choose('Agent', 'claude-opus');
		await choose('Cores', 'cores:8');
		expect(screen.getByText('Execution settings: claude-opus · 8 cores · 16Gi')).toBeTruthy();
		await choose('Ops target', 'AWS');
		expect(screen.getByText('Execution settings: claude-opus · ops aws · 8 cores · 16Gi')).toBeTruthy();
	});

	it('follows the project and the agent: ops targets, efforts and the default\'s name', async () => {
		mount();
		await choose('Agent', 'claude-opus');
		expect(efforts()).toEqual(['Default', 'low', 'medium', 'high', 'xhigh', 'max']);
		await fireEvent.click(screen.getByRole('radio', { name: 'max' }));
		await choose('Agent', '');
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'high' }).checked).toBe(true);
		await choose('Agent', 'deepseek');
		expect(efforts()).toEqual([]);
		expect(screen.getByText('deepseek takes no effort setting.')).toBeTruthy();
		await choose('Cores', 'cores:8');
		await choose('Memory', 'memory:4');
		await choose('Project', 'wiki');
		// wiki has no ops target: no select to offer one.
		expect(screen.queryByLabelText('Ops target')).toBeNull();
		expect(field<HTMLSelectElement>('Agent').options[0].textContent).toBe('claude-opus');
		// wiki lacks cores:8 but lists memory:4, which stays chosen.
		expect(field<HTMLSelectElement>('Cores').value).toBe('');
		expect(field<HTMLSelectElement>('Memory').value).toBe('memory:4');
		// wiki configures no default: no choice reads plain Default.
		expect(field<HTMLSelectElement>('Cores').options[0].textContent).toBe('Default');
		expect(field<HTMLSelectElement>('Memory').options[0].textContent).toBe('Default');
		expect([...field<HTMLSelectElement>('Cores').options].map((o) => o.textContent)).toEqual(['Default', '2 cores']);
		// wiki's default agent, claude-opus, takes no default effort: none reads plain Default.
		await choose('Agent', '');
		expect(efforts()).toEqual(['Default', 'low', 'medium', 'high', 'xhigh', 'max']);
	});

	it('reads no agent plainly where the project has no default agent', () => {
		const options = OPTIONS.map((o) => (o.project === 'gordon' ? { ...o, defaultAgent: null } : o));
		const { api } = fakeApi();
		render(NewTaskForm, {
			options,
			initial: emptyDraft(options, 'gordon'),
			notCarried: [],
			create: api.create,
			loadTasks: api.tasks,
			loadTask: api.task,
			newKey: keys(),
			oncreated: () => {}
		});
		expect([...field<HTMLSelectElement>('Agent').options].map((o) => o.textContent)).toEqual([
			'Default (none configured)', 'claude-opus', 'deepseek', 'gpt-sol'
		]);
	});

	it('opens a draft naming the defaults explicitly at none, and saves none', async () => {
		const initial: Draft = {
			...emptyDraft(OPTIONS, 'gordon'), agent: 'gpt-sol', effort: 'high', cores: 'cores:2', memory: 'memory:16'
		};
		const { created } = mount(initial);
		expect(field<HTMLSelectElement>('Agent').value).toBe('');
		expect(field<HTMLSelectElement>('Agent').selectedOptions[0].textContent).toBe('gpt-sol');
		expect(field<HTMLSelectElement>('Cores').selectedOptions[0].textContent).toBe('2 cores');
		expect(field<HTMLSelectElement>('Memory').selectedOptions[0].textContent).toBe('16Gi');
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'high' }).checked).toBe(true);
		await writeIdea('Pinned');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft).toMatchObject({ agent: '', effort: '', cores: '', memory: '' });
	});

	it('takes the new project\'s auto-merge default when the project changes', async () => {
		const options = OPTIONS.map((o) => (o.project === 'wiki' ? { ...o, defaultAutoMerge: false } : o));
		const { api } = fakeApi();
		render(NewTaskForm, {
			options,
			initial: emptyDraft(options, 'gordon'),
			notCarried: [],
			create: api.create,
			loadTasks: api.tasks,
			loadTask: api.task,
			newKey: keys(),
			oncreated: () => {}
		});
		const autoMerge = () => screen.getByRole<HTMLInputElement>('checkbox', { name: 'Auto merge' }).checked;
		expect(autoMerge()).toBe(true);
		await choose('Project', 'wiki');
		expect(autoMerge()).toBe(false);
		await choose('Project', 'gordon');
		expect(autoMerge()).toBe(true);
	});

	it('makes an ops task of the target picked, and a code task again once it is cleared', async () => {
		const { created } = mount();
		await writeIdea('Rotate the keys');
		await choose('Ops target', 'AWS');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft).toMatchObject({ mode: 'OPS', opsTarget: 'AWS' });
		await writeIdea('Rotate the certs');
		await choose('Ops target', 'CLUSTER');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(created[1]).toMatchObject({ send: true, draft: { mode: 'OPS', opsTarget: 'CLUSTER' } });
		await writeIdea('Fix the parser');
		await choose('Ops target', '');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[2]).toMatchObject({ send: false, draft: { mode: 'DO', opsTarget: '' } });
	});

	it('disables Plan while an ops target is picked, saying why: a plan takes a code task', async () => {
		mount();
		await writeIdea('Rotate the keys');
		const plan = () => screen.getByRole<HTMLButtonElement>('button', { name: 'Plan' });
		expect(plan().disabled).toBe(false);
		await choose('Ops target', 'CLUSTER');
		expect(plan().disabled).toBe(true);
		expect(screen.getByText('Plan makes a code task: clear the ops target.')).toBeTruthy();
		await choose('Ops target', '');
		expect(plan().disabled).toBe(false);
		expect(screen.queryByText('Plan makes a code task: clear the ops target.')).toBeNull();
	});

	it('makes a code task where the project\'s default mode is chat, and offers no chat button', async () => {
		const { created } = mount();
		expect(OPTIONS[0]).toMatchObject({ project: 'gordon', defaultMode: 'ASK' });
		expect(screen.queryByRole('button', { name: /chat/i })).toBeNull();
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(created.map((c) => [c.draft.mode, c.send])).toEqual([['DO', true]]);
	});

	it('opens a chat draft from the quick-add line as a code task', () => {
		mount({ ...emptyDraft(OPTIONS, 'gordon'), title: 'Why', mode: 'ASK' });
		expect(field<HTMLSelectElement>('Ops target').value).toBe('');
		expect(screen.getByText(/Dispatch starts gpt-sol on the task\./)).toBeTruthy();
	});

	it('saves for later with typed fields, then starts a new task under a new key', async () => {
		const { created, made } = mount();
		await writeIdea(' Fix it \nSee @eric and *this* +that');
		await choose('Cores', 'cores:8');
		await choose('Memory', 'memory:4');
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Local' }));
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'Auto merge' }).checked).toBe(true);
		await fireEvent.click(screen.getByRole('checkbox', { name: 'Auto merge' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created).toEqual([
			{
				key: 'k1',
				send: false,
				draft: {
					project: 'gordon',
					title: '',
					description: ' Fix it \nSee @eric and *this* +that',
					agent: '',
					mode: 'DO',
					opsTarget: '',
					effort: '',
					cores: 'cores:8',
					memory: 'memory:4',
					account: '',
					local: true,
					manualSteps: false,
					autoMerge: false,
					relations: [],
					attachments: []
				}
			}
		]);
		expect(made).toEqual(['gordon']);
		const status = screen.getByRole('status');
		expect(status.textContent).toContain('“Fix it” is on its way to gordon: it waits in the backlog');
		expect(within(status).getByRole('link', { name: "Open gordon's board" }).getAttribute('href')).toBe('/board/gordon');
		expect(field('Idea').value).toBe('');
		await writeIdea('Next');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(created[1]).toMatchObject({ key: 'k2', send: true });
	});

	it('offers the accounts of the chosen agent, resets the choice when the new agent lacks it, and sends it', async () => {
		const { created } = mount();
		expect(screen.queryByLabelText('Account')).toBeNull();
		await choose('Agent', 'claude-opus');
		expect(
			within(field<HTMLSelectElement>('Account')).getAllByRole('option').map((o) => o.textContent)
		).toEqual(['primary', 'secondary']);
		await choose('Account', 'secondary');
		expect(field<HTMLSelectElement>('Account').value).toBe('secondary');
		await choose('Agent', 'deepseek');
		expect(screen.queryByLabelText('Account')).toBeNull();
		await choose('Agent', 'claude-opus');
		expect(field<HTMLSelectElement>('Account').value).toBe('');
		await choose('Account', 'secondary');
		await writeIdea('Why');
		await fireEvent.keyDown(field('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => c.draft.account)).toEqual(['secondary']);
	});

	it('plans now on Ctrl+Enter; the form\'s own Enter in the idea field is a newline', async () => {
		const { created } = mount();
		await writeIdea('Why');
		await fireEvent.keyDown(field('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => [c.draft.description, c.send])).toEqual([['Why', 'plan-now']]);
		// Enter alone never submits: it is the textarea's own newline, left to the browser.
		await writeIdea('Later\n');
		await fireEvent.keyDown(field('Idea'), { key: 'Enter' });
		expect(created).toHaveLength(1);
	});

	it('names the actions Save for later, Plan and Dispatch, and says what Dispatch starts', async () => {
		const { created } = mount();
		const actions = [...document.querySelectorAll('.actions button')].map((b) => b.textContent?.trim());
		expect(actions).toEqual(['Save for later', 'Plan', 'Dispatch']);
		expect(screen.getByText('Dispatch starts gpt-sol on the task.')).toBeTruthy();
		await choose('Ops target', 'AWS');
		expect(screen.getByText('Dispatch starts gpt-sol on the aws ops task.')).toBeTruthy();
		await choose('Ops target', '');
		await writeIdea('Build');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await settle();
		expect(created.map((c) => [c.draft.mode, c.send])).toEqual([['DO', true]]);
	});

	it('derives the title from the idea\'s first non-blank line', async () => {
		const { created } = mount();
		await writeIdea('\n  Rotate the keys  \nand check the logs');
		expect(screen.getByText('One idea, no separate title: its provisional title is "Rotate the keys", the first non-blank line.', { exact: false })).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft.title).toBe('');
		expect(screen.getByRole('status').textContent).toContain('“Rotate the keys” is on its way to gordon');
	});

	it('disables every action, saying nothing beside it, while the idea is blank', () => {
		mount();
		// Save for later takes a blank idea no better than the others: all three need one.
		expect(screen.queryByText('Write the idea.')).toBeNull();
		expect(document.querySelectorAll('.action .problem')).toHaveLength(0);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Save for later' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Plan' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Dispatch' }).disabled).toBe(true);
	});

	it('says Save for later needs no agent, unlike Plan and Dispatch', async () => {
		const orphan = OPTIONS.map((o) => (o.project === 'gordon' ? { ...o, defaultAgent: null } : o));
		const { api } = fakeApi();
		render(NewTaskForm, {
			options: orphan,
			initial: emptyDraft(orphan, 'gordon'),
			create: api.create,
			loadTasks: api.tasks,
			loadTask: api.task,
			newKey: keys(),
			oncreated: () => {}
		});
		await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: 'Fix it' } });
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Save for later' }).disabled).toBe(false);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Plan' }).disabled).toBe(true);
		expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Dispatch' }).disabled).toBe(true);
		expect(screen.getAllByText('gordon has no default agent: pick one.')).toHaveLength(2);
	});

	// The disabled button never reaches submit; the Ctrl+Enter path, which
	// does, is pinned in NewTaskFormPlanNow.test.ts.
	it('sends nothing without an idea: its send button is disabled', async () => {
		const { created } = mount();
		const send = screen.getByRole<HTMLButtonElement>('button', { name: 'Dispatch' });
		expect(send.disabled).toBe(true);
		await fireEvent.click(send);
		await settle();
		expect(created).toEqual([]);
	});

	// Enter in a field submits the form whatever the disabled button says:
	// that path reaches submit and must still send nothing and say nothing.
	it('sends nothing and sets no alert when the form is submitted with a blank idea', async () => {
		const { created } = mount();
		await fireEvent.submit(document.querySelector('form')!);
		await settle();
		expect(created).toEqual([]);
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('keeps the draft and its key when the save fails', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new Error('bad command: no agent "x"'));
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not save the task: bad command: no agent "x"');
		expect(field('Idea').value).toBe('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(api.create.mock.calls.map((c) => c[1])).toEqual(['k1', 'k1']);
	});

	it('opens with a quick-add line\'s draft and lists what the line could not carry', () => {
		const draft: Draft = {
			...emptyDraft(OPTIONS, 'wiki'),
			title: 'Fix it',
			agent: 'gpt-sol',
			effort: 'xhigh',
			cores: 'cores:2',
			memory: 'memory:4',
			manualSteps: true,
			autoMerge: true,
			relations: [{ kind: 'BLOCKED_BY', task: '12', title: 'Add retry' }]
		};
		mount(draft, ['*dooo: no mode or flag "dooo"']);
		// A title the quick-add line carried folds into the one idea field.
		expect(field('Idea').value).toBe('Fix it');
		expect(field<HTMLSelectElement>('Project').value).toBe('wiki');
		expect(field<HTMLSelectElement>('Agent').value).toBe('gpt-sol');
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'xhigh' }).checked).toBe(true);
		expect(field<HTMLSelectElement>('Cores').value).toBe('cores:2');
		expect(field<HTMLSelectElement>('Memory').value).toBe('memory:4');
		// Manual steps after merge is the agent's flag, set on its pull request: the form offers no checkbox for it.
		const flags = screen.getByRole('group', { name: 'Flags' });
		expect(within(flags).getAllByRole('checkbox').map((c) => c.parentElement?.textContent?.trim())).toEqual(['Local', 'Auto merge']);
		// The flag the line set is shown, so it is never sent unseen.
		expect(within(flags).getByRole('note').textContent?.replace(/\s+/g, ' ').trim()).toBe('Manual steps after merge, from *manual-steps. Clear');
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'Auto merge' }).checked).toBe(true);
		expect(within(screen.getByRole('list', { name: 'Blocked by: picked' })).getByText('#12 Add retry')).toBeTruthy();
		const alert = screen.getByRole('alert');
		expect(alert.querySelector('p')?.textContent).toBe("Some of the line's tokens are not in this form:");
		expect(alert.textContent).toContain('*dooo: no mode or flag "dooo"');
	});

	it('sends the manual steps a quick-add line set when it is not cleared', async () => {
		const { created } = mount({ ...emptyDraft(OPTIONS, 'gordon'), description: 'Fix it', manualSteps: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created.map((c) => c.draft.manualSteps)).toEqual([true]);
	});

	it('sends no manual steps once the quick-add line\'s flag is cleared', async () => {
		const { created } = mount({ ...emptyDraft(OPTIONS, 'gordon'), description: 'Fix it', manualSteps: true });
		const flags = screen.getByRole('group', { name: 'Flags' });
		await fireEvent.click(within(flags).getByRole('button', { name: 'Clear' }));
		expect(within(flags).queryByRole('note')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created.map((c) => c.draft.manualSteps)).toEqual([false]);
	});

	it('shows no manual steps note when the draft has none', () => {
		mount();
		expect(within(screen.getByRole('group', { name: 'Flags' })).queryByRole('note')).toBeNull();
	});

	it('picks relations by title or id, each task once, and removes them', async () => {
		const { api, created } = mount();
		await writeIdea('Fix it');
		await fireEvent.input(field('Parent'), { target: { value: 'retry' } });
		await settle();
		const found = within(screen.getByRole('list', { name: 'Parent: matching tasks' })).getAllByRole('button');
		expect(found.map((b) => b.textContent?.replace(/\s+/g, ' ').trim())).toEqual(['#12 Add retry gordon', '#13 Retry the upload gordon']);
		await fireEvent.click(found[0]);
		expect(field('Parent').value).toBe('');
		// A task already related is not offered again, under any relation.
		await fireEvent.input(field('Blocked by'), { target: { value: 'retry' } });
		await settle();
		await fireEvent.keyDown(field('Blocked by'), { key: 'Enter' });
		expect(within(screen.getByRole('list', { name: 'Blocked by: picked' })).getByText('#13 Retry the upload')).toBeTruthy();
		// An id the recent tasks lack is read on its own.
		await fireEvent.input(field('Related'), { target: { value: '#99' } });
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: /#99\s+An old one/ }));
		await fireEvent.input(field('Related'), { target: { value: 'nothing like it' } });
		await settle();
		expect(screen.getByText('No task matches.')).toBeTruthy();
		expect(api.tasks).toHaveBeenCalledTimes(1);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove blocked by #13' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft.relations).toEqual([
			{ kind: 'PARENT', task: '12', title: 'Add retry' },
			{ kind: 'RELATED', task: '99', title: 'An old one' }
		]);
	});

	it('says so when the tasks cannot be read, and reads them again on the next search', async () => {
		const { api } = mount();
		api.tasks.mockRejectedValueOnce(new Error('database unavailable'));
		await fireEvent.input(field('Parent'), { target: { value: 'retry' } });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the tasks: database unavailable');
		await fireEvent.input(field('Parent'), { target: { value: 'retry ' } });
		await settle();
		expect(screen.getByRole('list', { name: 'Parent: matching tasks' })).toBeTruthy();
	});

	it('takes no relation past the API\'s bound', () => {
		const relations = Array.from({ length: MAX_RELATIONS }, (_, i) => ({ kind: 'RELATED' as const, task: String(i + 100), title: 'T' }));
		mount({ ...emptyDraft(OPTIONS, 'gordon'), relations });
		expect(field('Parent').disabled).toBe(true);
		expect(field('Related').getAttribute('placeholder')).toBe('No more relations fit');
	});

	it('says under which key and title the task was stored, and that it is no branch', async () => {
		const { stored } = mount();
		await writeIdea(' Fix it ');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(stored).toEqual([{ key: 'k1', title: 'Fix it', branch: false }]);
	});
});

describe('NewTaskForm key and outcome', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	async function save() {
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
	}

	it('asks before saving in another project after a failure that may have stored the task', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new ApiError('database unavailable'));
		await writeIdea('Fix it');
		await save();
		await choose('Project', 'wiki');
		await save();
		expect(api.create).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('alert').textContent).toContain(
			'The earlier attempt may have been stored in gordon: saving in wiki could create the task twice.'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(api.create).toHaveBeenCalledTimes(1);
		await save();
		await fireEvent.click(screen.getByRole('button', { name: 'Save in wiki anyway' }));
		await settle();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['wiki', 'k2']
		]);
	});

	it('keeps the key when the project comes back to the one it was sent for', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new Error('Gordon is unreachable'));
		await writeIdea('Fix it');
		await save();
		await choose('Project', 'wiki');
		await choose('Project', 'gordon');
		await save();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['gordon', 'k1']
		]);
	});

	it('takes a new key for another project at once after a refusal the API answered', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new ApiError('bad command: no agent "x"', true));
		await writeIdea('Fix it');
		await save();
		await choose('Project', 'wiki');
		await save();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['wiki', 'k2']
		]);
	});

	it('takes a new key for another send kind at once after a refusal the API answered', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new ApiError('bad command: no agent "x"', true));
		await writeIdea('Fix it');
		await save();
		await fireEvent.click(screen.getByRole('button', { name: 'Plan' }));
		await settle();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1], c[2]])).toEqual([
			['gordon', 'k1', false],
			['gordon', 'k2', PLAN_NOW]
		]);
	});

	it('says a stored task was refused, and gives its draft back to save again under a new key', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'refused', unchanged: false, reason: 'unknown-agent' }));
		const { api } = mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(outcome).toHaveBeenCalledWith('gordon', 'k1');
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain('“Fix it” was not created in gordon: refused: unknown-agent.');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Edit it again' }));
		expect(field('Idea').value).toBe('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(api.create.mock.calls.map((c) => c[1])).toEqual(['k1', 'k2']);
	});

	it('says a stored task was created once Gordon created it', async () => {
		vi.useFakeTimers();
		const outcome = vi
			.fn<(project: string, key: string) => Promise<Outcome>>()
			.mockResolvedValueOnce({ state: 'waiting' })
			.mockResolvedValue({ state: 'recorded' });
		mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 2));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon: its first message follows.');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 2));
		expect(outcome).toHaveBeenCalledTimes(2);
	});

	it('collapses the notice of a created task once CREATED_NOTICE_MS passed', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS - 1));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await act(() => vi.advanceTimersByTimeAsync(1));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await act(() => vi.advanceTimersByTimeAsync(0));
		await act(() => vi.advanceTimersByTimeAsync(NOTICE_OUTRO_MS - 1));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await act(() => vi.runOnlyPendingTimersAsync());
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('stops the pending fade when it is unmounted before the notice of a created task clears', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		const { unmount } = mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		const pending = vi.getTimerCount();
		unmount();
		expect(vi.getTimerCount()).toBe(pending - 1);
	});

	it('keeps the notice of the next task when the one before it fades', async () => {
		vi.useFakeTimers();
		const outcome = vi
			.fn<(project: string, key: string) => Promise<Outcome>>()
			.mockImplementation(async (_project, key) => (key === 'k1' ? { state: 'recorded' } : { state: 'waiting' }));
		mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await writeIdea('Fix that');
		await fireEvent.click(screen.getByRole('button', { name: 'Dispatch' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix that” is on its way to gordon');
	});

	it('keeps the draft the owner edited while it was sent, and says the task that was sent', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'refused', unchanged: false, reason: 'unknown-agent' }));
		const { api } = mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		let release: () => void = () => {};
		api.create.mockImplementationOnce(
			(draft) =>
				new Promise((resolve) => {
					release = () => resolve({ project: draft.project, command: 'create-task', duplicate: false });
				})
		);
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await writeIdea('Fix it now');
		release();
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(field('Idea').value).toBe('Fix it now');
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		await fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Edit it again' }));
		expect(field('Idea').value).toBe('Fix it');
	});
});
