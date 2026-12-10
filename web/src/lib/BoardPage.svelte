<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import BoardColumn from './BoardColumn.svelte';
	import ProjectNav from './ProjectNav.svelte';
	import {
		boardShows,
		commandMessage,
		dropCommand,
		FOLLOW_MS,
		markFailure,
		FOLLOW_READS,
		parentsByTask,
		REFRESH_MS,
		statusOf,
		taskCount,
		type Board,
		type BoardColumn as Column,
		type BoardCommand,
		type BoardPage,
		type CommandReceipt,
		type ProjectEntry,
		type ProjectMark
	} from './board';
	import type { TaskSummary } from './thread';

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

	let page = $state<BoardPage | undefined>();
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();
	let readAt = $state(0);
	let dragging = $state<TaskSummary | undefined>();
	let sending = $state<string | undefined>();
	let marking = $state(false);
	let reading: Promise<void> | undefined;
	let readAgain = false;

	/** A change the page made that the board has not shown yet: shown
	 * once settled holds, given up after left more reads. */
	interface Follow {
		settled: (b: Board) => boolean;
		left: number;
	}
	let follows: Follow[] = [];
	let followTimer: ReturnType<typeof setInterval> | undefined;
	/** Set once the page is unmounted: a follow resuming after that
	 * starts no timer. */
	let gone = false;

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

	/** Reads the board now and, until it shows the change settled
	 * describes, every followMs for at most followReads reads. */
	async function follow(settled: (b: Board) => boolean) {
		if (gone) {
			return;
		}
		await refresh(true);
		if (gone || (page && settled(page.board))) {
			return;
		}
		follows.push({ settled, left: followReads });
		followTimer ??= setInterval(followTick, followMs);
	}

	/** A hidden tab skips the read but still counts the tick, so a
	 * follow ends within followReads ticks; showing the tab reads it.
	 * Only the follows there when the tick began count it: one added
	 * while its read was under way keeps all its reads. */
	async function followTick() {
		const ticked = new Set(follows);
		if (document.visibilityState !== 'hidden') {
			await refresh(true);
		}
		const board = page?.board;
		follows = follows.filter((f) => !ticked.has(f) || (--f.left > 0 && !(board && f.settled(board))));
		if (follows.length === 0) {
			stopFollowing();
		}
	}

	function stopFollowing() {
		clearInterval(followTimer);
		followTimer = undefined;
		follows = [];
	}

	/** A task was stored for creation in taskProject: when this board
	 * shows that project, it reads until one more task is on it. */
	export function created(taskProject: string) {
		if (!boardShows(project, taskProject, page?.projects ?? [])) {
			return;
		}
		const before = page ? taskCount(page.board) : undefined;
		void follow((b) => before === undefined || taskCount(b) > before);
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
			error = undefined;
		} catch (e) {
			notice = undefined;
			error = `Could not send the ${command} of “${task.title}”: ${message(e)}`;
			return;
		} finally {
			sending = undefined;
		}
		const from = task.status;
		await follow((b) => statusOf(b, task.id) !== from);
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
			error = undefined;
		} catch (e) {
			error = markFailure(m, p, on, message(e));
			return;
		} finally {
			marking = false;
		}
		if (gone) {
			return;
		}
		await refresh(true);
	}

	function message(e: unknown): string {
		return e instanceof Error ? e.message : String(e);
	}

	onDestroy(() => {
		gone = true;
		stopFollowing();
	});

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
	<ProjectNav projects={page?.projects ?? []} current={project} busy={marking} onmark={setMark} />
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
