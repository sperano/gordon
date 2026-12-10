<script lang="ts">
	import { taskNumber } from './tasknumber';
	// The dependency graph with its writes. A drop of a node on another, or
	// a node's Relate button, opens the relation form: the page says what
	// would be saved (or why it cannot be) and saves only on confirmation.
	// A saved relation is a setRelation command to Vikunja; its edge is
	// dashed until the task sync reads it back, and it can be undone. Each
	// drawn edge can be removed from the list under the graph.
	import DependencyGraph from './DependencyGraph.svelte';
	import GraphRelate, { type Proposal } from './GraphRelate.svelte';
	import {
		graphChangeLabel,
		graphChangeState,
		graphProblem,
		OUTCOME_POLL_MS,
		type GraphChange,
		type GraphKind
	} from './graphedit';
	import type { Outcome } from './commands';
	import { Outbox, pollOutcomes, type PollBudget, type Tracked } from './outbox.svelte';
	import type { TaskGraph } from './parent';
	import RelationChanges, { type ShownChange } from './RelationChanges.svelte';
	import { inFlight, RELATION_POLL_LIMIT_MS, RELATION_POLL_MS, relationSlot, undecided, type RelationsApi } from './relations';
	import type { TaskSummary } from './thread';

	interface Props {
		graph: TaskGraph;
		/** Sets the relations; without it the graph is only read. */
		api?: RelationsApi;
		newKey?: () => string;
		/** Reads the graph again (a change may have arrived). */
		onrefresh: () => void;
		outcomePollMs?: number;
		/** How long, in visible time, a command's outcome is read before it is shown as unknown. */
		outcomePollLimitMs?: number;
		relationPollMs?: number;
	}

	let {
		graph,
		api,
		newKey = () => crypto.randomUUID(),
		onrefresh,
		outcomePollMs = OUTCOME_POLL_MS,
		outcomePollLimitMs = RELATION_POLL_LIMIT_MS,
		relationPollMs = RELATION_POLL_MS
	}: Props = $props();

	// svelte-ignore state_referenced_locally
	const outbox = new Outbox(newKey);
	/** What each stored command's task says of it, by idempotency key. */
	let outcomes = $state<Record<string, Outcome>>({});
	let proposal = $state<Proposal | undefined>();
	/** Counts the proposals opened: each is a fresh form. */
	let opened = $state(0);

	const byId = $derived(new Map(graph.subtasks.map((t) => [t.id, t])));
	const changes = $derived(
		outbox.items.map((item): ShownChange & { change: GraphChange } => {
			const change = item.data as GraphChange;
			const outcome = outcomes[item.key] ?? { state: 'waiting' };
			const tracked: Tracked = { ...item, outcome, inThread: false };
			return { item: tracked, change, state: graphChangeState(item, outcome, change, graph.edges), label: graphChangeLabel(change) };
		})
	);
	const pending = $derived(
		changes
			.filter((c) => c.change.kind === 'BLOCKED_BY' && !c.change.remove && inFlight(c.state))
			.map((c) => ({ task: c.change.task, blockedBy: c.change.other }))
	);
	/** The commands still to be decided, as "task key" pairs: a string, so the poll restarts only when they change. */
	const deciding = $derived(
		changes
			.filter((c) => c.state === 'deciding')
			.map((c) => `${c.change.task} ${c.item.key}`)
			.join('\n')
	);
	const awaited = $derived(changes.some((c) => c.state === 'accepted' && c.change.kind === 'BLOCKED_BY'));
	const drawnEdges = $derived(
		graph.edges.flatMap((e) => {
			const task = byId.get(e.task);
			const other = byId.get(e.blockedBy);
			return task && other ? [{ task, other }] : [];
		})
	);

	function send(change: GraphChange) {
		if (!api) {
			return;
		}
		const set = api.set;
		const slot = `${relationSlot(change.kind, change.other)}:${change.task}`;
		const same = changes.filter((c) => c.item.slot === slot);
		if (same.some((c) => undecided(c.state))) {
			return;
		}
		// The relation's earlier changes are decided: this one takes their place.
		for (const c of same) {
			outbox.dismiss(c.item.key);
		}
		void outbox.send(slot, graphChangeLabel(change), '', (key) => set(change.task, key, change.kind, change.other, change.remove), change);
	}

	function open(task: TaskSummary, other: TaskSummary | undefined) {
		proposal = { task: task.id, other: other?.id ?? '', kind: 'BLOCKED_BY' };
		opened++;
	}

	function save(kind: GraphKind, task: TaskSummary, other: TaskSummary) {
		send({ kind, task: task.id, taskTitle: task.title, other: other.id, title: other.title, remove: false });
		proposal = undefined;
	}

	// Visible poll ticks each command has used: kept when the effect reruns
	// because another command was decided, so none gets a fresh limit.
	const polled: PollBudget = new Map();

	// Asks what became of each command still to be decided, while the page is
	// visible and for outcomePollLimitMs of visible time at most: past it,
	// a command still waiting is shown as unknown.
	$effect(() => {
		if (!api || deciding === '') {
			return;
		}
		const waiting = deciding.split('\n').map((line) => {
			const [task, key] = line.split(' ');
			return { task, key };
		});
		const read = api.outcome;
		return pollOutcomes(
			waiting,
			(w) => w.key,
			(w) => read(w.task, w.key),
			(w, o) => {
				outcomes = { ...outcomes, [w.key]: o };
				onrefresh();
			},
			outcomePollMs,
			outcomePollLimitMs,
			polled
		);
	});

	// An accepted edge is drawn once the task sync read it back: read the
	// graph again until it is, for RELATION_POLL_LIMIT_MS at most.
	$effect(() => {
		if (!awaited) {
			return;
		}
		const until = Date.now() + RELATION_POLL_LIMIT_MS;
		const timer = setInterval(() => {
			if (Date.now() > until) {
				clearInterval(timer);
			} else if (document.visibilityState !== 'hidden') {
				onrefresh();
			}
		}, relationPollMs);
		return () => clearInterval(timer);
	});

	// A change the graph now draws is done: its line goes.
	$effect(() => {
		for (const c of changes) {
			if (c.state === 'shown') {
				outbox.dismiss(c.item.key);
			}
		}
	});
