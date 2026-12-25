<script lang="ts">
	import { taskNumber } from './tasknumber';
	// One task of the board: its parent's color stripe, its number
	// (taskNumber: the task key), its title (a link
	// to its thread), its project on the every-project board, its typed fields and its agent pull requests (links
	// to GitHub).
	import { formatTime } from '../run/lib/format';
	import { draggable, parentTone, type BoardParentTask } from './board';
	import { age, modeLabel, taskHref } from './inbox';
	import { priorityChip, priorityLabel } from './priority';
	import TagChip from './TagChip.svelte';
	import { isRgbColor } from './settings';
	import type { TaskSummary } from './thread';
	import OriginChip from './OriginChip.svelte';
	import PullRequestLinks from './PullRequestLinks.svelte';
	import type { PullRequest } from './thread';

	interface Props {
		task: TaskSummary;
		parent: BoardParentTask | undefined;
		/** The task's agent pull requests, the highest number first. */
		pullRequests: PullRequest[];
		/** A #rrggbb or one of settings.PROJECT_COLORS; empty keeps the ordinary border. */
		projectColor: string;
		/** Whether the card names its project (the every-project board). */
		showProject: boolean;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		/** A command for this task is on its way. */
		sending: boolean;
		ondragstart: (task: TaskSummary) => void;
		ondragend: () => void;
	}

	let { task, parent, pullRequests, projectColor, showProject, now, sending, ondragstart, ondragend }: Props = $props();

	const canDrag = $derived(draggable(task) && !sending);

	function start(e: DragEvent) {
		e.dataTransfer?.setData('text/plain', task.id);
		if (e.dataTransfer) {
			e.dataTransfer.effectAllowed = 'move';
		}
		ondragstart(task);
	}
</script>

<li
	class="card"
	class:project-violet={projectColor === 'violet'}
	class:project-teal={projectColor === 'teal'}
	class:project-orange={projectColor === 'orange'}
	class:project-pink={projectColor === 'pink'}
	class:project-blue={projectColor === 'blue'}
	class:project-green={projectColor === 'green'}
	style:border-color={isRgbColor(projectColor) ? projectColor : undefined}
	class:has-parent={parent !== undefined}
	class:sending
	class:archived={task.archived}
	data-parent-tone={parent ? parentTone(parent.id) : undefined}
	draggable={canDrag ? 'true' : 'false'}
	ondragstart={canDrag ? start : undefined}
	{ondragend}
	aria-busy={sending ? 'true' : undefined}
>
	{#if parent}
		<span class="stripe parent-{parentTone(parent.id)}" title="Subtask of {taskNumber(parent)} {parent.title}"></span>
	{/if}
	<span class="id">{taskNumber(task)}</span>
	<a class="title" href={taskHref(task)} draggable="false">{task.title}</a>
	{#if parent}
		<span class="parent">subtask of {parent.title}</span>
	{/if}
	<span class="meta">
		{#if showProject}<span class="chip project" title="Project">{task.project}</span>{/if}
		<span>{modeLabel(task.mode)}</span>
		{#if task.agent}<span>{task.agent}</span>{/if}
		{#if task.priority}<span class={priorityChip(task.priority)} title="Priority">{priorityLabel(task.priority)}</span>{/if}
		{#each task.tags ?? [] as tag (tag.name)}<TagChip {tag} />{/each}
		{#if task.archived}<span class="chip" title="Archived: read-only">archived</span>{/if}
		{#if task.local}<span class="chip warning">local</span>{/if}
		{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
		<OriginChip origin={task.origin} />
		<PullRequestLinks {pullRequests} />
		<time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now)}</time>
	</span>
</li>

<style>
	.card {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-2) var(--space-3);
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	.card[draggable='true'] {
		cursor: grab;
	}
	.project-violet {
		border-color: var(--color-parent-1);
	}
	.project-teal {
		border-color: var(--color-parent-2);
	}
	.project-orange {
		border-color: var(--color-parent-3);
	}
	.project-pink {
		border-color: var(--color-parent-4);
	}
	.project-blue {
		border-color: var(--color-parent-5);
	}
	.project-green {
		border-color: var(--color-parent-6);
	}
	.archived {
		opacity: 0.7;
		border-style: dashed;
	}
	.has-parent {
		padding-left: calc(var(--space-3) + var(--space-1));
	}
	.sending {
		opacity: 0.6;
	}
	.stripe {
		position: absolute;
		inset: 0 auto 0 0;
		width: var(--space-1);
		border-radius: var(--radius-sm) 0 0 var(--radius-sm);
	}
	.parent-1 {
		background: var(--color-parent-1);
	}
	.parent-2 {
		background: var(--color-parent-2);
	}
	.parent-3 {
		background: var(--color-parent-3);
	}
	.parent-4 {
		background: var(--color-parent-4);
	}
	.parent-5 {
		background: var(--color-parent-5);
	}
	.parent-6 {
		background: var(--color-parent-6);
	}
	.id,
	.parent,
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.title {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1) var(--space-2);
	}
</style>
