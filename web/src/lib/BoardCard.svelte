<script lang="ts">
	import { taskNumber } from './tasknumber';
	// One task of the board: its parent's color stripe, its number
	// (taskNumber: the task key), its title (a link to its thread), its
	// planning badge or status badge, its resolved agent/effort/resources,
	// its project on the every-project board, its typed fields and its
	// agent pull requests (links to GitHub), and its contextual
	// primary action, when the task has one. Task controls opens the task drawer (BoardDrawer),
	// a quicker view of the same controls the task page offers.
	import { formatTime } from '../run/lib/format';
	import { draggable, parentTone, type BoardParentTask } from './board';
	import { cardActions, cardBadge, resolvedChoices, resolvedSummary, type ProjectDefaults } from './boardaction';
	import { age, modeLabel, taskHref } from './inbox';
	import type { PlanningActivity } from './planning';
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
		/** The task's planning activity; undefined for a task never planned (or whose column the board does not ask planning for). */
		planning?: PlanningActivity;
		/** A Queued or blocked task's open blocker; undefined otherwise, or while a Queued one waits for an execution slot instead. */
		blocker?: BoardParentTask;
		/** The card is in the board's blocked lane: it never drags. */
		blocked?: boolean;
		/** The card is in a panel whose cards never drag (BoardNeedsApproval), whatever the task. */
		fixed?: boolean;
		/** Every configured project's execution defaults, by name (boardcard.ts's projectDefaults). */
		defaults?: Map<string, ProjectDefaults>;
		ondragstart: (task: TaskSummary) => void;
		ondragend: () => void;
		/** Opens the task drawer. */
		onopen?: (task: TaskSummary) => void;
		/** Sends Plan at once (a saved idea's card action). */
		onplan?: (task: TaskSummary) => void;
		/** Sends Dispatch at once (a saved idea's card action). */
		onstart?: (task: TaskSummary) => void;
		/** Sends Don't start at once: cancels a queued start (a blocked Queued card's action). */
		oncancel?: (task: TaskSummary) => void;
	}

	let {
		task,
		parent,
		pullRequests,
		projectColor,
		showProject,
		now,
		sending,
		planning,
		blocker,
		blocked = false,
		fixed = false,
		defaults = new Map(),
		ondragstart,
		ondragend,
		onopen = () => {},
		onplan = () => {},
		onstart = () => {},
		oncancel = () => {}
	}: Props = $props();

	const canDrag = $derived(draggable(task) && !blocked && !fixed && !sending);
	const badge = $derived(cardBadge(task, planning, blocker, blocked));
	const resolved = $derived(resolvedSummary(resolvedChoices(task, defaults)));
	const actions = $derived(cardActions(task, planning, blocker, parent, defaults.get(task.project)?.askLane ?? false));

	function start(e: DragEvent) {
		e.dataTransfer?.setData('text/plain', task.id);
		if (e.dataTransfer) {
			e.dataTransfer.effectAllowed = 'move';
		}
		ondragstart(task);
	}

	function act(action: (typeof actions)[number]) {
		if (action.kind === 'planNow') {
			onplan(task);
		} else if (action.kind === 'startNow') {
			onstart(task);
		} else if (action.kind === 'cancelStart') {
			oncancel(task);
		}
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
	<div class="head">
		<span class="id">{taskNumber(task)}</span>
		{#if badge}<span class="chip" title={badge.text} class:info={badge.tone === 'info'} class:success={badge.tone === 'success'} class:warning={badge.tone === 'warning'}>{badge.text}</span>{/if}
		<button type="button" class="open" aria-label="Task controls for {task.title}" onclick={() => onopen(task)}>Task controls</button>
	</div>
	<a class="title" href={taskHref(task)} draggable="false">{task.title}</a>
	{#if parent}
		<span class="parent">subtask of {parent.title}</span>
	{/if}
	<span class="resolved">{resolved}</span>
	<span class="meta">
		{#if showProject}<span class="chip project" title="Project">{task.project}</span>{/if}
		<span>{modeLabel(task.mode)}</span>
		{#if task.priority}<span class={priorityChip(task.priority)} title="Priority">{priorityLabel(task.priority)}</span>{/if}
		{#each task.tags ?? [] as tag (tag.name)}<TagChip {tag} />{/each}
		{#if task.archived}<span class="chip" title="Archived: read-only">archived</span>{/if}
		{#if task.local}<span class="chip warning">local</span>{/if}
		{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
		<OriginChip origin={task.origin} />
		<PullRequestLinks {pullRequests} />
		<time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now)}</time>
	</span>
	{#if actions.length > 0}
	<div class="actions">
		{#each actions as action (action.label)}
			{#if action.kind === 'link'}
				<a class="action" href={action.href}>{action.label}</a>
			{:else}
				<button type="button" class="action" class:primary={action.kind === 'planNow'} disabled={sending} onclick={() => act(action)}>
					{action.label}
				</button>
			{/if}
		{/each}
	</div>
	{/if}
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
	.meta,
	.resolved {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	/* Wraps rather than overflows the fixed-width column: a long badge
	   pushes Task controls onto its own line, still right-aligned. */
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-2);
	}
	/* A long badge (Blocked by <title>) stays on one line, clipped to
	   the card width with an ellipsis rather than overflowing it. */
	.head .chip {
		max-width: 100%;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.open {
		flex-shrink: 0;
		white-space: nowrap;
		margin-left: auto;
		color: var(--color-muted);
		font-size: var(--font-size-xs);
		background: none;
		border: none;
		padding: 0;
		text-decoration: underline;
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
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.action {
		font-size: var(--font-size-sm);
	}
	.action.primary {
		color: var(--color-on-accent);
		background: var(--color-accent);
		border-color: var(--color-accent);
	}
</style>
