<script lang="ts">
	import { onMount } from 'svelte';
	import { REFRESH_MS } from './inbox';
	import { accountSummary, type AccountLimit } from './limits';

	interface Props {
		/** Reads the accounts' limits (loadLimits bound to fetch). */
		load: () => Promise<AccountLimit[]>;
		refreshMs?: number;
	}

	let { load, refreshMs = REFRESH_MS }: Props = $props();

	let accounts = $state<AccountLimit[] | undefined>();
	let failed = $state(false);
	let loading = false;

	const TONES = { UNKNOWN: '', CLEAR: 'success', LIMITED: 'danger', INACTIVE: 'warning' } as const;

	/** Reads the limits unless a read is under way; a failed read keeps
	 * the last answer and marks it stale. */
	async function refresh() {
		if (loading) {
			return;
		}
		loading = true;
		try {
			accounts = await load();
			failed = false;
		} catch {
			failed = true;
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		refresh();
		const timer = setInterval(() => {
			if (document.visibilityState !== 'hidden') {
				refresh();
			}
		}, refreshMs);
		return () => clearInterval(timer);
	});
</script>

<ul class="limits" aria-label="Account limits">
	{#each accounts ?? [] as a (a.credential)}
		<li class="chip {TONES[a.state]}">{accountSummary(a)}</li>
	{/each}
	{#if failed}
		<li class="chip warning">limits not read</li>
	{/if}
</ul>

<style>
	.limits {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
		list-style: none;
		margin: 0;
		padding: 0;
	}
</style>
