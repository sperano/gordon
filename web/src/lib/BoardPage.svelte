<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import BoardColumn from './BoardColumn.svelte';
	import ViewSwitch from './ViewSwitch.svelte';
	import {
		boardHref,
		commandMessage,
		dropCommand,
		FOLLOW_MS,
		FOLLOW_READS,
		parentsByTask,
		REFRESH_MS,
		statusOf,
		type BoardColumn as Column,
		type BoardCommand,
		type BoardPage,
		type CommandReceipt
	} from './board';
	import { BoardReader, errorMessage } from './boardreader.svelte';
	import { poll } from './poll';
	import type { TaskSummary } from './thread';

	interface Props {
		/** The board's project; null for every project's. */
		project: string | null;
		/** Reads the board (loadBoard bound to fetch). */
		load: (project: string | null) => Promise<BoardPage>;
		/** Sends a drag's command (sendCommand bound to fetch). */
		send: (command: BoardCommand, id: string, key: string) => Promise<CommandReceipt>;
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

	const parents = $derived(reader.page ? parentsByTask(reader.page.board) : new Map());

	/** A task was stored for creation in taskProject: when this board
	 * shows that project, it reads until one more task is on it. */
	export function created(taskProject: string) {
		reader.created(project, taskProject);
	}

	/** Sends the command a drop of task on column means, then, once it is
	 * stored, reads the board until the task leaves its column: the
	 * worker decides the command from the fresh task, so the card moves
	 * once the board shows its new status. A refused command leaves the
	 * board as it was. */
	async function drop(task: TaskSummary, column: Column) {
		dragging = undefined;
		const command = dropCommand(task.status, column.status);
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

	onDestroy(() => reader.stop());

	// A hidden tab skips its reads and catches up when shown again.
	onMount(() => poll(() => void reader.refresh(), refreshMs));
</script>

<div class="board-page">
	<nav class="projects" aria-label="Projects">
		<a href={boardHref(null)} aria-current={project === null ? 'page' : undefined}>All projects</a>
		{#each reader.page?.projects ?? [] as p (p)}
			<a href={boardHref(p)} aria-current={project === p ? 'page' : undefined}>{p}</a>
		{/each}
	</nav>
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
			{#each reader.page.board.columns as column (column.status)}
				<BoardColumn
					{column}
					{parents}
					now={reader.readAt}
					{dragging}
					{sending}
					ondragstart={(task) => (dragging = task)}
					ondragend={() => (dragging = undefined)}
					ondrop={drop}
				/>
			{/each}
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
	}
	.projects {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
	}
	.projects a[aria-current='page'] {
		font-weight: 700;
		text-decoration: none;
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
	.columns {
		display: flex;
		align-items: flex-start;
		gap: var(--space-3);
		overflow-x: auto;
		padding-bottom: var(--space-2);
	}
</style>
