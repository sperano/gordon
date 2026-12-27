import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { Outcome } from './commands';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, MAX_RELATIONS, SEARCH_DEBOUNCE_MS, type Draft } from './newtask';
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

describe('NewTaskForm', () => {
	it('opens at the project\'s defaults, the title focused, and offers no attachment without an upload', () => {
		mount();
		expect(document.activeElement).toBe(field('Title'));
		expect(field<HTMLSelectElement>('Project').value).toBe('gordon');
		expect(field<HTMLSelectElement>('Agent').selectedOptions[0].textContent).toBe('Default (gpt-sol)');
		expect(field<HTMLSelectElement>('Mode').value).toBe('ASK');
		expect([...field<HTMLSelectElement>('Mode').options].map((o) => o.textContent)).toEqual(['ask', 'do', 'ops']);
		expect(screen.queryByLabelText('Ops target')).toBeNull();
		expect([...field<HTMLSelectElement>('Cores').options].map((o) => o.textContent)).toEqual([
			'Default (2 cores)', '1 core', '2 cores', '8 cores'
		]);
		expect([...field<HTMLSelectElement>('Cores').options].map((o) => o.value)).toEqual(['', 'cores:1', 'cores:2', 'cores:8']);
		expect([...field<HTMLSelectElement>('Memory').options].map((o) => o.textContent)).toEqual([
			'Default (16Gi)', '4Gi', '16Gi'
		]);
		expect([...field<HTMLSelectElement>('Memory').options].map((o) => o.value)).toEqual(['', 'memory:4', 'memory:16']);
		expect(field<HTMLSelectElement>('Cores').value).toBe('');
		expect(field<HTMLSelectElement>('Memory').value).toBe('');
		expect(efforts()).toEqual(['Default (high)', 'low', 'medium', 'high', 'xhigh']);
		expect(document.querySelector('input[type="file"]')).toBeNull();
		expect(screen.getByText('Markdown, saved as written: no token is read here.')).toBeTruthy();
	});

	it('follows the project and the agent: modes, efforts and the default\'s name', async () => {
		mount();
		await choose('Agent', 'claude-opus');
		expect(efforts()).toEqual(['Default', 'low', 'medium', 'high', 'xhigh', 'max']);
		await fireEvent.click(screen.getByRole('radio', { name: 'max' }));
		await choose('Agent', 'gpt-sol');
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'Default (high)' }).checked).toBe(true);
		await choose('Agent', 'deepseek');
		expect(efforts()).toEqual([]);
		expect(screen.getByText('deepseek takes no effort setting.')).toBeTruthy();
		await choose('Cores', 'cores:8');
		await choose('Memory', 'memory:16');
		await choose('Project', 'wiki');
		expect([...field<HTMLSelectElement>('Mode').options].map((o) => o.value)).toEqual(['DO']);
		expect(field<HTMLSelectElement>('Mode').value).toBe('DO');
		expect(field<HTMLSelectElement>('Agent').options[0].textContent).toBe('Default (claude-opus)');
		expect(field<HTMLSelectElement>('Cores').value).toBe('');
		expect(field<HTMLSelectElement>('Memory').value).toBe('');
		// wiki configures no default: no choice reads plain Default.
		expect(field<HTMLSelectElement>('Cores').options[0].textContent).toBe('Default');
		expect(field<HTMLSelectElement>('Memory').options[0].textContent).toBe('Default');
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

	it('offers an ops task the project\'s targets, and sends the one picked', async () => {
		const { created } = mount();
		await fireEvent.input(field('Title'), { target: { value: 'Rotate the keys' } });
		await choose('Mode', 'OPS');
		const target = field<HTMLSelectElement>('Ops target');
		expect([...target.options].map((o) => o.textContent)).toEqual(['cluster', 'aws']);
		expect(target.value).toBe('CLUSTER');
		await choose('Ops target', 'AWS');
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft).toMatchObject({ mode: 'OPS', opsTarget: 'AWS' });
		await choose('Mode', 'DO');
		expect(screen.queryByLabelText('Ops target')).toBeNull();
	});

	it('saves for later with typed fields, then starts a new task under a new key', async () => {
		const { created, made } = mount();
		await fireEvent.input(field('Title'), { target: { value: ' Fix it ' } });
		await fireEvent.input(field('Description'), { target: { value: 'See @eric and *this* +that' } });
		await choose('Mode', 'DO');
		await choose('Cores', 'cores:8');
		await choose('Memory', 'memory:16');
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
					title: ' Fix it ',
					description: 'See @eric and *this* +that',
					agent: '',
					mode: 'DO',
					opsTarget: '',
					effort: '',
					cores: 'cores:8',
					memory: 'memory:16',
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
		expect(field('Title').value).toBe('');
		await fireEvent.input(field('Title'), { target: { value: 'Next' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
		await settle();
		expect(created[1]).toMatchObject({ key: 'k2', send: true });
	});

	it('offers the accounts of the chosen agent, resets the choice when the new agent lacks it, and sends it', async () => {
		const { created } = mount();
		expect(screen.queryByLabelText('Account')).toBeNull();
		await choose('Agent', 'claude-opus');
		expect(
			within(field<HTMLSelectElement>('Account')).getAllByRole('option').map((o) => o.textContent)
		).toEqual(['Default (primary)', 'primary', 'secondary']);
		await choose('Account', 'secondary');
		expect(field<HTMLSelectElement>('Account').value).toBe('secondary');
		await choose('Agent', 'deepseek');
		expect(screen.queryByLabelText('Account')).toBeNull();
		await choose('Agent', 'claude-opus');
		expect(field<HTMLSelectElement>('Account').value).toBe('');
		await choose('Account', 'secondary');
		await fireEvent.input(field('Title'), { target: { value: 'Why' } });
		await fireEvent.keyDown(field('Title'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => c.draft.account)).toEqual(['secondary']);
	});

	it('asks now on Ctrl+Enter and saves for later on the form\'s Enter', async () => {
		const { created } = mount();
		await fireEvent.input(field('Title'), { target: { value: 'Why' } });
		await fireEvent.keyDown(field('Title'), { key: 'Enter', ctrlKey: true });
		await settle();
		await fireEvent.input(field('Title'), { target: { value: 'Later' } });
		await fireEvent.submit(screen.getByRole('form', { name: 'New task' }));
		await settle();
		expect(created.map((c) => [c.draft.title, c.send])).toEqual([
			['Why', true],
			['Later', false]
		]);
	});

	it('names the send button and says what it does in the chosen mode', async () => {
		const { created } = mount();
		expect(screen.getByRole('button', { name: 'Ask now' })).toBeTruthy();
		expect(document.querySelector('.actions .muted')?.textContent).toBe(
			"Ask now sends the description (the title without one) to gordon's ask session. Ctrl+Enter does the same. " +
				"Ask first saves a do task and sends its text (the description, else the title) to gordon's ask session, " +
				'which answers it or proposes a plan of subtasks for you to approve.'
		);
		await choose('Mode', 'DO');
		expect(screen.queryByRole('button', { name: 'Ask now' })).toBeNull();
		expect(screen.getByText(/Do now starts gpt-sol on the task\./)).toBeTruthy();
		await fireEvent.input(field('Title'), { target: { value: 'Build' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Do now' }));
		await settle();
		expect(created.map((c) => [c.draft.mode, c.send])).toEqual([['DO', true]]);
	});

	it('sends nothing without a title', async () => {
		const { created } = mount();
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Give the task a title.');
	});

	it('keeps the draft and its key when the save fails', async () => {
		const { api } = mount();
		api.create.mockRejectedValueOnce(new Error('bad command: no agent "x"'));
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not save the task: bad command: no agent "x"');
		expect(field('Title').value).toBe('Fix it');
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
		expect(field('Title').value).toBe('Fix it');
		expect(field<HTMLSelectElement>('Project').value).toBe('wiki');
		expect(field<HTMLSelectElement>('Agent').value).toBe('gpt-sol');
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'xhigh' }).checked).toBe(true);
		expect(field<HTMLSelectElement>('Cores').value).toBe('cores:2');
		expect(field<HTMLSelectElement>('Memory').value).toBe('memory:4');
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'Manual steps after merge' }).checked).toBe(true);
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: 'Auto merge' }).checked).toBe(true);
		expect(within(screen.getByRole('list', { name: 'Blocked by: picked' })).getByText('#12 Add retry')).toBeTruthy();
		expect(screen.getByRole('alert').textContent).toContain('*dooo: no mode or flag "dooo"');
	});

	it('picks relations by title or id, each task once, and removes them', async () => {
		const { api, created } = mount();
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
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
		await fireEvent.input(field('Title'), { target: { value: ' Fix it ' } });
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await save();
		await choose('Project', 'wiki');
		await save();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['wiki', 'k2']
		]);
	});

	it('says a stored task was refused, and gives its draft back to save again under a new key', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'refused', unchanged: false, reason: 'unknown-agent' }));
		const { api } = mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(outcome).toHaveBeenCalledWith('gordon', 'k1');
		await act(() => vi.advanceTimersByTimeAsync(CREATED_NOTICE_MS));
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain('“Fix it” was not created in gordon: refused: unknown-agent.');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Edit it again' }));
		expect(field('Title').value).toBe('Fix it');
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 2));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon: its first message follows.');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS * 2));
		expect(outcome).toHaveBeenCalledTimes(2);
	});

	it('collapses the notice of a created task once CREATED_NOTICE_MS passed', async () => {
		vi.useFakeTimers();
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		mount(emptyDraft(OPTIONS, 'gordon'), [], outcome);
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		expect(screen.getByRole('status').textContent).toContain('“Fix it” was created in gordon');
		await fireEvent.input(field('Title'), { target: { value: 'Fix that' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask now' }));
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
		await fireEvent.input(field('Title'), { target: { value: 'Fix it' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await fireEvent.input(field('Title'), { target: { value: 'Fix it now' } });
		release();
		await act(() => vi.advanceTimersByTimeAsync(0));
		expect(field('Title').value).toBe('Fix it now');
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await act(() => vi.advanceTimersByTimeAsync(CREATE_POLL_MS));
		await fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Edit it again' }));
		expect(field('Title').value).toBe('Fix it');
	});
});
