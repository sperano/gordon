<script lang="ts">
	// The owner's API tokens for native clients: minted, listed and revoked
	// here only (Gordon refuses these calls to a token). A revocation holds
	// at once, so it asks first.
	import { onMount } from 'svelte';
	import { formatTime } from '../run/lib/format';
	import { age } from './inbox';
	import MintTokenForm from './MintTokenForm.svelte';
	import { failure } from './newtask';
	import { dateOf, tokenState, type ApiToken, type ApiTokens, type TokensApi } from './apitokens';

	interface Props {
		api: TokensApi;
		now: () => number;
	}

	let { api, now }: Props = $props();

	const uid = $props.id();
	let section = $state<ApiTokens | undefined>();
	let error = $state<string | undefined>();
	let confirming = $state<ApiToken | undefined>();
	let revoking = $state(false);

	const STATE_CHIP = { active: 'success', expired: 'warning', revoked: 'danger' } as const;

	// The newest read issued: an older one's answer is dropped, since a
	// later read or a mint or revocation applied since supersedes it.
	let latest = 0;
	let reading = 0;

	async function read() {
		const mine = ++latest;
		reading++;
		error = undefined;
		try {
			const got = await api.load();
			if (mine === latest) {
				section = got;
			}
		} catch (e) {
			if (mine === latest) {
				error = `Could not read the tokens: ${failure(e)}`;
			}
		} finally {
			reading--;
		}
	}

	/** A mint or revocation was applied to the list: a read in flight was
	 * issued before it, so its answer is dropped and the list read again. */
	function changed() {
		if (reading > 0) {
			void read();
		}
	}

	function replace(token: ApiToken) {
		if (section) {
			section.tokens = section.tokens.map((t) => (t.id === token.id ? token : t));
			changed();
		}
	}

	function minted(token: ApiToken) {
		if (section) {
			section.tokens = [token, ...section.tokens];
			changed();
		}
	}

	async function revoke() {
		const token = confirming;
		if (!token || revoking) {
			return;
		}
		revoking = true;
		error = undefined;
		try {
			replace(await api.revoke(token.id));
			confirming = undefined;
		} catch (e) {
			error = `Could not revoke ${token.name}: ${failure(e)}`;
		} finally {
			revoking = false;
		}
	}

	onMount(() => void read());
</script>

<section class="surface tokens" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>API tokens</h2>
	<p class="muted">
		For native clients (the macOS app, the terminal client), sent as <code>Authorization: Bearer</code> to the token
		listener. A token acts as you on the API, but cannot list, mint or revoke tokens: that is done only here. Every
		token starts with <code>{section?.prefix ?? 'gordon_pat_'}</code>, so a leaked one can be searched for.
	</p>
	{#if error}
		<div class="error" role="alert">
			<p>{error}</p>
			{#if !section}
				<button type="button" onclick={read}>Try again</button>
			{/if}
		</div>
	{/if}
	{#if section}
		{#if section.enabled}
			<MintTokenForm
				defaultDays={section.defaultExpiryDays}
				maxDays={section.maxExpiryDays}
				mint={api.mint}
				onminted={(m) => minted(m.token)}
				onuncertain={() => void read()}
			/>
		{:else}
			<p class="off" role="note">{section.disabledReason}</p>
		{/if}
		{#if confirming}
			<div class="confirm" role="group" aria-label="Confirm">
				<span role="alert">Revoke {confirming.name}? Its next request is refused, and its open streams end.</span>
				<button type="button" class="primary" disabled={revoking} onclick={revoke}>Revoke</button>
				<button type="button" disabled={revoking} onclick={() => (confirming = undefined)}>Keep it</button>
			</div>
		{/if}
		{#if section.tokens.length > 0}
			<ul class="list" aria-label="Tokens">
				{#each section.tokens as t (t.id)}
					{@const state = tokenState(t, now())}
					<li>
						<div class="head">
							<strong>{t.name}</strong>
							<span class="chip {STATE_CHIP[state]}">{state}</span>
						</div>
						<p class="muted">
							Created <time datetime={t.createdAt} title={formatTime(t.createdAt)}>{age(t.createdAt, now())}</time>
							· last used
							{#if t.lastUsedAt}
								<time datetime={t.lastUsedAt} title={formatTime(t.lastUsedAt)}>{age(t.lastUsedAt, now())}</time>
							{:else}
								never
							{/if}
							{#if state === 'revoked' && t.revokedAt}
								· revoked <time datetime={t.revokedAt} title={formatTime(t.revokedAt)}>{age(t.revokedAt, now())}</time>
							{:else}
								· {state === 'expired' ? 'expired' : 'expires'}
								<time datetime={t.expiresAt} title={formatTime(t.expiresAt)}>{dateOf(t.expiresAt)}</time>
							{/if}
						</p>
						{#if state !== 'revoked'}
							<button type="button" aria-label={`Revoke ${t.name}`} onclick={() => (confirming = t)}>Revoke</button>
						{/if}
					</li>
				{/each}
			</ul>
		{:else}
			<p class="muted">No token yet.</p>
		{/if}
	{:else if !error}
		<p class="muted">Reading the tokens…</p>
	{/if}
</section>

<style>
	.tokens {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--page-wide);
		box-sizing: border-box;
		overflow-wrap: anywhere;
	}
	h2,
	p {
		margin: 0;
	}
	.muted,
	.off {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.list {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.list li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	.head {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-width: 8rem;
	}
	.list .muted {
		flex: 1;
		min-width: min(100%, 14rem);
	}
	.confirm,
	.error {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
	}
	.confirm {
		background: var(--color-surface-sunken);
	}
	.error {
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
