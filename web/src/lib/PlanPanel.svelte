<script lang="ts">
	// The task's latest plan revision, reviewed above the thread: its
	// brief, acceptance criteria, exclusions and assumptions, its execution
	// choices (resolved, never the bare word "Default"), and the owner's
	// decision. Either plan shape offers "Approve and dispatch" (the one
	// approve button naming the plan, apart from the proposals'). A
	// one-task plan's agent, effort, cores and memory are picked here
	// (PlanChoicesPicker) and sent with the approval (planApprovalChoices),
	// which Gordon applies in place of the revision's; a children plan's
	// subtasks take none (PlanChildren). Approving or keeping names
	// the exact revision shown; a later revision makes it stale
	// (plan-changed), read from the command's own outcome, never retried
	// blindly. Once approved, the panel keeps the revision's content for
	// context and hides only its actions, below which the outcome line
	// takes their place. Once changes are requested (sent this visit, or
	// the latest planning request still open on the revision shown:
	// planRevisionAwaited), the actions hide until the revised plan is
	// ready; while the revision shown already answers an open request
	// (planFinishing), they hide until its turn ends. It sits under the task description, so it does not
	// repeat the idea it plans.
	import { onDestroy, untrack } from 'svelte';
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import { approvalEnded } from './followrun';
	import PlanChildren from './PlanChildren.svelte';
	import PlanChoicesPicker from './PlanChoicesPicker.svelte';
	import type { Receipt } from './commands';
	import type { NewTaskProject } from './newtask';
	import { PlanCommandTracker, type PlanCommandKind, type ReadPlanOutcome } from './plandecision.svelte';
	import {
		PLAN_KEPT_TEXT,
		planApprovedLine,
		planAwaitsDecision,
		planRefusalText,
		type PlanApproval,
		type PlanChoices,
		type PlanRevision
	} from './plan';
	import { inheritedChoices, NO_PICKS, planApprovalChoices } from './planpicks';
	import { planFinishing, planningStamp, planRevisionAwaited, type PlanningActivity } from './planning';
	import type { CoreChoice, MemoryChoice, TaskStatus } from './thread';

	interface Props {
		id: string;
		status: TaskStatus;
		openBlockers: number;
		archived: boolean;
		plan: PlanRevision | null;
		approval: PlanApproval | null;
		/** The task's latest planning request: while it is open, a revised plan is coming and the actions hide. */
		planning?: PlanningActivity | null;
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		/** The task's project's new-task options, for the resolved agent and effort; undefined while not loaded. */
		project?: NewTaskProject;
		/** Approves the plan's revision (approvePlan); without it the panel only reads. */
		approvePlan?: (id: string, key: string, revision: number, choices?: PlanChoices) => Promise<Receipt>;
		/** Keeps the plan's revision as a draft (keepPlan). */
		keepPlan?: (id: string, key: string, revision: number) => Promise<Receipt>;
		/** Asks the project's Session to revise the plan, with the owner's text (planNow). */
		planNow?: (id: string, key: string, text: string | null) => Promise<Receipt>;
		/** Called once Gordon took the approval of a one-task plan: the task's run starts on this page. */
		onstart?: () => void;
		/** Called once Gordon refused or failed the approval, or never said what became of it: no run is coming to follow. */
		onstartended?: () => void;
		/** What became of a sent plan command (commandOutcome). */
		outcome?: ReadPlanOutcome;
		newKey: () => string;
		/** Reads the page's surroundings again once a plan command is recorded. */
		ondecided: () => void;
		pollMs?: number;
		pollLimitMs?: number;
		/** The task's own choices, which a one-task plan takes where the revision names none. */
		inherited?: PlanChoices;
		/** The owner's picks over the shown revision's choices (planpicks), sent with its approval. */
		picks?: PlanChoices;
		onpick?: (picks: PlanChoices) => void;
	}

	let {
		id,
		status,
		openBlockers,
		archived,
		plan,
		approval,
		planning = null,
		coreChoices,
		memoryChoices,
		project,
		approvePlan,
		keepPlan,
		planNow,
		onstart,
		onstartended,
		outcome,
		newKey,
		ondecided,
		pollMs = 5_000,
		pollLimitMs = 5 * 60_000,
		inherited = NO_PICKS,
		picks = NO_PICKS,
		onpick
	}: Props = $props();

	const tracker = new PlanCommandTracker();
	let sending = $state(false);
	let error = $state<string | undefined>();
	/** Whether Request changes' composer is open. */
	let composing = $state(false);
	let composedText = $state('');

	onDestroy(() => tracker.close());

	$effect(() => {
		if (tracker.sent?.kind === 'approve' && approvalEnded(tracker.outcome)) {
			untrack(() => onstartended?.());
		}
	});

	/** Once approval names this revision, there is nothing left to decide: the panel hides its actions and shows the outcome line under the kept revision content. */
	const decided = $derived(plan !== null && !planAwaitsDecision(plan, approval));
	/** The revision shown is the one kept for later (keepPlan): Keep for later has nothing left to do, approval still applies. */
	const kept = $derived(plan !== null && plan.keptAt !== null && !decided);
	/** The latest planning request as it stood when changes were last sent this visit: until it moves on, the request just sent is not reflected yet. */
	let planningAtSend = $state<string | null>(null);
	/** Changes sent this visit on the revision shown, neither refused nor failed, and the planning request not yet seen to move on (a superseded or failed request since gives the actions back). */
	const sentAwaitsRevision = $derived(
		plan !== null &&
			tracker.sent?.kind === 'request-changes' &&
			tracker.sent.revision === plan.revision &&
			(tracker.outcome.state === 'waiting' || tracker.outcome.state === 'recorded') &&
			planningStamp(planning) === planningAtSend
	);
	/** Changes were requested on the revision shown (sentAwaitsRevision, or the open planning request): nothing is offered until the revised plan is ready. */
	const awaitingRevision = $derived(plan !== null && !decided && (sentAwaitsRevision || planRevisionAwaited(planning, plan.revision)));
	/** The revision shown already answers the open planning request, whose turn is not over (planFinishing): nothing is offered until it ends. */
	const finishing = $derived(plan !== null && !decided && !awaitingRevision && planFinishing(planning, plan.revision));
	const brief = $derived(plan ? parseMarkdown(plan.brief) : []);
	const base = $derived(plan && plan.shape === 'TASK' && plan.task ? inheritedChoices(plan.task, inherited) : undefined);
	const busy = $derived(sending || archived);

	const PLAN_REVISION_AWAITED_TEXT = 'Changes requested: the project Session will answer with a revised plan.';
	const PLAN_FINISHING_TEXT = 'The project Session is finishing its plan.';

	function send(kind: PlanCommandKind, revision: number, call: (key: string) => Promise<Receipt>, onsent?: () => void) {
		if (busy) {
			return;
		}
		sending = true;
		tracker.clear();
		error = undefined;
		const key = newKey();
		call(key)
			.then((receipt) => {
				tracker.track({ kind, revision, key, duplicate: receipt.duplicate }, outcome, pollMs, pollLimitMs, ondecided);
				onsent?.();
			})
			.catch((e) => {
				error = `Could not send the plan command: ${e instanceof Error ? e.message : String(e)}`;
			})
			.finally(() => {
				sending = false;
			});
	}

	function approve() {
		const call = approvePlan;
		if (call && plan) {
			const revision = plan.revision;
			// A subtasks plan starts its children's runs, on their own pages.
			const started = plan.shape === 'TASK' ? onstart : undefined;
			const choices = planApprovalChoices(plan, picks);
			send('approve', revision, (key) => call(id, key, revision, choices), started);
		}
	}

	function keep() {
		const call = keepPlan;
		if (call && plan) {
			const revision = plan.revision;
			send('keep', revision, (key) => call(id, key, revision));
		}
	}

	function openComposer() {
		composing = true;
		composedText = '';
	}

	function sendComposed() {
		const call = planNow;
		const text = composedText.trim();
		if (!call || !plan || text === '') {
			return;
		}
		const revision = plan.revision;
		planningAtSend = planningStamp(planning);
		send('request-changes', revision, (key) => call(id, key, text));
		composing = false;
	}

	/**
	 * The outcome line under the actions: the command's own refusal or
	 * failure (plan-changed read as its own text), else, once recorded,
	 * what the plan did (a request for changes only while its revision is
	 * awaited); an approval already stored (a reload after
	 * approving, with nothing sent this visit) reads the same way the
	 * approve command's own recorded line would.
	 */
	const outcomeLine = $derived.by(() => {
		if (!tracker.sent) {
			if (decided && plan) {
				return { text: planApprovedLine(plan.shape, status, openBlockers), tone: 'success' } as const;
			}
			if (awaitingRevision) {
				return { text: PLAN_REVISION_AWAITED_TEXT, tone: 'neutral' } as const;
			}
			if (finishing) {
				return { text: PLAN_FINISHING_TEXT, tone: 'neutral' } as const;
			}
			return kept ? ({ text: PLAN_KEPT_TEXT, tone: 'neutral' } as const) : undefined;
		}
		const refusal = planRefusalText(tracker.outcome);
		if (refusal) {
			return { text: refusal, tone: tracker.outcome.state === 'refused' && tracker.outcome.unchanged ? 'neutral' : 'danger' } as const;
		}
		if (tracker.outcome.state === 'recorded') {
			if (tracker.sent.kind === 'keep') {
				return { text: PLAN_KEPT_TEXT, tone: 'success' } as const;
			}
			if (tracker.sent.kind === 'approve') {
				return { text: planApprovedLine(plan?.shape ?? 'TASK', status, openBlockers), tone: 'success' } as const;
			}
			// Once the request moved on (superseded, failed, or the revised plan shown), the line would be stale.
			return awaitingRevision ? ({ text: 'Sent: the project Session will answer with a revised plan.', tone: 'success' } as const) : undefined;
		}
		if (tracker.outcome.state === 'unknown') {
			return { text: 'Sent, but Gordon has not said what became of it: look at the task.', tone: 'neutral' } as const;
		}
		return { text: tracker.sent.kind === 'approve' ? 'Starting…' : 'Sending…', tone: 'info' } as const;
	});
