<script lang="ts">
	// The owner's go or no-go on a task's page. On an agent's subtask still
	// waiting for it, a banner with Approve and Reject, sent to its parent
	// with its proposal id; on a parent whose agent's proposals wait, the
	// Agent subtasks panel, deciding the proposals it shows. The outcome
	// stays under them, focused so the keyboard keeps its place once the
	// buttons go. A sent decision is only queued: the page's surroundings are
	// read again until its proposals are decided, as the relation poll does.
	import { tick } from 'svelte';
	import ProposalsPanel from './ProposalsPanel.svelte';
	import {
		decisionMessage,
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
		agentSubtasks: AgentSubtasks;
		/** Sends the owner's decision (sendDecision bound to fetch); without it the page only reads. */
		decide?: (decision: Decision, id: string, key: string, proposals: string[]) => Promise<DecisionReceipt>;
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
		agentSubtasks,
		decide,
		newKey,
		ondecided,
		pollMs = RELATION_POLL_MS,
		pollLimitMs = RELATION_POLL_LIMIT_MS
	}: Props = $props();

	let deciding = $state(false);
	let notice = $state<string | undefined>();
	let error = $state<string | undefined>();
	let outcome = $state<HTMLElement | undefined>();
	/** The proposals of the last decision sent. */
	let sent = $state<string[]>([]);

	const proposed = $derived(ownProposal?.state === 'PROPOSED' ? ownProposal : null);
	const open = $derived(waiting(agentSubtasks).length > 0);
	const awaited = $derived(stillProposed(sent, ownProposal, agentSubtasks));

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
		try {
			const receipt = await decide(decision, parent, newKey(), proposals);
			notice = decisionMessage(decision, proposals.length, receipt.duplicate);
			error = undefined;
			sent = proposals;
		} catch (e) {
			notice = undefined;
			error = `Could not send the decision: ${e instanceof Error ? e.message : String(e)}`;
		} finally {
			deciding = false;
		}
		await tick();
		outcome?.focus();
		if (notice) {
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
	<ProposalsPanel subtasks={agentSubtasks} ondecide={(d, proposals) => send(d, id, proposals)} busy={deciding || !decide} />
{/if}
{#if notice}
	<p class="notice" role="status" tabindex="-1" bind:this={outcome}>{notice}</p>
{:else if error}
	<p class="error" role="alert" tabindex="-1" bind:this={outcome}>{error}</p>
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
	.notice,
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.notice {
		color: var(--color-info);
		background: var(--color-info-bg);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
