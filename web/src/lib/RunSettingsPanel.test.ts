import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import RunSettingsPanel from './RunSettingsPanel.svelte';
import { kindOptions, type RunSettings, type RunSettingsOptions } from './runsettings';

const EFFORTS: Record<string, string[]> = { 'claude-opus': ['low', 'medium', 'high'], 'claude-sonnet': ['low'], '': ['medium'] };

function options(over: Partial<RunSettingsOptions> = {}): RunSettingsOptions {
	return {
		kinds: kindOptions(['CLUSTER']),
		agents: ['claude-opus', 'claude-sonnet'],
		efforts: (agent) => EFFORTS[agent] ?? [],
		cores: [
			{ name: 'small', cores: 2, default: true },
			{ name: 'large', cores: 8, default: false }
		],
		memory: [
			{ name: 'm4', memory: '4Gi', default: true },
			{ name: 'm16', memory: '16Gi', default: false }
		],
		accounts: [
			{ name: 'personal', default: true },
			{ name: 'team', default: false }
		],
		locked: {},
		...over
	};
}

const INITIAL: RunSettings = {
	kind: 'DO',
	agent: 'claude-opus',
	effort: 'high',
	cores: '',
	memory: '',
	account: '',
	local: false,
	autoMerge: false
};

function setup(
	over: { options?: Partial<RunSettingsOptions>; initial?: Partial<RunSettings>; cancel?: boolean; busy?: boolean; note?: string; embedded?: boolean } = {}
) {
	const onsubmit = vi.fn();
	const oncancel = vi.fn();
	render(RunSettingsPanel, {
		title: 'Run settings',
		options: options(over.options),
		initial: { ...INITIAL, ...over.initial },
		submitLabel: 'Start',
		note: over.note,
		busy: over.busy ?? false,
		embedded: over.embedded,
		onsubmit,
		...(over.cancel === false ? {} : { oncancel })
	});
	const role = over.embedded ? 'group' : 'form';
	return { onsubmit, oncancel, form: screen.getByRole(role, { name: 'Run settings' }) };
}

function radios(group: string) {
	return within(screen.getByRole('radiogroup', { name: group }))
		.getAllByRole('radio')
		.map((r) => [r.textContent, r.getAttribute('aria-checked')]);
}

function effortOptions() {
	const select = combo('Effort');
	return [...select.options].map((o) => [o.value, o.textContent, o.selected]);
}

function combo(name: string) {
	return screen.getByRole('combobox', { name: new RegExp(`^${name}`) }) as HTMLSelectElement;
}

