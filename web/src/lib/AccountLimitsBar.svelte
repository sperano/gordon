<script lang="ts">
	import { onMount } from 'svelte';
	import { REFRESH_MS } from './inbox';
	import { githubSummary, githubTitle, githubTone } from './githubLimits';
	import { accountSummary, accountTitle, accountTone, type HeaderLimits } from './limits';

	interface Props {
		/** Reads the accounts' and GitHub's limits (loadLimits bound to fetch). */
		load: () => Promise<HeaderLimits>;
		refreshMs?: number;
	}

	let { load, refreshMs = REFRESH_MS }: Props = $props();

	let limits = $state<HeaderLimits | undefined>();
	let failed = $state(false);
	let loading = false;

	/** Reads the limits unless a read is under way; a failed read, or a
	 * failed GitHub read alone, keeps the last answer (of GitHub's budgets
	 * only, for the latter) and marks it stale. */
	async function refresh() {
		if (loading) {
			return;
		}
		loading = true;
		try {
			const next = await load();
			limits = { accounts: next.accounts, github: next.github ?? limits?.github ?? [] };
			failed = next.github === null;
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
	{#each limits?.accounts ?? [] as a (a.credential)}
		<li class="chip {accountTone(a)}" title={accountTitle(a)}>{accountSummary(a)}</li>
	{/each}
	{#each limits?.github ?? [] as g (g.resource)}
		<li class="chip {githubTone(g)}" title={githubTitle(g)}>{githubSummary(g)}</li>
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
