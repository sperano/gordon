<script lang="ts">
	// The owner's go or no-go on a task's page. On an agent's subtask still
	// waiting for it, a banner with Approve and Reject, sent to its parent
	// with its proposal id; on a parent whose agent's proposals wait, the
	// Agent subtasks panel, deciding the proposals it shows. A subtask
	// closed or archived waits for nothing: no banner; one whose parent is
	// archived is decided as any other, and so are an archived parent's
	// proposals (their subtasks are live tasks). A waiting proposal's Approve and
	// Reject go as soon as the owner clicks one, and stay gone until the
	// page reads it decided; they come back only when its decision could
	// not be sent or Gordon says it did nothing, even once a later decision
	// replaced it on the page. The Reject offered on an approved proposal
	// whose task is not created yet stays (ProposalsPanel). The outcome
	// stays under the buttons, focused so the keyboard keeps its place once
	// they go. A sent decision is only queued: its command is asked what
	// the worker made of it (decision.svelte.ts), and the page's
	// surroundings are read again until its proposals are decided, as the
	// relation poll does, or until Gordon says it did nothing. A cores,
	// memory or agent change on a waiting proposal goes to its task
	// (setResources, setAgent) and is followed the same way.
	import { onDestroy, tick } from 'svelte';
	import ProposalsPanel from './ProposalsPanel.svelte';
	import type { Receipt, ResourceChoice } from './commands';
	import { changeLine, type ProposalChange, type ResourcesLine } from './subtasks';
	import type { CoreChoice, MemoryChoice } from './thread';
	import { DecisionTracker, decisionView, didNothing, type ReadOutcome } from './decision.svelte';
	import {
		ownGo,
		stillProposed,
		waiting,
		type AgentSubtasks,
		type Decision,
		type DecisionReceipt,
		type OwnProposal
	} from './subtasks';
	import { pollOutcomes } from './outbox.svelte';
	import { RELATION_POLL_LIMIT_MS, RELATION_POLL_MS } from './relations';
	import { threadHref } from './thread';

	interface Props {
		/** The task the page shows. */
		id: string;
		ownProposal: OwnProposal | null;
		/** The task is done or won't do. */
		closed?: boolean;
		/** The task is archived (read-only). */
		archived?: boolean;
		/** The task's own plan revision waits for the owner's decision: the proposals offer no start. */
		planPending?: boolean;
		agentSubtasks: AgentSubtasks;
		/** Sends the owner's decision (sendDecision bound to fetch); without it the page only reads. */
		decide?: (decision: Decision, id: string, key: string, proposals: string[]) => Promise<DecisionReceipt>;
		/** Asks what became of a sent decision's command (commandOutcome); without it only the page's proposals say. */
		outcome?: ReadOutcome;
		newKey: () => string;
		/** Reads the page's surroundings again once a decision is stored. */
		ondecided: () => void;
		/** How often the surroundings are read again while a sent decision is not shown. */
		pollMs?: number;
		/** How long they are: past it, the decision shows at the next visit. */
		pollLimitMs?: number;
		/** The configured choices a proposal's resources read by and are changed to. */
		coreChoices?: CoreChoice[];
		memoryChoices?: MemoryChoice[];
		/** Sets a proposal's task's cores and memory (setResources); without it they are only shown. */
		setResources?: (task: string, key: string, choice: ResourceChoice) => Promise<Receipt>;
		/** The agents a proposal's task may be set to. */
		agents?: string[];
		/** Sets a proposal's task's agent (setAgent); without it the agent is only shown. */
		setAgent?: (task: string, key: string, agent: string) => Promise<Receipt>;
	}

	let {
		id,
		ownProposal,
		closed = false,
		archived = false,
		planPending = false,
		agentSubtasks,
		decide,
		outcome,
		newKey,
		ondecided,
		pollMs = RELATION_POLL_MS,
		pollLimitMs = RELATION_POLL_LIMIT_MS,
		coreChoices = [],
		memoryChoices = [],
		setResources,
		agents = [],
		setAgent
	}: Props = $props();

	let deciding = $state(false);
	/** The proposals the owner clicked a decision on, this visit. */
	let clicked = $state.raw<ReadonlySet<string>>(new Set());
	let error = $state<string | undefined>();
	let line = $state<HTMLElement | undefined>();
	const tracker = new DecisionTracker();
	/** Stops the polls of earlier decisions a later one replaced on the page. */
	const earlier = new Set<() => void>();
	/** A change of a proposal's task (resources or agent) is on its way. */
	let changing = $state(false);
	let changed = $state<ResourcesLine | undefined>();
	/** Stops following the last change. */
	let stopChange: (() => void) | undefined;
	onDestroy(() => {
		tracker.close();
		stopChange?.();
		for (const stop of earlier) {
			stop();
		}
	});

	const go = $derived(ownGo(ownProposal, closed || archived));
	const proposed = $derived(go !== 'none' ? ownProposal : null);
	const open = $derived(waiting(agentSubtasks).length > 0);
	const pending = $derived(stillProposed(tracker.sent?.proposals ?? [], ownProposal, agentSubtasks));
	const awaited = $derived(pending && !didNothing(tracker.outcome));
	/** The proposals of the last decision, which Gordon said did nothing. */
	const refused = $derived(tracker.sent && didNothing(tracker.outcome) ? tracker.sent.proposals : []);
	/** The proposals whose buttons are gone: clicked, and not refused. */
	const decided = $derived(without(clicked, refused));
	const view = $derived(tracker.sent && decisionView(tracker.sent, tracker.outcome, !pending));

	$effect(() => {
		if (!awaited) {
			return;
		}
		const until = Date.now() + pollLimitMs;
		const timer = setInterval(() => {
			if (Date.now() > until) {
				clearInterval(timer);
			} else if (document.visibilityState !== 'hidden') {
				ondecided();
			}
		}, pollMs);
		return () => clearInterval(timer);
	});

	/** The ids of set but those of drop. */
	function without(set: ReadonlySet<string>, drop: readonly string[]): ReadonlySet<string> {
		return new Set([...set].filter((x) => !drop.includes(x)));
	}

	/**
	 * Keeps asking what became of the decision on the page while a later one
	 * replaces it: if Gordon says it did nothing, its proposals get their
	 * buttons back; once it is recorded, the page is read again.
	 */
	function followEarlier() {
		const d = tracker.sent;
		const read = outcome;
		if (!d || !read || tracker.outcome.state !== 'waiting') {
			return;
		}
		const stop = pollOutcomes(
			[d.key],
			(key) => key,
			(key) => read(d.task, key),
			(_key, o) => {
				earlier.delete(stop);
				if (didNothing(o)) {
					clicked = without(clicked, d.proposals);
				} else if (o.state === 'recorded') {
					ondecided();
				}
			},
			pollMs,
			pollLimitMs
		);
		earlier.add(stop);
	}

	/** Sets the cores and memory of the proposal whose task is task, then follows what became of it. */
	function sendResources(task: string, choice: ResourceChoice) {
		const send = setResources;
		if (send) {
			void sendChange('resources', task, (key) => send(task, key, choice));
		}
	}

	/** Sets the agent of the proposal whose task is task, then follows what became of it. */
	function sendAgent(task: string, agent: string) {
		const send = setAgent;
		if (send) {
			void sendChange('agent', task, (key) => send(task, key, agent));
		}
	}

	/** Sends a change of the proposal whose task is task under a new key, then follows what became of it. */
	async function sendChange(change: ProposalChange, task: string, send: (key: string) => Promise<Receipt>) {
		const title = agentSubtasks.proposals.find((p) => p.task === task)?.title ?? task;
		if (changing) {
			return;
		}
		changing = true;
		stopChange?.();
		stopChange = undefined;
		try {
			const key = newKey();
			await send(key);
			changed = changeLine(change, title, { state: 'waiting' });
			const read = outcome;
			if (read) {
				stopChange = pollOutcomes(
					[key],
					(k) => k,
					(k) => read(task, k),
					(_k, o) => {
						changed = changeLine(change, title, o);
						if (o.state === 'recorded') {
							ondecided();
						}
					},
					pollMs,
					pollLimitMs
				);
			}
		} catch (e) {
			changed = { tone: 'danger', text: `Could not send the ${change} change: ${e instanceof Error ? e.message : String(e)}` };
		} finally {
			changing = false;
		}
		ondecided();
	}

	/** Sends the owner's go or no-go on parent's proposals, then says what became of it. */
	async function send(decision: Decision, parent: string, proposals: string[]) {
		if (!decide || deciding) {
			return;
		}
		deciding = true;
		// The last decision's refusal is forgotten with it: keep its buttons.
		clicked = new Set([...without(clicked, refused), ...proposals]);
		followEarlier();
		tracker.clear();
		try {
			const key = newKey();
			const receipt = await decide(decision, parent, key, proposals);
			error = undefined;
			const sent = { decision, task: parent, key, proposals, duplicate: receipt.duplicate };
			tracker.track(sent, outcome, pollMs, pollLimitMs, ondecided);
		} catch (e) {
			error = `Could not send the decision: ${e instanceof Error ? e.message : String(e)}`;
			clicked = without(clicked, proposals);
		} finally {
			deciding = false;
		}
		await tick();
		line?.focus();
		if (tracker.sent) {
			ondecided();
		}
	}
