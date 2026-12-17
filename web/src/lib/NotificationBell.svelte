<script lang="ts">
	import { onMount } from 'svelte';
	import { age, REFRESH_MS, taskHref } from './inbox';
	import {
		arrivedAfter,
		bellLabel,
		kindLabel,
		latestId,
		unreadOf,
		unreadPastList,
		type Notification,
		type AlertPermission,
		type Alerts,
		type Notifications,
		type NotificationsApi
	} from './notifications';
	import NotificationToasts from './NotificationToasts.svelte';
	import PushToggle from './PushToggle.svelte';
	import type { PushApi, PushDevice } from './webpush';
	import { poll } from './poll';
	import { addToasts, dropToast } from './toasts';

	interface Props {
		api: NotificationsApi;
		alerts: Alerts;
		/** The task whose page is open: its unread notifications are read. */
		currentTask?: string | null;
		now: () => number;
		/** Opens a page (a desktop alert's click). */
		go: (href: string) => void;
		refreshMs?: number;
		/** How long a toast stays (toasts.ts's TOAST_MS by default). */
		toastMs?: number;
		/** Web Push to this device: Gordon's side and the browser's; the
		 * panel offers no push without them. */
		push?: { api: PushApi; device: PushDevice };
	}

	let { api, alerts, currentTask = null, now, go, refreshMs = REFRESH_MS, toastMs, push }: Props = $props();

	let notes = $state<Notifications | undefined>();
	/** The last read failed; cleared by the next read that answers. */
	let readFailed = $state(false);
	/** The last mark failed; cleared by the next mark that answers. */
	let markFailed = $state(false);
	let open = $state(false);
	let permission = $state<AlertPermission>('unsupported');
	/** The notifications that arrived while this tab was open, on screen. */
	let toasts = $state<Notification[]>([]);
	/** The bell's bottom edge in the viewport when toasts last arrived
	 * (0 once scrolled out of view): the stack starts below it. */
	let toastsTop = $state(0);
	let bell: HTMLElement | undefined;
	/** The highest id this tab has read: only later ones toast or
	 * alert. None before the first read, which does neither. */
	let seen: number | undefined;
	/** The read in flight, if any, and whether one asked to read again
	 * after it (a mark's, which a read started before it cannot see). */
	let reading: Promise<void> | undefined;
	let again = false;
	/** The marks, one after another: a mark asked while one is in flight
	 * waits for it, never dropped. */
	let marks: Promise<void> = Promise.resolve();

	/** Reads the list; a poll joins a read in flight, while fresh (after
	 * a mark) reads once more after it. */
	function refresh(fresh = false): Promise<void> {
		if (reading) {
			again ||= fresh;
			return reading;
		}
		reading = readUntilFresh().finally(() => (reading = undefined));
		return reading;
	}

	async function readUntilFresh() {
		do {
			again = false;
			await readOnce();
		} while (again);
	}

	async function readOnce() {
		let next: Notifications;
		try {
			next = await api.load();
		} catch {
			readFailed = true;
			return;
		}
		const arrived = seen !== undefined ? arrivedAfter(next.items, seen) : [];
		seen = Math.max(seen ?? 0, latestId(next.items));
		notes = next;
		readFailed = false;
		if (arrived.length > 0) {
			toastsTop = Math.max(0, bell?.getBoundingClientRect().bottom ?? 0);
		}
		toasts = addToasts(toasts, arrived, currentTask);
		if (alerts.permission() === 'granted') {
			arrived.forEach(showAlert);
		}
	}

	function showAlert(n: Notification) {
		try {
			alerts.show(n, () => go(taskHref({ id: n.task })));
		} catch {
			// A browser that refuses the alert (Chrome on Android throws
			// even when granted): the bell still counts it.
		}
	}

	/** Marks read up to the latest listed, only task's when given, after
	 * the marks before it, then reads again. */
	function markRead(task?: string): Promise<void> {
		marks = marks.then(() => sendMark(task));
		return marks;
	}

	async function sendMark(task?: string) {
		if (!notes) {
			return;
		}
		try {
			await api.markRead(String(latestId(notes.items)), task);
			markFailed = false;
		} catch {
			markFailed = true;
		}
		await refresh(true);
	}

	/** The open task's last mark, as task/latest id: a task is marked
	 * once per list, so a mark that failed or left it unread is not
	 * repeated until a newer notification arrives. */
	let markedFor = '';

	$effect(() => {
		if (currentTask === null || !notes) {
			return;
		}
		// An unread past the list's end may be the open task's: mark it too.
		if (!unreadOf(notes.items, currentTask) && !unreadPastList(notes)) {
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

<div class="bell" bind:this={bell}>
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
			{#if readFailed}
				<p class="chip warning">notifications not read</p>
			{/if}
			{#if markFailed}
				<p class="chip warning">notifications not marked read</p>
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
				<p class="meta">No unread notifications.</p>
			{/if}
			{#if permission === 'default'}
				<button type="button" onclick={enableAlerts}>Enable desktop alerts</button>
			{:else if permission === 'denied'}
				<p class="meta">Desktop alerts are blocked in this browser.</p>
			{/if}
			{#if push}
				<PushToggle api={push.api} device={push.device} />
			{/if}
		</section>
	{/if}
</div>

<NotificationToasts {toasts} dismiss={(id) => (toasts = dropToast(toasts, id))} visibleMs={toastMs} top={toastsTop} />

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
