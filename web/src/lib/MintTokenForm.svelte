<script lang="ts">
	// Mints an API token and shows it once: Gordon stores only its digest,
	// so once dismissed it cannot be shown again.
	import { untrack } from 'svelte';
	import { refusedForSure } from './api';
	import { daysProblem, mintFailure, nameProblem, type MintedToken } from './apitokens';
	import TokenQr from './TokenQr.svelte';

	interface Props {
		defaultDays: number;
		maxDays: number;
		mint: (name: string, days: number) => Promise<MintedToken>;
		/** Called with each token minted, for the list. */
		onminted: (minted: MintedToken) => void;
		/** Called when a mint failed in a way that may have stored it: the
		 * list is read again, so the token shows if it was. */
		onuncertain: () => void;
	}

	let { defaultDays, maxDays, mint, onminted, onuncertain }: Props = $props();

	const uid = $props.id();
	let name = $state('');
	let days = $state<number | null>(untrack(() => defaultDays));
	let errors = $state<{ name?: string; days?: string }>({});
	let error = $state<string | undefined>();
	let busy = $state(false);
	/** The token just minted, until dismissed. */
	let shown = $state<MintedToken | undefined>();
	let copied = $state(false);

	/** Mints unless one is in flight or a minted token is still shown:
	 * minting again would hide that token for good. The fields are
	 * disabled while busy, so the reset on success clears what was sent. */
	async function submit() {
		if (busy || shown) {
			return;
		}
		error = undefined;
		const n = nameProblem(name);
		const d = daysProblem(days, maxDays);
		errors = { ...(n ? { name: n } : {}), ...(d ? { days: d } : {}) };
		if (n || d) {
			return;
		}
		busy = true;
		try {
			const minted = await mint(name, days!);
			shown = minted;
			copied = false;
			name = '';
			days = defaultDays;
			onminted(minted);
		} catch (e) {
			error = mintFailure(e, name.trim());
			if (!refusedForSure(e)) {
				onuncertain();
			}
		} finally {
			busy = false;
		}
	}

	async function copy() {
		if (!shown) {
			return;
		}
		try {
			await navigator.clipboard.writeText(shown.secret);
			copied = true;
		} catch {
			error = 'Could not copy: select the token and copy it by hand.';
		}
	}
</script>

{#if shown}
	<div class="shown" role="group" aria-labelledby={`${uid}-shown`}>
		<p id={`${uid}-shown`}>
			<strong>{shown.token.name}</strong>: copy this token now. It is shown only this once; Gordon keeps only its digest.
		</p>
		<input
			class="secret"
			type="text"
			readonly
			aria-label={`Token for ${shown.token.name}`}
			value={shown.secret}
			onfocus={(e) => e.currentTarget.select()}
		/>
		<p class="muted">Or scan it with the iOS app:</p>
		<TokenQr secret={shown.secret} name={shown.token.name} />
		<div class="buttons">
			<button type="button" onclick={copy}>Copy</button>
			<button type="button" class="primary" onclick={() => (shown = undefined)}>I have copied it</button>
			{#if copied}
				<span class="chip success" role="status">copied</span>
			{/if}
		</div>
	</div>
{/if}
<form
	class="mint"
	aria-label="Mint a token"
	novalidate
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	<div class="field">
		<label for={`${uid}-name`}>Name</label>
		<input
			id={`${uid}-name`}
			type="text"
			autocomplete="off"
			placeholder="laptop, phone, tui"
			disabled={busy}
			bind:value={name}
			aria-invalid={errors.name ? 'true' : undefined}
			aria-describedby={errors.name ? `${uid}-name-error` : undefined}
		/>
		{#if errors.name}
			<p class="field-error" id={`${uid}-name-error`} role="alert">{errors.name}</p>
		{/if}
	</div>
	<div class="field days">
		<label for={`${uid}-days`}>Expires after (days)</label>
		<input
			id={`${uid}-days`}
			type="number"
			inputmode="numeric"
			min="1"
			max={maxDays}
			step="1"
			disabled={busy}
			bind:value={days}
			aria-invalid={errors.days ? 'true' : undefined}
			aria-describedby={errors.days ? `${uid}-days-error` : `${uid}-days-hint`}
		/>
		{#if errors.days}
			<p class="field-error" id={`${uid}-days-error`} role="alert">{errors.days}</p>
		{:else}
			<p class="muted" id={`${uid}-days-hint`}>At most {maxDays}.</p>
		{/if}
	</div>
	<button type="submit" class="primary" disabled={busy || shown !== undefined}>Mint token</button>
	{#if shown}
		<p class="muted held">Copy the token above and dismiss it before minting another.</p>
	{/if}
</form>
{#if error}
	<p class="error" role="alert">{error}</p>
{/if}

<style>
	.mint {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-2) var(--space-3);
	}
	.mint > button {
		margin-top: calc(var(--font-size-sm) * 1.5 + var(--space-1));
	}
	.field {
		display: flex;
		flex: 1;
		flex-direction: column;
		gap: var(--space-1);
		min-width: min(100%, 10rem);
	}
	.days {
		flex: 0 1 9rem;
	}
	label {
		font-size: var(--font-size-sm);
		font-weight: 600;
	}
	[aria-invalid='true'] {
		border-color: var(--color-danger);
	}
	.shown {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	.held {
		flex-basis: 100%;
	}
	.secret {
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
	}
	.buttons {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	p {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.field-error,
	.error {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
	}
</style>
