<script lang="ts">
	// A planned task's main pane tabs (plantabs.ts): "Plan vN" for the
	// latest revision, one tab per older revision, and "Thread". The latest
	// revision's tab holds its decision (the latest snippet: PlanPanel); an
	// older one's only reads, replaced by the latest; a comparison
	// (PlanCompare) shows in its newer revision's tab. The thread itself
	// stays the page's: this pane renders nothing for it, nor for the draft
	// (DraftView, which selects no tab).
	import type { Snippet } from 'svelte';
	import PlanCompare from './PlanCompare.svelte';
	import PlanRevisionView from './PlanRevisionView.svelte';
	import type { NewTaskProject } from './newtask';
	import type { PlanApproval, PlanRevision } from './plan';
	import { paneTabs, tabOf, type PaneView } from './plantabs';
	import type { CoreChoice, MemoryChoice } from './thread';

	interface Props {
		/** Every revision of the plan, oldest first. */
		revisions: PlanRevision[];
		approval: PlanApproval | null;
		view: PaneView;
		onview: (view: PaneView) => void;
		/** The latest revision's panel, with its decision. */
		latest: Snippet;
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		project?: NewTaskProject;
	}

	let { revisions, approval, view, onview, latest, coreChoices, memoryChoices, project }: Props = $props();

	const tabs = $derived(paneTabs(revisions));
	const newest = $derived(revisions.reduce((n, r) => Math.max(n, r.revision), 0));
	const current = $derived(tabOf(view));
	const byNumber = (n: number) => revisions.find((r) => r.revision === n);
	const shown = $derived(view.kind === 'plan' || view.kind === 'compare' ? byNumber(view.revision) : undefined);
	const previous = $derived(view.kind === 'compare' ? byNumber(view.revision - 1) : undefined);
</script>

{#if tabs.length > 0}
	<div class="tabs" role="tablist" aria-label="Plan and thread">
		{#each tabs as t (t.id)}
			<button
				type="button"
				role="tab"
				id="pane-tab-{t.id}"
				aria-selected={t.id === current}
				aria-controls="pane-panel"
				onclick={() => onview(t.view)}>{t.label}</button
			>
		{/each}
	</div>
	{#if shown}
		<div class="panel" role="tabpanel" id="pane-panel" aria-labelledby="pane-tab-{current}">
			{#if view.kind === 'compare' && previous}
				<PlanCompare before={previous} after={shown} onclose={() => onview({ kind: 'plan', revision: shown.revision })} />
			{:else if shown.revision === newest}
				{@render latest()}
			{:else}
				<section class="surface">
					<p class="replaced" role="note">
						{approval?.revision === shown.revision
							? `Revision ${shown.revision}, approved.`
							: `Revision ${shown.revision}, replaced by v${newest}.`}
					</p>
					<PlanRevisionView plan={shown} {coreChoices} {memoryChoices} {project} />
				</section>
			{/if}
		</div>
	{/if}
{/if}

<style>
	.tabs {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
		border-bottom: 1px solid var(--color-border);
	}
	.tabs button {
		padding: var(--space-1) var(--space-3);
		border: none;
		border-bottom: 2px solid transparent;
		border-radius: 0;
		margin-bottom: -1px;
		background: none;
		color: var(--color-link);
	}
	.tabs button:hover {
		background: var(--color-hover);
	}
	.tabs button[aria-selected='true'] {
		color: var(--color-fg);
		font-weight: 600;
		border-bottom-color: var(--color-accent);
	}
	.surface {
		padding: var(--space-4);
	}
	.replaced {
		margin: 0 0 var(--space-3);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-neutral);
		background: var(--color-neutral-bg);
	}
</style>
