<script lang="ts">
	// Two revisions of the plan side by side (plancompare.ts): one row per
	// field, the older revision's lines at the left and the newer's at the
	// right, a removed line struck through and an added one marked. A
	// field that did not change stays, muted, for context.
	import { comparePlans } from './plancompare';
	import type { PlanRevision } from './plan';

	interface Props {
		before: PlanRevision;
		after: PlanRevision;
		onclose: () => void;
	}

	let { before, after, onclose }: Props = $props();

	const fields = $derived(comparePlans(before, after));
	const changes = $derived(fields.filter((f) => f.changed).length);
</script>

<section class="compare" aria-labelledby="compare-heading">
	<div class="heading">
		<h3 id="compare-heading">Compare v{before.revision} ↔ v{after.revision}</h3>
		<span class="chip">{changes === 0 ? 'no changes' : changes === 1 ? '1 field changed' : `${changes} fields changed`}</span>
		<button type="button" onclick={onclose}>Close comparison</button>
	</div>
	<table>
		<thead>
			<tr><th scope="col">Field</th><th scope="col">v{before.revision}</th><th scope="col">v{after.revision}</th></tr>
		</thead>
		<tbody>
			{#each fields as f (f.label)}
				<tr class:unchanged={!f.changed}>
					<th scope="row">{f.label}</th>
					{#each [f.before, f.after] as side, i (i)}
						<td>
							{#each side as line, j (j)}
								<div class="line {line.state}">
									{#if line.state !== 'same'}<span class="visually-hidden">{`${line.state}: `}</span>{/if}{line.text}
								</div>
							{/each}
						</td>
					{/each}
				</tr>
			{/each}
		</tbody>
	</table>
</section>

<style>
	.compare {
		padding: var(--space-4);
		overflow-x: auto;
	}
	.heading {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	h3 {
		margin: 0;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		table-layout: fixed;
	}
	th,
	td {
		padding: var(--space-2);
		border-bottom: 1px solid var(--color-border);
		text-align: left;
		vertical-align: top;
		overflow-wrap: anywhere;
	}
	thead th:first-child,
	tbody th {
		width: 9rem;
		color: var(--color-muted);
	}
	.unchanged td {
		color: var(--color-muted);
	}
	.line + .line {
		margin-top: var(--space-1);
	}
	.removed {
		color: var(--color-danger);
		background: var(--color-danger-bg);
		text-decoration: line-through;
	}
	.added {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}
</style>
