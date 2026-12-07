<script lang="ts">
	import { onMount } from 'svelte';
	import BoardColumn from './BoardColumn.svelte';
	import {
		boardHref,
		commandMessage,
		dropCommand,
		parentsByTask,
		REFRESH_MS,
		type BoardColumn as Column,
		type BoardCommand,
		type BoardPage,
		type CommandReceipt
	} from './board';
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
	}

	let { project, load, send, newKey = () => crypto.randomUUID(), now, refreshMs = REFRESH_MS }: Props = $props();

	let page = $state<BoardPage | undefined>();
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();
	let readAt = $state(0);
	let dragging = $state<TaskSummary | undefined>();
	let sending = $state<string | undefined>();
	let reading: Promise<void> | undefined;
	let readAgain = false;

	const parents = $derived(page ? parentsByTask(page.board) : new Map());

	/** Reads the board. While a read is under way, a periodic read is
	 * skipped, but one that must see a change made since (again) runs
	 * once more after it, and both settle with the last read. A failed
	 * read keeps the last answer on screen under the error. */
	function refresh(again = false): Promise<void> {
		if (reading) {
			readAgain ||= again;
			return reading;
		}
		reading = readUntilCurrent();
		return reading;
	}

	async function readUntilCurrent() {
		do {
			readAgain = false;
			try {
				page = await load(project);
				error = undefined;
			} catch (e) {
				error = `Could not read the board: ${message(e)}`;
			} finally {
				readAt = now();
			}
		} while (readAgain);
		reading = undefined;
	}

	/** Sends the command a drop of task on column means, then, once it is
	 * stored, reads the board again: the worker decides the command from
	 * the fresh task, so the card moves once the board shows its new
	 * status. A refused command leaves the board as it was. */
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
			error = undefined;
		} catch (e) {
			notice = undefined;
			error = `Could not send the ${command} of “${task.title}”: ${message(e)}`;
			return;
		} finally {
			sending = undefined;
		}
		await refresh(true);
	}

	function message(e: unknown): string {
		return e instanceof Error ? e.message : String(e);
	}

	onMount(() => {
		refresh();
		// A hidden tab skips its reads and catches up when shown again.
		const timer = setInterval(() => {
			if (document.visibilityState !== 'hidden') {
				refresh();
			}
		}, refreshMs);
		const onVisible = () => {
			if (document.visibilityState === 'visible') {
				refresh();
			}
		};
		document.addEventListener('visibilitychange', onVisible);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', onVisible);
		};
	});
</script>

<div class="board-page">
	<nav class="projects" aria-label="Projects">
		<a href={boardHref(null)} aria-current={project === null ? 'page' : undefined}>All projects</a>
		{#each page?.projects ?? [] as p (p)}
			<a href={boardHref(p)} aria-current={project === p ? 'page' : undefined}>{p}</a>
		{/each}
	</nav>
	<p class="hint">Drag a task to running to start it, to done to close it; nothing else moves a task.</p>
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
	{#if notice}
		<p class="notice" role="status">{notice}</p>
	{/if}
	{#if page}
		<div class="columns">
			{#each page.board.columns as column (column.status)}
				<BoardColumn
					{column}
					{parents}
					now={readAt}
					{dragging}
					{sending}
					ondragstart={(task) => (dragging = task)}
					ondragend={() => (dragging = undefined)}
					ondrop={drop}
				/>
			{/each}
		</div>
	{:else if !error}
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
