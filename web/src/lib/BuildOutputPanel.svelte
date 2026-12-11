<script lang="ts">
	// A build's output under its row: what Gordon stored from the pods of
	// the build's Kelos Task, in the run view the task pages use, read
	// again every pollMs until the stream has ended.
	import { onMount } from 'svelte';
	import RunOutput from '../run/RunOutput.svelte';
	import { BuildOutput, OUTPUT_POLL_MS, type OutputReaders, type OutputState } from './buildoutput';
	import { poll } from './poll';

	interface Props {
		/** The build's Kelos Task. */
		taskName: string;
		read: OutputReaders;
		pollMs?: number;
	}

	let { taskName, read, pollMs = OUTPUT_POLL_MS }: Props = $props();

	let output = $state<OutputState>();
	let error = $state<string>();

	onMount(() => {
		const reader = new BuildOutput(taskName, read);
		let busy = false;
		let stop: (() => void) | undefined;
		const refresh = async () => {
			if (busy) return;
			busy = true;
			try {
				output = await reader.refresh();
				error = undefined;
				if (output.kind === 'run' && output.done) stop?.();
			} catch (e) {
				error = e instanceof Error ? e.message : String(e);
			} finally {
				busy = false;
			}
		};
		stop = poll(() => void refresh(), pollMs);
		return () => stop?.();
	});
</script>

<div class="output" aria-label="Output of {taskName}">
	{#if error}
		<p class="error" role="alert">Could not read the output: {error}</p>
	{/if}
	{#if output === undefined}
		{#if !error}<p class="note" role="status">Reading the output…</p>{/if}
	{:else if output.kind === 'none'}
		<p class="note">
			Gordon has stored no output of this Task yet: it reads a build's pods once the Task exists, while
			its run events are on.
		</p>
	{:else}
		<RunOutput view={output.view} live={!output.done} />
	{/if}
</div>

<style>
	.output {
		grid-column: 1 / -1;
		padding: var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
	}
	.note {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		margin: 0 0 var(--space-2);
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>
