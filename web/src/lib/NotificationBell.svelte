<script lang="ts">
	import { onMount } from 'svelte';
	import { age, REFRESH_MS, taskHref } from './inbox';
	import {
		arrivedAfter,
		bellLabel,
		kindLabel,
		latestId,
		unreadOf,
		type AlertPermission,
		type Alerts,
		type Notifications,
		type NotificationsApi
	} from './notifications';
	import { poll } from './poll';

	interface Props {
		api: NotificationsApi;
		alerts: Alerts;
		/** The task whose page is open: its unread notifications are read. */
		currentTask?: string | null;
		now: () => number;
		/** Opens a page (a desktop alert's click). */
		go: (href: string) => void;
		refreshMs?: number;
	}

	let { api, alerts, currentTask = null, now, go, refreshMs = REFRESH_MS }: Props = $props();

	let notes = $state<Notifications | undefined>();
	let failed = $state(false);
	let open = $state(false);
	let permission = $state<AlertPermission>('unsupported');
	/** The highest id this tab has read: only later ones alert. None
	 * before the first read, which alerts nothing. */
	let seen: number | undefined;
	let loading = false;
	let marking = false;

	async function refresh() {
		if (loading) {
			return;
		}
		loading = true;
		try {
			const next = await api.load();
			if (seen !== undefined && alerts.permission() === 'granted') {
				for (const n of arrivedAfter(next.items, seen)) {
					alerts.show(n, () => go(taskHref({ id: n.task })));
				}
			}
			seen = Math.max(seen ?? 0, latestId(next.items));
			notes = next;
			failed = false;
		} catch {
			failed = true;
		} finally {
			loading = false;
		}
	}

	/** Marks read up to the latest listed, only task's when given, then reads again. */
	async function markRead(task?: string) {
		if (marking || !notes) {
			return;
		}
		marking = true;
		try {
			await api.markRead(String(latestId(notes.items)), task);
		} catch {
			failed = true;
		} finally {
			marking = false;
		}
		await refresh();
	}

	/** The open task's last mark, as task/latest id: a task is marked
	 * once per list, so a mark that failed or left it unread is not
	 * repeated until a newer notification arrives. */
	let markedFor = '';

	$effect(() => {
		if (currentTask === null || !notes || !unreadOf(notes.items, currentTask)) {
			return;
		}
		const key = `${currentTask}/${latestId(notes.items)}`;
		if (key !== markedFor) {
			markedFor = key;
			markRead(currentTask);
		}
	});

	async function enableAlerts() {
		permission = await alerts.request();
	}

	function keydown(e: KeyboardEvent) {
		if (open && e.key === 'Escape') {
			open = false;
		}
	}

	onMount(() => {
		permission = alerts.permission();
		return poll(refresh, refreshMs);
	});
</script>

<svelte:window onkeydown={keydown} />

<div class="bell">
	<button
		type="button"
		aria-label={bellLabel(notes?.unread ?? 0)}
		aria-expanded={open}
		aria-controls="notifications-panel"
		onclick={() => (open = !open)}
	>
		<span aria-hidden="true">🔔</span>
		{#if notes && notes.unread > 0}
			<span class="chip attention count" aria-hidden="true">{notes.unread}</span>
		{/if}
	</button>
	{#if open}
		<section id="notifications-panel" class="surface panel" aria-label="Notifications">
			<div class="head">
				<h2>Notifications</h2>
				{#if notes && notes.unread > 0}
					<button type="button" onclick={() => markRead()}>Mark all read</button>
				{/if}
			</div>
			{#if failed}
				<p class="chip warning">notifications not read</p>
			{/if}
			{#if notes && notes.items.length > 0}
				<ul>
					{#each notes.items as n (n.id)}
						<li class:unread={n.readAt === null}>
							<a href={taskHref({ id: n.task })}>{n.title}</a>
							<span class="meta">{kindLabel(n.kind)} · {n.project} · {age(n.at, now())}</span>
						</li>
					{/each}
				</ul>
			{:else if notes}
				<p class="meta">Nothing yet.</p>
			{/if}
			{#if permission === 'default'}
				<button type="button" onclick={enableAlerts}>Enable desktop alerts</button>
			{:else if permission === 'denied'}
				<p class="meta">Desktop alerts are blocked in this browser.</p>
			{/if}
		</section>
	{/if}
</div>

<style>
	.bell {
		position: relative;
	}
	.count {
		margin-left: var(--space-1);
	}
	.panel {
		position: absolute;
		right: 0;
		z-index: 10;
		width: var(--page-narrow);
		max-width: 90vw;
		max-height: 70vh;
		overflow-y: auto;
		margin-top: var(--space-1);
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	h2 {
		margin: 0;
		font-size: var(--font-size-md);
	}
	ul {
		list-style: none;
		margin: var(--space-2) 0;
		padding: 0;
	}
	li {
		display: flex;
		flex-direction: column;
		padding: var(--space-1) 0;
		border-bottom: 1px solid var(--color-border);
	}
	li.unread a {
		font-weight: 700;
	}
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
