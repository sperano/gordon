<script lang="ts">
	// The task's planning activity, above the thread and its plan review
	// (PlanPanel): the owner's open request for a plan from the project's
	// Session, as a compact step line (PLANNING_STEPS) with Cancel planning
	// while the plan is still being drafted (planningCancellable),
	// or, once the request has failed, why (planningFailedText) and the
	// owner's three ways on: Retry (the same request again, a fresh
	// planNow), Keep for later (cancelPlanning, which ends the failed
	// request: the task stays in the backlog as a saved idea, to plan or
	// start whenever), or an explicit Dispatch
	// (startTask). Once the plan is ready for review (PLAN_READY), this
	// panel hides itself: PlanPanel takes over. Nothing here moves the task
	// optimistically: each action's own line shows what Gordon said once it
	// answers (commandOutcome), sending or waiting until then.
	import { onDestroy } from 'svelte';
	import type { Receipt } from './commands';
	import { DISPATCH } from './inbox';
	import { planningCancellable, planningFailedText, planningOutcomeText, PLANNING_STEPS, type PlanningActivity } from './planning';
	import { PlanningCommandTracker, type PlanningCommandKind, type ReadPlanningOutcome } from './planningdecision.svelte';

	interface Props {
		id: string;
		archived: boolean;
		/** The task's latest planning request; null (or hidden) for nothing to show. */
		planning: PlanningActivity | null;
		/** Cancels the open request (cancelPlanning); without it the panel only reads. */
		cancelPlanning?: (id: string, key: string) => Promise<Receipt>;
		/** Asks again with the same request (planNow with no text); offered once the request failed. */
		retry?: (id: string, key: string) => Promise<Receipt>;
		/** Starts the task now instead of waiting on a plan (startTask). */
		startTask?: (id: string, key: string) => Promise<Receipt>;
		/** What became of a sent planning command (commandOutcome). */
		outcome?: ReadPlanningOutcome;
		newKey: () => string;
		/** Reads the page's surroundings again once a planning command is recorded. */
		ondecided: () => void;
		pollMs?: number;
		pollLimitMs?: number;
	}

	let { id, archived, planning, cancelPlanning, retry, startTask, outcome, newKey, ondecided, pollMs = 5_000, pollLimitMs = 5 * 60_000 }: Props = $props();

	const tracker = new PlanningCommandTracker();
	onDestroy(() => tracker.close());
	let error = $state<string | undefined>();
	/** Set from the first call() to the receipt, so a second click in that window is ignored (tracker.sent is only set once the receipt arrives). */
	let sending = $state(false);

	const DONE_TEXT: Record<PlanningCommandKind, string> = {
		cancel: 'Planning cancelled.',
		keep: 'Kept for later: the task stays in the backlog.',
		retry: 'Sent: the project Session will try again.',
		'start-now': 'Starting…'
	};

	/** The last sent command's recorded outcome line, kept across the stale-tracker clear below for retry and Start Now: recording either is itself what moves planning to a new requestedAt (via ondecided's reload), so without this the confirmation is cleared by the very reload it caused before it is ever seen. A cancel's own "Planning cancelled." (or a keep's line) does not carry over: a later, unrelated request replacing it should show as new, not trailed by the stale cancel line (below). Forgotten on the next command sent. */
	let completedLine = $state<{ text: string; tone: 'success' } | undefined>();

	/** The request a sent command belongs to; a later request (a retry's fresh planNow, or a new Plan Now after a cancel) carries a new requestedAt, so the stale tracker is forgotten instead of hiding the new request's own actions. */
	let trackedRequestedAt: string | undefined;
	$effect(() => {
		const requestedAt = planning?.requestedAt;
		if (requestedAt !== trackedRequestedAt) {
			trackedRequestedAt = requestedAt;
			completedLine =
				tracker.sent && tracker.sent.kind !== 'cancel' && tracker.sent.kind !== 'keep' && tracker.outcome.state === 'recorded'
					? { text: DONE_TEXT[tracker.sent.kind], tone: 'success' }
					: undefined;
			tracker.clear();
		}
	});

	const busy = $derived(archived || sending || tracker.sent !== undefined);

	function send(kind: PlanningCommandKind, call: (key: string) => Promise<Receipt>) {
		if (busy) {
			return;
		}
		sending = true;
		tracker.clear();
		completedLine = undefined;
		error = undefined;
		const key = newKey();
		call(key)
			.then((receipt) => {
				tracker.track({ kind, key, duplicate: receipt.duplicate }, outcome, pollMs, pollLimitMs, ondecided);
			})
			.catch((e) => {
				error = `Could not send the command: ${e instanceof Error ? e.message : String(e)}`;
			})
			.finally(() => {
				sending = false;
			});
	}

	function cancel() {
		if (cancelPlanning) {
			send('cancel', (key) => cancelPlanning(id, key));
		}
	}

	function keepForLater() {
		if (cancelPlanning) {
			send('keep', (key) => cancelPlanning(id, key));
		}
	}

	function retryNow() {
		if (retry) {
			send('retry', (key) => retry(id, key));
		}
	}

	function startNow() {
		if (startTask) {
			send('start-now', (key) => startTask(id, key));
		}
	}

	const outcomeLine = $derived.by(() => {
		if (!tracker.sent) {
			return undefined;
		}
		const text = planningOutcomeText(tracker.outcome);
		if (text) {
			return { text, tone: 'danger' } as const;
		}
		if (tracker.outcome.state === 'recorded') {
			return { text: DONE_TEXT[tracker.sent.kind], tone: 'success' } as const;
		}
		if (tracker.outcome.state === 'unknown') {
			return { text: 'Sent, but Gordon has not said what became of it: look at the task.', tone: 'neutral' } as const;
		}
		return { text: 'Sending…', tone: 'info' } as const;
	});

	const visible = $derived(!!planning && planning.state !== 'SUPERSEDED' && planning.state !== 'PLAN_READY');
	const failed = $derived(planning?.state === 'FAILED');
	const currentStep = $derived(
		planning && planning.state !== 'FAILED' ? PLANNING_STEPS.findIndex((s) => s.state === planning.state) : -1
	);
