<script lang="ts">
	// The thread's header: the task's typed fields, its pull requests and
	// the image builds their merges started (each linked on the builds
	// page), and the tasks related to it
	// (RelationEditor), and when it was created and last updated. Its edit
	// controls share one compact row. The shell
	// masthead identifies and links the project.
	import { formatTime } from '../run/lib/format';
	import type { TaskBuild } from './builds';
	import { buildHref, finishedLabel, stateTone } from './buildsview';
	import { age, modeLabel, opsTargetLabel } from './inbox';
	import PriorityControl from './PriorityControl.svelte';
	import { priorityChip, priorityLabel, type PriorityApi, type PriorityState } from './priority';
	import RelationEditor, { type RelationEdits } from './RelationEditor.svelte';
	import SnoozeControl from './SnoozeControl.svelte';
	import TagChip from './TagChip.svelte';
	import TagEditor from './TagEditor.svelte';
	import TaskTitle from './TaskTitle.svelte';
	import type { Snippet } from 'svelte';
	import type { TitleApi, TitleState } from './title';
	import type { TagsApi, TagsState } from './tags';
	import { snoozable, snoozeLabel, type SnoozeApi, type SnoozeState } from './snooze';
	import StatusBadge from './StatusBadge.svelte';
	import OriginChip from './OriginChip.svelte';
	import { coresLabel, coresTitle, memoryLabel, memoryTitle } from './resources';
	import {
		threadHref,
		type CoreChoice,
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
		edits,
		snooze,
		onsnooze = () => {},
		priority,
		onpriority = () => {},
		tags,
		ontags = () => {},
		title,
		ontitle = () => {},
		now = Date.now(),
		relating = $bindable(false),
		menu,
		stage
	}: {
		task: TaskSummary;
		relations: Relations;
		pullRequests: PullRequest[];
		/** The image builds the merges of its pull requests started. */
		builds?: TaskBuild[];
		/** The configured cores and memory choices: the chips show a task's choice by its value, the default's for a task without one. */
		coreChoices?: CoreChoice[];
		memoryChoices?: MemoryChoice[];
		edits?: RelationEdits;
		/** Snoozes the task; without it the snooze is only shown. */
		snooze?: SnoozeApi;
		/** The task's snooze as a write answered it. */
		onsnooze?: (state: SnoozeState) => void;
		/** Sets the task's priority; without it the priority is only shown. */
		priority?: PriorityApi;
		/** The task's priority as a write answered it. */
		onpriority?: (state: PriorityState) => void;
		/** Sets the task's tags; without it the tags are only shown. */
		tags?: TagsApi;
		/** The task's tags as a write answered them. */
		ontags?: (state: TagsState) => void;
		/** Edits the task's title (click it); without it the title is only shown. */
		title?: TitleApi;
		/** The task's title as a write answered it. */
		ontitle?: (state: TitleState) => void;
		/** The page's clock (ms since the epoch) the created and updated ages count from. */
		now?: number;
		/** Whether the relation picker is open. */
		relating?: boolean;
		/** The Task menu, at the right of the title. */
		menu?: Snippet;
		/** The stage stepper, under the title. */
		stage?: Snippet;
	} = $props();

	const snoozed = $derived(snoozeLabel(task));
</script>

<header class="task-header">
	<div class="title">
		<StatusBadge status={task.status} large />
		<TaskTitle {task} api={title} onchange={ontitle} />
		{#if menu}<div class="menu">{@render menu()}</div>{/if}
	</div>
	{@render stage?.()}
	{#if task.archived}
		<p class="archived" role="note">Archived: read-only. No command can be sent to this task but a go or no-go on its agent's subtasks.</p>
	{:else if task.deleted}
		<p class="archived" role="note">Deleted: left out of the board, the list and the inbox.</p>
	{/if}
	<p class="fields">
		<span class="chip info">{modeLabel(task.mode)}{task.opsTarget ? ` · ${opsTargetLabel(task.opsTarget)}` : ''}</span>
		{#if task.priority}<span class={priorityChip(task.priority)} title="Priority">priority {priorityLabel(task.priority)}</span>{/if}
		<span class="chip">{task.agent ?? 'default agent'}</span>
		{#if task.effort}<span class="chip">effort {task.effort}</span>{/if}
		<span class="chip" title={coresTitle(coreChoices, task.cores)}>{coresLabel(coreChoices, task.cores)}</span>
		<span class="chip" title={memoryTitle(memoryChoices, task.memory)}>memory {memoryLabel(memoryChoices, task.memory)}</span>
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
		{#if snoozed}<span class="chip info">{snoozed}</span>{/if}
		{#if !tags || task.archived}
			{#each task.tags ?? [] as tag (tag.name)}<TagChip {tag} />{/each}
		{/if}
		<span class="dates">
			created <time datetime={task.createdAt} title={formatTime(task.createdAt)}>{age(task.createdAt, now)}</time>
			· updated <time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now)}</time>
		</span>
	</p>
	<!-- One wrapping row: each control's group lays its pieces out in it
	     (display: contents); their errors, the relation list and the
	     relation adder each take a line of their own under it. -->
	<div class="task-toolbar">
		{#if tags && !task.archived}
			<TagEditor {task} api={tags} onchange={ontags} />
		{/if}
		{#if priority && !task.archived}
			<PriorityControl {task} api={priority} onchange={onpriority} />
		{/if}
		{#if snooze && snoozable(task)}
			<SnoozeControl {task} api={snooze} onchange={onsnooze} />
		{/if}
		<RelationEditor task={task.id} {relations} {edits} bind:adding={relating} />
	</div>
</header>

<style>
	/* Positioned: the title's failed-save message is drawn under this row,
	   as wide as the row at most. */
	.title {
		position: relative;
		display: flex;
		align-items: center;
		gap: var(--space-3);
	}
	.title .menu {
		margin-left: auto;
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: var(--space-2);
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
	.dates {
		margin-left: auto;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.task-toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
		font-size: var(--font-size-sm);
	}
	/* Every button, select and field of the row at one compact size.
	   :where keeps it below each control's own rules and leaves the
	   remove × buttons as they are. */
	:global(.task-toolbar :where(button:not(.remove), input, select)) {
		box-sizing: border-box;
		height: var(--control-height-sm);
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
	}
	.fields a.chip {
		text-decoration: none;
	}
</style>
