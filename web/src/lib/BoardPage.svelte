<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import BoardColumn from './BoardColumn.svelte';
	import ProjectNav from './ProjectNav.svelte';
	import ViewSwitch from './ViewSwitch.svelte';
	import {
		commandMessage,
		dropCommand,
		FOLLOW_MS,
		markFailure,
		FOLLOW_READS,
		parentsByTask,
		pullRequestsByTask,
		REFRESH_MS,
		statusOf,
		type BoardCommand,
		type BoardPage,
		type CommandReceipt,
		type ProjectEntry,
		type ProjectMark
	} from './board';
	import { BoardReader, errorMessage } from './boardreader.svelte';
	import { poll } from './poll';
	import type { TaskStatus, TaskSummary } from './thread';

	interface Props {
		/** The board's project; null for every project's. */
		project: string | null;
		/** Reads the board (loadBoard bound to fetch). */
		load: (project: string | null) => Promise<BoardPage>;
		/** Sends a drag's command (sendCommand bound to fetch). */
		send: (command: BoardCommand, id: string, key: string) => Promise<CommandReceipt>;
		/** Sets a mark of a project (markProject bound to fetch). */
		mark: (mark: ProjectMark, project: string, on: boolean) => Promise<ProjectEntry>;
		/** A fresh idempotency key for each drop. */
		newKey?: () => string;
		/** The clock the ages are measured against, read at each refresh. */
		now: () => number;
		refreshMs?: number;
		/** How often it reads while a change it made has not shown yet. */
		followMs?: number;
		/** How many such reads it makes before leaving the change to refreshMs. */
		followReads?: number;
	}

	let {
		project,
		load,
		send,
		mark,
		newKey = () => crypto.randomUUID(),
		now,
		refreshMs = REFRESH_MS,
		followMs = FOLLOW_MS,
		followReads = FOLLOW_READS
	}: Props = $props();

	// The props are read once: the app mounts a new page for another project.
	// svelte-ignore state_referenced_locally
	const reader = new BoardReader({ load: () => load(project), now, what: 'the board', followMs, followReads });
	let notice = $state<string | undefined>();
	let dragging = $state<TaskSummary | undefined>();
	let sending = $state<string | undefined>();
	let marking = $state(false);

	const parents = $derived(reader.page ? parentsByTask(reader.page.board) : new Map());
	const pullRequests = $derived(reader.page ? pullRequestsByTask(reader.page.board) : new Map());
	const projectColors = $derived(new Map(reader.page?.projects.map((p) => [p.name, p.color]) ?? []));

	/** A task was stored for creation in taskProject: when this board
	 * shows that project, it reads until one more task is on it. */
	export function created(taskProject: string) {
		reader.created(project, taskProject);
	}

	/** Sends the command a drop of task on status's column means, then, once it is
	 * stored, reads the board until the task leaves its column: the
	 * worker decides the command from the fresh task, so the card moves
	 * once the board shows its new status. A refused command leaves the
	 * board as it was. */
	async function drop(task: TaskSummary, status: TaskStatus) {
		dragging = undefined;
		const command = dropCommand(task.status, status);
		if (command === null || sending !== undefined) {
			return;
		}
		sending = task.id;
		try {
			const receipt = await send(command, task.id, newKey());
			notice = commandMessage(command, task, receipt.duplicate);
			reader.error = undefined;
		} catch (e) {
			notice = undefined;
			reader.error = `Could not send the ${command} of “${task.title}”: ${errorMessage(e)}`;
			return;
		} finally {
			sending = undefined;
		}
		const from = task.status;
		await reader.follow((b) => statusOf(b, task.id) !== from);
	}

	/** Sets mark of p to on, then reads the board again: the project
	 * list moves, and an archive changes the every-project board. */
	async function setMark(m: ProjectMark, p: string, on: boolean) {
		if (marking) {
			return;
		}
		marking = true;
		try {
			await mark(m, p, on);
			reader.error = undefined;
		} catch (e) {
			reader.error = markFailure(m, p, on, errorMessage(e));
			return;
		} finally {
			marking = false;
		}
		if (reader.stopped) {
			return;
		}
		await reader.refresh(true);
	}

	onDestroy(() => reader.stop());

	// A hidden tab skips its reads and catches up when shown again.
	onMount(() => poll(() => void reader.refresh(), refreshMs));
</script>

<div class="board-page">
	<ProjectNav projects={reader.page?.projects ?? []} current={project} busy={marking} onmark={setMark} />
	<ViewSwitch {project} current="board" />
	<p class="hint">Drag a task to running to start it, to done to close it; nothing else moves a task.</p>
	{#if reader.error}
		<p class="error" role="alert">{reader.error}</p>
	{/if}
	{#if notice}
		<p class="notice" role="status">{notice}</p>
	{/if}
	{#if reader.page}
		<div class="columns">
			<div class="lanes">
				<BoardColumn
					column={reader.page.board.needsApproval}
					{parents}
					{pullRequests}
					{projectColors}
					showProject={project === null}
					now={reader.readAt}
					{dragging}
					{sending}
					ondragstart={(task) => (dragging = task)}
					ondragend={() => (dragging = undefined)}
					ondrop={drop}
				/>
				{#each reader.page.board.columns as column (column.status)}
					<BoardColumn
						{column}
						{parents}
						{pullRequests}
						{projectColors}
						showProject={project === null}
						now={reader.readAt}
						{dragging}
						{sending}
						ondragstart={(task) => (dragging = task)}
						ondragend={() => (dragging = undefined)}
						ondrop={drop}
					/>
				{/each}
			</div>
		</div>
	{:else if !reader.error}
		<p class="loading">Reading the board…</p>
	{/if}
</div>

<style>
	.board-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		flex: 1;
		min-height: 0;
	}
	.hint,
	.loading {
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error,
	.notice {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	/* The board's one scroll box, both ways: every column moves together. */
	.columns {
		flex: 1;
		min-height: 0;
		overflow: auto;
		padding-bottom: var(--space-2);
	}
	/* As tall as the tallest column, and at least the box: every column's
	   background and drop target runs the board's whole height. */
	.lanes {
		display: flex;
		align-items: stretch;
		gap: var(--space-3);
		width: max-content;
		min-height: 100%;
	}
</style>
