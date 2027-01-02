<script lang="ts">
	// The task drawer a board card's "Task controls" button opens (or a
	// drop on Running or the Closed view): the task's row commands
	// (rowCommands, as the task page's stage stepper and Task menu send
	// them) in a CommandRow, quicker than navigating away.
	// Dragging to Running never starts at once here: the owner sees the
	// resolved agent, effort and resources (and, with a plan ready for
	// review, that Dispatch would skip it) before clicking Dispatch themselves.
	import { onDestroy } from 'svelte';
	import type { BoardParentTask } from './board';
	import { blockedStart, cardActions, cardBadge, resolvedChoices, resolvedSummary, type ProjectDefaults } from './boardaction';
	import { rowCommands, type CommandsApi, type RestartRun, type RowCommandSpec } from './commands';
	import CommandRow from './CommandRow.svelte';
	import { taskHref } from './inbox';
	import { commandFadeMs, Outbox, pollStored, STORED_OUTCOME_POLL_LIMIT_MS, STORED_OUTCOME_POLL_MS } from './outbox.svelte';
	import type { PlanningActivity } from './planning';
	import PullRequestLinks from './PullRequestLinks.svelte';
	import { statusLabel } from './thread';
	import type { PullRequest, TaskSummary } from './thread';

	/** How long a command's recorded confirmation stays in the drawer. */
	const DONE_FADE_MS = 5_000;

	interface Props {
		task: TaskSummary;
		parent: BoardParentTask | undefined;
		pullRequests: PullRequest[];
		planning: PlanningActivity | undefined;
		blocker: BoardParentTask | undefined;
		/** The task is in the board's blocked lane. */
		blocked?: boolean;
		defaults: Map<string, ProjectDefaults>;
		api: CommandsApi;
		newKey: () => string;
		/** A command of the task was recorded: the board should read again. */
		onrecorded: () => void;
		onclose: () => void;
	}

	let { task, parent, pullRequests, planning, blocker, blocked = false, defaults, api, newKey, onrecorded, onclose }: Props = $props();

	// The drawer is recreated for a fresh task (BoardPage keys it by id), so
	// newKey is read once for its one outbox, as BoardReader reads its load.
	// svelte-ignore state_referenced_locally
	const outbox = new Outbox(newKey);
	onDestroy(() => outbox.stopFading());

	const badge = $derived(cardBadge(task, planning, blocker, blocked));
	const resolved = $derived(resolvedSummary(resolvedChoices(task, defaults)));
	const actions = $derived(cardActions(task, planning, blocker, parent, defaults.get(task.project)?.askLane ?? false));
	/** Dispatch is withheld while a plan is ready for review: the owner reviews it on the task page first, never an unseen approval by drag. */
	const planBlocksStart = $derived(planning?.state === 'PLAN_READY');

	/** The task's live run, approximated from its status alone (the board
	 * holds no run list): Running always has one, a Queued start never
	 * does yet (Gordon's only Queued reason is an open blocker, never a
	 * submitted run awaiting a slot). */
	const runs: RestartRun[] = $derived(task.status === 'RUNNING' ? [{ family: 'task-implement', state: 'active' }] : []);

	const commands = $derived.by((): RowCommandSpec[] => {
		const specs = rowCommands(task.status, pullRequests, runs, task.archived, task.deleted ?? false, task.autoMerge ?? false, false);
		return planBlocksStart ? specs.filter((s) => s.command !== 'startTask') : blockedStart(specs, task.openBlockers ?? 0);
	});

	const tracked = $derived(outbox.tracked([]));
	const busy = $derived(
		new Set(tracked.filter((i) => i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting')).map((i) => i.slot))
	);
	const undecidedKeys = $derived(outbox.undecided([]).join('\n'));

	$effect(() => {
		if (undecidedKeys === '') {
			return;
		}
		return pollStored(outbox, undecidedKeys.split('\n'), (key) => api.outcome(task.id, key), STORED_OUTCOME_POLL_MS, STORED_OUTCOME_POLL_LIMIT_MS);
	});

	const notified = new Set<string>();
	$effect(() => {
		for (const item of tracked) {
			const ms = commandFadeMs(item, DONE_FADE_MS);
			if (ms !== undefined) {
				outbox.fade(item.key, ms);
			}
			if (item.outcome.state === 'recorded' && !notified.has(item.key)) {
				notified.add(item.key);
				onrecorded();
			}
		}
	});

	function send(spec: RowCommandSpec) {
		void outbox.send(spec.command, spec.sent ?? spec.label, '', (key) => api.command(spec.command, task.id, key));
	}

	function retry(key: string) {
		void outbox.retry(key);
	}
</script>

<div class="drawer" role="dialog" aria-label="Task controls for {task.title}">
	<button type="button" class="close" onclick={onclose}>Close</button>
	<span class="status">{statusLabel(task.status)}</span>
	{#if badge}
		<span class="chip" class:info={badge.tone === 'info'} class:success={badge.tone === 'success'} class:warning={badge.tone === 'warning'}>
			{badge.text}
		</span>
	{/if}
	<h2><a href={taskHref(task)}>{task.title}</a></h2>
	{#if parent}
		<p class="detail">Subtask of {parent.title}</p>
	{:else if task.status === 'QUEUED'}
		<p class="detail">{blocker ? `Starts when ${blocker.title} is done.` : 'Waiting for an execution slot. No pod is running yet.'}</p>
	{:else if blocker}
		<p class="detail">Blocked by {blocker.title}: start it to have it run once its blockers are done.</p>
	{/if}
	<p class="detail">{resolved}</p>
	{#if pullRequests.length > 0}
		<span class="pull-requests"><PullRequestLinks {pullRequests} /></span>
	{/if}
	{#if planBlocksStart}
		<p class="detail warning">A plan is ready for review: review it on the task page before starting.</p>
	{/if}
	<div class="primary-actions">
		{#each actions as action (action.label)}
			{#if action.kind === 'link'}
				<a class="action" href={action.href}>{action.label}</a>
			{/if}
		{/each}
		<a class="action" href={taskHref(task)}>Open task</a>
	</div>
	<CommandRow {commands} sent={tracked} {busy} onsend={send} onretry={retry} />
</div>

<style>
	.drawer {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-4);
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
	}
	.close {
		align-self: flex-end;
	}
	.status {
		color: var(--color-muted);
		text-transform: uppercase;
		font-size: var(--font-size-xs);
	}
	h2 {
		margin: 0;
		font-size: var(--font-size-lg);
	}
	.detail {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.detail.warning {
		color: var(--color-warning);
	}
	.primary-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
