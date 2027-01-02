// The form's Start at choice and its run settings: what each choice
// sends, when Plan is unavailable, the summary line, and the panel.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, PLAN_NOW, SEARCH_DEBOUNCE_MS } from './newtask';
import {
	applySettings,
	chooseSetting,
	createAt,
	fakeApi,
	keys,
	openSettings,
	OPTIONS,
	pickSegment,
	settingSelect,
	settingsPanel,
	summary
} from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

const DEFAULT_SUMMARY = 'code change · gpt-sol · high · 2 cores · 16Gi';
const SETTINGS_OPEN = 'Apply or cancel the run settings first.';
const PLAN_OPS = 'Plan makes a code task: make it a code change.';
const PLAN_OFFERED = 'The gordon Session drafts a plan you approve.';

function mount(project = 'gordon', options = OPTIONS) {
	const { api, created } = fakeApi();
	render(NewTaskForm, {
		options,
		initial: emptyDraft(options, project),
		create: api.create,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys(),
		oncreated: () => {}
	});
	return { created };
}

async function writeIdea(text: string) {
	await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: text } });
}

function card(name: 'Draft' | 'Plan' | 'Run', description?: string): HTMLInputElement {
	return screen.getByRole<HTMLInputElement>('radio', { name, description });
}

function button(name: string): HTMLButtonElement {
	return screen.getByRole<HTMLButtonElement>('button', { name });
}

describe('NewTaskForm Start at', () => {
	it.each([
		['Draft', 'Create', false],
		['Plan', 'Create & plan', PLAN_NOW],
		['Run', 'Create & run', true]
	] as const)('sends %s through the %s button', async (start, label, send) => {
		const { created } = mount();
		await writeIdea('Fix it');
		await fireEvent.click(screen.getByRole('radio', { name: start }));
		await fireEvent.click(button(label));
		await settle();
		expect(created.map((c) => c.send)).toEqual([send]);
	});

	it.each([
		['Control', 'Draft', { ctrlKey: true }, false],
		['Meta', 'Draft', { metaKey: true }, false],
		['Control', 'Run', { ctrlKey: true }, true]
	] as const)('submits the chosen start on %s+Enter with %s picked', async (_name, start, modifier, send) => {
		const { created } = mount();
		await writeIdea('Fix it');
		await fireEvent.click(card(start));
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ...modifier });
		await settle();
		expect(created.map((c) => c.send)).toEqual([send]);
	});

	it("shows the Draft card's line and the run settings note", () => {
		mount();
		expect(card('Draft', 'Saved to the backlog. Nothing starts.')).toBeTruthy();
		expect(document.querySelector('.heading .muted')?.textContent).toBe("used by Run, or as the plan's defaults");
	});

	it('falls back from Plan to Draft when the new project cannot plan', async () => {
		mount();
		await writeIdea('Fix it');
		expect(card('Plan').checked).toBe(true);
		await fireEvent.change(screen.getByLabelText('Project'), { target: { value: 'wiki' } });
		expect([card('Plan', 'wiki has no chat lane: Plan needs one.').disabled, card('Plan').checked, card('Draft').checked]).toEqual([true, false, true]);
		expect(button('Create').disabled).toBe(false);
	});

	it('keeps a picked Plan, and sends it, when the new project can plan too', async () => {
		const options = [...OPTIONS, { ...OPTIONS[0], project: 'portal' }];
		const { created } = mount('gordon', options);
		await writeIdea('Fix it');
		expect(card('Plan').checked).toBe(true);
		await fireEvent.change(screen.getByLabelText('Project'), { target: { value: 'portal' } });
		expect([card('Plan', 'The portal Session drafts a plan you approve.').checked, card('Draft').checked]).toEqual([true, false]);
		await fireEvent.click(button('Create & plan'));
		await settle();
		expect(created.map((c) => [c.draft.project, c.send])).toEqual([['portal', PLAN_NOW]]);
	});

	it('keeps Draft when the new project can plan', async () => {
		mount('wiki');
		await fireEvent.change(screen.getByLabelText('Project'), { target: { value: 'gordon' } });
		expect([card('Plan').checked, card('Draft').checked]).toEqual([false, true]);
	});

	it('disables Plan, saying why, in a project without an ask lane', () => {
		mount('wiki');
		expect(card('Plan', 'wiki has no chat lane: Plan needs one.').disabled).toBe(true);
	});

	it('disables Plan and its button while the kind is ops, until it is a code change again', async () => {
		mount();
		await writeIdea('Rotate the keys');
		expect(card('Plan', PLAN_OFFERED).disabled).toBe(false);
		await openSettings();
		await pickSegment('Kind', 'ops · cluster');
		await applySettings();
		expect(card('Plan', PLAN_OPS).disabled).toBe(true);
		expect(button('Create & plan').disabled).toBe(true);
		expect(document.querySelector('.action .problem')?.textContent).toBe(PLAN_OPS);
		await openSettings();
		await pickSegment('Kind', 'code change');
		await applySettings();
		expect(card('Plan', PLAN_OFFERED).disabled).toBe(false);
		expect(button('Create & plan').disabled).toBe(false);
		expect(document.querySelector('.action .problem')).toBeNull();
	});
});