</script>

<DependencyGraph
	subtasks={graph.subtasks}
	edges={graph.edges}
	{pending}
	onpropose={api ? open : undefined}
	onrelate={api ? (task) => open(task, undefined) : undefined}
/>
<p class="hint">
	An arrow goes from a blocker to the task it holds back; a subtask without one starts by itself.
	{#if api}
		Drag a node onto another, or use a node's Relate button, to relate the two: nothing is saved before you confirm.
		A dashed arrow is saved and waits for Gordon to read it back from Vikunja.
	{/if}
</p>
{#if api && proposal}
	{#key opened}
		<GraphRelate
			subtasks={graph.subtasks}
			bind:proposal
			problem={(kind, task, other) => graphProblem(kind, task, other, graph)}
			onsave={save}
			oncancel={() => (proposal = undefined)}
		/>
	{/key}
{/if}
{#if api}
	<RelationChanges
		changes={changes.filter((c) => c.state !== 'shown')}
		onretry={(key) => void outbox.retry(key)}
		ondismiss={(key) => outbox.dismiss(key)}
		onundo={(c) => send({ ...(c as GraphChange), remove: !c.remove })}
	/>
	{#if drawnEdges.length > 0}
		<details class="edges">
			<summary>{drawnEdges.length} blocked-by {drawnEdges.length === 1 ? 'relation' : 'relations'}</summary>
			<ul aria-label="Blocked-by relations">
				{#each drawnEdges as { task, other } (`${task.id}<${other.id}`)}
					<li>
						<span>{taskNumber(task)} {task.title} waits for {taskNumber(other)} {other.title}</span>
						<button
							type="button"
							aria-label={`Remove: ${taskNumber(task)} waits for ${taskNumber(other)}`}
							onclick={() =>
								send({ kind: 'BLOCKED_BY', task: task.id, taskTitle: task.title, other: other.id, title: other.title, remove: true })}
							>Remove</button
						>
					</li>
				{/each}
			</ul>
		</details>
	{/if}
{/if}

<style>
	.hint {
		margin: var(--space-2) 0 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.edges {
		margin-top: var(--space-3);
		font-size: var(--font-size-sm);
	}
	.edges ul {
		list-style: none;
		margin: var(--space-2) 0 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	.edges li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2);
	}
	.edges button {
		padding: 0 var(--space-2);
	}
</style>
