<script lang="ts">
	import { boardHref, markLabel, type ProjectEntry, type ProjectMark } from './board';
	import ProjectColor from './ProjectColor.svelte';

	interface Props {
		/** The projects, favorites first and archived last (projectList's order). */
		projects: ProjectEntry[];
		/** The board's project; null for every project's. */
		current: string | null;
		/** Whether a mark is being sent: the buttons wait for it. */
		busy?: boolean;
		/** Sets mark of project to on. */
		onmark: (mark: ProjectMark, project: string, on: boolean) => void;
	}

	let { projects, current, busy = false, onmark }: Props = $props();

	const live = $derived(projects.filter((p) => !p.archived));
	const archived = $derived(projects.filter((p) => p.archived));
	const shown = $derived(projects.find((p) => p.name === current));
</script>

{#snippet link(p: ProjectEntry)}
	<a href={boardHref(p.name)} aria-current={current === p.name ? 'page' : undefined}
		><ProjectColor color={p.color} />{#if p.favorite}<span class="star" aria-hidden="true">★</span>{/if}{p.name}</a
	>
{/snippet}

<div class="project-nav">
	<nav class="projects" aria-label="Projects">
		<a href={boardHref(null)} aria-current={current === null ? 'page' : undefined}>All projects</a>
		{#each live as p (p.name)}
			{@render link(p)}
		{/each}
	</nav>
	{#if archived.length > 0}
		<details class="archived" open={shown?.archived}>
			<summary>Archived projects ({archived.length})</summary>
			<nav class="projects" aria-label="Archived projects">
				{#each archived as p (p.name)}
					{@render link(p)}
				{/each}
			</nav>
		</details>
	{/if}
	{#if shown}
		<div class="marks">
			{#if shown.archived}
				<span class="muted">Archived: its tasks stay off the every-project board.</span>
			{/if}
			<button type="button" disabled={busy} onclick={() => onmark('favorite', shown.name, !shown.favorite)}
				>{markLabel('favorite', shown)}</button
			>
			<button type="button" disabled={busy} onclick={() => onmark('archived', shown.name, !shown.archived)}
				>{markLabel('archived', shown)}</button
			>
		</div>
	{/if}
</div>

<style>
	.project-nav {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.projects {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.projects a[aria-current='page'] {
		font-weight: 700;
		text-decoration: none;
	}
	.projects a {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
	}
	.star {
		margin-right: 0;
	}
	.archived summary {
		cursor: pointer;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.archived .projects {
		margin-top: var(--space-1);
	}
	.marks {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
