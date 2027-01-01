<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import BoardBlocked from './BoardBlocked.svelte';
	import BoardClosed from './BoardClosed.svelte';
	import BoardColumn from './BoardColumn.svelte';
	import BoardDrawer from './BoardDrawer.svelte';
	import BoardNeedsApproval from './BoardNeedsApproval.svelte';
	import BoardPlanning from './BoardPlanning.svelte';
	import ProjectMarks from './ProjectMarks.svelte';
	import ViewSwitch from './ViewSwitch.svelte';
	import {
		blockerByTask,
		commandMessage,
		dropCommand,
		FOLLOW_MS,
		markFailure,
		FOLLOW_READS,
		parentsByTask,
		planningByTask,
		pullRequestsByTask,
		REFRESH_MS,
		statusOf,
		taskById,
		type BoardColumn as BoardColumnData,
	type BoardCommand,
		type BoardPage,
		type CommandReceipt,
		type ProjectEntry,
		type ProjectMark
	} from './board';
	import { projectDefaults, type ProjectDefaults } from './boardaction';
	import { BoardReader, errorMessage } from './boardreader.svelte';
	import type { CommandsApi } from './commands';
	import type { NewTaskProject } from './newtask';
	import { poll } from './poll';
	import type { TaskStatus, TaskSummary } from './thread';

	/** The default desktop board's lanes, left to right: Blocked (BoardBlocked),
	 * Backlog, Planning (BoardPlanning), Needs approval (BoardNeedsApproval,
	 * shown unless its toggle hides it), then the other status columns in
	 * ACTIVE_STATUSES' order. Done and Won't do are a counted view
	 * (BoardClosed), not lanes here. */
	const ACTIVE_STATUSES: TaskStatus[] = ['BACKLOG', 'WAITING_ON_YOU', 'QUEUED', 'RUNNING', 'REVIEW', 'READY_TO_MERGE'];

	interface Props {
		/** The board's project; null for every project's. */
		project: string | null;
		/** Reads the board (loadBoard bound to fetch). */
		load: (project: string | null) => Promise<BoardPage>;
		/** Sends a card's own direct action (Dispatch, Plan). */
		send: (command: BoardCommand, id: string, key: string) => Promise<CommandReceipt>;
		/** Sets a mark of a project (markProject bound to fetch). */
		mark: (mark: ProjectMark, project: string, on: boolean) => Promise<ProjectEntry>;
		/** Reads every configured project's execution defaults (newtask.ts's loadOptions). */
		loadOptions: () => Promise<NewTaskProject[]>;
		/** The task drawer's commands, as the task page sends them. */
		commands: CommandsApi;
		/** A fresh idempotency key for each command. */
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
		loadOptions,
		commands,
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
	let showApproval = $state(true);
	let showClosed = $state(false);
	let drawerTask = $state<TaskSummary | undefined>();
	let closedOver = $state(false);
	let defaults = $state(new Map<string, ProjectDefaults>());

	const parents = $derived(reader.page ? parentsByTask(reader.page.board) : new Map());
	const pullRequests = $derived(reader.page ? pullRequestsByTask(reader.page.board) : new Map());
	const planning = $derived(reader.page ? planningByTask(reader.page.board) : new Map());
	const blockers = $derived(reader.page ? blockerByTask(reader.page.board) : new Map());
	const projectColors = $derived(new Map(reader.page?.projects.map((p) => [p.name, p.color]) ?? []));
	const activeColumns = $derived(reader.page ? ACTIVE_STATUSES.flatMap((status) => reader.page!.board.columns.filter((c) => c.status === status)) : []);
	const backlogColumn = $derived(activeColumns.find((c) => c.status === 'BACKLOG'));
	const laterColumns = $derived(activeColumns.filter((c) => c.status !== 'BACKLOG'));
	const doneColumn = $derived(reader.page?.board.columns.find((c) => c.status === 'DONE'));
	const wontDoColumn = $derived(reader.page?.board.columns.find((c) => c.status === 'WONT_DO'));
	const closedTotal = $derived((doneColumn?.total ?? 0) + (wontDoColumn?.total ?? 0));
	// Re-resolved from the current board on every refresh, not the snapshot
	// openDrawer took: a command the drawer records changes the task's
	// status, and the drawer's own controls (CommandRow) must follow it
	// rather than keep offering what it recorded already. Falls back to
	// the snapshot only when the fresh board no longer lists the task (a
	// column past its most recent tasks).
	const drawerInfo = $derived.by(() => {
		const snapshot = drawerTask;
		if (!snapshot) {
			return undefined;
		}
		const task = (reader.page && taskById(reader.page.board, snapshot.id)) ?? snapshot;
		const blocked = reader.page?.board.blocked.tasks.some((t) => t.id === task.id) ?? false;
		return { task, parent: parents.get(task.id), planning: planning.get(task.id), blocker: blockers.get(task.id), blocked };
	});

	/** A task was stored for creation in taskProject: when this board
	 * shows that project, it reads until one more task is on it. */
	export function created(taskProject: string) {
		reader.created(project, taskProject);
	}

	/** Sends command on task directly (a card's own Plan or
	 * Dispatch), then, once it is stored, reads the board until the task's
	 * column changes: the worker decides the command from the fresh
	 * task, so the card moves once the board shows its new status. A
	 * refused command leaves the board as it was. */
	async function direct(command: BoardCommand, task: TaskSummary) {
		if (sending !== undefined) {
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

	/** Opens the task drawer on task: a drag to Running or to the Closed
	 * view shows it here first, resolved settings and all, rather than
	 * sending a command sight unseen. */
	function openDrawer(task: TaskSummary) {
		dragging = undefined;
		drawerTask = task;
	}

	function closeDrawer() {
		drawerTask = undefined;
	}

	/** A card was dropped on a column that takes it (Running): opens its
	 * drawer instead of starting it at once. */
	function dropOnColumn(task: TaskSummary, _status: TaskStatus) {
		openDrawer(task);
	}

	function closedDragOver(e: DragEvent) {
		if (dragging === undefined || dragging.status === 'DONE' || dragging.status === 'WONT_DO') {
			return;
		}
		e.preventDefault();
		if (e.dataTransfer) {
			e.dataTransfer.dropEffect = 'move';
		}
		closedOver = true;
	}

	function closedDrop(e: DragEvent) {
		closedOver = false;
		if (dragging === undefined || dragging.status === 'DONE' || dragging.status === 'WONT_DO') {
			return;
		}
		e.preventDefault();
		openDrawer(dragging);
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
	onMount(() => {
		// Resolved execution defaults are a card's extra detail, not core
		// data: a failed read leaves every card showing its own choice alone
		// (resolvedSummary's "default agent" fallback), not an error banner.
		void loadOptions().then(
			(options) => (defaults = projectDefaults(options ?? [])),
			() => {}
		);
		return poll(() => void reader.refresh(), refreshMs);
	});
</script>

{#snippet statusColumn(column: BoardColumnData | undefined)}
	{#if column && reader.page}
		<BoardColumn
			{column}
			{parents}
			{pullRequests}
			{planning}
			{blockers}
			{defaults}
			{projectColors}
			showProject={project === null}
			now={reader.readAt}
			{dragging}
			{sending}
			ondragstart={(task) => (dragging = task)}
			ondragend={() => (dragging = undefined)}
			ondrop={dropOnColumn}
			onopen={openDrawer}
			onplan={(task) => void direct('planNow', task)}
			onstart={(task) => void direct('start', task)}
		/>
	{/if}
{/snippet}

<div class="board-page">
	<ProjectMarks projects={reader.page?.projects ?? []} current={project} busy={marking} onmark={setMark} />
	<ViewSwitch {project} current="board" />
	<div class="toolbar">
		<button type="button" aria-pressed={showApproval} onclick={() => (showApproval = !showApproval)}>
			Needs approval · {reader.page?.board.needsApproval.total ?? 0}
		</button>
		<button
			type="button"
			class="closed-toggle"
			class:over={closedOver}
			aria-pressed={showClosed}
			ondragover={closedDragOver}
			ondragleave={() => (closedOver = false)}
			ondrop={closedDrop}
			onclick={() => (showClosed = !showClosed)}
		>
			Closed: Done / Won't do · {closedTotal}
		</button>
	</div>
	<p class="hint">Drag a task to running to open its drawer on resolved settings; nothing else moves a task.</p>
	{#if reader.error}
		<p class="error" role="alert">{reader.error}</p>
	{/if}
	{#if notice}
		<p class="notice" role="status">{notice}</p>
	{/if}
	{#if reader.page}
		{#if showClosed && doneColumn && wontDoColumn}
			<BoardClosed
				done={doneColumn}
				wontDo={wontDoColumn}
				{parents}
				{pullRequests}
				{defaults}
				{projectColors}
				showProject={project === null}
				now={reader.readAt}
				onopen={openDrawer}
			/>
		{/if}
		<div class="columns">
			<div class="lanes">
				<BoardBlocked
					lane={reader.page.board.blocked}
					{parents}
					{pullRequests}
					{planning}
					{blockers}
					{defaults}
					{projectColors}
					showProject={project === null}
					now={reader.readAt}
					onopen={openDrawer}
				/>
				{@render statusColumn(backlogColumn)}
				<BoardPlanning
					lane={reader.page.board.planningLane}
					{parents}
					{pullRequests}
					{planning}
					{blockers}
					{defaults}
					{projectColors}
					showProject={project === null}
					now={reader.readAt}
					{sending}
					ondragstart={(task) => (dragging = task)}
					ondragend={() => (dragging = undefined)}
					onopen={openDrawer}
				/>
				{#if showApproval}
					<BoardNeedsApproval
						lane={reader.page.board.needsApproval}
						{parents}
						{pullRequests}
						{planning}
						{defaults}
						{projectColors}
						showProject={project === null}
						now={reader.readAt}
						onopen={openDrawer}
					/>
				{/if}
				{#each laterColumns as column (column.status)}
					{@render statusColumn(column)}
				{/each}
			</div>
		</div>
	{:else if !reader.error}
		<p class="loading">Reading the board…</p>
	{/if}
	{#if drawerInfo}
		<div class="drawer-overlay" role="presentation" onclick={closeDrawer} onkeydown={(e) => e.key === 'Escape' && closeDrawer()}>
			<div class="drawer-wrap" onclick={(e) => e.stopPropagation()} role="presentation">
				{#key drawerInfo.task.id}
					<BoardDrawer
						task={drawerInfo.task}
						parent={drawerInfo.parent}
						pullRequests={pullRequests.get(drawerInfo.task.id) ?? []}
						planning={drawerInfo.planning}
						blocker={drawerInfo.blocker}
						blocked={drawerInfo.blocked}
						{defaults}
						api={commands}
						{newKey}
						onrecorded={() => void reader.refresh(true)}
						onclose={closeDrawer}
					/>
				{/key}
			</div>
		</div>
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
	.toolbar {
		display: flex;
		gap: var(--space-2);
	}
	.toolbar button {
		border-radius: var(--radius-pill);
	}
	.toolbar button[aria-pressed='true'] {
		color: var(--color-on-accent);
		background: var(--color-accent);
		border-color: var(--color-accent);
	}
	.closed-toggle.over {
		outline: 2px dashed var(--color-accent);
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
	.drawer-overlay {
		position: fixed;
		inset: 0;
		display: flex;
		justify-content: flex-end;
		z-index: 10;
	}
	.drawer-overlay::before {
		content: '';
		position: fixed;
		inset: 0;
		background: var(--color-shadow);
		opacity: 0.6;
	}
	.drawer-wrap {
		position: relative;
		width: min(28rem, 100%);
		height: 100%;
		overflow: auto;
	}
</style>
