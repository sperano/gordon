<script lang="ts">
	// The task's latest plan revision, reviewed in its plan tab: its
	// fields (PlanRevisionView) and where the owner's decision stands. The
	// decisions themselves are the stage stepper's (Approve, Keep for
	// later) and the composer's (Revise): the panel offers no action of
	// its own. A one-task plan's agent, effort, cores and memory are
	// picked here (PlanChoicesPicker) and handed to onpick, which the
	// stepper's approval sends (planApprovalChoices); a children plan's
	// subtasks take none (PlanChildren). Under the revision, one line
	// reads the stored state: approved (planApprovedLine), changes
	// requested (the latest planning request still open on the revision
	// shown: planRevisionAwaited), finishing (the revision shown already
	// answers an open request: planFinishing), or kept for later. It sits
	// under the task description, so it does not repeat the idea it plans.
	import PlanRevisionView from './PlanRevisionView.svelte';
	import type { NewTaskProject } from './newtask';
	import { PLAN_KEPT_TEXT, planApprovedLine, planAwaitsDecision, type PlanApproval, type PlanChoices, type PlanRevision } from './plan';
	import { NO_PICKS } from './planpicks';
	import { planFinishing, planRevisionAwaited, type PlanningActivity } from './planning';
	import type { CoreChoice, MemoryChoice, TaskStatus } from './thread';

	interface Props {
		status: TaskStatus;
		openBlockers: number;
		archived: boolean;
		plan: PlanRevision | null;
		approval: PlanApproval | null;
		/** The task's latest planning request: while it is open, a revised plan is coming. */
		planning?: PlanningActivity | null;
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		/** The task's project's new-task options, for the resolved agent and effort; undefined while not loaded. */
		project?: NewTaskProject;
		/** The task's own choices, which a one-task plan takes where the revision names none. */
		inherited?: PlanChoices;
		/** The owner's picks over the shown revision's choices (planpicks), sent with its approval. */
		picks?: PlanChoices;
		onpick?: (picks: PlanChoices) => void;
	}

	let {
		status,
		openBlockers,
		archived,
		plan,
		approval,
		planning = null,
		coreChoices,
		memoryChoices,
		project,
		inherited = NO_PICKS,
		picks = NO_PICKS,
		onpick
	}: Props = $props();

	/** Once approval names this revision, there is nothing left to decide: the choices only read and the approved line shows. */
	const decided = $derived(plan !== null && !planAwaitsDecision(plan, approval));

	const PLAN_REVISION_AWAITED_TEXT = 'Changes requested: the project Session will answer with a revised plan.';
	const PLAN_FINISHING_TEXT = 'The project Session is finishing its plan.';

	/** The line under the revision, from the stored state alone: approved, changes requested, finishing, or kept for later; none while the plan simply awaits a decision. */
	const stateLine = $derived.by(() => {
		if (!plan) {
			return undefined;
		}
		if (decided) {
			return { text: planApprovedLine(plan.shape, status, openBlockers), tone: 'success' } as const;
		}
		if (planRevisionAwaited(planning, plan.revision)) {
			return { text: PLAN_REVISION_AWAITED_TEXT, tone: 'neutral' } as const;
		}
		if (planFinishing(planning, plan.revision)) {
			return { text: PLAN_FINISHING_TEXT, tone: 'neutral' } as const;
		}
		return plan.keptAt !== null ? ({ text: PLAN_KEPT_TEXT, tone: 'neutral' } as const) : undefined;
	});
</script>

{#if plan}
	<section class="surface" aria-labelledby="plan-heading">
		<div class="heading">
			<h3 id="plan-heading">Plan</h3>
			<span class="chip">revision {plan.revision} · {plan.shape === 'CHILDREN' ? 'subtasks' : 'one task'}</span>
		</div>
		<!-- A new revision starts with its choices closed, as its picks start from its own. -->
		{#key plan.revision}
		<PlanRevisionView
			{plan}
			{coreChoices}
			{memoryChoices}
			{project}
			{inherited}
			{picks}
			disabled={archived}
			onpick={decided || !onpick ? undefined : (p) => onpick?.(p)}
		/>
		{/key}
		{#if stateLine}
			<p class="line {stateLine.tone}" role="status">{stateLine.text}</p>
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
	h3 {
		margin: 0 0 var(--space-2);
	}
	.line {
		margin: var(--space-3) 0 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.success {
		color: var(--color-success);
		background: var(--color-success-bg);
	}
	.neutral {
		color: var(--color-neutral);
		background: var(--color-neutral-bg);
	}
</style>
