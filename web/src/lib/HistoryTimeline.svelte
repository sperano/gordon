<script lang="ts">
	// The history on one time axis: a row per lane, a dot per event, a bar
	// per run (solid between recorded ends; dashed when its start is not
	// recorded, or it ended without a recorded end time, then reaching the
	// axis's end). The list beside it is the
	// accessible reading; this is the picture.
	import { formatTime } from '../run/lib/format';
	import { LANES, type History, type HistoryRun, type Lane } from './history';

	let { history, now }: { history: History; now: number } = $props();

	const WIDTH = 1000;
	const LABEL_WIDTH = 90;
	const LANE_HEIGHT = 32;
	const AXIS_HEIGHT = 24;
	const DOT_RADIUS = 4;
	const BAR_HEIGHT = 10;
	/** Room left and right of the axis so the first and last dots show whole. */
	const PAD = 8;

	const height = LANES.length * LANE_HEIGHT + AXIS_HEIGHT;
	const from = $derived(history.from ?? now);
	const span = $derived(Math.max(1, (history.to ?? now) - from));

	function x(t: number): number {
		return LABEL_WIDTH + PAD + ((t - from) / span) * (WIDTH - LABEL_WIDTH - 2 * PAD);
	}

	function laneY(lane: Lane): number {
		return LANES.findIndex((l) => l.lane === lane) * LANE_HEIGHT + LANE_HEIGHT / 2;
	}

	function iso(t: number): string {
		return new Date(t).toISOString().replace(/\.\d{3}Z$/, 'Z');
	}

	/** A run's bar end: its end, now while running, the axis's end when unknown. */
	function barEnd(run: HistoryRun): number {
		if (run.end !== undefined) {
			return run.end;
		}
		return run.open === 'running' ? Math.max(run.at, now) : (history.to ?? run.at);
	}

	function tone(run: HistoryRun): string {
		if (run.open === 'running') {
			return 'running';
		}
		if (run.phase === 'succeeded') {
			return 'success';
		}
		return run.phase === 'failed' ? 'failure' : 'unknown';
	}
</script>

<svg class="timeline" viewBox="0 0 {WIDTH} {height}" role="img" aria-label="Timeline of the task's history">
	{#each LANES as l, i (l.lane)}
		<line class="grid" x1={LABEL_WIDTH} x2={WIDTH} y1={(i + 1) * LANE_HEIGHT} y2={(i + 1) * LANE_HEIGHT} />
		<text class="lane" x="0" y={laneY(l.lane) + 4}>{l.label}</text>
	{/each}
	{#each history.items as item (item.key)}
		{#if item.kind === 'run'}
			<rect
				class="bar {tone(item)}"
				class:dashed={item.open === 'unknown' || item.start !== 'started'}
				x={x(item.at)}
				y={laneY('agents') - BAR_HEIGHT / 2}
				width={Math.max(2, x(barEnd(item)) - x(item.at))}
				height={BAR_HEIGHT}
			><title>{item.label}</title></rect>
		{:else}
			<circle class="dot" cx={x(item.at)} cy={laneY(item.lane)} r={DOT_RADIUS}
				><title>{formatTime(iso(item.at))} · {item.label}</title></circle
			>
		{/if}
	{/each}
	<text class="axis" x={LABEL_WIDTH} y={height - 6}>{formatTime(iso(from))}</text>
	<text class="axis end" x={WIDTH} y={height - 6}>{formatTime(iso(from + span))}</text>
</svg>

<style>
	.timeline {
		width: 100%;
		height: auto;
		display: block;
	}
	.grid {
		stroke: var(--color-chart-grid);
	}
	.lane,
	.axis {
		fill: var(--color-muted);
		font-size: 12px;
	}
	.axis.end {
		text-anchor: end;
	}
	.dot {
		fill: var(--color-chart-event);
	}
	.bar.running {
		fill: var(--color-chart-running);
	}
	.bar.success {
		fill: var(--color-chart-success);
	}
	.bar.failure {
		fill: var(--color-chart-failure);
	}
	.bar.unknown {
		fill: var(--color-chart-unknown);
	}
	.bar.dashed {
		fill: none;
		stroke: var(--color-chart-unknown);
		stroke-dasharray: 4 3;
	}
</style>
