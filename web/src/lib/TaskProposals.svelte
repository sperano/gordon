<script lang="ts">
	// The owner's go or no-go on a task's page. On an agent's subtask still
	// waiting for it, a banner with Approve and Reject, sent to its parent
	// with its proposal id; on a parent whose agent's proposals wait, the
	// Agent subtasks panel, deciding the proposals it shows. A subtask
	// closed or archived waits for nothing: no banner; one whose parent is
	// archived says why it cannot be decided instead of offering buttons
	// Gordon would refuse (task-archived). The outcome
	// stays under them, focused so the keyboard keeps its place once the
	// buttons go. A sent decision is only queued: its command is asked what
	// the worker made of it (decision.svelte.ts), and the page's
	// surroundings are read again until its proposals are decided, as the
	// relation poll does, or until Gordon says it did nothing.
	import { onDestroy, tick } from 'svelte';
	import ProposalsPanel from './ProposalsPanel.svelte';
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
	}

	let {
		id,
		ownProposal,
		closed = false,
		archived = false,
		agentSubtasks,
		decide,
		outcome,
		newKey,
		ondecided,
		pollMs = RELATION_POLL_MS,
		pollLimitMs = RELATION_POLL_LIMIT_MS
	}: Props = $props();

	let deciding = $state(false);
	let error = $state<string | undefined>();
	let line = $state<HTMLElement | undefined>();
	const tracker = new DecisionTracker();
	onDestroy(() => tracker.close());

	const go = $derived(ownGo(ownProposal, closed || archived));
	const proposed = $derived(go !== 'none' ? ownProposal : null);
	const open = $derived(waiting(agentSubtasks).length > 0);
	const pending = $derived(stillProposed(tracker.sent?.proposals ?? [], ownProposal, agentSubtasks));
	const awaited = $derived(pending && !didNothing(tracker.outcome));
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

	/** Sends the owner's go or no-go on parent's proposals, then says what became of it. */
	async function send(decision: Decision, parent: string, proposals: string[]) {
		if (!decide || deciding) {
			return;
		}
		deciding = true;
		tracker.clear();
		try {
			const key = newKey();
			const receipt = await decide(decision, parent, key, proposals);
			error = undefined;
			const sent = { decision, task: parent, key, proposals, duplicate: receipt.duplicate };
			tracker.track(sent, outcome, pollMs, pollLimitMs, ondecided);
		} catch (e) {
			error = `Could not send the decision: ${e instanceof Error ? e.message : String(e)}`;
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
		{#if go === 'parent-archived' && proposed.parent}
			<p>
				The agent of <a href={threadHref(proposed.parent.id)}>{proposed.parent.title}</a> proposed this subtask, but that
				task is archived (read-only): Gordon refuses a go or no-go on it, so this subtask cannot be approved.
			</p>
		{:else if proposed.parent}
			{@const parent = proposed.parent}
			<p>
				The agent of <a href={threadHref(parent.id)}>{parent.title}</a> proposed this subtask: it does not start until you
				approve it.
			</p>
			<p class="actions">
				<button type="button" disabled={deciding || !decide} onclick={() => send('approve', parent.id, [proposed.id])}>
					Approve
				</button>
				<button type="button" disabled={deciding || !decide} onclick={() => send('reject', parent.id, [proposed.id])}>
					Reject
				</button>
			</p>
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
		{archived}
	/>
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
