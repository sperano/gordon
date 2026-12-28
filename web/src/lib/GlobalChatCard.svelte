<script lang="ts">
	// The settings page's global chat section: one select of the Session
	// templates the routing configuration offers, which chooses the model
	// the global chat runs. Switching replaces the Session: the new one
	// starts without the old one's conversation, the thread stays.
	import { onMount } from 'svelte';
	import { failure } from './newtask';
	import { SWITCH_POLL_MS, templateLabel, type GlobalChat, type GlobalChatApi, type GlobalChatSession } from './globalchat';
	import { pollSwitch, SessionReads, SWITCH_POLL_LIMIT_MS } from './switchpoll';

	interface Props {
		api: GlobalChatApi;
		/** How often it reads the Session again while it is switching. */
		pollMs?: number;
		/** How long it reads a switch again at most. */
		pollLimitMs?: number;
	}

	let { api, pollMs = SWITCH_POLL_MS, pollLimitMs = SWITCH_POLL_LIMIT_MS }: Props = $props();

	const uid = $props.id();
	/** Undefined before the read; null when the Session is deployed with Kelos. */
	let session = $state<GlobalChatSession | null | undefined>();
	let picked = $state('');
	let saving = $state(false);
	/** Why the last read failed; the next answer clears it. */
	let readError = $state<string | undefined>();
	/** Why the last switch failed; only the next switch clears it, not a poll's answer. */
	let switchError = $state<string | undefined>();
	/** Of the answers, only a change of this restarts the switch poll, so a poll's answer does not reset its limit. */
	const switching = $derived(session?.switching === true);
	/** Counts the switches the owner started here: each one restarts the poll and its limit,
	 * even when the Session was already switching when it answered. */
	let switchesStarted = $state(0);

	/** Applies an answer; the owner's pick stays unless it was the choice the answer replaces. */
	function show(chat: GlobalChat) {
		const before = session?.chosen.name ?? '';
		session = chat.session;
		if (picked === before) {
			picked = chat.session?.chosen.name ?? '';
		}
		readError = undefined;
	}

	/** The reads of the Session: the first one, a switch's answer and the switch poll's. */
	const reads = new SessionReads(show, (e) => {
		readError = `Could not read the global chat: ${failure(e)}`;
	});

	async function save() {
		saving = true;
		switchError = undefined;
		await reads.run(
			async () => {
				const chat = await api.setTemplate(picked);
				switchesStarted++;
				return chat;
			},
			(e) => {
				switchError = `Could not switch the global chat: ${failure(e)}`;
			}
		);
		saving = false;
	}

	onMount(() => void reads.run(() => api.load()));

	// A switch ends without telling Settings: read the Session again until it does.
	$effect(() => {
		void switchesStarted;
		if (!switching) {
			return;
		}
		return pollSwitch(reads, () => api.load(), pollMs, pollLimitMs);
	});
</script>

<section class="surface global-chat" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Global chat</h2>
	{#if session}
		<form
			onsubmit={(e) => {
				e.preventDefault();
				void save();
			}}
		>
			<label for={`${uid}-template`}>Model</label>
			<select id={`${uid}-template`} bind:value={picked} disabled={saving}>
				{#each session.templates as t (t.name)}
					<option value={t.name}>{templateLabel(t)}</option>
				{/each}
			</select>
			<button type="submit" disabled={saving || picked === session.chosen.name}>Switch</button>
		</form>
		<p class="muted">Switching restarts the global Session and drops its conversation; the thread stays.</p>
		{#if session.switching}
			<p class="muted" role="status">Switching to {templateLabel(session.chosen)}: messages wait until it is ready.</p>
		{/if}
	{:else if session === null}
		<p class="muted">The global Session is deployed with Kelos: its model is not chosen here.</p>
	{:else if !readError}
		<p class="muted">Reading the global chat…</p>
	{/if}
	{#if switchError}
		<p class="error" role="alert">{switchError}</p>
	{/if}
	{#if readError}
		<p class="error" role="alert">{readError}</p>
	{/if}
</section>

<style>
	.global-chat {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--page-wide);
		box-sizing: border-box;
	}
	h2,
	p {
		margin: 0;
	}
	form {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
