<script lang="ts">
	import { accountLabel, needingYou, remedy, resetLabel, windowLabel, type AccountLimit } from './limits';

	interface Props {
		accounts: AccountLimit[];
	}

	let { accounts }: Props = $props();

	const limited = $derived(needingYou(accounts));
</script>

{#if limited.length > 0}
	<section class="surface section" aria-label="Limited accounts">
		<h2>Limited accounts <span class="count">{limited.length}</span></h2>
		<ul>
			{#each limited as account (account.credential)}
				<li>
					<span class="name">{accountLabel(account)}</span>
					<span class="windows">
						{#each account.windows.filter((w) => w.active) as w (w.type + w.stoppedAt)}
							<span class="chip danger">{windowLabel(w.type)} until {resetLabel(w)}</span>
						{/each}
					</span>
					<p class="remedy">{remedy(account)}</p>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	.section {
		border-left-width: var(--space-1);
		border-left-color: var(--color-danger);
	}
	h2 {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		margin: 0 0 var(--space-3);
	}
	.count {
		border-radius: var(--radius-pill);
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	li {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	li:first-child {
		border-top: none;
	}
	.name {
		font-weight: 600;
	}
	.windows {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
	}
	.remedy {
		flex-basis: 100%;
		margin: 0;
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
