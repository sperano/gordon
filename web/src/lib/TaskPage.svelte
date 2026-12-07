<script lang="ts">
	// The task thread page: the header, the transcript with each run's
	// output where it started (the live one streaming), the runs and the
	// tasks around it on the side, and under the thread the reply box and
	// the one-click commands. The task query reads it once; the task's event
	// stream keeps it current, and brings what became of what was sent.
	import { onMount } from 'svelte';
	import CommandRow from './CommandRow.svelte';
	import ReplyBox from './ReplyBox.svelte';
	import RunBlock from './RunBlock.svelte';
	import TaskHeader from './TaskHeader.svelte';
	import TaskSidebar from './TaskSidebar.svelte';
	import TaskTabs from './TaskTabs.svelte';
	import ThreadEntry from './ThreadEntry.svelte';
	import {
		progressOf,
		rowCommands,
		sentThroughGordon,
		type CommandsApi,
		type MessageMode,
		type Progress,
		type RowCommandSpec
	} from './commands';
	import { APP_TITLE } from './inbox';
	import { Outbox } from './outbox.svelte';
	import { openTaskStream, type OpenSource, type StreamStatus } from './taskstream';
	import { placeRuns, type RunEventPage, type Thread, type ThreadSide } from './thread';
	import { ThreadState, type Defer } from './threadstate.svelte';

	interface Props {
		id: string;
		/** Reads the thread (loadThread bound to fetch); null for no such task. */
		load: (id: string) => Promise<Thread | null>;
		/** Reads what surrounds the thread again (loadSide bound to fetch). */
		loadSide: (id: string) => Promise<ThreadSide | null>;
		/** Reads a page of a run's stored events (loadRunEvents bound to fetch). */
		loadEvents: (uid: string, after: number) => Promise<RunEventPage>;
		/** Opens the task's event stream (an EventSource by default). */
		openSource?: OpenSource;
		/** Delays the rendering of streamed run events (tests render at once). */
		defer?: Defer;
		/** Sends the reply box's messages and the commands; without it the page only reads. */
		commands?: CommandsApi;
		/** A fresh idempotency key for each message and command. */
		newKey?: () => string;
	}

	let { id, load, loadSide, loadEvents, openSource, defer, commands, newKey = () => crypto.randomUUID() }: Props = $props();

	/** The outbox slot of the reply box's messages; a command's is its name. */
	const MESSAGE_SLOT = 'message';
	const RETRACT_SLOT = 'retract:';
	const MODE_LABELS: Record<MessageMode, string> = { ASK: 'ask', DO: 'do' };
	// svelte-ignore state_referenced_locally
	const outbox = new Outbox(newKey);

	let page = $state<ThreadState | undefined>();
	let missing = $state(false);
	let error = $state<string | undefined>();
	let streamStatus = $state<StreamStatus>('connecting');
	let runErrors = $state<Record<string, string>>({});
	let closeStream: (() => void) | undefined;
	const loadingRuns = new Set<string>();
	let sideReading = false;
	let sideAgain = false;

	const items = $derived(
		page ? placeRuns(page.entries, [...page.runs.values()].map((v) => v.header)) : []
	);

	const tracked = $derived(page ? outbox.tracked(page.task.vikunjaId, page.entries) : []);
	// A message leaves the box's list once the transcript holds it: the thread shows it from there.
	const pendingMessages = $derived(tracked.filter((i) => i.slot === MESSAGE_SLOT && i.outcome.state === 'waiting'));
	const sentCommands = $derived(tracked.filter((i) => i.slot !== MESSAGE_SLOT));
	const busy = $derived(
		new Set(
			sentCommands
				.filter((i) => i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting'))
				.map((i) => i.slot)
		)
	);
	const applicable = $derived(page ? rowCommands(page.task.status, page.side.pullRequests) : []);
	const progress = $derived.by(() => {
		const entries = page?.entries ?? [];
		const out = new Map<string, Progress>();
		for (const e of entries) {
			const p = sentThroughGordon(e) ? progressOf(e, entries) : undefined;
			if (p) {
				out.set(e.id, p);
			}
		}
		return out;
	});

	function sendMessage(api: CommandsApi, mode: MessageMode, text: string) {
		void outbox.send(MESSAGE_SLOT, MODE_LABELS[mode], text, (key) => api.sendMessage(id, key, mode, text));
	}

	function sendCommand(api: CommandsApi, spec: RowCommandSpec) {
		void outbox.send(spec.command, spec.label, '', (key) => api.command(spec.command, id, key));
	}

	function retract(api: CommandsApi, messageId: string) {
		if (!busy.has(RETRACT_SLOT + messageId)) {
			void outbox.send(RETRACT_SLOT + messageId, 'Retract', '', (key) => api.retract(id, key, messageId));
		}
	}

	function message(e: unknown): string {
		return e instanceof Error ? e.message : String(e);
	}

	function connect(s: ThreadState) {
		closeStream?.();
		closeStream = openTaskStream(
			id,
			s.cursor(),
			{
				task: (task) => {
					const before = s.task.status;
					s.setTask(task);
					if (task.status !== before) {
						void refreshSide(s);
					}
				},
				entry: (entry) => {
					if (s.addEntry(entry)) {
						void refreshSide(s);
					}
				},
				run: (header) => s.setRunHeader(header),
				runEvent: (msg) => s.addRunEvent(msg),
				gone: () => (missing = true),
				status: (status) => (streamStatus = status)
			},
			openSource
		);
	}

	/** Reads what surrounds the thread again; a read asked for during one runs once after it. */
	async function refreshSide(s: ThreadState) {
		if (sideReading) {
			sideAgain = true;
			return;
		}
		sideReading = true;
		try {
			do {
				sideAgain = false;
				const side = await loadSide(id);
				if (side === null) {
					missing = true;
					return;
				}
				s.setSide(side);
			} while (sideAgain);
		} catch (e) {
			error = message(e);
		} finally {
			sideReading = false;
		}
	}

	/** Reads the stored events of an ended run the page does not hold, page by page. */
	async function readRun(uid: string) {
		const s = page;
		if (!s || !s.incomplete(uid) || loadingRuns.has(uid)) {
			return;
		}
		loadingRuns.add(uid);
		try {
			let page: RunEventPage;
			do {
				page = await loadEvents(uid, s.position(uid));
				s.addRunEvents(uid, page.events);
			} while (page.next !== null && page.events.length > 0);
			const { [uid]: _, ...rest } = runErrors;
			runErrors = rest;
		} catch (e) {
			runErrors = { ...runErrors, [uid]: message(e) };
		} finally {
			loadingRuns.delete(uid);
		}
	}

	onMount(() => {
		let stopped = false;
		load(id)
			.then((thread) => {
				if (stopped) {
					return;
				}
				if (thread === null) {
					missing = true;
					return;
				}
				const s = new ThreadState(thread, defer);
				page = s;
				connect(s);
			})
			.catch((e: unknown) => {
				error = message(e);
			});
		return () => {
			stopped = true;
			closeStream?.();
			document.title = APP_TITLE;
		};
	});

	$effect(() => {
		document.title = page ? `${page.task.title} · ${APP_TITLE}` : APP_TITLE;
	});
</script>

{#if missing}
	<section class="surface">
		<h2>No such task</h2>
		<p>Task {id} does not exist (or no longer does). <a href="/">Back to the inbox</a></p>
	</section>
{:else if page}
	<div class="page">
		<section class="surface thread">
			<TaskTabs {id} current="thread" />
			<TaskHeader task={page.task} relations={page.side.relations} pullRequests={page.side.pullRequests} />
			{#if error}
				<p class="error" role="alert">Could not read the task: {error}</p>
			{/if}
			{#if streamStatus === 'reconnecting'}
				<p class="notice" role="status">Live updates interrupted: reconnecting…</p>
			{:else if streamStatus === 'closed'}
				<p class="notice" role="status">
					Live updates stopped.
					<button type="button" onclick={() => page && connect(page)}>Reconnect</button>
				</p>
			{/if}
			{#if page.truncated}
				<p class="notice" role="note">The transcript is longer than this page reads: its oldest entries are shown.</p>
			{/if}
			<ol class="entries" aria-label="Thread">
				{#each items as item (item.kind === 'entry' ? `e${item.entry.id}` : `r${item.uid}`)}
					<li>
						{#if item.kind === 'entry'}
							<ThreadEntry
								entry={item.entry}
								progress={progress.get(item.entry.id)}
								onretract={commands ? (m) => commands && retract(commands, m) : undefined}
							/>
						{:else}
							{@const view = page.runs.get(item.uid)}
							{#if view}
								<RunBlock {view} onopen={readRun} />
								{#if runErrors[item.uid]}
									<p class="error" role="alert">Could not read the run's output: {runErrors[item.uid]}</p>
								{/if}
							{/if}
						{/if}
					</li>
				{:else}
					<li class="empty">Nothing in the thread yet.</li>
				{/each}
			</ol>
			{#if commands}
				{@const api = commands}
				<ReplyBox
					project={page.task.project}
					modes={page.side.messageModes}
					pending={pendingMessages}
					onsend={(mode, text) => sendMessage(api, mode, text)}
					onretry={(key) => void outbox.retry(key)}
					ondiscard={(key) => outbox.dismiss(key)}
				/>
				<CommandRow
					commands={applicable}
					sent={sentCommands}
					{busy}
					onsend={(spec) => sendCommand(api, spec)}
					onretry={(key) => void outbox.retry(key)}
					ondismiss={(key) => outbox.dismiss(key)}
				/>
			{/if}
		</section>
		<TaskSidebar id={page.task.id} runs={page.side.runs} subtasks={page.side.relations.subtasks} siblings={page.side.siblings} />
	</div>
{:else if error}
	<p class="error" role="alert">Could not read the task: {error}</p>
{:else}
	<p class="loading">Reading the task…</p>
{/if}

<style>
	.page {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 18rem;
		gap: var(--space-6);
		align-items: start;
		max-width: var(--page-wide);
	}
	@media (max-width: 60rem) {
		.page {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.thread {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.entries {
		list-style: none;
		margin: 0;
		padding: var(--space-4) 0 0;
		border-top: 1px solid var(--color-border);
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.empty,
	.loading {
		color: var(--color-muted);
	}
	.notice {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
