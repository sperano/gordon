<script lang="ts">
	// The task page's stage stepper, under the title: Draft, Plan, Run,
	// Review, then Done or Won't do (stage.ts), and at its right the next
	// step's actions (stageactions.ts), with the stage's other commands in
	// More ▾. An action whose command asks first (Stop run) shows its
	// question inline before it is sent; a disabled one says why beside
	// the buttons. A reached Draft or Plan step is a button that opens it
	// to read (onstep); the other steps only show.
	import MenuButton, { type MenuItem } from './MenuButton.svelte';
	import { stepViewable, type Stage, type Step } from './stage';
	import type { StageAction, StageActions } from './stageactions';

	interface Props {
		steps: Step[];
		actions: StageActions;
		/** The actions whose command is on its way, by StageAction label: their buttons wait. */
		busy?: ReadonlySet<string>;
		onaction: (action: StageAction) => void;
		/** Opens a reached Draft or Plan step to read; without it no step is a button. */
		onstep?: (stage: Stage) => void;
	}

	let { steps, actions, busy = new Set(), onaction, onstep }: Props = $props();

	let confirming = $state<StageAction | undefined>();

	/** The same action among those offered now: the question stands only while its command is still offered. */
	function stillOffered(action: StageAction): boolean {
		return [...actions.main, ...actions.more].some(
			(a) => a.kind === action.kind && a.label === action.label && a.command?.command === action.command?.command
		);
	}

	$effect(() => {
		if (confirming && !stillOffered(confirming)) {
			confirming = undefined;
		}
	});

	const reasons = $derived([...new Set(actions.main.filter((a) => a.disabled).map((a) => a.disabled as string))]);

	function choose(action: StageAction) {
		if (action.disabled) {
			return;
		}
		if (action.command?.confirm) {
			confirming = action;
		} else {
			onaction(action);
		}
	}

	function confirm() {
		const action = confirming;
		confirming = undefined;
		if (action && stillOffered(action)) {
			onaction(action);
		}
	}

	const moreItems = $derived<MenuItem[]>(
		actions.more.map((a) => ({
			id: `${a.kind}:${a.command?.command ?? a.label}`,
			label: a.label,
			hint: a.hint,
			disabled: a.disabled ?? (busy.has(a.label) ? 'Sending…' : undefined),
			danger: a.danger,
			onselect: () => choose(a)
		}))
	);
</script>

<section class="stage" aria-label="Stage">
	<ol class="steps" aria-label="Stages">
		{#each steps as step (step.stage)}
			<li class="step {step.state} tone-{step.tone}" aria-current={step.state === 'current' ? 'step' : undefined}>
				{#if onstep && stepViewable(step)}
					<button type="button" class="open" title="Read it (read only)" onclick={() => onstep(step.stage)}>
						<span class="mark" aria-hidden="true"></span>
						<span class="label">{step.label}</span>
					</button>
				{:else}
					<span class="mark" aria-hidden="true"></span>
					<span class="label">{step.label}</span>
					{#if step.detail}<span class="detail">· {step.detail}</span>{/if}
					{#if step.state === 'skipped'}<span class="visually-hidden">(skipped)</span>{/if}
				{/if}
			</li>
		{/each}
	</ol>
	{#if actions.main.length > 0 || actions.more.length > 0}
		<div class="next" role="group" aria-label="Next step">
			{#each actions.main as action (action.kind + action.label)}
				{#if action.href}
					<a class="button-link" href={action.href} target="_blank" rel="noopener noreferrer" title={action.hint}
						>{action.label}</a
					>
				{:else}
					<button
						type="button"
						class:primary={action.primary}
						class:danger={action.danger}
						title={action.disabled ?? action.hint}
						disabled={!!action.disabled || busy.has(action.label)}
						onclick={() => choose(action)}>{action.label}</button
					>
				{/if}
			{/each}
			{#if actions.more.length > 0}
				<MenuButton label="More ▾" menuLabel="More" items={moreItems} />
			{/if}
		</div>
	{/if}
	{#if reasons.length > 0}
		<p class="reasons">{reasons.join(' ')}</p>
	{/if}
	{#if confirming}
		<div class="confirm" role="group" aria-label="Confirm">
			<span role="alert">{confirming.command?.confirm}</span>
			<button type="button" class="primary" onclick={confirm}>{confirming.label}</button>
			<button type="button" onclick={() => (confirming = undefined)}>Keep as is</button>
		</div>
	{/if}
</section>

<style>
	.stage {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--color-border);
		border-radius: var(--radius);
		background: var(--color-surface);
	}
	.steps {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.step {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		color: var(--color-muted);
	}
	.step + .step::before {
		content: '';
		width: 2.5rem;
		border-top: 1px solid var(--color-border);
		margin-right: var(--space-1);
	}
	.step.done + .step::before {
		border-top-color: var(--color-success);
	}
	.open {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: 0;
		border: none;
		background: none;
		color: inherit;
		font: inherit;
		cursor: pointer;
	}
	.open:hover .label,
	.open:focus-visible .label {
		color: var(--color-link);
		text-decoration: underline;
	}
	.mark {
		flex: none;
		width: 0.9rem;
		height: 0.9rem;
		border-radius: 50%;
		border: 2px solid var(--color-control-border);
	}
	.step.done .mark {
		background: var(--color-success);
		border-color: var(--color-success);
	}
	.step.skipped .mark {
		border-style: dashed;
	}
	.step.skipped .label {
		text-decoration: line-through;
	}
	.step.current {
		color: var(--color-fg);
		font-weight: 600;
	}
	.step.current .mark {
		background: var(--color-accent);
		border-color: var(--color-accent);
	}
	.step.current.tone-plan .mark {
		background: var(--color-warning);
		border-color: var(--color-warning);
	}
	.step.current.tone-running .mark {
		background: var(--color-running);
		border-color: var(--color-running);
	}
	.step.current.tone-success .mark {
		background: var(--color-success);
		border-color: var(--color-success);
	}
	.step.current.tone-closed .mark {
		background: var(--color-muted);
		border-color: var(--color-muted);
	}
	.detail {
		color: var(--color-muted);
		font-weight: 400;
		font-size: var(--font-size-sm);
	}
	.next {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.next button.danger {
		color: var(--color-danger);
		border-color: var(--color-danger);
	}
	.button-link {
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--color-control-border);
		border-radius: var(--radius-sm);
	}
	.reasons {
		flex-basis: 100%;
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
		text-align: right;
	}
	.confirm {
		flex-basis: 100%;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.confirm button {
		color: var(--color-fg);
	}
	.confirm button.primary {
		color: var(--color-on-accent);
	}
	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}
</style>
