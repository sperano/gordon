<script lang="ts">
	import { taskNumber } from './tasknumber';
	// The graph page's relation form: the task, the other task and how
	// they relate, said back as a sentence before anything is saved. A drop
	// on the graph fills it; it is also the keyboard's way to the same
	// relation.
	import { onMount } from 'svelte';
	import { GRAPH_KIND_LABELS, GRAPH_KINDS, relationSentence, type GraphKind } from './graphedit';
	import type { TaskSummary } from './thread';

	export interface Proposal {
		task: string;
		/** '' until one is chosen. */
		other: string;
		kind: GraphKind;
	}

	interface Props {
		subtasks: TaskSummary[];
		proposal: Proposal;
		/** Why the page does not send it; undefined when it does. */
		problem: (kind: GraphKind, task: TaskSummary, other: TaskSummary) => string | undefined;
		onsave: (kind: GraphKind, task: TaskSummary, other: TaskSummary) => void;
		oncancel: () => void;
	}

	let { subtasks, proposal = $bindable(), problem, onsave, oncancel }: Props = $props();

	const uid = $props.id();
	let otherSelect: HTMLSelectElement;
	let kindSelect: HTMLSelectElement;

	const task = $derived(subtasks.find((t) => t.id === proposal.task));
	const other = $derived(subtasks.find((t) => t.id === proposal.other));
	const refused = $derived(task && other ? problem(proposal.kind, task, other) : undefined);

	function submit(e: SubmitEvent) {
		e.preventDefault();
		if (task && other && refused === undefined) {
			onsave(proposal.kind, task, other);
		}
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			oncancel();
		}
	}

	// The first choice still to make takes the focus: the other task, else the kind.
	onMount(() => (proposal.other === '' ? otherSelect : kindSelect).focus());
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<form class="relate" aria-label="Relate two subtasks" onsubmit={submit} onkeydown={keydown}>
	<div class="field">
		<label for={`${uid}-task`}>Task</label>
		<select id={`${uid}-task`} bind:value={proposal.task}>
			{#each subtasks as t (t.id)}
				<option value={t.id}>{taskNumber(t)} {t.title}</option>
			{/each}
		</select>
	</div>
	<div class="field">
		<label for={`${uid}-kind`}>Relation</label>
		<select bind:this={kindSelect} id={`${uid}-kind`} bind:value={proposal.kind}>
			{#each GRAPH_KINDS as k (k)}
				<option value={k}>{GRAPH_KIND_LABELS[k]}</option>
			{/each}
		</select>
	</div>
	<div class="field">
		<label for={`${uid}-other`}>Other task</label>
		<select bind:this={otherSelect} id={`${uid}-other`} bind:value={proposal.other}>
			<option value="" disabled>Pick a subtask</option>
			{#each subtasks as t (t.id)}
				{#if t.id !== proposal.task}
					<option value={t.id}>{taskNumber(t)} {t.title}</option>
				{/if}
			{/each}
		</select>
	</div>
	<div class="confirm">
		{#if refused}
			<p class="refused" role="alert">{refused}</p>
		{:else if task && other}
			<p role="status">Save: {relationSentence(proposal.kind, task, other)}?</p>
		{:else}
			<p class="muted">Pick the other task.</p>
		{/if}
		<button type="submit" class="primary" disabled={!task || !other || refused !== undefined}>Save relation</button>
		<button type="button" onclick={oncancel}>Cancel</button>
	</div>
</form>

<style>
	.relate {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-4);
		margin-top: var(--space-3);
		padding: var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.field label {
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	select {
		max-width: 20rem;
	}
	.confirm {
		flex-basis: 100%;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.confirm p {
		flex: 1 1 16rem;
		margin: 0;
	}
	.refused {
		color: var(--color-danger);
	}
	.muted {
		color: var(--color-muted);
	}
</style>
