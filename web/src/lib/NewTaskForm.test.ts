import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { Outcome } from './commands';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, MAX_RELATIONS, PLAN_NOW, SEARCH_DEBOUNCE_MS, type Draft } from './newtask';
import { CREATE_POLL_MS, CREATED_NOTICE_MS } from './newtaskoutcome';
import {
	applySettings,
	chooseSetting,
	createAt,
	fakeApi,
	keys,
	openSettings,
	OPTIONS,
	pickSegment,
	segments,
	settingSelect,
	summary
} from './newtask.fixture';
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

function optionsOf(name: 'Agent' | 'Cores' | 'Memory' | 'Account'): (string | null)[] {
	return [...settingSelect(name).options].map((o) => o.textContent);
}

function efforts(): string[] {
	return segments('Effort').map(([label]) => label);
}

async function chooseProject(value: string) {
	await fireEvent.change(field<HTMLSelectElement>('Project'), { target: { value } });
}

/** Picks kind in the run settings panel and applies it. */
async function applyKind(kind: string) {
	await openSettings();
	await pickSegment('Kind', kind);
	await applySettings();
}

/** Writes idea, the form's sole input (no separate title). */
async function writeIdea(text: string) {
	await fireEvent.input(field<HTMLTextAreaElement>('Idea'), { target: { value: text } });
}

