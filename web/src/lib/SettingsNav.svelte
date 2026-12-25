<script lang="ts">
	// The settings page's head: a project picker in place of a row of every
	// project's link, and the page's sections, the ones no project's included.
	import { settingsHref, type SettingsSection } from './settings';

	interface Props {
		projects: string[];
		/** The project whose settings the page shows. */
		current: string;
		sections: SettingsSection[];
		/** Loads another project's settings page. */
		go: (href: string) => void;
	}

	let { projects, current, sections, go }: Props = $props();

	const uid = $props.id();

	function pick(e: Event & { currentTarget: HTMLSelectElement }) {
		const project = e.currentTarget.value;
		if (project !== current) go(settingsHref(project));
	}
</script>

<div class="settings-nav">
	<label for={`${uid}-project`}>Project</label>
	<select id={`${uid}-project`} value={current} onchange={pick}>
		{#each projects as p (p)}
			<option value={p}>{p}</option>
		{/each}
	</select>
	<nav aria-label="Settings sections">
		{#each sections as s (s.id)}
			<a href={`#${s.id}`}>{s.label}</a>
		{/each}
	</nav>
</div>

<style>
	.settings-nav {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	label {
		font-weight: 700;
	}
	nav {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		margin-inline-start: auto;
		font-size: var(--font-size-sm);
	}
</style>
