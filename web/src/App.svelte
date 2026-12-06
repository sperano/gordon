<script lang="ts">
	import InboxPage from './lib/InboxPage.svelte';
	import ThemeToggle from './lib/ThemeToggle.svelte';
	import { loadInbox, type Inbox } from './lib/inbox';
	import { routeOf } from './lib/route';

	interface Props {
		/** The path the page shows (location.pathname). */
		pathname?: string;
		/** Reads the inbox (the web API through fetch). */
		load?: () => Promise<Inbox>;
		now?: () => number;
	}

	let {
		pathname = window.location.pathname,
		load = () => loadInbox((input, init) => fetch(input, init)),
		now = Date.now
	}: Props = $props();

	const route = $derived(routeOf(pathname));
	const headings = { inbox: 'Inbox', task: 'Task', 'not-found': 'Not found' } as const;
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
		</ul>
		<div class="nav-foot">
			<ThemeToggle />
		</div>
	</nav>
	<div class="page">
		<header class="top">
			<h1>{headings[route.page]}</h1>
		</header>
		<main class="main">
			{#if route.page === 'inbox'}
				<InboxPage {load} {now} />
			{:else if route.page === 'task'}
				<section class="surface">
					<h2>Task {route.id}</h2>
					<p>The task thread page is not built yet. <a href="/">Back to the inbox</a></p>
				</section>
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