describe('NewTaskForm', () => {
	it('opens at the project\'s defaults, the idea focused, and offers no attachment without an upload', async () => {
		mount();
		expect(document.activeElement).toBe(field('Idea'));
		expect(field<HTMLSelectElement>('Project').value).toBe('gordon');
		// No mode to pick: Start at and the kind decide it, a code task by default.
		expect(screen.queryByLabelText('Mode')).toBeNull();
		expect(document.querySelector('input[type="file"]')).toBeNull();
		expect(screen.getByText(/^One idea, no separate title/)).toBeTruthy();
		await openSettings();
		expect(segments('Kind')).toEqual([
			['code change', true],
			['ops · cluster', false],
			['ops · aws', false]
		]);
		expect(settingSelect('Agent').selectedOptions[0].textContent).toBe('default agent');
		expect(optionsOf('Agent')).toEqual(['default agent', 'claude-opus', 'deepseek', 'gpt-sol']);
		expect(optionsOf('Cores')).toEqual(['2 cores', '1 core', '8 cores']);
		expect([...settingSelect('Cores').options].map((o) => o.value)).toEqual(['', 'cores:1', 'cores:8']);
		expect(optionsOf('Memory')).toEqual(['16Gi', '4Gi']);
		expect([...settingSelect('Memory').options].map((o) => o.value)).toEqual(['', 'memory:4']);
		expect(settingSelect('Cores').value).toBe('');
		expect(settingSelect('Memory').value).toBe('');
		expect(segments('Effort')).toEqual([
			['default', true],
			['low', false],
			['medium', false],
			['high', false],
			['xhigh', false]
		]);
	});

	it('shows the resolved defaults on the run settings summary, and what is applied', async () => {
		mount();
		expect(summary()).toBe('code change · gpt-sol · high · 2 cores · 16Gi');
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		await chooseSetting('Cores', 'cores:8');
		await applySettings();
		expect(summary()).toBe('code change · claude-opus · default effort · 8 cores · 16Gi · primary');
		await applyKind('ops · aws');
		expect(summary()).toBe('ops · aws · claude-opus · default effort · 8 cores · 16Gi · primary');
	});

	it('follows the project and the agent: kinds, efforts and choices', async () => {
		mount();
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		expect(efforts()).toEqual(['default', 'low', 'medium', 'high', 'xhigh', 'max']);
		await pickSegment('Effort', 'max');
		// An effort the next agent does not take goes back to its default.
		await chooseSetting('Agent', 'gpt-sol');
		expect(segments('Effort').filter(([, checked]) => checked)).toEqual([['default', true]]);
		await chooseSetting('Agent', 'deepseek');
		expect(efforts()).toEqual(['default']);
		await chooseSetting('Cores', 'cores:8');
		await chooseSetting('Memory', 'memory:4');
		await applySettings();
		expect(summary()).toBe('code change · deepseek · 8 cores · 4Gi');
		await chooseProject('wiki');
		// wiki lacks cores:8 but lists memory:4, which stays chosen.
		expect(summary()).toBe('code change · deepseek · default cores · 4Gi');
		await openSettings();
		expect(segments('Kind')).toEqual([['code change', true]]);
		expect(settingSelect('Cores').value).toBe('');
		expect(settingSelect('Memory').value).toBe('memory:4');
		// wiki configures no default: no choice reads plain default.
		expect(optionsOf('Cores')).toEqual(['default', '2 cores']);
		expect(optionsOf('Memory')[0]).toBe('default');
		await chooseSetting('Agent', 'claude-opus');
		await applySettings();
		// wiki's default agent, claude-opus, takes no default effort.
		expect(summary()).toBe('code change · claude-opus · default effort · default cores · 4Gi · primary');
	});

	it('reads no agent plainly where the project has no default agent', async () => {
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
		expect(summary()).toBe('code change · the default agent · 2 cores · 16Gi');
		expect(screen.getByRole('radio', { name: 'Run', description: 'the default agent starts now. Settings below.' })).toBeTruthy();
		await openSettings();
		expect(settingSelect('Agent').selectedOptions[0].textContent).toBe('default agent');
		expect(optionsOf('Agent')).toEqual(['default agent', 'claude-opus', 'deepseek', 'gpt-sol']);
	});

	it('opens a draft naming the defaults explicitly at none, and saves none', async () => {
		const initial: Draft = {
			...emptyDraft(OPTIONS, 'gordon'), agent: 'gpt-sol', effort: 'high', cores: 'cores:2', memory: 'memory:16'
		};
		const { created } = mount(initial);
		expect(summary()).toBe('code change · gpt-sol · high · 2 cores · 16Gi');
		await openSettings();
		expect(settingSelect('Agent').value).toBe('');
		expect(settingSelect('Cores').selectedOptions[0].textContent).toBe('2 cores');
		expect(settingSelect('Memory').selectedOptions[0].textContent).toBe('16Gi');
		expect(segments('Effort').filter(([, checked]) => checked)).toEqual([['default', true]]);
		await applySettings();
		await writeIdea('Pinned');
		await createAt('draft');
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
		const autoMerge = () => screen.getByRole<HTMLInputElement>('switch', { name: 'Auto merge' }).checked;
		expect(autoMerge()).toBe(true);
		await chooseProject('wiki');
		expect(autoMerge()).toBe(false);
		await chooseProject('gordon');
		expect(autoMerge()).toBe(true);
	});

	it('makes an ops task of the kind applied, and a code task again once code change is applied', async () => {
		const { created } = mount();
		await writeIdea('Rotate the keys');
		await applyKind('ops · aws');
		await createAt('draft');
		await settle();
		expect(created[0].draft).toMatchObject({ mode: 'OPS', opsTarget: 'AWS' });
		await writeIdea('Rotate the certs');
		await applyKind('ops · cluster');
		await createAt('run');
		await settle();
		expect(created[1]).toMatchObject({ send: true, draft: { mode: 'OPS', opsTarget: 'CLUSTER' } });
		await writeIdea('Fix the parser');
		await applyKind('code change');
		await createAt('draft');
		await settle();
		expect(created[2]).toMatchObject({ send: false, draft: { mode: 'DO', opsTarget: '' } });
	});

	it('makes a code task where the project\'s default mode is chat, and offers no chat button', async () => {
		const { created } = mount();
		expect(OPTIONS[0]).toMatchObject({ project: 'gordon', defaultMode: 'ASK' });
		expect(screen.queryByRole('button', { name: /chat/i })).toBeNull();
		await writeIdea('Fix it');
		await createAt('run');
		await settle();
		expect(created.map((c) => [c.draft.mode, c.send])).toEqual([['DO', true]]);
	});

	it('opens a chat draft from the quick-add line as a code task', async () => {
		mount({ ...emptyDraft(OPTIONS, 'gordon'), title: 'Why', mode: 'ASK' });
		expect(summary()).toBe('code change · gpt-sol · high · 2 cores · 16Gi');
		await openSettings();
		expect(segments('Kind').filter(([, checked]) => checked)).toEqual([['code change', true]]);
	});

	it('saves a draft with typed fields, then starts a new task under a new key', async () => {
		const { created, made } = mount();
		await writeIdea(' Fix it \nSee @eric and *this* +that');
		await openSettings();
		await chooseSetting('Cores', 'cores:8');
		await chooseSetting('Memory', 'memory:4');
		await applySettings();
		await fireEvent.click(screen.getByRole('switch', { name: 'Local' }));
		expect(screen.getByRole<HTMLInputElement>('switch', { name: 'Auto merge' }).checked).toBe(true);
		await fireEvent.click(screen.getByRole('switch', { name: 'Auto merge' }));
		await createAt('draft');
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
		await createAt('run');
		await settle();
		expect(created[1]).toMatchObject({ key: 'k2', send: true });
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

	it('offers Start at Draft, Plan and Run with one primary button, and says which agent Run starts', async () => {
		const { created } = mount();
		const cards = within(screen.getByRole('group', { name: 'Start at' })).getAllByRole('radio');
		expect(cards.map((c) => c.getAttribute('aria-label'))).toEqual(['Draft', 'Plan', 'Run']);
		expect([...document.querySelectorAll('.actions button')].map((b) => b.textContent?.trim())).toEqual(['Create & plan']);
		expect(screen.getByRole('radio', { name: 'Run', description: 'gpt-sol starts now. Settings below.' })).toBeTruthy();
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		await applySettings();
		expect(screen.getByRole('radio', { name: 'Run', description: 'claude-opus starts now. Settings below.' })).toBeTruthy();
		await writeIdea('Build');
		await createAt('run');
		await settle();
		expect(created.map((c) => [c.draft.mode, c.send])).toEqual([['DO', true]]);
	});

	it('derives the title from the idea\'s first non-blank line', async () => {
		const { created } = mount();
		await writeIdea('\n  Rotate the keys  \nand check the logs');
		expect(screen.getByText('One idea, no separate title: its provisional title is "Rotate the keys", the first non-blank line.', { exact: false })).toBeTruthy();
		await createAt('draft');
		await settle();
		expect(created[0].draft.title).toBe('');
		expect(screen.getByRole('status').textContent).toContain('“Rotate the keys” is on its way to gordon');
	});

	it('disables the primary button for every start, saying nothing beside it, while the idea is blank', async () => {
		mount();
		for (const [start, label] of [['Draft', 'Create'], ['Plan', 'Create & plan'], ['Run', 'Create & run']]) {
			await fireEvent.click(screen.getByRole('radio', { name: start }));
			expect(screen.getByRole<HTMLButtonElement>('button', { name: label }).disabled).toBe(true);
			expect(screen.queryByText('Write the idea.')).toBeNull();
			expect(document.querySelectorAll('.action .problem')).toHaveLength(0);
		}
	});

	it('says Draft needs no agent, unlike Plan and Run', async () => {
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
		const problems = () => [...document.querySelectorAll('.action .problem')].map((p) => p.textContent);
		for (const [start, label, disabled, said] of [
			['Draft', 'Create', false, []],
			['Plan', 'Create & plan', true, ['gordon has no default agent: pick one.']],
			['Run', 'Create & run', true, ['gordon has no default agent: pick one.']]
		] as const) {
			await fireEvent.click(screen.getByRole('radio', { name: start }));
			expect(screen.getByRole<HTMLButtonElement>('button', { name: label }).disabled).toBe(disabled);
			expect(problems()).toEqual(said);
		}
	});

	// The disabled button never reaches submit; the Ctrl+Enter path, which
	// does, is pinned in NewTaskFormPlanNow.test.ts.
	it('sends nothing without an idea: its primary button is disabled', async () => {
		const { created } = mount();
		await fireEvent.click(screen.getByRole('radio', { name: 'Run' }));
		const send = screen.getByRole<HTMLButtonElement>('button', { name: 'Create & run' });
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
		await createAt('draft');
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not save the task: bad command: no agent "x"');
		expect(field('Idea').value).toBe('Fix it');
		await createAt('draft');
		await settle();
		expect(api.create.mock.calls.map((c) => c[1])).toEqual(['k1', 'k1']);
	});

	it('opens with a quick-add line\'s draft and lists what the line could not carry', async () => {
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
		expect(summary()).toBe('code change · gpt-sol · xhigh · 2 cores · 4Gi');
		// Manual steps after merge is the agent's flag, set on its pull request: the form offers no switch for it.
		const settings = screen.getByRole('region', { name: 'Run settings' });
		expect(within(settings).getAllByRole('switch').map((c) => c.parentElement?.textContent?.trim())).toEqual(['Auto merge', 'Local']);
		expect(within(settings).queryByRole('checkbox')).toBeNull();
		// The flag the line set is shown, so it is never sent unseen.
		expect(within(settings).getByRole('note').textContent?.replace(/\s+/g, ' ').trim()).toBe('Manual steps after merge, from *manual-steps. Clear');
		expect(screen.getByRole<HTMLInputElement>('switch', { name: 'Auto merge' }).checked).toBe(true);
		await openSettings();
		expect(settingSelect('Agent').value).toBe('gpt-sol');
		expect(segments('Effort').filter(([, checked]) => checked)).toEqual([['xhigh', true]]);
		expect(settingSelect('Cores').value).toBe('cores:2');
		expect(settingSelect('Memory').value).toBe('memory:4');
		expect(within(screen.getByRole('list', { name: 'Blocked by: picked' })).getByText('#12 Add retry')).toBeTruthy();
		const alert = screen.getByRole('alert');
		expect(alert.querySelector('p')?.textContent).toBe("Some of the line's tokens are not in this form:");
		expect(alert.textContent).toContain('*dooo: no mode or flag "dooo"');
	});

	it('sends the manual steps a quick-add line set when it is not cleared', async () => {
		const { created } = mount({ ...emptyDraft(OPTIONS, 'gordon'), description: 'Fix it', manualSteps: true });
		await createAt('draft');
		await settle();
		expect(created.map((c) => c.draft.manualSteps)).toEqual([true]);
	});

	it('sends no manual steps once the quick-add line\'s flag is cleared', async () => {
		const { created } = mount({ ...emptyDraft(OPTIONS, 'gordon'), description: 'Fix it', manualSteps: true });
		const settings = screen.getByRole('region', { name: 'Run settings' });
		await fireEvent.click(within(settings).getByRole('button', { name: 'Clear' }));
		expect(within(settings).queryByRole('note')).toBeNull();
		await createAt('draft');
		await settle();
		expect(created.map((c) => c.draft.manualSteps)).toEqual([false]);
	});

	it('shows no manual steps note when the draft has none', () => {
		mount();
		expect(within(screen.getByRole('region', { name: 'Run settings' })).queryByRole('note')).toBeNull();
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
		await createAt('draft');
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
		await createAt('draft');
		await settle();
		expect(stored).toEqual([{ key: 'k1', title: 'Fix it', branch: false }]);
	});
});

describe('NewTaskForm key and outcome', () => {
	afterEach(() => {
		vi.useRealTimers();
	});

	async function save() {
		await createAt('draft');
		await settle();
	}

	it('asks before saving in another project after a failure that may have stored the task', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new ApiError('database unavailable'));
		await writeIdea('Fix it');
		await save();
		await chooseProject('wiki');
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
		await chooseProject('wiki');
		await chooseProject('gordon');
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
		await chooseProject('wiki');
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
		await createAt('plan');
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
		await createAt('draft');
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(outcome).toHaveBeenCalledWith('gordon', 'k1');
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain('“Fix it” was not created in gordon: refused: unknown-agent.');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Edit it again' }));
		expect(field('Idea').value).toBe('Fix it');
		await createAt('draft');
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
		await createAt('run');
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
		await createAt('run');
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
		await createAt('run');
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
		await createAt('run');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await writeIdea('Fix that');
		await createAt('run');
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
		await createAt('draft');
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
