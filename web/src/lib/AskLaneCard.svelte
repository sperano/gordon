<script lang="ts">
	import { formatTime } from '../run/lib/format';
	import { age, taskHref } from './inbox';
	import { timeoutLabel, type AskLane, type AskTurn } from './settings';

	interface Props {
		project: string;
		/** The project's ask lane; null when the configuration gives it none. */
		lane: AskLane | null;
		now: () => number;
	}

	let { project, lane, now }: Props = $props();

	const uid = $props.id();
</script>

{#snippet turn(t: AskTurn | null, none: string)}
	{#if t}
		<time datetime={t.at} title={formatTime(t.at)}>{age(t.at, now())}</time>
		on <a href={taskHref({ id: t.task })}>task {t.task}</a>{#if t.status}, {t.status}{/if}
	{:else}
		{none}
	{/if}
{/snippet}

<section class="ask-lane" aria-labelledby={`${uid}-title`}>
	<h3 id={`${uid}-title`}>Warm pod (chat lane)</h3>
	{#if lane}
		<dl>
			<dt>Session</dt>
			<dd><code>{lane.session}</code></dd>
			<dt>Agent</dt>
			<dd>{lane.agent}</dd>
			<dt>Turn timeout</dt>
			<dd>{timeoutLabel(lane.turnTimeoutSeconds)}</dd>
			<dt>Last chat message</dt>
			<dd>{@render turn(lane.lastAsk, 'none yet')}</dd>
			<dt>Last reply</dt>
			<dd>{@render turn(lane.lastReply, 'none yet')}</dd>
		</dl>
		<p class="muted">
			Read-only here. The session's name, agent and turn timeout are {project}'s <code>ask_session</code> in the routing
			configuration, and the pod itself (image, idle suspend, clone) is deployed with Kelos: both change by a pull
			request to the deployment's repository. Whether the pod is running, idle or suspended is not shown: only the
			cluster knows, and this app does not read it. The last chat message and reply come from the tasks' transcripts.
		</p>
	{:else}
		<p class="muted">
			{project} has no chat lane: its routing configuration names no <code>ask_session</code>, so chat messages are refused and
			a new task in chat mode takes do. Adding one is a pull request to the deployment's repository (the routing entry
			and the Kelos Session it names).
		</p>
	{/if}
</section>

<style>
	.ask-lane {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
		background: var(--color-surface-sunken);
	}
	h3,
	dl,
	.muted {
		margin: 0;
	}
	dl {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		gap: var(--space-1) var(--space-4);
	}
	dt {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	dd {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
</style>
