<script lang="ts">
	import BoardPage from './lib/BoardPage.svelte';
	import CostPage from './lib/CostPage.svelte';
	import HistoryPage from './lib/HistoryPage.svelte';
	import InboxPage from './lib/InboxPage.svelte';
	import ParentPage from './lib/ParentPage.svelte';
	import TaskPage from './lib/TaskPage.svelte';
	import ThemeToggle from './lib/ThemeToggle.svelte';
	import type { Fetch } from './lib/api';
	import { loadBoard, sendCommand } from './lib/board';
	import { loadCost } from './lib/cost';
	import { loadInbox, type Inbox } from './lib/inbox';
	import { loadParent } from './lib/parent';
	import { routeOf } from './lib/route';
	import VikunjaRedirect from './lib/VikunjaRedirect.svelte';
	import type { OpenSource } from './lib/taskstream';
	import { loadGordonId, loadRunEvents, loadSide, loadThread } from './lib/thread';

	interface Props {
		/** The path the page shows (location.pathname). */
		pathname?: string;
		/** Reads the inbox (the web API through fetch). */
		load?: () => Promise<Inbox>;
		now?: () => number;
		/** The web API's transport, for the thread page. */
		fetchFn?: Fetch;
		/** Opens a task's event stream (an EventSource by default). */
		openSource?: OpenSource;
		/** A fresh idempotency key for each board drop. */
		newKey?: () => string;
	}

	let {
		pathname = window.location.pathname,
		load = () => loadInbox((input, init) => fetch(input, init)),
		now = Date.now,
		fetchFn = (input, init) => fetch(input, init),
		openSource,
		newKey
	}: Props = $props();

	/** The path an old Vikunja link was replaced with; none until then. */
	let replaced = $state<string | undefined>();
	const route = $derived(routeOf(replaced ?? pathname));

	function replace(href: string) {
		window.history.replaceState(null, '', href);
		replaced = href;
	}
	const headings = {
		inbox: 'Inbox',
		task: 'Task',
		graph: 'Subtasks',
		history: 'History',
		cost: 'Cost',
		vikunja: 'Task',
		board: 'Board',
		'not-found': 'Not found'
	} as const;
	const heading = $derived(
		route.page === 'board' ? `${route.project ?? 'All projects'} / Board` : headings[route.page]
	);
</script>

<div class="shell">
	<nav class="nav" aria-label="Gordon">
		<div class="brand">
			<span class="name">gordon</span>
			<span class="tagline">one app, one ledger</span>
		</div>
		<ul class="links">
			<li>
				<a href="/" aria-current={route.page === 'inbox' ? 'page' : undefined}>Inbox</a>
			</li>
			<li>
				<a href="/board" aria-current={route.page === 'board' ? 'page' : undefined}>Board</a>
			</li>
		</ul>
		<div class="nav-foot">
			<ThemeToggle />
		</div>
	</nav>
	<div class="page">
		<header class="top">
			<h1>{heading}</h1>
		</header>
		<main class="main">
			{#if route.page === 'inbox'}
				<InboxPage {load} {now} />
			{:else if route.page === 'task'}
				<TaskPage
					id={route.id}
					load={(id) => loadThread(fetchFn, id)}
					loadSide={(id) => loadSide(fetchFn, id)}
					loadEvents={(uid, after) => loadRunEvents(fetchFn, uid, after)}
					{openSource}
				/>
			{:else if route.page === 'graph'}
				<ParentPage id={route.id} load={(id) => loadParent(fetchFn, id)} {now} />
			{:else if route.page === 'history'}
				<HistoryPage id={route.id} load={(id) => loadThread(fetchFn, id)} {now} />
			{:else if route.page === 'cost'}
				<CostPage id={route.id} load={(id) => loadCost(fetchFn, id)} />
			{:else if route.page === 'vikunja'}
				<VikunjaRedirect
					vikunjaId={route.vikunjaId}
					load={(n) => loadGordonId(fetchFn, n)}
					{replace}
				/>
			{:else if route.page === 'board'}
				<BoardPage
					project={route.project}
					load={(project) => loadBoard(fetchFn, project)}
					send={(command, id, key) => sendCommand(fetchFn, command, id, key)}
					{newKey}
					{now}
				/>
			{:else}
				<section class="surface">
					<h2>Nothing here</h2>
					<p>No page has this address. <a href="/">Go to the inbox</a></p>
				</section>
			{/if}
		</main>
	</div>
</div>

<style>
	.shell {
		display: grid;
		grid-template-columns: var(--nav-width) 1fr;
		min-height: 100vh;
	}
	.nav {
		display: flex;
		flex-direction: column;
		justify-content: space-between;
		background: var(--color-nav-bg);
		color: var(--color-nav-fg);
		padding: var(--space-6) var(--space-4);
	}
	.brand {
		display: flex;
		flex-direction: column;
	}
	.links {
		flex: 1;
		list-style: none;
		margin: var(--space-6) 0 0;
		padding: 0;
	}
	.links a {
		display: block;
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-nav-fg);
		text-decoration: none;
	}
	.links a:hover {
		background: var(--color-nav-hover);
	}
	.links a[aria-current='page'] {
		background: var(--color-nav-current);
	}
	.links a:focus-visible {
		outline-color: var(--color-nav-focus);
	}
	.name {
		font-size: var(--font-size-xl);
		font-weight: 700;
	}
	.tagline {
		color: var(--color-nav-muted);
		font-size: var(--font-size-xs);
	}
	.page {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.top {
		background: var(--color-surface);
		border-bottom: 1px solid var(--color-border);
		padding: var(--space-3) var(--space-6);
	}
	.top h1 {
		margin: 0;
		font-size: var(--font-size-md);
	}
	.main {
		padding: var(--space-6);
	}
	.main h2 {
		margin-top: 0;
	}
</style>
