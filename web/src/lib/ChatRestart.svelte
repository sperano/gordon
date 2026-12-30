<script lang="ts">
	// A chat header's Restart session button: asked to confirm, it sends
	// the restartChatSession command once, under one key. Gordon deletes
	// the Session's pod, which Kelos starts again; the chat's thread then
	// shows the restart's notice (or the command's refusal).
	import { failure } from './newtask';
	import type { Receipt } from './commands';

	interface Props {
		/** The chat's Session, which the confirmation names; null when the header does not know it. */
		session: string | null;
		/** Sends the restart under key. */
		restart: (key: string) => Promise<Receipt>;
		newKey: () => string;
	}

	let { session, restart, newKey }: Props = $props();

	type Phase = 'idle' | 'confirming' | 'sending' | 'sent';
	let phase = $state<Phase>('idle');
	let error = $state<string | undefined>();
	/**
	 * The key of the restart being sent: kept until a send succeeds, so a retry after a failed answer (one that may
	 * have been stored), even after a Cancel, is stored once.
	 */
	let key: string | undefined;

	const name = $derived(session === null ? "the chat's Session" : `Session ${session}`);

	async function send() {
		if (phase === 'sending') {
			return;
		}
		key ??= newKey();
		phase = 'sending';
		error = undefined;
		try {
			await restart(key);
			key = undefined;
			phase = 'sent';
		} catch (e) {
			error = `Could not restart ${name}: ${failure(e)}`;
			phase = 'confirming';
		}
	}

	function ask() {
		phase = 'confirming';
		error = undefined;
	}

	function keep() {
		phase = 'idle';
		error = undefined;
	}
</script>

<div class="restart">
	{#if phase === 'confirming' || phase === 'sending'}
		<div class="confirm" role="group" aria-label="Confirm the restart">
			<span>
				{#if session === null}Restart the chat's Session?{:else}Restart Session <code>{session}</code>?{/if}
				A turn under way is cut off; the conversation and the workspace are kept.
			</span>
			<button type="button" class="primary" disabled={phase === 'sending'} onclick={send}>
				{phase === 'sending' ? 'Restarting…' : 'Restart'}
			</button>
			<button type="button" disabled={phase === 'sending'} onclick={keep}>Cancel</button>
		</div>
	{:else}
		<button type="button" title="Delete the Session's pod: Kelos starts a new one" onclick={ask}>
			Restart session
		</button>
		{#if phase === 'sent'}
			<span class="sent" role="status">Restart sent: the thread says when it is done.</span>
		{/if}
	{/if}
	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
</div>

<style>
	.restart {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--font-size-sm);
	}
	.confirm,
	.error {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.confirm {
		background: var(--color-surface-sunken);
	}
	.sent {
		color: var(--color-muted);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
