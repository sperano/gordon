<script lang="ts">
	// The list's table: a row per task, the columns the owner chose, a
	// header click sorting by its column. The title cell also links the
	// task's agent pull requests.
	import { formatTime } from '../run/lib/format';
	import StatusBadge from './StatusBadge.svelte';
	import OriginChip from './OriginChip.svelte';
	import PullRequestLinks from './PullRequestLinks.svelte';
	import TagChip from './TagChip.svelte';
	import { parentTone } from './board';
	import { age, modeLabel, taskHref } from './inbox';
	import { COLUMN_LABELS, type ListColumn, type ListRow, type ListSort, type SortColumn } from './tasklist';
	import { taskNumber } from './tasknumber';

	interface Props {
		rows: ListRow[];
		columns: ListColumn[];
		sort: ListSort;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		onsort: (column: SortColumn) => void;
	}

	let { rows, columns, sort, now, onsort }: Props = $props();

	function ariaSort(column: ListColumn): 'ascending' | 'descending' | undefined {
		if (column !== sort.column) {
			return undefined;
		}
		return sort.direction === 'asc' ? 'ascending' : 'descending';
	}
</script>

<div class="scroll">
	<table>
		<thead>
			<tr>
				{#each columns as column (column)}
					<th scope="col" aria-sort={ariaSort(column)}>
						{#if column === 'flags'}
							{COLUMN_LABELS[column]}
						{:else}
							<button type="button" onclick={() => onsort(column)}>
								{COLUMN_LABELS[column]}
								{#if column === sort.column}<span aria-hidden="true">{sort.direction === 'asc' ? '▲' : '▼'}</span>{/if}
							</button>
						{/if}
					</th>
				{/each}
			</tr>
		</thead>
		<tbody>
			{#each rows as { task, parent, pullRequests } (task.id)}
				<tr class:archived={task.archived}>
					{#each columns as column (column)}
						<td class={column}>
							{#if column === 'id'}
								{taskNumber(task)}
							{:else if column === 'title'}
								<a href={taskHref(task)} data-row-link>{task.title}</a>
								{#each task.tags ?? [] as tag (tag.name)}<TagChip {tag} />{/each}
								<PullRequestLinks {pullRequests} />
							{:else if column === 'project'}
								{task.project}
							{:else if column === 'status'}
								<StatusBadge status={task.status} small />
							{:else if column === 'mode'}
								{modeLabel(task.mode)}
							{:else if column === 'agent'}
								{task.agent ?? ''}
							{:else if column === 'effort'}
								{task.effort ?? ''}
							{:else if column === 'parent'}
								{#if parent}
									<span class="stripe parent-{parentTone(parent.id)}"></span>
									<a href={taskHref(parent)}>{parent.title}</a>
								{/if}
							{:else if column === 'flags'}
								{#if task.archived}<span class="chip" title="Archived: read-only">archived</span>{/if}
								{#if task.local}<span class="chip warning">local</span>{/if}
								{#if task.manualSteps}<span class="chip attention">manual steps</span>{/if}
								<OriginChip origin={task.origin} />
							{:else if column === 'created'}
								<time datetime={task.createdAt} title={formatTime(task.createdAt)}>{age(task.createdAt, now)}</time>
							{:else if column === 'updated'}
								<time datetime={task.updatedAt} title={formatTime(task.updatedAt)}>{age(task.updatedAt, now)}</time>
							{/if}
						</td>
					{/each}
				</tr>
			{:else}
				<tr>
					<td class="empty" colspan={columns.length}>No task to list.</td>
				</tr>
			{/each}
		</tbody>
	</table>
</div>

<style>
	.scroll {
		overflow-x: auto;
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: var(--font-size-sm);
	}
	th,
	td {
		padding: var(--space-1) var(--space-3);
		text-align: left;
		border-bottom: 1px solid var(--color-border);
		vertical-align: baseline;
	}
	tbody tr:last-child td {
		border-bottom: none;
	}
	th {
		white-space: nowrap;
	}
	th button {
		padding: 0;
		font: inherit;
		font-weight: 700;
		color: inherit;
		background: none;
		border: none;
		cursor: pointer;
	}
	.id,
	.created,
	.updated,
	.empty {
		color: var(--color-muted);
		white-space: nowrap;
	}
	.title a {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.title :global(.tag),
	.title :global(.pr) {
		margin-left: var(--space-1);
	}
	.flags {
		white-space: nowrap;
	}
	.archived {
		opacity: 0.7;
	}
	.stripe {
		display: inline-block;
		width: var(--space-1);
		height: 1em;
		margin-right: var(--space-1);
		vertical-align: middle;
		border-radius: var(--radius-sm);
	}
	.parent-1 {
		background: var(--color-parent-1);
	}
	.parent-2 {
		background: var(--color-parent-2);
	}
	.parent-3 {
		background: var(--color-parent-3);
	}
	.parent-4 {
		background: var(--color-parent-4);
	}
	.parent-5 {
		background: var(--color-parent-5);
	}
	.parent-6 {
		background: var(--color-parent-6);
	}
</style>
