<script lang="ts">
	import { taskNumber } from './tasknumber';
	// A task's history tab: its transcript and stored runs on one time
	// axis, then the same as a chronological list (the accessible
	// reading). Read every REFRESH_MS while the tab is visible; a failed
	// read keeps the last answer on screen under the error.
	import { onMount } from 'svelte';
	import { formatDuration, formatTime } from '../run/lib/format';
	import HistoryTimeline from './HistoryTimeline.svelte';
	import StatusBadge from './StatusBadge.svelte';
	import TaskTabs from './TaskTabs.svelte';
	import { historyOf, LANES, runSpan, type HistoryItem } from './history';
	import { APP_TITLE } from './inbox';
	import { REFRESH_MS } from './parent';
	import { poll } from './poll';
	import type { Thread } from './thread';

	interface Props {
		id: string;
		/** Reads the thread (loadThread bound to fetch); null for no such task. */
		load: (id: string) => Promise<Thread | null>;
		/** The clock a running run's bar reaches, read at each refresh. */
		now: () => number;
		refreshMs?: number;
		/** Reports the loaded task's project to the shell. */
		onproject?: (project: string) => void;
	}

	let { id, load, now, refreshMs = REFRESH_MS, onproject }: Props = $props();

	let thread = $state<Thread | null | undefined>();
	let error = $state<string | undefined>();
	let readAt = $state(0);
	let reading = false;

	const history = $derived(thread ? historyOf(thread.entries, thread.runStreams, readAt) : undefined);
	const laneLabels = new Map(LANES.map((l) => [l.lane, l.label]));

	$effect(() => {
		document.title = thread ? `${thread.task.title} · history · ${APP_TITLE}` : APP_TITLE;
	});

	async function refresh() {
		if (reading) {
			return;
		}
		reading = true;
		try {
			const t = await load(id);
			readAt = now();
			thread = t;
			if (t) onproject?.(t.task.project);
			error = undefined;
		} catch (e) {
			error = `Could not read the history: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			reading = false;
		}
	}

	function iso(t: number): string {
		return new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');
	}

	function when(item: HistoryItem): string {
		if (item.kind === 'run' && item.start !== 'started') {
			return `${formatTime(iso(item.at))} (${item.start === 'created' ? 'created' : 'first stored'})`;
		}
		return formatTime(iso(item.at));
	}

	onMount(() => {
		const stop = poll(refresh, refreshMs);
		return () => {
			stop();
			document.title = APP_TITLE;
		};
	});
</script>

<div class="history-page">
	<TaskTabs {id} current="history" />
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if thread && history}
		<section class="surface" aria-labelledby="history-heading">
			<h2 id="history-heading">
				<span class="id">{taskNumber(thread.task)}</span> {thread.task.title} <StatusBadge status={thread.task.status} />
			</h2>
			{#if thread.truncated}
				<p class="notice" role="note">The transcript is longer than this page reads: its oldest entries are shown.</p>
			{/if}
			{#if history.items.length === 0}
				<p class="hint">Nothing has happened on this task yet.</p>
			{:else}
				<HistoryTimeline {history} now={readAt} />
				<p class="hint">
					Dots are recorded events, bars runs between their recorded start and end; a dashed bar lacks a
					recorded start or end time. A gap is time with nothing recorded, not idle time.
				</p>
			{/if}
		</section>
		{#if history.items.length > 0}
			<section class="surface" aria-labelledby="events-heading">
				<h3 id="events-heading">Events</h3>
				<ol class="items" aria-label="History">
					{#each history.items as item (item.key)}
						<li class={item.kind}>
							<time datetime={iso(item.at)}>{when(item)}</time>
							<span class="lane">{laneLabels.get(item.lane)}</span>
							<span class="what">
								{item.label}
								{#if item.kind === 'run'}
									<span class="muted">· {item.phase ?? 'phase unknown'} · {runSpan(item, formatDuration)}</span>
								{/if}
							</span>
						</li>
					{/each}
				</ol>
			</section>
		{/if}
	{:else if thread === null}
		<section class="surface"><p>No task has this id.</p></section>
	{:else if !error}
		<p class="hint">Reading the history…</p>
	{/if}
</div>

<style>
	.history-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--page-wide);
	}
	.surface {
		padding: var(--space-4);
	}
	h2,
	h3 {
		margin: 0 0 var(--space-2);
	}
	.id,
	.muted,
	.lane {
		color: var(--color-muted);
	}
	.items {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		font-size: var(--font-size-sm);
	}
	.items li {
		display: grid;
		grid-template-columns: 16rem 5rem 1fr;
		gap: var(--space-2);
	}
	@media (max-width: 48rem) {
		.items li {
			grid-template-columns: 1fr;
			gap: 0;
		}
	}
	.hint {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error,
	.notice {
		margin: 0 0 var(--space-2);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
</style>
