<script lang="ts">
	// A run's settings, confirmed inline before a start (the task page's
	// Skip to Run and Run without the plan) or saved for the next run (the
	// task page's Edit next run): the kind as a
	// segmented control, the agent, the effort, cores, memory,
	// account, and Local and Auto merge as toggles. It edits a copy of
	// initial and hands the whole of it to onsubmit; the host sends what
	// changed (runsettings.ts changedFields). A field its host cannot
	// change (options.locked) shows read-only with the reason.
	import { untrack } from 'svelte';
	import { accountChoiceLabel, asChoice, choiceOptions, coresValue, noAccountLabel, noCoresLabel, noMemoryLabel } from './resources';
	import type { RunSettingField, RunSettings, RunSettingsOptions } from './runsettings';

	interface Props {
		/** The panel's name, its region's label. */
		title: string;
		options: RunSettingsOptions;
		initial: RunSettings;
		/** The confirm button: Start, or Save for the next run. */
		submitLabel: string;
		/** A line under the title (what the settings apply to); none by default. */
		note?: string;
		/** While the host sends: the buttons wait. */
		busy?: boolean;
		onsubmit: (settings: RunSettings) => void;
		/** Closes the panel without sending; without it there is no Cancel. */
		oncancel?: () => void;
		/** Inside its host's own form (the new-task dialog): a group, not a form of its own, whose
		 * confirm button is no submit button, so it never submits the host's form. */
		embedded?: boolean;
	}

	let { title, options, initial, submitLabel, note, busy = false, onsubmit, oncancel, embedded = false }: Props = $props();

	/** How the agent select names the project's default agent. */
	const DEFAULT_AGENT = 'default agent';
	/** How the effort control names the agent's own effort. */
	const DEFAULT_EFFORT = 'default';

	let settings = $state<RunSettings>(untrack(() => ({ ...initial })));

	const efforts = $derived(options.efforts(settings.agent));
	/** The effort choices: the agent's own, the agent's efforts, and the task's when the agent does not list it. */
	const effortItems = $derived([
		{ value: '', label: DEFAULT_EFFORT },
		...(settings.effort !== '' && !efforts.includes(settings.effort) ? [settings.effort, ...efforts] : efforts).map((e) => ({
			value: e,
			label: e
		}))
	]);
	const coreOptions = $derived(choiceOptions(options.cores, noCoresLabel(options.cores), coresValue));
	const memoryOptions = $derived(choiceOptions(options.memory, noMemoryLabel(options.memory), (m) => m.memory));
	const accounts = $derived(options.accountsFor ? options.accountsFor(settings.agent) : options.accounts);
	const accountOptions = $derived(choiceOptions(accounts, noAccountLabel(accounts), (c) => c.name));
	/** The kinds: the configured ones, and the task's own when none of them is (an ask task's). */
	const kinds = $derived(
		options.kinds.some((k) => k.value === settings.kind)
			? options.kinds
			: [...options.kinds, { value: settings.kind, label: settings.kind.toLowerCase() }]
	);
	/** The agents: the configured ones, after the task's own and the one picked when they are not. */
	const agents = $derived([
		...new Set([initial.agent, settings.agent].filter((a) => a !== '' && !options.agents.includes(a))),
		...options.agents
	]);
	/** The project's default agent stays offered while it is the task's or the one picked, so a pick can go back to it. */
	const offersDefaultAgent = $derived(initial.agent === '' || settings.agent === '');

	function locked(field: RunSettingField): string | undefined {
		return options.locked[field];
	}

	/** Picks agent, dropping an effort it does not take and, when the accounts follow the agent, an
	 * account its runner does not list. */
	function setAgent(agent: string) {
		const next = options.efforts(agent);
		const listed = !options.accountsFor || options.accountsFor(agent).some((c) => c.name === settings.account);
		settings = {
			...settings,
			agent,
			effort: next.includes(settings.effort) ? settings.effort : '',
			account: listed ? settings.account : ''
		};
	}

	function submit(e: Event) {
		e.preventDefault();
		onsubmit({ ...settings });
	}
</script>

