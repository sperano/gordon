<script lang="ts">
	import { taskNumber } from './tasknumber';
	// A parent task's page: its header, its subtasks' blocked-by graph and
	// a card per subtask with its last message. Read every REFRESH_MS
	// while the tab is visible, like the board.
	import { onDestroy, onMount } from 'svelte';
	import ChildCard from './ChildCard.svelte';
	import GraphEditor from './GraphEditor.svelte';
	import ProposalsPanel from './ProposalsPanel.svelte';
	import StatusBadge from './StatusBadge.svelte';
	import { APP_TITLE } from './inbox';
	import { childCounts, isClosed, overlapText, REFRESH_MS, scheduleText, type TaskGraph } from './parent';
	import type { RelationsApi } from './relations';
	import { DecisionTracker, decisionView, type ReadOutcome } from './decision.svelte';
	import { OUTCOME_POLL_MS } from './graphedit';
	import { RELATION_POLL_LIMIT_MS } from './relations';
	import { stillProposed, type Decision, type DecisionReceipt } from './subtasks';
	import { statusLabel, threadHref } from './thread';

	interface Props {
		id: string;
		/** Reads the graph (loadParent bound to fetch); null for no such task. */
		load: (id: string) => Promise<TaskGraph | null>;
		/** The clock the ages are measured against, read at each refresh. */
		now: () => number;
		refreshMs?: number;
		/** Sets the subtasks' relations; without it the graph is only read. */
		relations?: RelationsApi;
		/** A fresh idempotency key for each relation change and each decision. */
		newKey?: () => string;
		/** Sends the owner's decision on the task's proposals (sendDecision bound to fetch). */
		decide?: (decision: Decision, id: string, key: string, proposals: string[]) => Promise<DecisionReceipt>;
		/** Asks what became of a sent decision's command (commandOutcome); without it only the graph says. */
		outcome?: ReadOutcome;
		/** How often a sent relation's or decision's outcome, and then its edge, is read. */
		outcomePollMs?: number;
		/** How long, in visible time, a sent relation's or decision's outcome is read before it is shown as unknown. */
		outcomePollLimitMs?: number;
		relationPollMs?: number;
		/** Reports the loaded task's project to the shell. */
		onproject?: (project: string) => void;
	}

	let {
		id,
		load,
		now,
		refreshMs = REFRESH_MS,
		relations,
		newKey = () => crypto.randomUUID(),
		outcomePollMs,
		outcomePollLimitMs,
		relationPollMs,
		decide,
		outcome,
		onproject
	}: Props = $props();
	let deciding = $state(false);
	const tracker = new DecisionTracker();
	onDestroy(() => tracker.close());

	let graph = $state<TaskGraph | null | undefined>();
	let error = $state<string | undefined>();
	const notice = $derived(
		tracker.sent &&
			decisionView(
				tracker.sent,
				tracker.outcome,
				graph?.agentSubtasks ? !stillProposed(tracker.sent.proposals, null, graph.agentSubtasks) : false
			)
	);
	let readAt = $state(0);
	let reading = false;

	const messages = $derived(new Map(graph?.lastMessages.map((m) => [m.task, m.entry]) ?? []));
	const states = $derived(new Map(graph?.schedule.nodes.map((n) => [n.task, n.state]) ?? []));
	const byId = $derived(new Map(graph?.subtasks.map((t) => [t.id, t]) ?? []));
	const overlaps = $derived(
		new Map(graph?.schedule.nodes.map((n) => [n.task, overlapText(n.overlapsWith, byId)]) ?? [])
	);

	$effect(() => {
		document.title = graph ? `${graph.task.title} · ${APP_TITLE}` : APP_TITLE;
	});

	/** Reads the graph unless a read is under way. A failed read keeps
	 * the last answer on screen under the error. */
	async function refresh() {
		if (reading) {
			return;
		}
		reading = true;
		try {
			graph = await load(id);
			if (graph) onproject?.(graph.task.project);
			error = undefined;
		} catch (e) {
			error = `Could not read the task: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			readAt = now();
			reading = false;
		}
	}

	/** Sends the owner's go or no-go, then reads the graph again once it
	 * is stored: the worker decides it from the fresh proposals, each
	 * exactly once. */
	async function ondecide(decision: Decision, proposals: string[]) {
		if (!decide || deciding) {
			return;
		}
		deciding = true;
		tracker.clear();
		try {
			const key = newKey();
			const receipt = await decide(decision, id, key, proposals);
			error = undefined;
			const sent = { decision, task: id, key, proposals, duplicate: receipt.duplicate };
			tracker.track(
				sent,
				outcome,
				outcomePollMs ?? OUTCOME_POLL_MS,
				outcomePollLimitMs ?? RELATION_POLL_LIMIT_MS,
				() => void refresh()
			);
		} catch (e) {
			error = `Could not send the decision: ${e instanceof Error ? e.message : String(e)}`;
			return;
		} finally {
			deciding = false;
		}
		await refresh();
	}

	onMount(() => {
		refresh();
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
			document.title = APP_TITLE;
		};
	});
</script>

{#if error}
	<p class="error" role="alert">{error}</p>
{/if}
{#if graph}
	<div class="parent-page">
		<header class="surface head">
			<h2><span class="id">{taskNumber(graph.task)}</span> {graph.task.title}</h2>
			<p class="facts">
				<StatusBadge status={graph.task.status} />
				<span>{graph.task.project}</span>
				<span>{graph.subtasks.length} {graph.subtasks.length === 1 ? 'subtask' : 'subtasks'}</span>
				{#each childCounts(graph.subtasks) as c (c.status)}
					<span>{c.count} {statusLabel(c.status)}</span>
				{/each}
				{#if graph.subtasks.length > 0}
					<span class="schedule">{scheduleText(graph.schedule)}</span>
				{/if}
				<a href={threadHref(graph.task.id)}>Open the thread</a>
			</p>
		</header>
		{#if notice}
			<p class="notice {notice.tone}" role={notice.role}>{notice.text}</p>
		{/if}
		{#if graph.agentSubtasks && graph.agentSubtasks.proposals.length > 0}
			<ProposalsPanel
				subtasks={graph.agentSubtasks}
				{ondecide}
				busy={deciding || !decide}
				startable={!isClosed(graph.task.status) && !graph.task.archived}
				planPending={graph.planPending ?? false}
			/>
		{/if}
		{#if graph.subtasks.length === 0}
			<section class="surface"><p class="hint">No subtask: nothing to draw.</p></section>
		{:else}
			<section class="surface" aria-labelledby="graph-heading">
				<h3 id="graph-heading">Dependency graph</h3>
				<GraphEditor {graph} api={relations} {newKey} onrefresh={refresh} {outcomePollMs} {outcomePollLimitMs} {relationPollMs} />
			</section>
			<section class="surface" aria-labelledby="children-heading">
				<h3 id="children-heading">Subtasks</h3>
				<ul class="children">
					{#each graph.subtasks as task (task.id)}
						<ChildCard
							{task}
							message={messages.get(task.id)}
							state={states.get(task.id)}
							overlap={overlaps.get(task.id) ?? null}
							now={readAt}
						/>
					{/each}
				</ul>
			</section>
		{/if}
	</div>
{:else if graph === null}
	<section class="surface"><p>No task has this id.</p></section>
{:else if !error}
	<p class="hint">Reading the task…</p>
{/if}

<style>
	.parent-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.surface {
		padding: var(--space-4);
	}
	h2,
	h3 {
		margin: 0 0 var(--space-2);
	}
	.id {
		color: var(--color-muted);
	}
	.facts {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1) var(--space-3);
		margin: 0;
		font-size: var(--font-size-sm);
	}
	.hint {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.children {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.error {
		margin: 0 0 var(--space-3);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.info {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.success {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.neutral {
		color: var(--color-neutral);
		background: var(--color-neutral-bg);
	}
	.danger {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
