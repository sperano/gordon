<script lang="ts">
	// One (image, environment) queue: its running build, the pending ones
	// and the recent finished ones, and the outcome of each cancel sent from it.
	import { SvelteMap, SvelteSet } from 'svelte/reactivity';
	import BuildRow from './BuildRow.svelte';
	import type { OutputReaders } from './buildoutput';
	import { cancelText, cancelTone, type Build, type BuildQueue, type CancelResult } from './builds';
	import { finishedLabel, queueActive, type CancelControls } from './buildsview';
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

	/** The builds a cancel was sent for and not answered yet. */
	const cancelling = new SvelteSet<string>();
	/** The build whose cancel waits for Confirm or Keep. */
	let confirming = $state<string>();
	/**
	 * Each build's last cancel answer, until its next cancel or its dismissal:
	 * one per build, so cancels answered together never hide each other.
	 */
	const notices = new SvelteMap<string, { text: string; tone: 'success' | 'warning' | 'danger' }>();

	const idle = $derived(!queueActive(queue));
	const last = $derived(queue.finished[0]);

	async function confirm(id: string): Promise<void> {
		confirming = undefined;
		cancelling.add(id);
		try {
			const result = await cancel(id);
			notices.set(id, { text: cancelText(id, result), tone: cancelTone(result) });
		} catch (e) {
			notices.set(id, { text: `Could not cancel build ${id}: ${e instanceof Error ? e.message : String(e)}`, tone: 'danger' });
		} finally {
			cancelling.delete(id);
		}
	}

	function controls(build: Build): CancelControls | undefined {
		if (!live) {
			return undefined;
		}
		return {
			confirming: confirming === build.id,
			cancelling: cancelling.has(build.id),
			onask: () => (confirming = build.id),
			onconfirm: () => void confirm(build.id),
			onkeep: () => (confirming = undefined)
		};
	}
</script>

<section class="surface queue" aria-label="{queue.image} {queue.environment}">
	<h2><span class="image">{queue.image}</span> <span class="env">{queue.environment}</span></h2>
	{#each notices as [id, notice] (id)}
		<p class="notice {notice.tone}" role="status">
			{notice.text}
			<button type="button" onclick={() => notices.delete(id)}>Dismiss</button>
		</p>
	{/each}
	{#if idle}
		<p class="note">
			Idle{#if last}{' · '}last {finishedLabel(last)}{#if last.finishedAt}{' '}{age(last.finishedAt, now)}{/if}{/if}
		</p>
	{/if}
	{#if queue.running}
		<h3>Running</h3>
		<ul aria-label="Running">
			<BuildRow build={queue.running} {now} cancel={controls(queue.running)} {output} linked={queue.running.id === linked} />
		</ul>
	{/if}
	{#if queue.pending.length > 0}
		<h3>Pending</h3>
		<ul aria-label="Pending">
			{#each queue.pending as build (build.id)}
				<BuildRow {build} {now} cancel={controls(build)} {output} linked={build.id === linked} />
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
	.notice {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		margin: 0 0 var(--space-2);
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
	}
	.notice.success {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.notice.warning {
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.notice.danger {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
