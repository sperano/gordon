<script lang="ts">
	// A children plan's subtasks, read-only before approval: no task
	// exists yet for any of them, so none of their agent, effort, cores or
	// memory can be overridden here (CommandRow's and ProposalsPanel's own-task
	// overrides both need a task id). The aligned content/resources rows and
	// their column tokens follow ProposalsPanel's redesign so a plan's
	// children read like any other subtask list.
	import { childLabel, planLayers, planSummaryLine, resolveChoices, type PlanChild } from './plan';
	import { coresLabel, memoryLabel } from './resources';
	import type { CoreChoice, MemoryChoice } from './thread';
	import type { NewTaskProject } from './newtask';

	interface Props {
		children: PlanChild[];
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		/** The task's project's new-task options, for the resolved agent and effort; undefined while not loaded. */
		project?: NewTaskProject;
	}

	let { children, coreChoices, memoryChoices, project }: Props = $props();

	const layers = $derived(planLayers(children));
	const summary = $derived(planSummaryLine(children));
	const titles = $derived(new Map(children.map((c) => [c.position, c.title])));

	/** The row's dependency line: "Starts first" or "After A, B completes". */
	function afterLine(child: PlanChild): string {
		if (child.blockedBy.length === 0) {
			return 'Starts first';
		}
		const names = child.blockedBy.map((b) => `“${titles.get(b) ?? childLabel(b)}”`).join(', ');
		return `After ${names} completes`;
	}

	/** The row's first descriptive line of its brief, blank for none. */
	function briefLine(brief: string): string {
		return brief.split('\n').find((line) => line.trim() !== '')?.trim() ?? '';
	}
</script>

<div class="chart" role="group" aria-label="Dependency chart">
	{#each layers as layer, i (i)}
		{#if i > 0}<span class="arrow" aria-hidden="true">→</span>{/if}
		<div class="layer">
			{#each layer as child (child.position)}
				<span class="pill">{childLabel(child.position)} · {child.title}</span>
			{/each}
		</div>
	{/each}
</div>
{#if summary}
	<p class="summary">{summary}</p>
{/if}
<ul class="children">
	{#each children as child (child.position)}
		{@const resolved = resolveChoices(child.choices, project, coreChoices, memoryChoices)}
		<li class="child">
			<div class="description">
				<span class="title">{childLabel(child.position)} · {child.title}</span>
				<div class="meta">{afterLine(child)}{briefLine(child.brief) ? ` · ${briefLine(child.brief)}` : ''}</div>
				<div class="meta agent">{resolved.agent} · {resolved.effort}</div>
			</div>
			<div class="resource-fields">
				<span><span class="meta">Cores</span><span>{coresLabel(coreChoices, child.choices.cores)}</span></span>
				<span><span class="meta">Memory</span><span>{memoryLabel(memoryChoices, child.choices.memory)}</span></span>
			</div>
		</li>
	{/each}
</ul>

<style>
	.chart {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin-bottom: var(--space-3);
	}
	.layer {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.pill {
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
		font-size: var(--font-size-sm);
	}
	.arrow {
		color: var(--color-muted);
	}
	.summary {
		margin: 0 0 var(--space-3);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.children {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.child {
		display: grid;
		grid-template-columns: minmax(0, 1fr) calc(2 * var(--proposal-resource-column) + var(--space-3));
		align-items: center;
		gap: var(--space-4);
		padding: var(--space-3) 0;
		border-top: 1px solid var(--color-border);
	}
	.description {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.title {
		font-weight: 600;
	}
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.description .meta {
		margin-top: var(--space-1);
	}
	.resource-fields {
		min-width: 0;
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-3);
		font-size: var(--font-size-sm);
		overflow-wrap: anywhere;
	}
	.resource-fields > span {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	@container (max-width: 48rem) {
		.child {
			grid-template-columns: minmax(0, 1fr);
			gap: var(--space-2);
		}
	}
</style>
