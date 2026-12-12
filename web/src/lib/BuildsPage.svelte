<script lang="ts">
	// The builds page: fonderie's image-build queues and builders, live
	// from the builds subscription, with the cancel of a pending or running
	// build, and each build's output, as a card per queue or as one table
	// of every build (the owner's choice, kept in localStorage). fonderie
	// going down shows a banner and marks the last snapshot stale.
	import { onMount } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import BuildersList from './BuildersList.svelte';
	import BuildQueueCard from './BuildQueueCard.svelte';
	import BuildsTable from './BuildsTable.svelte';
	import { BuildCancels } from './buildcancel.svelte';
	import type { OutputReaders } from './buildoutput';
	import type { Builds, CancelResult } from './builds';
	import type { Connection, OpenBuildsStream } from './buildsstream';
	import {
		BUILDS_VIEW_LABELS,
		BUILDS_VIEWS,
		loadBuildsView,
		saveBuildsView,
		type BuildsView
	} from './buildslist';
	import { isStale, orderQueues, queueKey } from './buildsview';
	import { CLOCK_MS } from './inbox';
	import { localStore } from './theme';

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
		/** Where the owner's view is kept (localStorage). */
		store?: Storage;
	}

	let { subscribe, cancel, output, now, clockMs = CLOCK_MS, linked, store = localStore() }: Props = $props();

	// The store is read once: the app mounts a new page for each visit.
	// svelte-ignore state_referenced_locally
	let view = $state<BuildsView>(loadBuildsView(store));

	/** The list view's cancels, kept while the queues are shown. The page
	 * keeps its cancel function: the app passes one for its life. */
	// svelte-ignore state_referenced_locally
	const listCancels = new BuildCancels(cancel);

	function pick(next: BuildsView) {
		view = next;
		saveBuildsView(store, next);
	}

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
				<div class="views" role="group" aria-label="View">
					{#each BUILDS_VIEWS as v (v)}
						<button type="button" aria-pressed={view === v} onclick={() => pick(v)}>{BUILDS_VIEW_LABELS[v]}</button>
					{/each}
				</div>
				{#if view === 'list'}
					<BuildsTable {queues} now={time} live={!stale} cancels={listCancels} {output} {linked} />
				{:else}
					<div class="queues">
						{#each queues as queue (queueKey(queue))}
							<BuildQueueCard {queue} now={time} live={!stale} {cancel} {output} {linked} />
						{:else}
							<p class="note">fonderie lists no queues.</p>
						{/each}
					</div>
				{/if}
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
	.views {
		display: flex;
		gap: var(--space-1);
	}
	.views button {
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	.views button[aria-pressed='true'] {
		font-weight: 700;
		background: var(--color-surface);
	}
	.queues {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 28rem), 1fr));
		gap: var(--space-4);
		align-items: start;
	}
</style>