</script>

{#if plan}
	<section class="surface" aria-labelledby="plan-heading">
		<div class="heading">
			<h3 id="plan-heading">Plan</h3>
			<span class="chip">revision {plan.revision} · {plan.shape === 'CHILDREN' ? 'subtasks' : 'one task'}</span>
		</div>
		<h4 class="title">{plan.title}</h4>
		<div class="brief"><Markdown blocks={brief} /></div>
		{#if plan.acceptanceCriteria.length > 0}
			<h5>Acceptance criteria</h5>
			<ul>
				{#each plan.acceptanceCriteria as c (c)}<li>{c}</li>{/each}
			</ul>
		{/if}
		{#if plan.assumptions.length > 0}
			<h5>Assumptions</h5>
			<ul>
				{#each plan.assumptions as a (a)}<li>{a}</li>{/each}
			</ul>
		{/if}
		{#if plan.shape === 'CHILDREN'}
			<PlanChildren children={plan.children} {coreChoices} {memoryChoices} {project} />
		{:else if base}
			<h5>Execution choices</h5>
			<div class="choices">
				<PlanChoicesPicker
					choices={base}
					{picks}
					{project}
					{coreChoices}
					{memoryChoices}
					disabled={busy || decided || !onpick}
					onpick={(p) => onpick?.(p)}
				/>
			</div>
		{/if}
		{#if plan.exclusions.length > 0}
			<h5>Exclusions</h5>
			<ul>
				{#each plan.exclusions as e (e)}<li>{e}</li>{/each}
			</ul>
		{/if}
		{#if !decided && !awaitingRevision && !finishing}
			{#if composing}
				<form
					class="composer"
					onsubmit={(e) => {
						e.preventDefault();
						sendComposed();
					}}
				>
					<label>
						<span>What should change?</span>
						<textarea bind:value={composedText} disabled={busy} rows="4"></textarea>
					</label>
					<p class="actions">
						<button type="submit" disabled={busy || composedText.trim() === ''}>Send</button>
						<button type="button" disabled={busy} onclick={() => (composing = false)}>Cancel</button>
					</p>
				</form>
			{:else}
				<p class="actions">
					<button type="button" class="primary" disabled={busy || !approvePlan} onclick={approve}>
						Approve and dispatch
					</button>
					<button type="button" disabled={busy || !planNow} onclick={openComposer}>Request changes</button>
					{#if !kept}
						<button type="button" disabled={busy || !keepPlan} onclick={keep}>Keep for later</button>
					{/if}
				</p>
			{/if}
		{/if}
		{#if outcomeLine}
			<p class="line {outcomeLine.tone}" role={outcomeLine.tone === 'danger' ? 'alert' : 'status'}>{outcomeLine.text}</p>
		{:else if error}
			<p class="line danger" role="alert">{error}</p>
		{/if}
	</section>
{/if}

<style>
	.surface {
		container-type: inline-size;
		padding: var(--space-4);
	}
	.heading {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	h3,
	h4,
	h5 {
		margin: 0 0 var(--space-2);
	}
	.title {
		font-size: var(--font-size-lg);
	}
	.brief {
		overflow-wrap: anywhere;
	}
	.choices {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	.composer {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.composer textarea {
		width: 100%;
		box-sizing: border-box;
		font: inherit;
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
