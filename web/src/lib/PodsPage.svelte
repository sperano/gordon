<script lang="ts">
	// The pods page: the agents' namespace's live pods, what each is for,
	// and what they ask for and use, read every refreshMs while the tab is
	// visible. A failed read keeps the last answer on screen under the error.
	// The image puller's and the cluster triage watcher's pods are left out
	// of every figure and list unless the owner shows them (each choice kept
	// in localStorage). A click on a column's header sorts the pods or the
	// nodes by it (each kept in localStorage too).
	import { onMount } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import { age, APP_TITLE, taskHref } from './inbox';
	import { poll } from './poll';
	import { HIDDEN_APPS, loadShown, saveShow, shownPods, type HiddenApp } from './podsfilter';
	import { localStore } from './theme';
	import { loadNodeSort, nextNodeSort, NODE_COLUMNS, nodeLabel, saveNodeSort, sortNodes, type NodeSortColumn } from './nodesort';
	import { loadPodSort, nextPodSort, POD_COLUMNS, savePodSort, sortPods, type PodSortColumn } from './podsort';
	import SortButton from './SortButton.svelte';
	import { ariaSort } from './tablesort';
	import { formatCores, formatMemory, percent, podStats, PODS_REFRESH_MS, type Pods, type PodStats } from './pods';

	interface Props {
		/** Reads the pods (loadPods bound to fetch). */
		load: () => Promise<Pods>;
		/** The clock the pods' ages are read from, at each read. */
		now: () => number;
		refreshMs?: number;
		/** Where the owner's choices to show the hidden apps and the sorts are kept (localStorage). */
		store?: Storage;
	}

	let { load, now, refreshMs = PODS_REFRESH_MS, store = localStore() }: Props = $props();

	// The store is read once: the app mounts a new page for each visit.
	// svelte-ignore state_referenced_locally
	let show = $state(loadShown(store));
	// svelte-ignore state_referenced_locally
	let sort = $state(loadPodSort(store));
	// svelte-ignore state_referenced_locally
	let nodeSort = $state(loadNodeSort(store));

	let pods = $state<Pods | undefined>();
	let error = $state<string | undefined>();
	let readAt = $state(0);
	let reading = false;
	const shown = $derived(pods ? shownPods(pods.pods, show) : []);
	const stats = $derived(pods ? podStats(shown) : undefined);
	const sorted = $derived(sortPods(shown, sort));
	const sortedNodes = $derived(stats ? sortNodes(stats.nodes, nodeSort) : []);

	function sortBy(column: PodSortColumn) {
		sort = nextPodSort(sort, column);
		savePodSort(store, sort);
	}

	function sortNodesBy(column: NodeSortColumn) {
		nodeSort = nextNodeSort(nodeSort, column);
		saveNodeSort(store, nodeSort);
	}

	function toggleShow(app: HiddenApp, e: Event) {
		const checked = (e.currentTarget as HTMLInputElement).checked;
		const next = new Set(show);
		if (checked) {
			next.add(app.app);
		} else {
			next.delete(app.app);
		}
		show = next;
		saveShow(store, app, checked);
	}

	async function refresh() {
		if (reading) {
			return;
		}
		reading = true;
		try {
			pods = await load();
			readAt = now();
			error = undefined;
		} catch (e) {
			error = `Could not read the pods: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			reading = false;
		}
	}

	onMount(() => {
		document.title = `pods · ${APP_TITLE}`;
		const stop = poll(refresh, refreshMs);
		return () => {
			stop();
			document.title = APP_TITLE;
		};
	});

	/** "used · n% of total what", or used alone when total is 0. */
	function share(used: number, total: number, format: (n: number) => string, what: string): string {
		const p = percent(used, total);
		return p === null ? format(used) : `${format(used)} · ${p}% of ${format(total)} ${what}`;
	}

	/**
	 * The memory in use and its share of the limits, read over the pods
	 * that have one: when some pods have none, the share names them.
	 */
	function memoryShare(s: PodStats): string {
		const { usage, limited } = s;
		if (limited.usage.memoryBytes === usage.memoryBytes) {
			return share(usage.memoryBytes, limited.limits.memoryBytes, formatMemory, 'limit');
		}
		const p = percent(limited.usage.memoryBytes, limited.limits.memoryBytes);
		const used = formatMemory(usage.memoryBytes);
		return p === null ? used : `${used} · pods with a limit at ${p}% of ${formatMemory(limited.limits.memoryBytes)}`;
	}
</script>

<div class="pods-page">
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if pods?.status === 'OFF'}
		<section class="surface"><p>The pods page is off: the deployment names no namespace.</p></section>
	{:else if pods?.status === 'DOWN'}
		<section class="surface"><p class="notice" role="note">The pods are unavailable: Kubernetes or the database did not answer.</p></section>
	{:else if pods && stats}
		<section class="surface" aria-labelledby="stats-heading">
			<h2 id="stats-heading">{stats.pods} {stats.pods === 1 ? 'pod' : 'pods'} in <code>{pods.namespace}</code></h2>
			<div class="options">
				{#each HIDDEN_APPS as app (app.app)}
					<label class="option"><input type="checkbox" checked={show.has(app.app)} onchange={(e) => toggleShow(app, e)} /> {app.label}</label>
				{/each}
			</div>
			{#if pods.truncated}
				<p class="notice" role="note">The namespace holds more pods than one read lists: the figures are a lower bound.</p>
			{/if}
			{#if !pods.metrics}
				<p class="notice" role="note">metrics-server did not answer: no usage is shown.</p>
			{/if}
			<dl class="stats">
				<div><dt>Running</dt><dd>{stats.running}</dd></div>
				<div><dt>Pending</dt><dd>{stats.pending}</dd></div>
				<div><dt>CPU in use</dt><dd>{pods.metrics ? share(stats.usage.cpuMillis, stats.meteredRequests.cpuMillis, formatCores, 'requested') : '–'}</dd></div>
				<div><dt>Memory in use</dt><dd>{pods.metrics ? memoryShare(stats) : '–'}</dd></div>
				<div><dt>Memory requested</dt><dd>{formatMemory(stats.requests.memoryBytes)}</dd></div>
				<div><dt>Restarts</dt><dd>{stats.restarts}</dd></div>
				{#if stats.busiest?.usage}
					<div><dt>Busiest</dt><dd><code>{stats.busiest.name}</code> at {formatCores(stats.busiest.usage.cpuMillis)}</dd></div>
				{/if}
				{#if stats.hungriest?.usage}
					<div><dt>Hungriest</dt><dd><code>{stats.hungriest.name}</code> at {formatMemory(stats.hungriest.usage.memoryBytes)}</dd></div>
				{/if}
				{#if stats.oldest}
					{@const at = stats.oldest.startedAt ?? stats.oldest.createdAt}
					<div><dt>Oldest</dt><dd><code>{stats.oldest.name}</code>, {stats.oldest.startedAt ? 'started' : 'created'} <time datetime={at} title={formatTime(at)}>{age(at, readAt)}</time></dd></div>
				{/if}
			</dl>
			{#if stats.agents.length > 0}
				<h3>Runs by agent</h3>
				<ul class="chips">
					{#each stats.agents as [agent, n] (agent)}<li>{agent} <strong>{n}</strong></li>{/each}
				</ul>
			{/if}
		</section>
		{#if stats.nodes.length > 0}
			<section class="surface" aria-labelledby="nodes-heading">
				<h3 id="nodes-heading">Nodes</h3>
				<table>
					<thead>
						<tr>
							{#each NODE_COLUMNS as c (c.column)}
								<th scope="col" class:num={c.num} aria-sort={ariaSort(nodeSort, c.column)}>
									<SortButton label={c.label} direction={c.column === nodeSort.column ? nodeSort.direction : undefined} onsort={() => sortNodesBy(c.column)} />
								</th>
							{/each}
						</tr>
					</thead>
					<tbody>
						{#each sortedNodes as n (n.node)}
							<tr>
								<th scope="row">{nodeLabel(n)}</th>
								<td class="num">{n.pods}</td>
								<td class="num">{pods.metrics ? formatCores(n.usage.cpuMillis) : '–'}</td>
								<td class="num">{pods.metrics ? formatMemory(n.usage.memoryBytes) : '–'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</section>
		{/if}
		<section class="surface" aria-labelledby="pods-heading">
			<h3 id="pods-heading">Pods</h3>
			{#if shown.length === 0}
				<p class="hint">No pod is running.</p>
			{:else}
				<table>
					<thead>
						<tr>
							{#each POD_COLUMNS as c (c.column)}
								<th scope="col" class:num={c.num} aria-sort={ariaSort(sort, c.column)}>
									<SortButton label={c.label} direction={c.column === sort.column ? sort.direction : undefined} onsort={() => sortBy(c.column)} />
								</th>
							{/each}
						</tr>
					</thead>
					<tbody>
						{#each sorted as p (p.name)}
							{@const at = p.startedAt ?? p.createdAt}
							<tr>
								<th scope="row" class="name">{p.name}</th>
								<td>
									{#if p.taskId}
										<a href={taskHref({ id: p.taskId })} title={p.detail ?? undefined}>{p.description}</a>
									{:else}
										{p.description}
									{/if}
								</td>
								<td>{p.phase}</td>
								<td>{p.node}</td>
								<td><time datetime={at} title={formatTime(at)}>{age(at, readAt)}</time></td>
								<td class="num">{p.usage ? formatCores(p.usage.cpuMillis) : '–'}
									<span class="muted block">req {formatCores(p.requests.cpuMillis)}</span></td>
								<td class="num">{p.usage ? formatMemory(p.usage.memoryBytes) : '–'}
									{#if p.limits.memoryBytes > 0}<span class="muted block">limit {formatMemory(p.limits.memoryBytes)}</span>{/if}</td>
								<td class="num">{p.ready}/{p.containers}</td>
								<td class="num">{p.restarts}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{/if}
		</section>
	{:else if !error}
		<p class="hint">Reading the pods…</p>
	{/if}
</div>

<style>
	.pods-page {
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
	.options {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.option {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		font-size: var(--font-size-sm);
	}
	.stats {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
		gap: var(--space-2) var(--space-4);
		margin: var(--space-2) 0;
	}
	dt {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	dd {
		margin: 0;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.chips li {
		padding: var(--space-1) var(--space-2);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		font-size: var(--font-size-sm);
	}
	.muted {
		color: var(--color-muted);
	}
	.block {
		display: block;
		font-size: var(--font-size-sm);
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
	/* A pod's name reads like the other columns: a row header only for assistive technology. */
	.name {
		font-weight: normal;
	}
	.num {
		text-align: right;
		font-variant-numeric: tabular-nums;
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