describe('NewTaskForm run settings', () => {
	it('summarizes every applied setting, and sends them', async () => {
		const { created } = mount();
		await writeIdea('Rotate the keys');
		expect(summary()).toBe(DEFAULT_SUMMARY);
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		await pickSegment('Effort', 'max');
		await chooseSetting('Cores', 'cores:8');
		await chooseSetting('Memory', 'memory:4');
		await pickSegment('Kind', 'ops · aws');
		await chooseSetting('Account', 'secondary');
		await applySettings();
		expect(summary()).toBe('ops · aws · claude-opus · max · 8 cores · 4Gi · secondary');
		await createAt('draft');
		await settle();
		expect(created.map((c) => c.draft)).toEqual([
			{
				...emptyDraft(OPTIONS, 'gordon'),
				description: 'Rotate the keys',
				agent: 'claude-opus',
				mode: 'OPS',
				opsTarget: 'AWS',
				effort: 'max',
				cores: 'cores:8',
				memory: 'memory:4',
				account: 'secondary'
			}
		]);
	});

	it('leaves the draft unchanged on Cancel', async () => {
		const { created } = mount();
		await writeIdea('Fix it');
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		await chooseSetting('Cores', 'cores:8');
		await pickSegment('Kind', 'ops · aws');
		await fireEvent.click(screen.getByRole('switch', { name: 'Local' }));
		await fireEvent.click(button('Cancel'));
		expect(summary()).toBe(DEFAULT_SUMMARY);
		expect(screen.getByRole<HTMLInputElement>('switch', { name: 'Local' }).checked).toBe(false);
		await createAt('draft');
		await settle();
		expect(created.map((c) => c.draft)).toEqual([{ ...emptyDraft(OPTIONS, 'gordon'), mode: 'DO', description: 'Fix it' }]);
	});

	it('applies the panel\'s Local and Auto merge switches', async () => {
		const { created } = mount();
		await writeIdea('Fix it');
		await openSettings();
		await fireEvent.click(screen.getByRole('switch', { name: 'Local' }));
		await fireEvent.click(screen.getByRole('switch', { name: 'Auto merge' }));
		await applySettings();
		await createAt('draft');
		await settle();
		expect(created.map((c) => [c.draft.local, c.draft.autoMerge])).toEqual([[true, false]]);
	});

	it('disables the primary button, saying why, while the panel is open', async () => {
		const { created } = mount();
		await writeIdea('Fix it');
		await openSettings();
		expect(button('Create & plan').disabled).toBe(true);
		expect(document.querySelector('.action .problem')?.textContent).toBe(SETTINGS_OPEN);
		await fireEvent.click(button('Create & plan'));
		await settle();
		expect(created).toEqual([]);
		await fireEvent.click(button('Cancel'));
		expect(button('Create & plan').disabled).toBe(false);
		expect(screen.queryByText(SETTINGS_OPEN)).toBeNull();
	});

	it('offers the accounts of the agent picked in the panel, resets the choice when the new agent lacks it, and sends it', async () => {
		const { created } = mount();
		const account = () => screen.queryByRole('combobox', { name: /^Account/ });
		await openSettings();
		expect(account()).toBeNull();
		await chooseSetting('Agent', 'claude-opus');
		expect([...settingSelect('Account').options].map((o) => o.textContent)).toEqual(['primary', 'secondary']);
		await chooseSetting('Account', 'secondary');
		await chooseSetting('Agent', 'deepseek');
		expect(account()).toBeNull();
		await applySettings();
		// deepseek's runner lists no account: the choice is not kept.
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		expect(settingSelect('Account').value).toBe('');
		await chooseSetting('Account', 'secondary');
		await applySettings();
		await writeIdea('Why');
		await createAt('draft');
		await settle();
		expect(created.map((c) => [c.draft.agent, c.draft.account])).toEqual([['claude-opus', 'secondary']]);
	});

	it('sends nothing on Ctrl+Enter while the panel is open', async () => {
		const { created } = mount();
		await writeIdea('Fix it');
		await openSettings();
		await chooseSetting('Agent', 'claude-opus');
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		await applySettings();
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => [c.draft.agent, c.send])).toEqual([['claude-opus', 'plan-now']]);
	});

	it('starts the next draft as a code task where the project\'s default mode is chat', async () => {
		const { created } = mount();
		await writeIdea('First');
		await createAt('draft');
		await settle();
		expect(summary()).toBe(DEFAULT_SUMMARY);
		await writeIdea('Second');
		await createAt('run');
		await settle();
		expect(created.map((c) => [c.draft.description, c.draft.mode, c.send])).toEqual([
			['First', 'DO', false],
			['Second', 'DO', true]
		]);
	});

	it('closes the panel when the project changes', async () => {
		mount();
		await openSettings();
		expect(settingsPanel()).toBeTruthy();
		await fireEvent.change(screen.getByLabelText('Project'), { target: { value: 'wiki' } });
		expect(screen.queryByRole('group', { name: 'Change run settings' })).toBeNull();
	});
});
