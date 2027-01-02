<script lang="ts">
	// One revision of a task's plan, as its plan tab reads it: the title,
	// outcome, scope, brief, acceptance criteria, exclusions, assumptions,
	// open questions, its shape (one task, or its subtasks with their order
	// and blockers: PlanChildren), and for a one-task plan what it runs
	// with, resolved (never the bare word "Default"). While the revision can
	// be approved (onpick given), "✎ change before approving" opens the
	// agent, effort, cores and memory selects (PlanChoicesPicker), whose
	// picks go with the approval; otherwise the choices only read.
	import Markdown from '../run/conversation/Markdown.svelte';
	import { parseMarkdown } from '../run/lib/markdown';
	import PlanChildren from './PlanChildren.svelte';
	import PlanChoicesPicker from './PlanChoicesPicker.svelte';
	import type { NewTaskProject } from './newtask';
	import { resolveChoices, type PlanChoices, type PlanRevision } from './plan';
	import { inheritedChoices, NO_PICKS, pickedAgent, pickedChoices } from './planpicks';
	import type { CoreChoice, MemoryChoice } from './thread';

	interface Props {
		plan: PlanRevision;
		coreChoices: CoreChoice[];
		memoryChoices: MemoryChoice[];
		project?: NewTaskProject;
		/** The task's own choices, which a one-task plan takes where the revision names none. */
		inherited?: PlanChoices;
		/** The owner's picks over the revision's choices. */
		picks?: PlanChoices;
		/** Whether the picks cannot change now (a command on its way). */
		disabled?: boolean;
		/** Records the owner's picks; without it the choices only read. */
		onpick?: (picks: PlanChoices) => void;
	}

	let { plan, coreChoices, memoryChoices, project, inherited = NO_PICKS, picks = NO_PICKS, disabled = false, onpick }: Props =
		$props();

	/** Whether the choices' selects are open. */
	let editing = $state(false);

	const brief = $derived(parseMarkdown(plan.brief));
	const base = $derived(plan.shape === 'TASK' && plan.task ? inheritedChoices(plan.task, inherited) : undefined);
	const runsWith = $derived(
		base
			? resolveChoices(
					{ ...pickedChoices(base, picks), agent: pickedAgent(base, picks, project) || null },
					project,
					coreChoices,
					memoryChoices
				)
			: undefined
	);
</script>

{#snippet list(heading: string, items: string[])}
	{#if items.length > 0}
		<h5>{heading}</h5>
		<ul>
			{#each items as item, i (i)}<li>{item}</li>{/each}
		</ul>
	{/if}
{/snippet}

<h4 class="title">{plan.title}</h4>
{#if plan.outcome.trim() !== ''}
	<h5>Outcome</h5>
	<p>{plan.outcome}</p>
{/if}
{#if plan.scope.trim() !== ''}
	<h5>Scope</h5>
	<p>{plan.scope}</p>
{/if}
<div class="brief"><Markdown blocks={brief} /></div>
{@render list('Acceptance criteria', plan.acceptanceCriteria)}
{@render list('Exclusions', plan.exclusions)}
{@render list('Assumptions', plan.assumptions)}
{@render list('Open questions', plan.openQuestions)}
<h5>Shape</h5>
{#if plan.shape === 'CHILDREN'}
	<PlanChildren children={plan.children} {coreChoices} {memoryChoices} {project} />
{:else}
	<p>One task: the task itself runs the plan.</p>
{/if}
{#if base && runsWith}
	<h5>Runs with</h5>
	<p class="runs-with">
		<span>{runsWith.agent}</span> · <span>{runsWith.effort}</span> · <span>{runsWith.cores}</span> ·
		<span>{runsWith.memory}</span>
		{#if onpick && !editing}
			<button type="button" {disabled} onclick={() => (editing = true)}>✎ change before approving</button>
		{/if}
	</p>
	{#if onpick && editing}
		<div class="choices">
			<PlanChoicesPicker choices={base} {picks} {project} {coreChoices} {memoryChoices} {disabled} onpick={(p) => onpick?.(p)} />
		</div>
	{/if}
{/if}

<style>
	h4,
	h5 {
		margin: 0 0 var(--space-2);
	}
	p {
		margin: 0 0 var(--space-3);
	}
	.title {
		font-size: var(--font-size-lg);
	}
	.brief {
		overflow-wrap: anywhere;
	}
	.runs-with {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1);
	}
	.runs-with button {
		margin-left: var(--space-2);
	}
	.choices {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
</style>