</script>

{#if visible && planning}
	<section class="surface" aria-labelledby="planning-heading">
		<h3 id="planning-heading">Planning</h3>
		{#if failed}
			<p class="line danger" role="alert">{planningFailedText(planning.reason)}</p>
			<p class="explain">
				Retry asks the same project Session again. Keep for later ends the failed request and leaves the saved
				idea in the backlog, to plan or start later. Dispatch begins implementation right away, from the task as
				it stands.
			</p>
			{#if !tracker.sent}
				<p class="actions">
					<button type="button" disabled={busy || !retry} onclick={retryNow}>Retry</button>
					<button type="button" disabled={busy || !cancelPlanning} onclick={keepForLater}>Keep for later</button>
					<button type="button" class="primary" disabled={busy || !startTask} onclick={startNow}>{DISPATCH}</button>
				</p>
			{/if}
		{:else}
			<ol class="steps">
				{#each PLANNING_STEPS as step, i (step.state)}
					<li class:current={i === currentStep} aria-current={i === currentStep ? 'step' : undefined}>{step.label}</li>
				{/each}
			</ol>
			{#if !tracker.sent && planningCancellable(planning.state)}
				<p class="actions">
					<button type="button" disabled={busy || !cancelPlanning} onclick={cancel}>
						Cancel planning
					</button>
				</p>
			{/if}
		{/if}
		{#if outcomeLine}
			<p class="line {outcomeLine.tone}" role={outcomeLine.tone === 'danger' ? 'alert' : 'status'}>{outcomeLine.text}</p>
		{:else if completedLine}
			<p class="line {completedLine.tone}" role="status">{completedLine.text}</p>
		{:else if error}
			<p class="line danger" role="alert">{error}</p>
		{/if}
	</section>
{/if}

<style>
	.surface {
		padding: var(--space-4);
	}
	h3 {
		margin: 0 0 var(--space-3);
	}
	.steps {
		list-style: none;
		margin: 0 0 var(--space-3);
		padding: 0;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.steps li:not(:last-child)::after {
		content: '→';
		margin-left: var(--space-2);
	}
	.steps li.current {
		color: var(--color-fg);
		font-weight: 600;
	}
	.explain {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin: var(--space-3) 0 0;
	}
	.line {
		margin: var(--space-3) 0 0;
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
