<script lang="ts">
	import { markLabel, type ProjectEntry, type ProjectMark } from './board';

	interface Props {
		/** The projects (projectList's order). */
		projects: ProjectEntry[];
		/** The board's project; null for every project's. */
		current: string | null;
		/** Whether a mark is being sent: the buttons wait for it. */
		busy?: boolean;
		/** Sets mark of project to on. */
		onmark: (mark: ProjectMark, project: string, on: boolean) => void;
	}

	let { projects, current, busy = false, onmark }: Props = $props();

	const shown = $derived(projects.find((p) => p.name === current));
</script>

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

<style>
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
