<script lang="ts">
	// The builds page's list view: every build of every queue in one
	// table (listBuilds' order), the answers of every cancel above.
	import BuildTableRow from './BuildTableRow.svelte';
	import CancelNotices from './CancelNotices.svelte';
	import type { BuildCancels } from './buildcancel.svelte';
	import type { OutputReaders } from './buildoutput';
	import { listBuilds } from './buildslist';
	import type { BuildQueue } from './builds';
	import { queueKey } from './buildsview';

	interface Props {
		queues: BuildQueue[];
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		/** False while the snapshot is not live: nothing can be cancelled from it. */
		live: boolean;
		/** The page's cancels, shared with the queue cards and kept across a switch of view. */
		cancels: BuildCancels;
		output: OutputReaders;
		/** The build id the page's link named, if any. */
		linked?: string;
	}

	let { queues, now, live, cancels, output, linked }: Props = $props();

	const HEADINGS = ['State', 'ID', 'Image', 'Environment', 'Node', 'Commit', 'When', 'Details', 'Actions'] as const;

	const rows = $derived(listBuilds(queues));
</script>

<section class="list" aria-label="Builds">
	<CancelNotices {cancels} />
	{#if rows.length === 0}
		<p class="note">No build is queued, running or recent.</p>
	{:else}
		<div class="scroll">
			<table>
				<thead>
					<tr>
						{#each HEADINGS as heading (heading)}
							<th scope="col">{heading}</th>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each rows as { build, place } (`${queueKey(build)}\u0000${build.id}`)}
						<BuildTableRow
							{build}
							{place}
							{now}
							{output}
							columns={HEADINGS.length}
							cancel={place === 'recent' ? undefined : cancels.controls(build, live)}
							linked={build.id === linked}
						/>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

<style>
	.note {
		margin: 0;
		color: var(--color-muted);
	}
	.scroll {
		overflow-x: auto;
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: var(--font-size-sm);
	}
	th {
		padding: var(--space-1) var(--space-3);
		text-align: left;
		white-space: nowrap;
		border-bottom: 1px solid var(--color-border);
	}
</style>
