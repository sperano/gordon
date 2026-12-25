<script lang="ts">
	// The inbox's chats with answers the owner has not read: each links its
	// chat's page, which marks them read. Shown only while there is one.
	import { formatTime } from '../run/lib/format';
	import { unreadChatHref, unreadLabel, type UnreadChat } from './chatreads';
	import { age } from './inbox';

	interface Props {
		chats: UnreadChat[];
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
	}

	let { chats, now }: Props = $props();

	const HEADING = 'Unread chat answers';
</script>

{#if chats.length > 0}
	<section class="surface section" aria-label={HEADING}>
		<h2>
			{HEADING}
			<span class="count">{chats.length}</span>
		</h2>
		<ul>
			{#each chats as chat (chat.task)}
				<li>
					<a class="title" href={unreadChatHref(chat)} data-row-link>{chat.title}</a>
					<span class="meta">
						<span class="chip info">{unreadLabel(chat.unread)}</span>
						<time datetime={chat.lastReplyAt} title={formatTime(chat.lastReplyAt)}>{age(chat.lastReplyAt, now)}</time>
					</span>
				</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	.section {
		border-left-width: var(--space-1);
		border-left-color: var(--color-info);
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
		color: var(--color-info);
		background: var(--color-info-bg);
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
		justify-content: space-between;
		gap: var(--space-1) var(--space-4);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	li:first-child {
		border-top: none;
	}
	.title {
		font-weight: 600;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-1);
	}
	time {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
