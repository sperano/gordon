<script lang="ts">
	import ThemeToggle from './lib/ThemeToggle.svelte';
</script>

<div class="shell">
	<nav class="nav" aria-label="Gordon">
		<div class="brand">
			<span class="name">gordon</span>
			<span class="tagline">one app, one ledger</span>
		</div>
		<div class="nav-foot">
			<ThemeToggle />
		</div>
	</nav>
	<div class="page">
		<header class="top">
			<h1>gordon</h1>
		</header>
		<main class="main">
			<section class="surface">
				<h2>Nothing to show yet</h2>
				<p>The inbox, the board and the task threads arrive here next.</p>
			</section>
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
