<script lang="ts">
	import { onMount } from 'svelte';
	import InboxSection from './InboxSection.svelte';
	import LimitedAccounts from './LimitedAccounts.svelte';
	import UnreadChats from './UnreadChats.svelte';
	import { inboxTitle, REFRESH_MS, type Inbox } from './inbox';
	import { forget, navigate, remember, ROW_LINK } from './keynav';

	interface Props {
		/** Reads the inbox (loadInbox bound to fetch). */
		load: () => Promise<Inbox>;
		/** The clock the ages are measured against, read at each refresh. */
		now: () => number;
		refreshMs?: number;
	}

	let { load, now, refreshMs = REFRESH_MS }: Props = $props();

	let inbox = $state<Inbox | undefined>();
	let error = $state<string | undefined>();
	let readAt = $state(0);
	let loading = false;
	let container = $state<HTMLElement | undefined>();

	function keydown(e: KeyboardEvent) {
		if (container) {
			navigate(e, container, ROW_LINK);
		}
	}

	/** Keeps the place of a focused row a refresh removes. */
	function focusin(e: FocusEvent) {
		if (container) {
			remember(e, container, ROW_LINK);
		}
	}

	/** Lets go of that place once the focus leaves the rows by choice. */
	function focusout() {
		if (container) {
			forget(container);
		}
	}

	/** Reads the inbox unless a read is under way; a failed read keeps the
	 * last answer on screen under the error. */
	async function refresh() {
		if (loading) {
			return;
		}
		loading = true;
		try {
			inbox = await load();
			error = undefined;
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
		} finally {
			readAt = now();
			loading = false;
		}
	}

	$effect(() => {
		document.title = inboxTitle(inbox);
	});

	onMount(() => {
		refresh();
		// A hidden tab skips its reads and catches up when shown again.
		const timer = setInterval(() => {
			if (document.visibilityState !== 'hidden') {
				refresh();
			}
		}, refreshMs);
		const onVisible = () => {
			if (document.visibilityState === 'visible') {
				refresh();
			}
		};
		document.addEventListener('visibilitychange', onVisible);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', onVisible);
			document.title = inboxTitle(undefined);
		};
	});
</script>

<svelte:window onkeydown={keydown} />

<div class="inbox" bind:this={container} onfocusin={focusin} onfocusout={focusout}>
	{#if error}
		<p class="error" role="alert">Could not read the inbox: {error}</p>
	{/if}
	{#if inbox}
		<LimitedAccounts accounts={inbox.accounts} />
		<InboxSection
			heading="Waiting on you"
			tone="waiting-on-you"
			tasks={inbox.waitingOnYou}
			empty="Nothing is waiting on you."
			now={readAt}
		/>
		<UnreadChats chats={inbox.unreadChats} now={readAt} />
		<InboxSection
			heading="Waiting for approval"
			tone="needs-approval"
			tasks={inbox.awaitingApproval}
			empty="No subtask waits for your approval."
			now={readAt}
		/>
		<InboxSection
			heading="Ready to merge"
			tone="ready-to-merge"
			tasks={inbox.readyToMerge}
			empty="No pull request is ready to merge."
			now={readAt}
		/>
		<InboxSection
			heading="In review"
			tone="review"
			tasks={inbox.review}
			empty="No pull request waits for your review."
			now={readAt}
		/>
		<p class="hint"><kbd>↑</kbd> <kbd>↓</kbd> or <kbd>j</kbd> <kbd>k</kbd> move between tasks, <kbd>Enter</kbd> opens one.</p>
	{:else if !error}
		<p class="loading">Reading the inbox…</p>
	{/if}
</div>

<style>
	.inbox {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
		max-width: var(--page-narrow);
	}
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
	.loading,
	.hint {
		color: var(--color-muted);
	}
	.hint {
		margin: 0;
		font-size: var(--font-size-sm);
	}
</style>
