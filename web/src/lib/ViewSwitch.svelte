<script lang="ts">
	// The views of a project's tasks, as Vikunja's view tabs: the board
	// (a column per status) and the list (one sortable table).
	import { boardHref } from './board';
	import { listHref } from './tasklist';

	let { project, current }: { project: string | null; current: 'board' | 'list' } = $props();
</script>

<nav class="views" aria-label="Views">
	<a href={boardHref(project)} aria-current={current === 'board' ? 'page' : undefined}>Board</a>
	<a href={listHref(project)} aria-current={current === 'list' ? 'page' : undefined}>List</a>
</nav>

<style>
	.views {
		display: flex;
		gap: var(--space-1);
	}
	.views a {
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		text-decoration: none;
	}
	.views a[aria-current='page'] {
		font-weight: 700;
		background: var(--color-surface);
	}
</style>
