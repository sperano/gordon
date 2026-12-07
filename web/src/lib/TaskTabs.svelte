<script lang="ts">
	// The tabs of a task's pages: its thread, its history, its cost. Plain
	// links: each tab is its own address.
	import { costHref } from './cost';
	import { historyHref } from './history';
	import { threadHref } from './thread';

	let { id, current }: { id: string; current: 'thread' | 'history' | 'cost' } = $props();

	const tabs = $derived([
		{ tab: 'thread', label: 'Thread', href: threadHref(id) },
		{ tab: 'history', label: 'History', href: historyHref(id) },
		{ tab: 'cost', label: 'Cost', href: costHref(id) }
	]);
</script>

<nav class="tabs" aria-label="Task views">
	{#each tabs as t (t.tab)}
		<a href={t.href} aria-current={t.tab === current ? 'page' : undefined}>{t.label}</a>
	{/each}
</nav>

<style>
	.tabs {
		display: flex;
		gap: var(--space-1);
		border-bottom: 1px solid var(--color-border);
	}
	.tabs a {
		padding: var(--space-1) var(--space-3);
		color: var(--color-link);
		text-decoration: none;
		border-bottom: 2px solid transparent;
		margin-bottom: -1px;
	}
	.tabs a:hover {
		background: var(--color-hover);
	}
	.tabs a[aria-current='page'] {
		color: var(--color-fg);
		font-weight: 600;
		border-bottom-color: var(--color-accent);
	}
</style>