</script>

{#if proposed}
	<section class="banner" aria-labelledby="go-heading">
		<h3 id="go-heading">Waiting for your go</h3>
		{#if proposed.parent}
			{@const parent = proposed.parent}
			<p>
				{#if proposed.standalone}
					A chat message on <a href={threadHref(parent.id)}>{parent.title}</a> proposed this task: it does not start until you
					approve it, then start it.
				{:else}
					The agent of <a href={threadHref(parent.id)}>{parent.title}</a> proposed this subtask: it does not start until
					you approve it.
				{/if}
			</p>
			{#if !decided.has(proposed.id)}
				<p class="actions">
					<button type="button" disabled={deciding || !decide} onclick={() => send('approve', parent.id, [proposed.id])}>
						{proposed.standalone ? 'Approve task' : 'Approve subtask'}
					</button>
					<button type="button" disabled={deciding || !decide} onclick={() => send('reject', parent.id, [proposed.id])}>
						Reject
					</button>
				</p>
			{/if}
		{:else}
			<p>An agent proposed this subtask, but Gordon does not hold its parent: it cannot be decided here.</p>
		{/if}
	</section>
{/if}
{#if open}
	<ProposalsPanel
		subtasks={agentSubtasks}
		ondecide={(d, proposals) => send(d, id, proposals)}
		busy={deciding || !decide}
		startable={!closed && !archived}
		{planPending}
		{decided}
		{coreChoices}
		{memoryChoices}
		onresources={setResources ? sendResources : undefined}
		{agents}
		onagent={setAgent ? sendAgent : undefined}
		resourcesBusy={changing}
	/>
{/if}
{#if changed}
	<p class="line {changed.tone}" role={changed.tone === 'danger' ? 'alert' : 'status'}>{changed.text}</p>
{/if}
{#if view}
	<p class="line {view.tone}" role={view.role} tabindex="-1" bind:this={line}>{view.text}</p>
{:else if error}
	<p class="line danger" role="alert" tabindex="-1" bind:this={line}>{error}</p>
{/if}

<style>
	.banner {
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--color-border);
		border-left: 4px solid var(--color-info);
		border-radius: var(--radius-sm);
	}
	h3 {
		margin: 0 0 var(--space-2);
	}
	p {
		margin: 0 0 var(--space-2);
	}
	.actions {
		display: flex;
		gap: var(--space-2);
		margin: 0;
	}
	.line {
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
