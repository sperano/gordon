<script lang="ts">
	// The thread's header: the task's typed fields, its pull requests and
	// the image builds their merges started (each linked on the builds
	// page), who has the ball, and the tasks related to it
	// (RelationEditor). The shell masthead identifies and links the project.
	import type { TaskBuild } from './builds';
	import { buildHref, finishedLabel, stateTone } from './buildsview';
	import { modeLabel } from './inbox';
	import PriorityControl from './PriorityControl.svelte';
	import { priorityChip, priorityLabel, type PriorityApi, type PriorityState } from './priority';
	import RelationEditor, { type RelationEdits } from './RelationEditor.svelte';
	import SnoozeControl from './SnoozeControl.svelte';
	import { snoozable, snoozeLabel, type SnoozeApi, type SnoozeState } from './snooze';
	import StatusBadge from './StatusBadge.svelte';
	import OriginChip from './OriginChip.svelte';
	import {
		LABEL_CORES_TITLE,
		LABEL_MEMORY_TITLE,
		NO_CORES_TITLE,
		NO_MEMORY_TITLE,
		unsetCoresLabel,
		unsetMemoryLabel
	} from './resources';
	import {
		ballOf,
		threadHref,
		type CoreChoice,
		type LabelChoices,
		type MemoryChoice,
		type PullRequest,
		type Relations,
		type TaskSummary
	} from './thread';

	let {
		task,
		relations,
		pullRequests,
		builds = [],
		coreChoices = [],
		memoryChoices = [],
		labelChoices,
		edits,
		snooze,
		onsnooze = () => {},
		priority,
		onpriority = () => {}
	}: {
		task: TaskSummary;
		relations: Relations;
		pullRequests: PullRequest[];
		/** The image builds the merges of its pull requests started. */
		builds?: TaskBuild[];
		/** The configured cores and memory choices: a task without one shows its labels' choice, else the default's value. */
		coreChoices?: CoreChoice[];
		memoryChoices?: MemoryChoice[];
		/** The choices its labels select, shown for a task without a choice of its own. */
		labelChoices?: LabelChoices;
		edits?: RelationEdits;
		/** Snoozes the task; without it the snooze is only shown. */
		snooze?: SnoozeApi;
		/** The task's snooze as a write answered it. */
		onsnooze?: (state: SnoozeState) => void;
		/** Sets the task's priority; without it the priority is only shown. */
		priority?: PriorityApi;
		/** The task's priority as a write answered it. */
		onpriority?: (state: PriorityState) => void;
	} = $props();

	const ball = $derived(ballOf(task.status));
	const snoozed = $derived(snoozeLabel(task));
	const coresTitle = $derived(
		task.cores ? 'The cores its runs request' : labelChoices?.cores ? LABEL_CORES_TITLE : NO_CORES_TITLE
	);
	const memoryTitle = $derived(
		task.memory ? 'The memory limit of its runs' : labelChoices?.memory ? LABEL_MEMORY_TITLE : NO_MEMORY_TITLE
	);
</script>

<header class="task-header">
	<div class="title">
		<h2>{task.title}</h2>
		<StatusBadge status={task.status} large />
	</div>
	{#if task.archived}
		<p class="archived" role="note">Archived from Vikunja: read-only. No command can be sent to this task.</p>
	{:else if task.deleted}
		<p class="archived" role="note">Deleted: left out of the board, the list and the inbox.</p>
	{/if}
	<p class="fields">
		<span class="chip info">{modeLabel(task.mode)}</span>
		{#if task.priority}<span class={priorityChip(task.priority)} title="Priority">priority {priorityLabel(task.priority)}</span>{/if}
		<span class="chip">{task.agent ?? 'default agent'}</span>
		{#if task.effort}<span class="chip">effort {task.effort}</span>{/if}
		<span class="chip" title={coresTitle}>cores {task.cores || unsetCoresLabel(coreChoices, labelChoices)}</span>
		<span class="chip" title={memoryTitle}>memory {task.memory || unsetMemoryLabel(memoryChoices, labelChoices)}</span>
		{#if task.local}<span class="chip warning">local</span>{/if}
		{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
		<OriginChip origin={task.origin} />
		{#if task.fixSuggestions}<span class="chip">fix suggestions</span>{/if}
		{#each pullRequests as pr (pr.url)}
			<a class="chip merged" href={pr.url} target="_blank" rel="noopener noreferrer"
				>{pr.repository}#{pr.number}</a
			>
		{/each}
		{#each builds as build (build.id)}
			<a
				class="chip {stateTone(build)}"
				href={buildHref(build.id)}
				title="Image build {build.id} ({build.environment}) on the builds page"
				>build {build.image} · {finishedLabel(build)}</a
			>
		{/each}
		<span class="chip ball {ball.holder}">{ball.label}</span>
		{#if snoozed}<span class="chip info">{snoozed}</span>{/if}
	</p>
	{#if priority && !task.archived}
		<PriorityControl {task} api={priority} onchange={onpriority} />
	{/if}
	{#if snooze && snoozable(task)}
		<SnoozeControl {task} api={snooze} onchange={onsnooze} />
	{/if}
	<RelationEditor task={task.id} {relations} {edits} />
</header>

<style>
	.title {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
	}
	h2 {
		margin: 0;
	}
	.archived {
		margin: var(--space-3) 0 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.fields {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
	}
	.fields a.chip {
		text-decoration: none;
	}
	.ball.agent {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.ball.you {
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.ball.gordon {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
</style>
