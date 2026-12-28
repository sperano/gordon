<script lang="ts">
	import { modeLabel, opsTargetLabel } from './inbox';
	import { coresValue, noAccountLabel, noCoresLabel, noMemoryLabel } from './resources';
	import { accountsOf, effortsOf, projectOptions, settle, type Draft, type NewTaskProject } from './newtask';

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
	const defaultEffort = $derived(
		draft.agent === '' || draft.agent === project?.defaultAgent ? (project?.defaultEffort ?? null) : null
	);

	function changed() {
		draft = settle(draft, options);
	}
</script>

<div class="row">
	<div class="field">
		<label for={`${uid}-agent`}>Agent</label>
		<select id={`${uid}-agent`} bind:value={draft.agent} onchange={changed}>
			<option value="">Default ({project?.defaultAgent ?? 'none configured'})</option>
			{#each project?.agents ?? [] as a (a.name)}
				<option value={a.name}>{a.name}</option>
			{/each}
		</select>
	</div>
	<div class="field">
		<label for={`${uid}-mode`}>Mode</label>
		<select id={`${uid}-mode`} bind:value={draft.mode} onchange={changed}>
			{#each project?.modes ?? [] as m (m)}
				<option value={m}>{modeLabel(m)}</option>
			{/each}
		</select>
	</div>
	{#if draft.mode === 'OPS'}
		<div class="field">
			<label for={`${uid}-target`}>Ops target</label>
			<select id={`${uid}-target`} bind:value={draft.opsTarget}>
				{#each project?.opsTargets ?? [] as target (target)}
					<option value={target}>{opsTargetLabel(target)}</option>
				{/each}
			</select>
		</div>
	{/if}
	<div class="field">
		<label for={`${uid}-cores`}>Cores</label>
		<select id={`${uid}-cores`} bind:value={draft.cores}>
			<option value="">{noCoresLabel(project?.cores ?? [], 'Default')}</option>
			{#each project?.cores ?? [] as choice (choice.name)}
				<option value={choice.name}>{coresValue(choice)}</option>
			{/each}
		</select>
	</div>
	<div class="field">
		<label for={`${uid}-memory`}>Memory</label>
		<select id={`${uid}-memory`} bind:value={draft.memory}>
			<option value="">{noMemoryLabel(project?.memory ?? [], 'Default')}</option>
			{#each project?.memory ?? [] as choice (choice.name)}
				<option value={choice.name}>{choice.memory}</option>
			{/each}
		</select>
	</div>
	{#if accounts.length > 0}
		<div class="field">
			<label for={`${uid}-account`}>Account</label>
			<select id={`${uid}-account`} bind:value={draft.account}>
				<option value="">{noAccountLabel(accounts, 'Default')}</option>
				{#each accounts as choice (choice.name)}
					<option value={choice.name}>{choice.name}</option>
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
				Default{defaultEffort ? ` (${defaultEffort})` : ''}
			</label>
			{#each efforts as e (e)}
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
