<script lang="ts">
	// The settings page's global chat section: one select of the Session
	// templates the routing configuration offers, which chooses the model
	// the global chat runs. Switching replaces the Session: the new one
	// starts without the old one's conversation, the thread stays.
	import { onMount } from 'svelte';
	import { failure } from './newtask';
	import { templateLabel, type GlobalChatApi, type GlobalChatSession } from './globalchat';

	let { api }: { api: GlobalChatApi } = $props();

	const uid = $props.id();
	/** Undefined before the read; null when the Session is deployed with Kelos. */
	let session = $state<GlobalChatSession | null | undefined>();
	let picked = $state('');
	let saving = $state(false);
	let error = $state<string | undefined>();

	function show(s: GlobalChatSession | null) {
		session = s;
		picked = s?.chosen.name ?? '';
	}

	async function read() {
		error = undefined;
		try {
			show((await api.load()).session);
		} catch (e) {
			error = `Could not read the global chat: ${failure(e)}`;
		}
	}

	async function save() {
		saving = true;
		error = undefined;
		try {
			show((await api.setTemplate(picked)).session);
		} catch (e) {
			error = `Could not switch the global chat: ${failure(e)}`;
		} finally {
			saving = false;
		}
	}

	onMount(() => void read());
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
			<p class="muted" role="status">Switching to {templateLabel(session.chosen)}: asks wait until it is ready.</p>
		{/if}
	{:else if session === null}
		<p class="muted">The global Session is deployed with Kelos: its model is not chosen here.</p>
	{:else if !error}
		<p class="muted">Reading the global chat…</p>
	{/if}
	{#if error}
		<p class="error" role="alert">{error}</p>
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
