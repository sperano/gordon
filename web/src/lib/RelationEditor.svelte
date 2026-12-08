<script lang="ts">
	// The header's relations: the task's parent, subtasks, blockers, the
	// tasks it blocks and those related, each removable, and a picker to
	// add one. Every change is a setRelation command; what is listed as a
	// relation is only what Gordon read back from Vikunja.
	import { tick } from 'svelte';
	import type { RelationTask } from './newtask';
	import RelationAdder from './RelationAdder.svelte';
	import RelationChanges, { type ShownChange } from './RelationChanges.svelte';
	import { EDIT_KINDS, inFlight, KIND_LABELS, relatedBy, relationProblem, type EditKind, type RelationChange } from './relations';
	import StatusBadge from './StatusBadge.svelte';
	import { threadHref, type RelatedTask, type Relations } from './thread';

	export interface RelationEdits {
		/** The changes sent and not shown yet. */
		changes: ShownChange[];
		/** The tasks a picker's text names. */
		search: (query: string) => Promise<RelationTask[]>;
		onset: (change: RelationChange) => void;
		onretry: (key: string) => void;
		ondismiss: (key: string) => void;
	}

	interface Props {
		/** The task's Gordon id. */
		task: string;
		relations: Relations;
		/** Without it the relations are only read. */
		edits?: RelationEdits;
	}

	let { task, relations, edits }: Props = $props();

	/** The header's groups, in order; subtasks by their plural. */
	const GROUP_LABELS: Record<EditKind, string> = { ...KIND_LABELS, SUBTASK: 'subtasks' };

	let adding = $state(false);
	let opener = $state<HTMLButtonElement | undefined>();

	const groups = $derived(
		EDIT_KINDS.map((kind) => ({ kind, tasks: relatedBy(relations, kind) })).filter((g) => g.tasks.length > 0)
	);
	/** The relations with a change still on its way: their remove buttons wait. */
	const moving = $derived(
		new Set((edits?.changes ?? []).filter((c) => inFlight(c.state)).map((c) => `${c.change.kind}:${c.change.other}`))
	);

	function remove(kind: EditKind, t: RelatedTask) {
		edits?.onset({ kind, other: t.id, title: t.title, remove: true });
	}

	function add(kind: EditKind, t: RelationTask) {
		edits?.onset({ kind, other: t.id, title: t.title, remove: false });
		close();
	}

	/** Closes the adder; the focus goes back to the button that opened it. */
	async function close() {
		adding = false;
		await tick();
		opener?.focus();
	}
</script>

<section class="relations" aria-label="Relations">
	{#if groups.length > 0}
		<dl>
			{#each groups as { kind, tasks } (kind)}
				<div>
					<dt>{GROUP_LABELS[kind]}</dt>
					{#each tasks as t (t.id)}
						<dd>
							<a href={threadHref(t.id)}>{t.title}</a>
							<StatusBadge status={t.status} small />
							{#if edits}
								<button
									type="button"
									class="remove"
									aria-label={`Remove ${KIND_LABELS[kind]} #${t.id} ${t.title}`}
									title={`Remove this ${KIND_LABELS[kind]} relation`}
									disabled={moving.has(`${kind}:${t.id}`)}
									onclick={() => remove(kind, t)}>×</button
								>
							{/if}
						</dd>
					{/each}
				</div>
			{/each}
		</dl>
	{/if}
	{#if edits}
		{#if adding}
			<RelationAdder
				kinds={EDIT_KINDS}
				search={edits.search}
				problem={(kind, t) => relationProblem(task, relations, kind, t.id)}
				onadd={add}
				oncancel={close}
			/>
		{:else}
			<button type="button" class="add" bind:this={opener} onclick={() => (adding = true)}>
				{groups.length > 0 ? 'Relate another task' : 'Relate a task'}
			</button>
		{/if}
		<RelationChanges
			changes={edits.changes}
			onretry={edits.onretry}
			ondismiss={edits.ondismiss}
			onundo={(c) => edits.onset({ ...c, remove: !c.remove })}
		/>
	{/if}
</section>

<style>
	.relations {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-2);
		margin-top: var(--space-3);
		font-size: var(--font-size-sm);
	}
	.relations > :global(.adder) {
		align-self: stretch;
	}
	dl {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-6);
		margin: 0;
	}
	dl div {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
	dt {
		color: var(--color-muted);
	}
	dd {
		display: inline-flex;
		align-items: baseline;
		gap: var(--space-1);
		margin: 0;
	}
	.remove {
		padding: 0 var(--space-1);
		border: none;
		border-radius: var(--radius-pill);
		background: none;
		color: var(--color-muted);
		line-height: 1;
	}
	.add {
		padding: 0 var(--space-2);
		color: var(--color-muted);
	}
</style>
