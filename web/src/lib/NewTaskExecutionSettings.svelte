<script lang="ts">
	import { opsTargetLabel, type OpsTarget } from './inbox';
	import { choiceOptions, coresValue, noAccountLabel, noCoresLabel, noMemoryLabel } from './resources';
	import {
		accountsOf,
		defaultEffortOf,
		effortsOf,
		formDraft,
		NO_DEFAULT,
		NO_DEFAULT_AGENT,
		projectOptions,
		settle,
		withOpsTarget,
		type Draft,
		type NewTaskProject
	} from './newtask';

	interface Props {
		options: NewTaskProject[];
		draft: Draft;
	}

	let { options, draft = $bindable() }: Props = $props();

	const uid = $props.id();

	const project = $derived(projectOptions(options, draft.project));
	const efforts = $derived(effortsOf(project, draft.agent));
	const accounts = $derived(accountsOf(project, draft.agent));
	const agentName = $derived(draft.agent === '' ? (project?.defaultAgent ?? 'the default agent') : draft.agent);
	const defaultEffort = $derived(defaultEffortOf(project, draft.agent));
	// Each select's none reads as the default's value, which has no option of its own.
	const agents = $derived((project?.agents ?? []).filter((a) => a.name !== project?.defaultAgent));
	const otherEfforts = $derived(efforts.filter((e) => e !== defaultEffort));
	const coreOptions = $derived(choiceOptions(project?.cores ?? [], noCoresLabel(project?.cores ?? [], NO_DEFAULT), coresValue));
	const memoryOptions = $derived(
		choiceOptions(project?.memory ?? [], noMemoryLabel(project?.memory ?? [], NO_DEFAULT), (m) => m.memory)
	);
	const accountOptions = $derived(choiceOptions(accounts, noAccountLabel(accounts, NO_DEFAULT), (a) => a.name));

	/** The Ops target select's none: the task is a code (DO) task. */
	const NO_OPS_TARGET = 'none (code task)';

	function changed() {
		draft = formDraft(settle(draft, options));
	}

	function targetChanged(e: Event) {
		draft = formDraft(settle(withOpsTarget(draft, (e.currentTarget as HTMLSelectElement).value as OpsTarget | ''), options));
	}
</script>

<div class="row">
	<div class="field">
		<label for={`${uid}-agent`}>Agent</label>
		<select id={`${uid}-agent`} bind:value={draft.agent} onchange={changed}>
			<option value="">{project?.defaultAgent ?? NO_DEFAULT_AGENT}</option>
			{#each agents as a (a.name)}
				<option value={a.name}>{a.name}</option>
			{/each}
		</select>
	</div>
	{#if (project?.opsTargets ?? []).length > 0}
		<div class="field">
			<label for={`${uid}-target`}>Ops target</label>
			<select id={`${uid}-target`} value={draft.opsTarget} onchange={targetChanged}>
				<option value="">{NO_OPS_TARGET}</option>
				{#each project?.opsTargets ?? [] as target (target)}
					<option value={target}>{opsTargetLabel(target)}</option>
				{/each}
			</select>
		</div>
	{/if}
	<div class="field">
		<label for={`${uid}-cores`}>Cores</label>
		<select id={`${uid}-cores`} bind:value={draft.cores}>
			{#each coreOptions as o (o.value)}
				<option value={o.value}>{o.label}</option>
			{/each}
		</select>
	</div>
	<div class="field">
		<label for={`${uid}-memory`}>Memory</label>
		<select id={`${uid}-memory`} bind:value={draft.memory}>
			{#each memoryOptions as o (o.value)}
				<option value={o.value}>{o.label}</option>
			{/each}
		</select>
	</div>
	{#if accounts.length > 0}
		<div class="field">
			<label for={`${uid}-account`}>Account</label>
			<select id={`${uid}-account`} bind:value={draft.account}>
				{#each accountOptions as o (o.value)}
					<option value={o.value}>{o.label}</option>
				{/each}
			</select>
		</div>
	{/if}
	<fieldset class="field efforts">
		<legend>Effort</legend>
		{#if efforts.length === 0}
			<p class="muted">{agentName} takes no effort setting.</p>
		{:else}
			<label class="option">
				<input type="radio" name={`${uid}-effort`} value="" bind:group={draft.effort} />
				{defaultEffort || NO_DEFAULT}
			</label>
			{#each otherEfforts as e (e)}
				<label class="option">
					<input type="radio" name={`${uid}-effort`} value={e} bind:group={draft.effort} />
					{e}
				</label>
			{/each}
		{/if}
	</fieldset>
</div>

<style>
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.field > label,
	legend {
		padding: 0;
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	fieldset {
		margin: 0;
		padding: 0;
		border: none;
	}
	.efforts {
		flex-direction: row;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.efforts legend {
		float: left;
		width: 100%;
		margin-bottom: var(--space-1);
	}
	.field > label.option,
	.option {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-weight: 400;
	}
	.muted {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
