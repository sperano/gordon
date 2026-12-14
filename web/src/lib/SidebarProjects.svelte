<script lang="ts">
	import { onMount } from 'svelte';
	import { boardHref } from './board';
	import type { ProjectEntry } from './board';
	import ProjectColor from './ProjectColor.svelte';
	import { sidebarProjects } from './sidebarprefs';

	interface Props {
		/** Reads the projects (loadProjects bound to fetch). */
		load: () => Promise<ProjectEntry[]>;
		/** The project whose board is on screen; null for none. */
		current: string | null;
		/** Colors saved on this page since the project list was read. */
		colors?: ReadonlyMap<string, string>;
		/** Whether the archived projects stay off the list (the current one stays). */
		hideArchived?: boolean;
		/** Reports the one project-list read to the shell. */
		onprojects?: (projects: ProjectEntry[]) => void;
	}

	let { load, current, colors = new Map(), hideArchived = false, onprojects }: Props = $props();

	let projects = $state<ProjectEntry[] | undefined>();
	let failed = $state(false);
	const listed = $derived(projects && sidebarProjects(projects, hideArchived, current));

	/** Read once per page: every link is a plain href, so moving to
	 * another page reads the list again. */
	onMount(async () => {
		try {
			projects = await load();
			onprojects?.(projects);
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
	{:else if listed?.length === 0}
		<p class="note">Every project is archived.</p>
	{:else if listed}
		<ul>
			{#each listed as p (p.name)}
				<li>
					<a href={boardHref(p.name)} aria-current={current === p.name ? 'page' : undefined}
						><ProjectColor color={colors.has(p.name) ? colors.get(p.name)! : p.color} /><span>{p.name}</span></a
					>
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
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-nav-fg);
		text-decoration: none;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	a span:last-child {
		overflow: hidden;
		text-overflow: ellipsis;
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
