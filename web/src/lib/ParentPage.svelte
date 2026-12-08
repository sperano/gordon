<script lang="ts">
	// A parent task's page: its header, its subtasks' blocked-by graph and
	// a card per subtask with its last message. Read every REFRESH_MS
	// while the tab is visible, like the board.
	import { onMount } from 'svelte';
	import ChildCard from './ChildCard.svelte';
	import DependencyGraph from './DependencyGraph.svelte';
	import ProposalsPanel from './ProposalsPanel.svelte';
	import StatusBadge from './StatusBadge.svelte';
	import { APP_TITLE } from './inbox';
	import {
		childCounts,
		overlapText,
		proposalMessage,
		propose,
		REFRESH_MS,
		scheduleText,
		type TaskGraph
	} from './parent';
	import { decisionMessage, type Decision, type DecisionReceipt } from './subtasks';
	import { statusLabel, threadHref, type TaskSummary } from './thread';

	interface Props {
		id: string;
		/** Reads the graph (loadParent bound to fetch); null for no such task. */
		load: (id: string) => Promise<TaskGraph | null>;
		/** The clock the ages are measured against, read at each refresh. */
		now: () => number;
		refreshMs?: number;
		/** Sends the owner's decision on the task's proposals (sendDecision bound to fetch). */
		decide?: (decision: Decision, id: string, key: string, proposals: string[]) => Promise<DecisionReceipt>;
		/** A fresh idempotency key for each decision. */
		newKey?: () => string;
	}

	let { id, load, now, refreshMs = REFRESH_MS, decide, newKey = () => crypto.randomUUID() }: Props = $props();
	let deciding = $state(false);

	let graph = $state<TaskGraph | null | undefined>();
	let error = $state<string | undefined>();
	let notice = $state<string | undefined>();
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
		try {
			const receipt = await decide(decision, id, newKey(), proposals);
			notice = decisionMessage(decision, proposals.length, receipt.duplicate);
			error = undefined;
		} catch (e) {
			notice = undefined;
			error = `Could not send the decision: ${e instanceof Error ? e.message : String(e)}`;
			return;
		} finally {
			deciding = false;
		}
		await refresh();
	}

	function onpropose(task: TaskSummary, blocker: TaskSummary) {
		notice = proposalMessage(propose(task.id, blocker.id, graph?.edges ?? []), task, blocker) ?? undefined;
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
			<h2><span class="id">#{graph.task.vikunjaId}</span> {graph.task.title}</h2>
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
			<p class="notice" role="status">{notice}</p>
		{/if}
		{#if graph.agentSubtasks && graph.agentSubtasks.proposals.length > 0}
			<ProposalsPanel subtasks={graph.agentSubtasks} {ondecide} busy={deciding || !decide} />
		{/if}
		{#if graph.subtasks.length === 0}
			<section class="surface"><p class="hint">No subtask: nothing to draw.</p></section>
		{:else}
			<section class="surface" aria-labelledby="graph-heading">
				<h3 id="graph-heading">Dependency graph</h3>
				<DependencyGraph subtasks={graph.subtasks} edges={graph.edges} {onpropose} />
				<p class="hint">
					An arrow goes from a blocker to the task it holds back; a subtask without one starts by
					itself. Drag a node onto another to ask whether it could wait for that one; nothing is saved yet.
				</p>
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
	.error,
	.notice {
		margin: 0 0 var(--space-3);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.notice {
		margin: 0;
		color: var(--color-info);
		background: var(--color-info-bg);
	}
</style>
