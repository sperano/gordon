<script lang="ts">
	// A task's status in its colour (app.css --color-status-*). The large
	// badge, the task page's, leads with the status's icon and sits before
	// the title.
	import { STATUS_ICON_VIEWBOX, statusIcon } from './statusicon';
	import { statusLabel, statusTone, type TaskStatus } from './thread';

	let {
		status,
		small = false,
		large = false
	}: { status: TaskStatus; small?: boolean; large?: boolean } = $props();
</script>

<span class="status {statusTone(status)}" class:small class:large
	>{#if large}<svg class="icon" viewBox={STATUS_ICON_VIEWBOX} aria-hidden="true"
			>{#each statusIcon(status) as d (d)}<path {d} />{/each}</svg
		>{/if}{statusLabel(status)}</span
>

<style>
	.status {
		border-radius: var(--radius-pill);
		padding: 0 var(--space-3);
		font-weight: 600;
		white-space: nowrap;
	}
	.small {
		padding: 0 var(--space-2);
		font-size: var(--font-size-sm);
	}
	.large {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1);
		padding: var(--space-1) var(--space-3);
		font-size: var(--font-size-md);
	}
	.icon {
		width: 1em;
		height: 1em;
		flex: none;
		fill: none;
		stroke: currentColor;
		stroke-width: 2.5;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
	.backlog {
		color: var(--color-status-backlog);
		background: var(--color-status-backlog-bg);
	}
	.queued {
		color: var(--color-status-queued);
		background: var(--color-status-queued-bg);
	}
	.running {
		color: var(--color-status-running);
		background: var(--color-status-running-bg);
	}
	.waiting-on-you {
		color: var(--color-status-waiting-on-you);
		background: var(--color-status-waiting-on-you-bg);
	}
	.review {
		color: var(--color-status-review);
		background: var(--color-status-review-bg);
	}
	.ready-to-merge {
		color: var(--color-status-ready-to-merge);
		background: var(--color-status-ready-to-merge-bg);
	}
	.done {
		color: var(--color-status-done);
		background: var(--color-status-done-bg);
		font-weight: 700;
	}
	.done:not(.large)::before {
		content: '✓ ';
	}
	.wont-do {
		color: var(--color-status-wont-do);
		background: var(--color-status-wont-do-bg);
	}
</style>
