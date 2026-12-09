<script lang="ts">
	import { onMount } from 'svelte';
	import { boardHref } from './board';

	interface Props {
		/** Reads the projects (loadProjects bound to fetch). */
		load: () => Promise<string[]>;
		/** The project whose board is on screen; null for none. */
		current: string | null;
	}

	let { load, current }: Props = $props();

	let projects = $state<string[] | undefined>();
	let failed = $state(false);

	/** Read once per page: every link is a plain href, so moving to
	 * another page reads the list again. */
	onMount(async () => {
		try {
			projects = await load();
		} catch {
			failed = true;
		}
	});
</script>

<section class="projects" aria-labelledby="sidebar-projects">
	<p class="label" id="sidebar-projects">Projects</p>
	{#if failed}
		<p class="note">Projects not read.</p>
	{:else if projects?.length === 0}
		<p class="note">No project has tasks yet.</p>
	{:else if projects}
		<ul>
			{#each projects as p (p)}
				<li>
					<a href={boardHref(p)} aria-current={current === p ? 'page' : undefined}>{p}</a>
				</li>
			{/each}
		</ul>
	{/if}
</section>

<style>
	.projects {
		margin-top: var(--space-6);
	}
	.label {
		margin: 0 0 var(--space-1);
		padding: 0 var(--space-2);
		color: var(--color-nav-muted);
		font-size: var(--font-size-xs);
		font-weight: 600;
		text-transform: uppercase;
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	a {
		display: block;
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-nav-fg);
		text-decoration: none;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	a:hover {
		background: var(--color-nav-hover);
	}
	a[aria-current='page'] {
		background: var(--color-nav-current);
	}
	a:focus-visible {
		outline-color: var(--color-nav-focus);
	}
	.note {
		margin: 0;
		padding: 0 var(--space-2);
		color: var(--color-nav-muted);
		font-size: var(--font-size-xs);
	}
</style>
