<script lang="ts">
	// A project's chat and planning agents in its settings form: each the
	// agent of one of its ask Sessions, or the global setting. A change
	// bubbles to the form, which saves it.
	import {
		answeringSession,
		inheritLabel,
		sessionAgentLabel,
		sessionAgentNames,
		type AgentDefaults,
		type AskSessionChoice
	} from './agentdefaults';
	import type { SettingsField } from './settings';

	interface Props {
		/** The project's ask Sessions, the ask Session first. */
		sessions: AskSessionChoice[];
		/** The global default agents, which a null follows. */
		global: AgentDefaults;
		chatAgent: string | null;
		planAgent: string | null;
		errors: Partial<Record<SettingsField, string>>;
	}

	let { sessions, global, chatAgent = $bindable(), planAgent = $bindable(), errors }: Props = $props();

	const uid = $props.id();
	const chat = $derived(answeringSession([chatAgent, global.chat], sessions));
	const plan = $derived(answeringSession([planAgent, global.plan], sessions));
</script>

{#if sessions.length === 0}
	<p class="muted">No chat lane here: no Session answers asks or plans.</p>
{:else}
	<div class="row">
		<div class="field">
			<label for={`${uid}-chat`}>Chat agent</label>
			<select
				id={`${uid}-chat`}
				bind:value={chatAgent}
				aria-invalid={errors.chatAgent ? 'true' : undefined}
				aria-describedby={errors.chatAgent ? `${uid}-chat-error` : `${uid}-hint`}
			>
				<option value={null}>{inheritLabel(global.chat, sessions)}</option>
				{#each sessionAgentNames(chatAgent, sessions) as name (name)}
					<option value={name}>{sessionAgentLabel(name, sessions)}</option>
				{/each}
			</select>
			{#if errors.chatAgent}
				<p class="field-error" id={`${uid}-chat-error`} role="alert">{errors.chatAgent}</p>
			{/if}
		</div>
		<div class="field">
			<label for={`${uid}-plan`}>Planning agent</label>
			<select
				id={`${uid}-plan`}
				bind:value={planAgent}
				aria-invalid={errors.planAgent ? 'true' : undefined}
				aria-describedby={errors.planAgent ? `${uid}-plan-error` : `${uid}-hint`}
			>
				<option value={null}>{inheritLabel(global.plan, sessions)}</option>
				{#each sessionAgentNames(planAgent, sessions) as name (name)}
					<option value={name}>{sessionAgentLabel(name, sessions)}</option>
				{/each}
			</select>
			{#if errors.planAgent}
				<p class="field-error" id={`${uid}-plan-error`} role="alert">{errors.planAgent}</p>
			{/if}
		</div>
	</div>
	<p class="muted" id={`${uid}-hint`}>
		Asks and the project chat go to {chat?.session} ({chat?.agent}), Plan Now and ask-first to {plan?.session}
		({plan?.agent}). Only the project's Sessions can answer: another agent needs a Session in the routing configuration.
	</p>
{/if}

<style>
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-4);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.field > label {
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	[aria-invalid='true'] {
		border-color: var(--color-danger);
	}
	.muted,
	.field-error {
		margin: 0;
		font-size: var(--font-size-sm);
	}
	.muted {
		color: var(--color-muted);
	}
	.field-error {
		color: var(--color-danger);
	}
</style>
