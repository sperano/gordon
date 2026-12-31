<script lang="ts">
	// The settings page's section of the settings that are no project's:
	// a change is saved at once.
	import { failure } from './newtask';
	import {
		choiceLabel,
		choiceNames,
		coreOptions,
		deploymentDefaultLabel,
		memoryOptions,
		type GlobalSettings,
		type GlobalSettingsEdit,
		type ResourceDefaults
	} from './settings';
	import { accountStateLabel, DEFAULT_ACCOUNT_REASON, withAccountSetting } from './settingsaccounts';
	import GlobalAgentDefaults from './GlobalAgentDefaults.svelte';
	import type { AgentDefaults } from './agentdefaults';

	interface Props {
		settings: GlobalSettings;
		/** Replaces the settings; answers the stored ones. */
		save: (edit: GlobalSettingsEdit) => Promise<GlobalSettings>;
		/** Reports the stored settings to the page. */
		onsaved: (settings: GlobalSettings) => void;
	}

	let { settings, save, onsaved }: Props = $props();

	const uid = $props.id();
	let busy = $state(false);
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();

	const cores = $derived(coreOptions(settings));
	const memory = $derived(memoryOptions(settings));

	/** Saves edit; failed, puts the control back with restore. */
	async function send(edit: GlobalSettingsEdit, restore: () => void) {
		busy = true;
		error = notice = undefined;
		try {
			onsaved(await save(edit));
			notice = 'Saved the global settings.';
		} catch (err) {
			restore();
			error = `Could not save the global settings: ${failure(err)}`;
		} finally {
			busy = false;
		}
	}

	function toggle(e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		// Only auto merge: Gordon keeps the stored cores and memory defaults.
		void send({ autoMerge: box.checked }, () => (box.checked = settings.autoMerge));
	}

	/** Saves the default key picked in its select ('' for none). */
	function pick(key: keyof ResourceDefaults, e: Event & { currentTarget: HTMLSelectElement }) {
		const select = e.currentTarget;
		const stored = settings.resourceDefaults[key];
		const resourceDefaults = { ...settings.resourceDefaults, [key]: select.value === '' ? null : select.value };
		void send({ autoMerge: settings.autoMerge, resourceDefaults }, () => (select.value = stored ?? ''));
	}

	/** Saves the default agents picked (Gordon takes all three at once). */
	function pickAgents(agentDefaults: AgentDefaults, restore: () => void) {
		void send({ autoMerge: settings.autoMerge, agentDefaults }, restore);
	}

	/** Saves name's account turned on or off; Gordon refuses this for the default account. */
	function toggleAccount(name: string, e: Event & { currentTarget: HTMLInputElement }) {
		const box = e.currentTarget;
		const stored = settings.accounts.find((a) => a.name === name);
		const accounts = withAccountSetting(settings.accounts, name, box.checked, stored?.enabledUntil ?? null);
		void send({ autoMerge: settings.autoMerge, accounts }, () => (box.checked = stored?.enabled ?? box.checked));
	}

	/** Saves name's account end date ('' for none). */
	function pickAccountEnd(name: string, e: Event & { currentTarget: HTMLInputElement }) {
		const input = e.currentTarget;
		const stored = settings.accounts.find((a) => a.name === name);
		const accounts = withAccountSetting(settings.accounts, name, stored?.enabled ?? true, input.value === '' ? null : input.value);
		void send({ autoMerge: settings.autoMerge, accounts }, () => (input.value = stored?.enabledUntil ?? ''));
	}
</script>

<section class="surface global-settings" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Global settings</h2>
	<label>
		<input
			type="checkbox"
			checked={settings.autoMerge}
			disabled={busy}
			aria-describedby={`${uid}-auto-merge-hint`}
			onchange={toggle}
		/>
		Auto merge new tasks
	</label>
	<p class="muted" id={`${uid}-auto-merge-hint`}>
		What a new task takes when its creation does not say, in every project whose own auto-merge setting follows this
		one: from the new-task form, quick add or an agent alike.
		{#if !settings.autoMergeConfigured}
			No auto-merge label is configured: no task takes auto merge until one is.
		{/if}
	</p>
	{#if cores.length > 0}
		<label for={`${uid}-cores`}>Global default cores</label>
		<select
			id={`${uid}-cores`}
			value={settings.resourceDefaults.cores ?? ''}
			disabled={busy}
			aria-describedby={`${uid}-resources-hint`}
			onchange={(e) => pick('cores', e)}
		>
			<option value="">Deployment default ({deploymentDefaultLabel(cores)})</option>
			{#each choiceNames(settings.resourceDefaults.cores, cores) as name (name)}
				<option value={name}>{choiceLabel(name, cores)}</option>
			{/each}
		</select>
	{/if}
	{#if memory.length > 0}
		<label for={`${uid}-memory`}>Global default memory</label>
		<select
			id={`${uid}-memory`}
			value={settings.resourceDefaults.memory ?? ''}
			disabled={busy}
			aria-describedby={`${uid}-resources-hint`}
			onchange={(e) => pick('memory', e)}
		>
			<option value="">Deployment default ({deploymentDefaultLabel(memory)})</option>
			{#each choiceNames(settings.resourceDefaults.memory, memory) as name (name)}
				<option value={name}>{choiceLabel(name, memory)}</option>
			{/each}
		</select>
	{/if}
	{#if cores.length > 0 || memory.length > 0}
		<p class="muted" id={`${uid}-resources-hint`}>
			What a task's runs take when the task chooses none, in every project whose own default follows this one. A
			live run keeps what it started with.
		</p>
	{/if}
	<GlobalAgentDefaults
		defaults={settings.agentDefaults}
		agents={settings.agents}
		defaultVariant={settings.defaultVariant}
		{busy}
		onpick={pickAgents}
	/>
	{#if settings.accounts.length > 0}
		<h3 id={`${uid}-accounts-title`}>Subscription accounts</h3>
		<ul class="accounts" aria-labelledby={`${uid}-accounts-title`}>
			{#each settings.accounts as account (account.name)}
				<li class="account-row">
					<label>
						<input
							type="checkbox"
							checked={account.enabled}
							disabled={busy || account.default}
							aria-describedby={account.default ? `${uid}-${account.name}-default-hint` : undefined}
							onchange={(e) => toggleAccount(account.name, e)}
						/>
						{account.name}
					</label>
					<input
						type="date"
						value={account.enabledUntil ?? ''}
						disabled={busy || account.default}
						aria-label={`${account.name} enabled until`}
						onchange={(e) => pickAccountEnd(account.name, e)}
					/>
					<span class="state">{accountStateLabel(account)}</span>
					{#if account.default}
						<p class="muted" id={`${uid}-${account.name}-default-hint`}>{DEFAULT_ACCOUNT_REASON}</p>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if error}
		<p class="error" role="alert">{error}</p>
	{:else if notice}
		<p class="muted" role="status">{notice}</p>
	{/if}
</section>

<style>
	.global-settings {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--page-wide);
		box-sizing: border-box;
	}
	h2,
	p {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		color: var(--color-danger);
	}
	label {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
	}
	h3 {
		font-size: var(--font-size-md);
	}
	.accounts {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.account-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	.account-row .muted {
		flex-basis: 100%;
	}
	.account-row .state {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