describe('RunSettingsPanel', () => {
	it('shows the settings it starts from, each kind a segment and each effort an option', () => {
		setup({ note: 'Applies from the next run.' });
		expect(screen.getByText('Applies from the next run.')).toBeTruthy();
		expect(radios('Kind')).toEqual([
			['code change', 'true'],
			['ops · cluster', 'false']
		]);
		expect(effortOptions()).toEqual([
			['', 'default', false],
			['low', 'low', false],
			['medium', 'medium', false],
			['high', 'high', true]
		]);
		expect(combo('Agent').value).toBe('claude-opus');
		expect([...combo('Agent').options].map((o) => o.textContent)).toEqual(['claude-opus', 'claude-sonnet']);
		expect([...combo('Cores').options].map((o) => [o.value, o.textContent])).toEqual([
			['', '2 cores'],
			['large', '8 cores']
		]);
		expect([...combo('Memory').options].map((o) => [o.value, o.textContent])).toEqual([
			['', '4Gi'],
			['m16', '16Gi']
		]);
		expect([...combo('Account').options].map((o) => [o.value, o.textContent])).toEqual([
			['', 'personal'],
			['team', 'team']
		]);
		expect((screen.getByRole('switch', { name: /^Local/ }) as HTMLInputElement).checked).toBe(false);
		expect((screen.getByRole('switch', { name: /^Auto merge/ }) as HTMLInputElement).checked).toBe(false);
	});

	it('hands the whole edited settings to its submit', async () => {
		const { onsubmit } = setup();
		await fireEvent.click(screen.getByRole('radio', { name: 'ops · cluster' }));
		await fireEvent.change(combo('Effort'), { target: { value: 'medium' } });
		await fireEvent.change(combo('Cores'), { target: { value: 'large' } });
		await fireEvent.change(combo('Memory'), { target: { value: 'm16' } });
		await fireEvent.change(combo('Account'), { target: { value: 'team' } });
		await fireEvent.click(screen.getByRole('switch', { name: /^Local/ }));
		await fireEvent.click(screen.getByRole('switch', { name: /^Auto merge/ }));
		expect(radios('Kind').map((r) => r[1])).toEqual(['false', 'true']);
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith({
			kind: 'OPS:CLUSTER',
			agent: 'claude-opus',
			effort: 'medium',
			cores: 'large',
			memory: 'm16',
			account: 'team',
			local: true,
			autoMerge: true
		});
	});

	it('submits an empty effort after the default option is picked again', async () => {
		const { onsubmit } = setup();
		await fireEvent.change(combo('Effort'), { target: { value: 'medium' } });
		await fireEvent.change(combo('Effort'), { target: { value: '' } });
		expect(combo('Effort').value).toBe('');
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith(expect.objectContaining({ effort: '' }));
	});

	it('submits the settings unchanged when nothing was edited', async () => {
		const { onsubmit } = setup({ initial: { cores: 'small', autoMerge: true } });
		expect(combo('Cores').value).toBe('');
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith({ ...INITIAL, cores: 'small', autoMerge: true });
	});

	it("resets an effort the new agent does not take, and keeps one it does", async () => {
		const { onsubmit } = setup();
		await fireEvent.change(combo('Agent'), { target: { value: 'claude-sonnet' } });
		expect(effortOptions()).toEqual([
			['', 'default', true],
			['low', 'low', false]
		]);
		await fireEvent.change(combo('Effort'), { target: { value: 'low' } });
		await fireEvent.change(combo('Agent'), { target: { value: 'claude-opus' } });
		expect(effortOptions().find((o) => o[2])).toEqual(['low', 'low', true]);
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith({ ...INITIAL, agent: 'claude-opus', effort: 'low' });
	});

	it("lists the task's own effort when its agent does not", () => {
		setup({ initial: { effort: 'max' } });
		expect(effortOptions()).toEqual([
			['', 'default', false],
			['max', 'max', true],
			['low', 'low', false],
			['medium', 'medium', false],
			['high', 'high', false]
		]);
	});

	it('names the default agent, and lists an agent no longer configured', () => {
		setup({ initial: { agent: '', effort: '' } });
		expect([...combo('Agent').options].map((o) => [o.value, o.textContent])).toEqual([
			['', 'default agent'],
			['claude-opus', 'claude-opus'],
			['claude-sonnet', 'claude-sonnet']
		]);
		expect(effortOptions()).toEqual([
			['', 'default', true],
			['medium', 'medium', false]
		]);
	});

	it('lists an agent no longer configured first', () => {
		setup({ initial: { agent: 'gpt-old', effort: '' } });
		expect([...combo('Agent').options].map((o) => o.value)).toEqual(['gpt-old', 'claude-opus', 'claude-sonnet']);
	});

	it('keeps the default agent offered once another is picked, so the pick can go back to it', async () => {
		const { onsubmit } = setup({ initial: { agent: '', effort: '' } });
		await fireEvent.change(combo('Agent'), { target: { value: 'claude-sonnet' } });
		expect([...combo('Agent').options].map((o) => o.value)).toEqual(['', 'claude-opus', 'claude-sonnet']);
		await fireEvent.change(combo('Agent'), { target: { value: '' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith({ ...INITIAL, agent: '', effort: '' });
	});

	it("keeps the task's unconfigured agent offered once another is picked", async () => {
		setup({ initial: { agent: 'gpt-old', effort: '' } });
		await fireEvent.change(combo('Agent'), { target: { value: 'claude-opus' } });
		expect([...combo('Agent').options].map((o) => o.value)).toEqual(['gpt-old', 'claude-opus', 'claude-sonnet']);
	});

	it("shows a kind none of the options names as the task's", () => {
		setup({ initial: { kind: 'ASK' } });
		expect(radios('Kind')).toEqual([
			['code change', 'false'],
			['ops · cluster', 'false'],
			['ask', 'true']
		]);
	});

	it('shows a locked field read-only, with its reason', async () => {
		const reason = 'Set when the task is created.';
		const { onsubmit } = setup({ options: { locked: { effort: reason, local: reason, agent: 'Fixed while live.', kind: 'Kind fixed.' } } });
		expect(combo('Effort').disabled).toBe(true);
		const kinds = within(screen.getByRole('radiogroup', { name: 'Kind' })).getAllByRole('radio') as HTMLButtonElement[];
		expect(kinds.every((b) => b.disabled)).toBe(true);
		expect(screen.getAllByText(reason)).toHaveLength(2);
		expect(screen.getByText('Fixed while live.')).toBeTruthy();
		expect(screen.getByText('Kind fixed.')).toBeTruthy();
		expect(combo('Agent').disabled).toBe(true);
		expect((screen.getByRole('switch', { name: /^Local/ }) as HTMLInputElement).disabled).toBe(true);
		expect((screen.getByRole('switch', { name: /^Auto merge/ }) as HTMLInputElement).disabled).toBe(false);
		expect(combo('Cores').disabled).toBe(false);
		await fireEvent.click(screen.getByRole('button', { name: 'Start' }));
		expect(onsubmit).toHaveBeenCalledWith(INITIAL);
	});

	it('locks cores, memory, account and auto merge when its host says so', () => {
		setup({ options: { locked: { cores: 'a', memory: 'b', account: 'c', autoMerge: 'd' } } });
		expect(combo('Cores').disabled).toBe(true);
		expect(combo('Memory').disabled).toBe(true);
		expect(combo('Account').disabled).toBe(true);
		expect((screen.getByRole('switch', { name: /^Auto merge/ }) as HTMLInputElement).disabled).toBe(true);
		expect(screen.getByText('d')).toBeTruthy();
	});

	it('shows no cores, memory or account select when none is configured', () => {
		setup({ options: { cores: [], memory: [], accounts: [] } });
		expect(screen.getAllByRole('combobox').map((c) => c.closest('label')?.querySelector('.name')?.textContent)).toEqual(['Agent', 'Effort']);
	});

	it('cancels without sending, and offers no Cancel without its handler', async () => {
		const { oncancel, onsubmit } = setup();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(oncancel).toHaveBeenCalledTimes(1);
		expect(onsubmit).not.toHaveBeenCalled();
	});

	it('offers no Cancel without its handler, and waits while busy', () => {
		setup({ cancel: false, busy: true });
		expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
		expect((screen.getByRole('button', { name: 'Start' }) as HTMLButtonElement).disabled).toBe(true);
	});

	it('offers the accounts of the agent picked when they follow it', async () => {
		const accountsFor = (agent: string) => (agent === 'claude-sonnet' ? [{ name: 'team', default: true }] : []);
		setup({ options: { accountsFor } });
		expect(screen.queryByRole('combobox', { name: 'Account' })).toBeNull();
		await fireEvent.change(screen.getByRole('combobox', { name: 'Agent' }), { target: { value: 'claude-sonnet' } });
		expect([...screen.getByRole<HTMLSelectElement>('combobox', { name: 'Account' }).options].map((o) => o.textContent)).toEqual(['team']);
	});

	it.each([
		['keeps an account the new agent lists', 'team', 'team'],
		['drops an account the new agent does not list', 'personal', '']
	])('%s', async (_name, account, kept) => {
		const team = { name: 'team', default: false };
		const accountsFor = (agent: string) => [{ name: agent === 'claude-sonnet' ? 'other' : 'personal', default: true }, team];
		const { onsubmit, form } = setup({ options: { accountsFor }, initial: { account } });
		await fireEvent.change(screen.getByRole('combobox', { name: 'Agent' }), { target: { value: 'claude-sonnet' } });
		expect(screen.getByRole<HTMLSelectElement>('combobox', { name: 'Account' }).value).toBe(kept);
		await fireEvent.submit(form);
		expect(onsubmit.mock.calls.map(([s]) => s.account)).toEqual([kept]);
	});

	it('embedded, is a group whose confirm button submits no form of its own', async () => {
		const outer = vi.fn((e: Event) => e.preventDefault());
		document.addEventListener('submit', outer);
		const { onsubmit, form } = setup({ embedded: true });
		expect(form.tagName).toBe('DIV');
		expect(document.querySelector('form')).toBeNull();
		const apply = screen.getByRole<HTMLButtonElement>('button', { name: 'Start' });
		expect(apply.type).toBe('button');
		await fireEvent.click(apply);
		document.removeEventListener('submit', outer);
		expect(onsubmit.mock.calls).toEqual([[INITIAL]]);
		expect(outer).not.toHaveBeenCalled();
	});
});
