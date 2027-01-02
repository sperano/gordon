<script lang="ts">
	// A run's stored output where it started in the thread: open while the
	// run is followed, collapsed once it ends; opening an ended run reads
	// the events the page does not hold yet.
	import { untrack } from 'svelte';
	import RunOutput from '../run/RunOutput.svelte';
	import { formatCount } from '../run/lib/format';
	import type { StoredRunView } from '../run/lib/stored';

	let {
		view,
		onopen
	}: {
		view: StoredRunView;
		/** The run shows open and has ended: read the events the page lacks. */
		onopen: (uid: string) => void;
	} = $props();

	const ENDED_LABELS: Record<string, string> = {
		run_finished: 'finished',
		run_deleted: 'Task deleted',
		run_not_found: 'no longer followed',
		stream_closed: 'stream closed'
	};

	const header = $derived(view.header);
	const live = $derived(header.ended === '');
	// A run followed when the page opened shows open; when it ends it
	// collapses, whatever the reader chose while it was live.
	let toggled: boolean | undefined = $state();
	let wasLive = untrack(() => view.header.ended === '');
	let openAtFirst = $state(untrack(() => wasLive));
	const open = $derived(toggled ?? openAtFirst);

	// The run ended while the page showed it: collapse and drop the reader's choice.
	$effect.pre(() => {
		if (wasLive && !live) {
			wasLive = false;
			openAtFirst = false;
			toggled = undefined;
		}
	});

	// An open run that ended may miss events the stream did not bring: read them.
	$effect(() => {
		if (open && header.ended !== '' && header.events >= 0) {
			onopen(header.taskUid);
		}
	});
</script>

<section class="run" class:live aria-label="Run {header.runName}">
	<header>
		<span class="mark" aria-hidden="true">{live ? '●' : '■'}</span>
		<strong>run {header.runName}</strong>
		<span class="chip {live ? 'success' : ''}">{live ? 'live' : (ENDED_LABELS[header.ended] ?? header.ended)}</span>
		<span class="count">{formatCount(header.events)} events</span>
		<button type="button" aria-expanded={open} onclick={() => (toggled = !open)}>
			{open ? 'Collapse' : 'Expand'}
		</button>
	</header>
	{#if open}
		<RunOutput {view} {live} />
		<p class="foot">
			{live ? 'Streaming from the pod as Gordon stores it.' : 'As Gordon stored it from the pod.'}
		</p>
	{/if}
</section>

<style>
	.run {
		padding: var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
	}
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.mark {
		color: var(--color-muted);
	}
	.live .mark {
		color: var(--color-success);
	}
	.count {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	header button {
		margin-left: auto;
	}
	.run > :global(.run-output) {
		margin-top: var(--space-3);
	}
	.foot {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
</style>
