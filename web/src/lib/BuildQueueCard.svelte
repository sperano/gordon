<script lang="ts">
	// One (image, environment) queue: its running build, the pending ones
	// and the recent finished ones, and the outcome of each cancel sent from it.
	import BuildRow from './BuildRow.svelte';
	import CancelNotices from './CancelNotices.svelte';
	import { BuildCancels } from './buildcancel.svelte';
	import type { OutputReaders } from './buildoutput';
	import type { BuildQueue, CancelResult } from './builds';
	import { finishedLabel, queueActive } from './buildsview';
	import { age } from './inbox';

	interface Props {
		queue: BuildQueue;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		/** False while the snapshot is not live: nothing can be cancelled from it. */
		live: boolean;
		cancel: (id: string) => Promise<CancelResult>;
		/** Reads a build's output. */
		output: OutputReaders;
		/** The build id the page's link named, if any. */
		linked?: string;
	}

	let { queue, now, live, cancel, output, linked }: Props = $props();

	/** Whether the linked build is a recent one: its list starts open. */
	const linkedFinished = $derived(linked !== undefined && queue.finished.some((b) => b.id === linked));

	// The card keeps its cancel function: the page passes one for its life.
	// svelte-ignore state_referenced_locally
	const cancels = new BuildCancels(cancel);

	const idle = $derived(!queueActive(queue));
	const last = $derived(queue.finished[0]);
</script>

<section class="surface queue" aria-label="{queue.image} {queue.environment}">
	<h2><span class="image">{queue.image}</span> <span class="env">{queue.environment}</span></h2>
	<CancelNotices {cancels} />
	{#if idle}
		<p class="note">
			Idle{#if last}{' · '}last {finishedLabel(last)}{#if last.finishedAt}{' '}{age(last.finishedAt, now)}{/if}{/if}
		</p>
	{/if}
	{#if queue.running}
		<h3>Running</h3>
		<ul aria-label="Running">
			<BuildRow build={queue.running} {now} cancel={cancels.controls(queue.running, live)} {output} linked={queue.running.id === linked} />
		</ul>
	{/if}
	{#if queue.pending.length > 0}
		<h3>Pending</h3>
		<ul aria-label="Pending">
			{#each queue.pending as build (build.id)}
				<BuildRow {build} {now} cancel={cancels.controls(build, live)} {output} linked={build.id === linked} />
			{/each}
		</ul>
	{/if}
	{#if queue.finished.length > 0}
		<details open={linkedFinished}>
			<summary>Recent ({queue.finished.length})</summary>
			<ul aria-label="Recent">
				{#each queue.finished as build (build.id)}
					<BuildRow {build} {now} {output} linked={build.id === linked} />
				{/each}
			</ul>
		</details>
	{/if}
</section>

<style>
	.queue {
		padding: var(--space-3) var(--space-4);
	}
	h2 {
		margin: 0 0 var(--space-2);
		font-size: var(--font-size-md);
	}
	.env {
		color: var(--color-muted);
		font-weight: 400;
	}
	h3 {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
		text-transform: uppercase;
		letter-spacing: 0.04em;
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	summary {
		margin-top: var(--space-2);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
		cursor: pointer;
	}
	.note {
		margin: 0;
		color: var(--color-muted);
	}
</style>