{#snippet segmented(label: string, field: 'kind', items: { value: string; label: string }[])}
	<div class="field">
		<span class="name" aria-hidden="true">{label}</span>
		<div class="segments" role="radiogroup" aria-label={label}>
			{#each items as item (item.value)}
				<button
					type="button"
					role="radio"
					aria-checked={settings[field] === item.value}
					class:selected={settings[field] === item.value}
					disabled={!!locked(field)}
					onclick={() => (settings = { ...settings, [field]: item.value })}
					>{item.label}</button
				>
			{/each}
		</div>
		{#if locked(field)}<span class="lock">{locked(field)}</span>{/if}
	</div>
{/snippet}

{#snippet lockNote(field: RunSettingField)}
	{#if locked(field)}<span class="lock">{locked(field)}</span>{/if}
{/snippet}

<svelte:element
	this={embedded ? 'div' : 'form'}
	class="run-settings"
	role={embedded ? 'group' : undefined}
	aria-label={title}
	onsubmit={embedded ? undefined : submit}
>
	<strong class="title">{title}</strong>
	{#if note}<p class="note">{note}</p>{/if}
	<div class="fields">
		{@render segmented('Kind', 'kind', kinds)}
		<div class="field">
			<label class="field">
				<span class="name">Agent</span>
				<select value={settings.agent} disabled={!!locked('agent')} onchange={(e) => setAgent(e.currentTarget.value)}>
					{#if offersDefaultAgent}<option value="">{DEFAULT_AGENT}</option>{/if}
					{#each agents as a (a)}<option value={a}>{a}</option>{/each}
				</select>
			</label>
			{@render lockNote('agent')}
		</div>
		<div class="field">
			<label class="field">
				<span class="name">Effort</span>
				<select
					value={settings.effort}
					disabled={!!locked('effort')}
					onchange={(e) => (settings = { ...settings, effort: e.currentTarget.value })}
				>
					{#each effortItems as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
				</select>
			</label>
			{@render lockNote('effort')}
		</div>
		{#if options.cores.length > 0}
			<div class="field">
				<label class="field">
					<span class="name">Cores</span>
					<select
						value={asChoice(options.cores, settings.cores)}
						disabled={!!locked('cores')}
						onchange={(e) => (settings = { ...settings, cores: e.currentTarget.value })}
					>
						{#each coreOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
					</select>
				</label>
				{@render lockNote('cores')}
			</div>
		{/if}
		{#if options.memory.length > 0}
			<div class="field">
				<label class="field">
					<span class="name">Memory</span>
					<select
						value={asChoice(options.memory, settings.memory)}
						disabled={!!locked('memory')}
						onchange={(e) => (settings = { ...settings, memory: e.currentTarget.value })}
					>
						{#each memoryOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
					</select>
				</label>
				{@render lockNote('memory')}
			</div>
		{/if}
		{#if accounts.length > 0}
			<div class="field">
				<label class="field">
					<span class="name">Account</span>
					<select
						value={asChoice(accounts, settings.account)}
						title={accountChoiceLabel(accounts, settings.account)}
						disabled={!!locked('account')}
						onchange={(e) => (settings = { ...settings, account: e.currentTarget.value })}
					>
						{#each accountOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
					</select>
				</label>
				{@render lockNote('account')}
			</div>
		{/if}
	</div>
	<div class="toggles">
		<div class="toggle">
			<label class="toggle">
				<input
					type="checkbox"
					role="switch"
					checked={settings.local}
					disabled={!!locked('local')}
					onchange={(e) => (settings = { ...settings, local: e.currentTarget.checked })}
				/>
				Local
			</label>
			{@render lockNote('local')}
		</div>
		<div class="toggle">
			<label class="toggle">
				<input
					type="checkbox"
					role="switch"
					checked={settings.autoMerge}
					disabled={!!locked('autoMerge')}
					onchange={(e) => (settings = { ...settings, autoMerge: e.currentTarget.checked })}
				/>
				Auto merge
			</label>
			{@render lockNote('autoMerge')}
		</div>
	</div>
	<div class="buttons">
		{#if embedded}
			<button type="button" class="primary" disabled={busy} onclick={submit}>{submitLabel}</button>
		{:else}
			<button type="submit" class="primary" disabled={busy}>{submitLabel}</button>
		{/if}
		{#if oncancel}<button type="button" disabled={busy} onclick={oncancel}>Cancel</button>{/if}
	</div>
</svelte:element>

<style>
	.run-settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
	}
	.title {
		font-size: var(--font-size-sm);
	}
	.note {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.fields {
		display: flex;
		flex-wrap: wrap;
		align-items: start;
		gap: var(--space-3) var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.name {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.segments {
		display: flex;
	}
	.segments button {
		font-size: var(--font-size-sm);
		border-radius: 0;
		margin-left: -1px;
	}
	.segments button:first-child {
		border-radius: var(--radius-sm) 0 0 var(--radius-sm);
		margin-left: 0;
	}
	.segments button:last-child {
		border-radius: 0 var(--radius-sm) var(--radius-sm) 0;
	}
	.segments button.selected {
		position: relative;
		color: var(--color-fg);
		background: var(--color-selected);
		border-color: var(--color-accent);
		font-weight: 600;
	}
	select {
		font-size: var(--font-size-sm);
	}
	.lock {
		max-width: 16rem;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.toggles {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.toggle {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: var(--space-2);
		font-size: var(--font-size-sm);
	}
	.buttons {
		display: flex;
		gap: var(--space-2);
	}
</style>
