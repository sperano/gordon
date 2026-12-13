<script lang="ts">
	import { taskNumber } from './tasknumber';
	// A task's cost tab: the total and each run's figures as their runners
	// reported them, read every REFRESH_MS while the tab is visible. A
	// failed read keeps the last answer on screen under the error.
	import { onMount } from 'svelte';
	import { formatCount, formatTime } from '../run/lib/format';
	import StatusBadge from './StatusBadge.svelte';
	import TaskTabs from './TaskTabs.svelte';
	import { formatCost, noteText, type CostPageData, type Tokens } from './cost';
	import { age, APP_TITLE } from './inbox';
	import { REFRESH_MS } from './parent';
	import { poll } from './poll';

	interface Props {
		id: string;
		/** Reads the cost (loadCost bound to fetch); null for no such task. */
		load: (id: string) => Promise<CostPageData | null>;
		/** The clock the runs' ages are read from, at each read. */
		now: () => number;
		refreshMs?: number;
		/** Reports the loaded task's project to the shell. */
		onproject?: (project: string) => void;
	}

	let { id, load, now, refreshMs = REFRESH_MS, onproject }: Props = $props();

	let page = $state<CostPageData | null | undefined>();
	let error = $state<string | undefined>();
	let readAt = $state(0);
	let reading = false;

	const TOKEN_COLUMNS: [keyof Tokens, string][] = [
		['input', 'Input'],
		['output', 'Output'],
		['cacheRead', 'Cache read'],
		['cacheWrite', 'Cache write'],
		['reasoning', 'Reasoning']
	];

	$effect(() => {
		document.title = page ? `${page.title} · cost · ${APP_TITLE}` : APP_TITLE;
	});

	async function refresh() {
		if (reading) {
			return;
		}
		reading = true;
		try {
			page = await load(id);
			if (page) onproject?.(page.project);
			readAt = now();
			error = undefined;
		} catch (e) {
			error = `Could not read the cost: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			reading = false;
		}
	}

	onMount(() => {
		const stop = poll(refresh, refreshMs);
		return () => {
			stop();
			document.title = APP_TITLE;
		};
	});
</script>

<div class="cost-page">
	<TaskTabs {id} current="cost" />
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if page}
		{@const cost = page.cost}
		<section class="surface" aria-labelledby="total-heading">
			<h2 id="total-heading"><span class="id">{taskNumber(page)}</span> {page.title} <StatusBadge status={page.status} /></h2>
			<p class="total"><strong>{formatCost(cost.costUSD, cost.status)}</strong> for {cost.runs.length}
				{cost.runs.length === 1 ? 'run' : 'runs'}</p>
			<p class="hint">
				As the runners reported it (Claude Code's own figure, OpenCode's estimate): not what was billed.
				A runner that reports no cost (Codex) leaves its run unknown, never $0.
			</p>
			{#if cost.omittedRuns > 0}
				<p class="notice" role="note">
					{cost.omittedRuns} older {cost.omittedRuns === 1 ? 'run is' : 'runs are'} left out: the total is a lower bound.
				</p>
			{/if}
		</section>
		{#if cost.runs.length === 0}
			<section class="surface"><p class="hint">No run output is stored for this task.</p></section>
		{:else}
			<section class="surface" aria-labelledby="runs-heading">
				<h3 id="runs-heading">Runs</h3>
				<table>
					<thead>
						<tr>
							<th scope="col">Run</th>
							<th scope="col">Cost</th>
							{#each TOKEN_COLUMNS as [, label] (label)}<th scope="col" class="num">{label}</th>{/each}
						</tr>
					</thead>
					<tbody>
						{#each cost.runs as run (run.taskUid)}
							<tr>
								<th scope="row">
									<span>{run.runName}</span>
									{#if run.runner}<span class="muted">({run.runner})</span>{/if}
									<time class="muted block" datetime={run.createdAt} title={formatTime(run.createdAt)}>{age(run.createdAt, readAt)}</time>
									{#if run.notes.length > 0}
										<ul class="notes">
											{#each run.notes as note (note)}<li>{noteText(note)}</li>{/each}
										</ul>
									{/if}
								</th>
								<td>{formatCost(run.costUSD, run.status)}</td>
								{#each TOKEN_COLUMNS as [key] (key)}<td class="num">{formatCount(run.tokens[key])}</td>{/each}
							</tr>
							{#if run.attempts.length > 1}
								{#each run.attempts as a (a.id)}
									<tr class="attempt">
										<th scope="row"><span class="muted">attempt</span> <code>{a.id}</code></th>
										<td>{formatCost(a.costUSD, a.status)}</td>
										{#each TOKEN_COLUMNS as [key] (key)}<td class="num">{formatCount(a.tokens[key])}</td>{/each}
									</tr>
								{/each}
							{/if}
						{/each}
					</tbody>
					<tfoot>
						<tr>
							<th scope="row">Total</th>
							<td>{formatCost(cost.costUSD, cost.status)}</td>
							{#each TOKEN_COLUMNS as [key] (key)}<td class="num">{formatCount(cost.tokens[key])}</td>{/each}
						</tr>
					</tfoot>
				</table>
				<p class="hint">Token counters are summed each on its own: runners count cached input and reasoning differently.</p>
			</section>
		{/if}
	{:else if page === null}
		<section class="surface"><p>No task has this id.</p></section>
	{:else if !error}
		<p class="hint">Reading the cost…</p>
	{/if}
</div>

<style>
	.cost-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		max-width: var(--page-wide);
	}
	.surface {
		padding: var(--space-4);
		overflow-x: auto;
	}
	h2,
	h3 {
		margin: 0 0 var(--space-2);
	}
	.id,
	.muted {
		color: var(--color-muted);
	}
	.block {
		display: block;
		font-weight: 400;
		font-size: var(--font-size-sm);
	}
	.notes {
		margin: 0;
		padding: 0;
		list-style: none;
		color: var(--color-warning);
		font-weight: 400;
		font-size: var(--font-size-sm);
	}
	.total {
		margin: 0;
		font-size: var(--font-size-lg);
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: var(--font-size-sm);
	}
	th,
	td {
		text-align: left;
		padding: var(--space-1) var(--space-2);
		border-bottom: 1px solid var(--color-border);
		vertical-align: top;
	}
	.num {
		text-align: right;
		font-variant-numeric: tabular-nums;
	}
	.attempt th {
		padding-left: var(--space-6);
		font-weight: 400;
	}
	tfoot th,
	tfoot td {
		font-weight: 600;
		border-bottom: none;
	}
	.hint {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error,
	.notice {
		margin: var(--space-2) 0 0;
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
