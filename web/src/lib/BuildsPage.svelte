<script lang="ts">
	// The builds page: fonderie's image-build queues and builders, live
	// from the builds subscription, with the cancel of a pending or running
	// build, and each build's output. fonderie going down shows a banner and marks the last snapshot
	// stale.
	import { onMount } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import BuildersList from './BuildersList.svelte';
	import BuildQueueCard from './BuildQueueCard.svelte';
	import type { OutputReaders } from './buildoutput';
	import type { Builds, CancelResult } from './builds';
	import type { Connection, OpenBuildsStream } from './buildsstream';
	import { isStale, orderQueues, queueKey } from './buildsview';
	import { CLOCK_MS } from './inbox';

	const SECOND_MS = 1000;

	interface Props {
		/** Opens the builds subscription (openBuildsStream bound to fetch). */
		subscribe: OpenBuildsStream;
		cancel: (id: string) => Promise<CancelResult>;
		/** Reads a build's output (loadBuildOutput and loadRunEvents bound to fetch). */
		output: OutputReaders;
		/** The clock the ages are measured against. */
		now: () => number;
		/** How often the ages are computed again. */
		clockMs?: number;
		/** The build id the page's link named (/builds#build-<id>): marked, scrolled to, its output shown. */
		linked?: string;
	}

	let { subscribe, cancel, output, now, clockMs = CLOCK_MS, linked }: Props = $props();

	let builds = $state<Builds>();
	let connection = $state<Connection>({ state: 'connecting' });
	let time = $state(0);

	const snapshot = $derived(builds?.snapshot ?? null);
	const stale = $derived(builds !== undefined && isStale(builds.status, connection.state === 'open'));
	const queues = $derived(snapshot ? orderQueues(snapshot.queues) : []);
	const statusText = $derived(connectionText(connection, builds));

	function connectionText(c: Connection, b: Builds | undefined): string {
		switch (c.state) {
			case 'connecting':
				return 'Connecting…';
			case 'open':
				return b?.status === 'UP' ? 'Live' : b?.status === 'DOWN' ? 'fonderie down' : 'Connected';
			case 'retrying':
				return `Reconnecting in ${Math.ceil(c.retryInMs / SECOND_MS)}s: ${c.error}`;
			case 'closed':
				return 'Off';
		}
	}

	onMount(() => {
		time = now();
		const stop = subscribe({
			onbuilds: (next) => {
				builds = next;
				time = now();
			},
			onconnection: (c) => (connection = c)
		});
		const clock = setInterval(() => (time = now()), clockMs);
		return () => {
			stop();
			clearInterval(clock);
		};
	});
</script>

<div class="builds">
	<p class="stream" role="status">{statusText}</p>
	{#if builds?.status === 'OFF'}
		<section class="surface">
			<p>The builds are off: this deployment configures no fonderie.</p>
		</section>
	{:else}
		{#if builds?.status === 'DOWN'}
			<p class="banner" role="alert">
				<strong>fonderie down</strong>{#if builds.downSince}{' '}since <time datetime={builds.downSince}
						>{formatTime(builds.downSince)}</time
					>{/if}.
				{#if snapshot}What follows is its last snapshot, no longer live.{:else}Gordon has no snapshot of it yet.{/if}
			</p>
		{/if}
		{#if snapshot}
			<div class="snapshot" class:stale>
				<p class="as-of">
					{#if stale}<span class="chip warning">stale</span>{/if}
					Snapshot of <time datetime={snapshot.generatedAt}>{formatTime(snapshot.generatedAt)}</time>
				</p>
				<BuildersList builders={snapshot.builders} now={time} />
				<div class="queues">
					{#each queues as queue (queueKey(queue))}
						<BuildQueueCard {queue} now={time} live={!stale} {cancel} {output} {linked} />
					{:else}
						<p class="note">fonderie lists no queues.</p>
					{/each}
				</div>
			</div>
		{:else if builds?.status !== 'DOWN'}
			<p class="note">Waiting for fonderie's first snapshot…</p>
		{/if}
	{/if}
</div>

<style>
	.builds {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--page-wide);
	}
	.stream,
	.note,
	.as-of {
		margin: 0;
		color: var(--color-muted);
	}
	.as-of {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.banner {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.snapshot {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.queues {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 28rem), 1fr));
		gap: var(--space-4);
		align-items: start;
	}
</style>
