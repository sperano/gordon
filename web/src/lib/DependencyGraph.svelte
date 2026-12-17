<script lang="ts">
	import { taskNumber } from './tasknumber';
	// The subtasks as a blocked-by graph: a column per depth, an arrow from
	// each blocker to the task it holds back. Dropping a node on another
	// proposes a relation of the dragged task to the other, which the page
	// confirms before it saves; each node's Relate button proposes the same
	// from the keyboard. An edge sent and not read back yet is dashed.
	import StatusBadge from './StatusBadge.svelte';
	import { blockersOf, layout, nodeTone, NODE_HEIGHT, NODE_WIDTH, type GraphEdge } from './parent';
	import { threadHref, type TaskSummary } from './thread';

	interface Props {
		subtasks: TaskSummary[];
		edges: GraphEdge[];
		/** The blocked-by edges sent and not in Gordon's relation rows yet. */
		pending?: GraphEdge[];
		/** task was dropped on other; without it nothing is dragged. */
		onpropose?: (task: TaskSummary, other: TaskSummary) => void;
		/** Opens the relation form on task; without it the nodes have no button. */
		onrelate?: (task: TaskSummary) => void;
	}

	let { subtasks, edges, pending = [], onpropose, onrelate }: Props = $props();

	const placed = $derived(layout(subtasks, edges));
	const byId = $derived(new Map(subtasks.map((t) => [t.id, t])));
	const blockers = $derived(blockersOf(edges));
	const at = $derived(new Map(placed.nodes.map((n) => [n.task.id, n])));
	/** The pending edges between two nodes drawn, placed like the others. */
	const dashed = $derived(
		pending.flatMap((e) => {
			const from = at.get(e.blockedBy);
			const to = at.get(e.task);
			return from && to
				? [{ ...e, x1: from.x + NODE_WIDTH, y1: from.y + NODE_HEIGHT / 2, x2: to.x, y2: to.y + NODE_HEIGHT / 2 }]
				: [];
		})
	);
	let dragging = $state<TaskSummary | undefined>();
	let over = $state<string | undefined>();

	/** The blockers of task, as the node writes them. */
	function blockedBy(task: TaskSummary): string {
		const ids = (blockers.get(task.id) ?? []).flatMap((b) => {
			const t = byId.get(b);
			return t ? [taskNumber(t)] : [];
		});
		return ids.length > 0 ? `blocked by ${ids.join(', ')}` : 'starts by itself';
	}

	function start(e: DragEvent, task: TaskSummary) {
		e.dataTransfer?.setData('text/plain', task.id);
		if (e.dataTransfer) {
			e.dataTransfer.effectAllowed = 'link';
		}
		dragging = task;
	}

	function dragover(e: DragEvent, target: TaskSummary) {
		if (dragging === undefined || dragging.id === target.id) {
			return;
		}
		e.preventDefault();
		if (e.dataTransfer) {
			e.dataTransfer.dropEffect = 'link';
		}
		over = target.id;
	}

	function drop(e: DragEvent, target: TaskSummary) {
		const task = dragging;
		dragging = over = undefined;
		if (task === undefined || task.id === target.id) {
			return;
		}
		e.preventDefault();
		onpropose?.(task, target);
	}

	/** An edge as a curve from its blocker's right side to its task's left. */
	function path(e: { x1: number; y1: number; x2: number; y2: number }): string {
		const bend = Math.max(Math.abs(e.x2 - e.x1) / 2, NODE_WIDTH / 4);
		return `M ${e.x1} ${e.y1} C ${e.x1 + bend} ${e.y1}, ${e.x2 - bend} ${e.y2}, ${e.x2} ${e.y2}`;
	}
</script>

<div class="scroll">
	<div class="canvas" style:width="{placed.width}px" style:height="{placed.height}px">
		<svg width={placed.width} height={placed.height} aria-hidden="true">
			<defs>
				<marker id="graph-arrow" viewBox="0 0 10 10" refX="10" refY="5" markerWidth="8" markerHeight="8" orient="auto">
					<path d="M 0 0 L 10 5 L 0 10 z" class="head" />
				</marker>
			</defs>
			{#each placed.edges as e (`${e.task}<${e.blockedBy}`)}
				<path class="edge" d={path(e)} marker-end="url(#graph-arrow)" data-edge="{e.task}<{e.blockedBy}" />
			{/each}
			{#each dashed as e (`${e.task}<${e.blockedBy}`)}
				<path class="edge pending" d={path(e)} marker-end="url(#graph-arrow)" data-pending="{e.task}<{e.blockedBy}" />
			{/each}
		</svg>
		<ul aria-label="Dependency graph">
			{#each placed.nodes as n (n.task.id)}
				{@const tone = nodeTone(n.task, blockers.get(n.task.id) ?? [], byId)}
				<li
					class="node {tone}"
					class:over={over === n.task.id}
					data-tone={tone}
					style:left="{n.x}px"
					style:top="{n.y}px"
					style:width="{NODE_WIDTH}px"
					style:height="{NODE_HEIGHT}px"
					draggable={onpropose ? 'true' : 'false'}
					class:fixed={!onpropose}
					ondragstart={(e) => start(e, n.task)}
					ondragend={() => (dragging = over = undefined)}
					ondragover={(e) => dragover(e, n.task)}
					ondragleave={() => (over = undefined)}
					ondrop={(e) => drop(e, n.task)}
				>
					<span class="top">
						<span class="id">{taskNumber(n.task)}</span>
						<StatusBadge status={n.task.status} small />
						{#if onrelate}
							<button
								type="button"
								class="relate"
								aria-label={`Relate ${taskNumber(n.task)} ${n.task.title} to another subtask`}
								onclick={() => onrelate(n.task)}>Relate</button
							>
						{/if}
					</span>
					<a class="title" href={threadHref(n.task.id)} draggable="false">{n.task.title}</a>
					<span class="meta">{blockedBy(n.task)}</span>
				</li>
			{/each}
		</ul>
	</div>
</div>

<style>
	.scroll {
		overflow: auto;
		padding-bottom: var(--space-2);
	}
	.canvas {
		position: relative;
	}
	svg {
		position: absolute;
		inset: 0;
		overflow: visible;
	}
	.edge {
		fill: none;
		stroke: var(--color-muted);
		stroke-width: 1.5;
	}
	.edge.pending {
		stroke-dasharray: 6 4;
	}
	.head {
		fill: var(--color-muted);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.node {
		position: absolute;
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding: var(--space-2) var(--space-3);
		background: var(--color-surface);
		border: 2px solid var(--color-control-border);
		border-radius: var(--radius-sm);
		overflow: hidden;
		cursor: grab;
	}
	.node.fixed {
		cursor: default;
	}
	.relate {
		margin-left: auto;
		padding: 0 var(--space-2);
		font-size: var(--font-size-xs);
	}
	.node.running {
		border-color: var(--color-success);
	}
	.node.waiting {
		border-color: var(--color-warning);
	}
	.node.over {
		outline: var(--focus-ring);
	}
	.top {
		display: flex;
		gap: var(--space-2);
		align-items: baseline;
	}
	.id,
	.meta {
		color: var(--color-muted);
		font-size: var(--font-size-xs);
	}
	.title {
		font-weight: 600;
		overflow: hidden;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
	}
</style>
